import { xmlResources } from "./plex-xml";
import {
  plexLinkRequired,
  sharedPeople,
  type Household,
  type PlexPerson,
} from "./household";
import {
  APIError,
  createAuthEndpoint,
  getSessionFromCtx,
} from "better-auth/api";
import { setSessionCookie } from "better-auth/cookies";
import { getJwtToken, type JwtOptions } from "better-auth/plugins/jwt";
import { createHmac, randomBytes } from "node:crypto";
import { isIPv4 } from "node:net";
import { z } from "zod";

const request = z.discriminatedUnion("action", [
  z
    .object({
      action: z.literal("start"),
      purpose: z.enum(["login", "link", "servers", "people"]),
    })
    .strict(),
  z.object({
    action: z.literal("members"),
    query: z.string().trim().max(160).optional(),
    cursor: z.string().min(1).max(256).optional(),
  }).strict(),
  z.object({ action: z.literal("memberAccess"), subject:z.string().min(1).max(256), suspended:z.boolean(), revision:z.number().int().nonnegative() }).strict(),
  z.object({ action: z.literal("requesterNames"), ids: z.array(z.string().min(1).max(256)).min(1).max(25) }).strict(),
  z.object({ action: z.literal("household") }).strict(),
  z
    .object({
      action: z.literal("issue"),
      label: z.string().trim().min(1).max(100),
    })
    .strict(),
  z.object({ action: z.literal("revoke"), id: z.uuid() }).strict(),
  z
    .object({ action: z.literal("invite"), choice: z.string().min(1).max(64) })
    .strict(),
  z.object({ action: z.literal("poll") }).strict(),
  z.object({ action: z.literal("cancel") }).strict(),
  z
    .object({
      action: z.literal("connect"),
      choice: z.string().max(64),
      confirmLan: z.boolean().optional(),
      linkSignIn: z.boolean().optional(),
    })
    .strict(),
]);
const pin = z.object({
  id: z.number().int().positive(),
  code: z.string().min(6).max(256),
  authToken: z.string().min(1).nullish(),
});
const identity = z.object({
  id: z.coerce.number().int().positive().optional(),
  uuid: z.string().min(1).max(128),
  username: z.string().trim().min(1).max(128).optional().catch(undefined),
  title: z.string().trim().min(1).max(128).optional().catch(undefined),
  email: z.email().optional().catch(undefined),
});
const flag = z
  .union([
    z.boolean(),
    z.literal(1),
    z.literal(0),
    z.literal("1"),
    z.literal("0"),
    z.literal("true"),
    z.literal("false"),
  ])
  .transform((v) => v === true || v === 1 || v === "1" || v === "true");
const resource = z.object({
  name: z.string().trim().min(1).max(100),
  owned: flag,
  clientIdentifier: z.string().min(1).max(256).nullish(),
  httpsRequired: flag.nullish(),
  provides: z.union([z.string(), z.array(z.string())]).nullish(),
  product: z.string().nullish(),
  accessToken: z.string().max(1024).nullish(),
  connections: z.array(z.unknown()).nullish(),
});
const connection = z.object({
  uri: z.url(),
  local: flag.nullish(),
  relay: flag.nullish(),
});
type Server = {
  id: string;
  name: string;
  url: string;
  token: string;
  local: boolean;
  machine?: string;
};
type Attempt = {
  purpose: "login" | "link" | "servers" | "people";
  people?: Map<string, PlexPerson>;
  sessionID?: string;
  expires: number;
  pin: z.infer<typeof pin>;
  servers?: Server[];
  signInUUID?: string;
  busy: boolean;
};
const random = () => randomBytes(24).toString("base64url");
function deny(message: string): never {
  throw new APIError("FORBIDDEN", { message });
}
function unavailable(): never {
  throw new APIError("SERVICE_UNAVAILABLE", {
    message: "Plex could not complete authorization. Please try again.",
  });
}
function privateAddress(host: string) {
  if (!isIPv4(host)) return false;
  const [a, b] = host.split(".").map(Number);
  return (
    a === 10 || (a === 172 && b >= 16 && b <= 31) || (a === 192 && b === 168)
  );
}
function serversFor(data: unknown, accountToken: string) {
  if (!Array.isArray(data)) return unavailable();
  const servers: Server[] = [];
  let owned = 0,
    shared = 0,
    unrecognized = 0;
  const found = new Set<string>();
  for (const item of data) {
    const parsed = resource.safeParse(item);
    if (!parsed.success) {
      unrecognized++;
      continue;
    }
    const r = parsed.data;
    const mediaServer =
      r.provides == null
        ? r.product === "Plex Media Server"
        : r.provides
            .toString()
            .split(",")
            .some((p) => p.trim().toLowerCase() === "server");
    if (!mediaServer) continue;
    if (!r.owned) {
      shared++;
      continue;
    }
    owned++;
    for (const raw of r.connections ?? []) {
      const c = connection.safeParse(raw);
      if (!c.success || c.data.relay) continue;
      const u = new URL(c.data.uri);
      if (u.username || u.password || u.pathname !== "/" || u.search || u.hash)
        continue;
      const secure =
        u.protocol === "https:" && u.hostname.endsWith(".plex.direct");
      const lan =
        c.data.local &&
        u.protocol === "http:" &&
        !r.httpsRequired &&
        privateAddress(u.hostname);
      if (!secure && !lan) continue;
      // A separate, token-free identity check is required for plain LAN
      // transport or when Plex omits an owned server's accessToken.
      const verify = !!lan || !r.accessToken;
      if (verify && !r.clientIdentifier) continue;
      if (found.has(u.origin)) continue;
      found.add(u.origin);
      servers.push({
        id: random(),
        name: r.name,
        url: u.origin,
        local: !!c.data.local,
        token: r.accessToken || accountToken,
        machine: verify ? r.clientIdentifier! : undefined,
      });
    }
  }
  const rank = (s: Server) => (s.url.startsWith("http:") ? 2 : s.local ? 0 : 1);
  servers.sort((a, b) => rank(a) - rank(b));
  return { servers, owned, shared, unrecognized };
}

async function matchesServer(server: Server) {
  if (!server.machine) return true;
  try {
    const res = await fetch(server.url + "/identity", {
      headers: { Accept: "application/json" },
      cache: "no-store",
      redirect: "error",
      signal: AbortSignal.timeout(4500),
    });
    if (!res.ok) return false;
    const data = await res.json();
    return data?.MediaContainer?.machineIdentifier === server.machine;
  } catch {
    return false;
  }
}

type Config = {
  household: Household;
  baseURL: string;
  secret: string;
  registrationAllowed: boolean;
  setupRequired: () => boolean;
  validSetupToken: (headers?: Headers) => boolean;
  jwt: JwtOptions;
};

export function plexAuth(cfg: Config) {
  const origin = new URL(cfg.baseURL).origin;
  const gateway = process.env.CASK_API_URL ?? "http://127.0.0.1:8080";
  const clientID = createHmac("sha256", cfg.secret)
    .update("cask:plex:client-id")
    .digest("hex")
    .slice(0, 32);
  const attempts = new Map<string, Attempt>();
  const cookie = "cask.plex";
  const attributes = {
    httpOnly: true,
    secure: origin.startsWith("https:"),
    sameSite: "lax" as const,
    path: "/api/auth/plex",
    maxAge: 300,
  };
  let starts = 0;
  async function plex(path: string, token?: string) {
    try {
      const url = path.startsWith("resources")
        ? "https://clients.plex.tv/api/v2/"
        : "https://plex.tv/api/v2/";
      const response = await fetch(url + path, {
        method: path.startsWith("pins?") ? "POST" : "GET",
        redirect: "error",
        cache: "no-store",
        signal: AbortSignal.timeout(9000),
        headers: {
          Accept: "application/json",
          "X-Plex-Product": "Cask",
          "X-Plex-Client-Identifier": clientID,
          "X-Plex-Version": "1.0",
          "X-Plex-Platform": "Web",
          ...(token ? { "X-Plex-Token": token } : {}),
        },
      });
      if (response.ok) return (await response.json()) as unknown;
    } catch {
      /* Never expose upstream responses or credentials. */
    }
    return unavailable();
  }
  async function discoverServers(token: string) {
    // Some accounts list devices only on the original Plex resource feed.
    // Apply exactly the same ownership and transport checks to both feeds.
    const results = [];
    for (const read of [
      () => plex("resources?includeHttps=1&includeRelay=0", token),
      () => xmlResources(token, clientID),
    ]) {
      try {
        const result = serversFor(await read(), token);
        if (result.servers.length) return result.servers;
        results.push(result);
      } catch {
        // Never include upstream errors, device records or tokens in messages.
      }
    }
    if (results.some((r) => r.owned))
      deny(
        "Plex found your server but provided no direct address Cask can use. Check Network settings in Plex or enter the server address manually.",
      );
    if (results.length < 2) unavailable();
    if (results.some((r) => r.unrecognized))
      deny(
        "Cask couldn’t verify all of the devices Plex returned. Try again or enter your server details manually.",
      );
    if (results.some((r) => r.shared))
      deny(
        "Plex only returned shared servers. Sign in with the account that owns your server.",
      );
    deny(
      "Plex returned no media servers. Check that your server is signed in and visible in Plex Web, then try again.",
    );
  }
  async function api(path: string, bearer: string, body?: unknown) {
    try {
      const r = await fetch(gateway + "/api/v1/" + path, {
        method: body ? "POST" : "GET",
        headers: {
          Authorization: "Bearer " + bearer,
          "Content-Type": "application/json",
        },
        body: body ? JSON.stringify(body) : undefined,
        cache: "no-store",
        redirect: "error",
        signal: AbortSignal.timeout(15000),
      });
      if (r.ok) return (await r.json()) as unknown;
    } catch {
      /* Only return a local message. */
    }
    return deny(
      "Cask could not verify administrator access or save the server. Check media connections.",
    );
  }
  function validateLogin(headers?: Headers) {
    if (cfg.setupRequired()) {
      if (!cfg.validSetupToken(headers))
        deny("Enter the Cask setup code first.");
    } else if (headers?.has("x-cask-setup-token"))
      deny("Setup has already completed.");
  }
  function expire(key: string) {
    const a = attempts.get(key);
    if (a && Date.now() >= a.expires) attempts.delete(key);
  }
  return {
    id: "cask-plex",
    endpoints: {
      plex: createAuthEndpoint(
        "/plex",
        { method: "POST", body: request, requireHeaders: true },
        async (ctx) => {
          if (ctx.headers.get("origin") !== origin)
            deny("Open Cask at its configured address.");
          ctx.setHeader("Cache-Control", "no-store");
          const input = ctx.body;
          const key = ctx.getCookie(cookie) ?? "";
          for (const k of attempts.keys()) expire(k);
          if (input.action === "cancel") {
            attempts.delete(key);
            ctx.setCookie(cookie, "", { ...attributes, maxAge: 0 });
            return ctx.json({ cancelled: true });
          }
          const current = await getSessionFromCtx(ctx);
          const adapter = ctx.context.internalAdapter;
          async function linkStatus(uuid: string) {
            if (!current) deny("Sign in to continue.");
            const existing = await adapter.findAccountByKey({
              providerId: "plex",
              accountId: uuid,
            });
            if (existing)
              return existing.userId === current.user.id ? "linked" : "taken";
            const methods = await adapter.findAccountByUserId(current.user.id);
            return methods.some((m) => m.providerId === "plex")
              ? "different"
              : "available";
          }
          async function linkPlex(uuid: string) {
            if (!current) deny("Sign in to continue.");
            const status = await linkStatus(uuid);
            if (status === "linked") return;
            if (status === "taken")
              deny("This Plex account is linked to another Cask user.");
            if (status === "different")
              deny(
                "You already use a different Plex account to sign in to Cask.",
              );
            await adapter.linkAccount({
              providerId: "plex",
              accountId: uuid,
              userId: current.user.id,
            });
          }
          async function adminToken() {
            if (!current) deny("Sign in to continue.");
            const jwt = await getJwtToken(ctx, cfg.jwt);
            const me = z
              .object({
                admin: z.literal(true),
                subject: z.literal(current.user.id),
              })
              .safeParse(await api("me", jwt));
            if (!me.success) deny("Only a Cask administrator can do that.");
            return jwt;
          }
          if (
            input.action === "memberAccess" ||
            input.action === "requesterNames" ||
            input.action === "members" ||
            input.action === "household" ||
            input.action === "issue" ||
            input.action === "revoke"
          ) {
            if (!current) deny("Sign in to continue.");
            await adminToken();
            if (input.action === "memberAccess") {
              cfg.household.setSuspended(current.user.id, input);
              return ctx.json({ suspended: input.suspended });
            }
            if (input.action === "requesterNames")
              return ctx.json(cfg.household.requesterNames(input.ids));
            if (input.action === "members")
              return ctx.json(cfg.household.directory(input.query ?? "", input.cursor ?? "", current.user.id));
            if (input.action === "issue")
              return ctx.json(
                cfg.household.invite(current.user.id, input.label),
              );
            if (input.action === "revoke") cfg.household.revoke(input.id);
            return ctx.json(cfg.household.list());
          }
          if (input.action === "start") {
            if (input.purpose === "login") {
              if (current) deny("Sign out before switching accounts.");
              validateLogin(ctx.headers);
            } else {
              if (!current) deny("Sign in to continue.");
              if (input.purpose === "servers" || input.purpose === "people")
                await adminToken();
            }
            attempts.delete(key);
            if (starts + attempts.size >= 128)
              throw new APIError("TOO_MANY_REQUESTS", {
                message: "Too many pending authorizations. Try again shortly.",
              });
            starts++;
            try {
              const started = pin.safeParse(await plex("pins?strong=true"));
              if (!started.success || started.data.authToken) unavailable();
              const nonce = random();
              attempts.set(nonce, {
                purpose: input.purpose,
                pin: started.data,
                sessionID: current?.session.id,
                expires: Date.now() + 300000,
                busy: false,
              });
              setTimeout(() => attempts.delete(nonce), 300000).unref();
              ctx.setCookie(cookie, nonce, attributes);
              const params = new URLSearchParams({
                clientID,
                code: started.data.code,
                "context[device][product]": "Cask",
              });
              return ctx.json({
                auth_url: "https://app.plex.tv/auth#?" + params,
              });
            } finally {
              starts--;
            }
          }
          const a = attempts.get(key);
          if (!a || a.sessionID !== current?.session.id || a.busy)
            deny("This Plex authorization has expired or is already in use.");
          const active = () => {
            if (attempts.get(key) !== a || Date.now() >= a.expires)
              deny("Start Plex authorization again.");
          };
          a.busy = true;
          try {
            if (input.action === "invite") {
              const person = a.people?.get(input.choice);
              if (!current || !person || a.purpose !== "people")
                deny("Choose a shared Plex account.");
              await adminToken();
              active();
              a.people?.delete(input.choice);
              return ctx.json(
                cfg.household.invite(current.user.id, person.name, person),
              );
            }
            if (input.action === "connect") {
              const server = a.servers?.find((s) => s.id === input.choice);
              if (a.purpose !== "servers" || !server)
                deny("Select a server from this authorization.");
              if (input.linkSignIn && !a.signInUUID)
                deny("Authorize your Plex account again to enable sign-in.");
              const jwt = await adminToken();
              active();
              if (server.url.startsWith("http:") && !input.confirmLan)
                deny(
                  "Confirm that you trust this local network before using HTTP.",
                );
              if (!(await matchesServer(server)))
                return ctx.json({
                  retry:
                    "The address did not identify the expected Plex server. Check its LAN address or select another connection.",
                });
              active();
              const body = {
                kind: "plex",
                name: server.name,
                url: server.url,
                apiKey: server.token,
              };
              const test = z
                .object({ connected: z.literal(true) })
                .safeParse(await api("catalog/connections/test", jwt, body));
              if (!test.success)
                return ctx.json({
                  retry:
                    "Cask could not reach that address. Check DNS and network access from the container, or choose another address.",
                });
              active();
              attempts.delete(key);
              await api("catalog/connections", jwt, body);
              // Saving the library and enabling personal sign-in are distinct
              // writes. Never ask for another server save if linking fails.
              if (input.linkSignIn && a.signInUUID) {
                try {
                  await linkPlex(a.signInUUID);
                  return ctx.json({ connected: true, linked: true });
                } catch {
                  return ctx.json({ connected: true, linked: false });
                }
              }
              return ctx.json({ connected: true });
            }
            if (a.servers || a.people) deny("Choose a result to continue.");
            const checked = pin.safeParse(await plex("pins/" + a.pin.id));
            active();
            if (
              !checked.success ||
              checked.data.id !== a.pin.id ||
              checked.data.code !== a.pin.code
            )
              unavailable();
            const token = checked.data.authToken;
            if (!token) return ctx.json({ pending: true });
            if (a.purpose === "people") {
              await adminToken();
              const [people, profile] = await Promise.all([sharedPeople(token, clientID),
                plex("user", token).then(data => identity.safeParse(data)).catch(() => undefined)]);
              const review = current && profile?.success ? cfg.household.review(current.user.id,profile.data.uuid,people) : undefined;
              active();
              a.people = new Map(people.map((person) => [random(), person]));
              return ctx.json({
                review,
                people: [...a.people].map(([choice, p]) => ({
                  choice,
                  name: p.name,
                })),
              });
            }
            if (a.purpose === "servers") {
              const [servers, profile] = await Promise.all([
                discoverServers(token),
                plex("user", token)
                  .then((data) => identity.safeParse(data))
                  .catch(() => undefined),
              ]);
              active();
              // Only use the identity verified by this PIN. Never use the
              // playback server credential or an email match as login proof.
              const account = profile?.success ? profile.data : undefined;
              const name =
                account?.username ?? account?.title ?? account?.email;
              const status = account
                ? await linkStatus(account.uuid)
                : "unavailable";
              active();
              if (account && name && status === "available")
                a.signInUUID = account.uuid;
              a.servers = servers;
              return ctx.json({
                sign_in: a.signInUUID
                  ? { status: "available", name, email: current?.user.email }
                  : { status: status === "linked" ? "linked" : "unavailable" },
                servers: servers.map(({ id, name, url, local }) => ({
                  id,
                  name,
                  url,
                  local,
                })),
              });
            }
            const profile = identity.safeParse(await plex("user", token));
            active();
            attempts.delete(key);
            ctx.setCookie(cookie, "", { ...attributes, maxAge: 0 });
            if (!profile.success)
              deny(
                "Plex did not return a valid account. Approve access with your personal Plex account.",
              );
            const { uuid, username, title, email } = profile.data;
            if (a.purpose === "link") {
              await linkPlex(uuid);
              cfg.household.recordPlex(uuid, profile.data.id);
              return ctx.json({ linked: true });
            }
            const account = { providerId: "plex", accountId: uuid };
            const linked = await adapter.findAccountByKey(account);
            validateLogin(ctx.headers);
            let user = linked
              ? await adapter.findUserById(linked.userId)
              : null;
            if (!user) {
              if (linked) deny("This Plex identity is unavailable.");
              if (!email) {
                if (!cfg.setupRequired()) plexLinkRequired();
                deny(
                  "Plex did not provide an email for the owner account. Use email and password to finish setup.",
                );
              }
              if (await adapter.findUserByEmail(email)) plexLinkRequired();
              const create = () =>
                adapter.createOAuthUser(
                  {
                    name: username ?? title ?? email,
                    email,
                    emailVerified: false,
                  },
                  account,
                );
              user = (
                await (cfg.setupRequired()
                  ? create()
                  : cfg.household.authorizePlex(
                      ctx.headers,
                      profile.data.id,
                      cfg.registrationAllowed,
                      create,
                    ))
              ).user;
            }
            cfg.household.recordPlex(uuid, profile.data.id);
            const session = await adapter.createSession(user.id);
            await setSessionCookie(ctx, { session, user });
            return ctx.json({ signed_in: true });
          } catch (e) {
            attempts.delete(key);
            if (e instanceof APIError) throw e;
            return unavailable();
          } finally {
            a.busy = false;
          }
        },
      ),
    },
  };
}
