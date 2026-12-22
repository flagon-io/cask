import {
  APIError,
  createAuthEndpoint,
  getSessionFromCtx,
} from "better-auth/api";
import { setSessionCookie } from "better-auth/cookies";
import { getJwtToken, type JwtOptions } from "better-auth/plugins/jwt";
import { createHmac, randomBytes } from "node:crypto";
import { z } from "zod";

const request = z.discriminatedUnion("action", [
  z
    .object({
      action: z.literal("start"),
      purpose: z.enum(["login", "link", "servers"]),
    })
    .strict(),
  z.object({ action: z.literal("poll") }).strict(),
  z.object({ action: z.literal("cancel") }).strict(),
  z
    .object({ action: z.literal("connect"), choice: z.string().max(64) })
    .strict(),
]);
const pin = z.object({
  id: z.number().int().positive(),
  code: z.string().min(6).max(256),
  authToken: z.string().min(1).nullish(),
});
const identity = z.object({
  uuid: z.string().min(1).max(128),
  username: z.string().min(1).max(128),
  email: z.email(),
});
const resource = z.object({
  name: z.string().trim().min(1).max(100),
  owned: z.literal(true),
  provides: z.string(),
  accessToken: z.string().min(1).max(1024),
  connections: z.array(z.unknown()),
});
const connection = z.object({
  uri: z.url(),
  local: z.boolean(),
  relay: z.boolean().optional(),
});
type Server = {
  id: string;
  name: string;
  url: string;
  token: string;
  local: boolean;
};
type Attempt = {
  purpose: "login" | "link" | "servers";
  sessionID?: string;
  expires: number;
  pin: z.infer<typeof pin>;
  servers?: Server[];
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
function serversFor(data: unknown): Server[] {
  if (!Array.isArray(data)) return unavailable();
  const servers: Server[] = [];
  for (const item of data) {
    const parsed = resource.safeParse(item);
    if (!parsed.success || !parsed.data.provides.split(",").includes("server"))
      continue;
    for (const address of parsed.data.connections) {
      const c = connection.safeParse(address);
      if (!c.success || c.data.relay) continue;
      const u = new URL(c.data.uri);
      if (
        u.protocol !== "https:" ||
        !u.hostname.endsWith(".plex.direct") ||
        u.username ||
        u.password ||
        u.pathname !== "/" ||
        u.search ||
        u.hash
      )
        continue;
      servers.push({
        id: random(),
        url: u.origin,
        name: parsed.data.name,
        token: parsed.data.accessToken,
        local: c.data.local,
      });
    }
  }
  return servers.sort((a, b) => Number(b.local) - Number(a.local));
}

type Config = {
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
          async function adminToken() {
            if (!current) deny("Sign in to continue.");
            const jwt = await getJwtToken(ctx, cfg.jwt);
            const me = z
              .object({
                admin: z.literal(true),
                subject: z.literal(current.user.id),
              })
              .safeParse(await api("me", jwt));
            if (!me.success)
              deny("Only a Cask administrator can connect a server.");
            return jwt;
          }
          if (input.action === "start") {
            if (input.purpose === "login") {
              if (current) deny("Sign out before switching accounts.");
              validateLogin(ctx.headers);
            } else {
              if (!current) deny("Sign in to continue.");
              if (input.purpose === "servers") await adminToken();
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
            if (input.action === "connect") {
              const server = a.servers?.find((s) => s.id === input.choice);
              if (a.purpose !== "servers" || !server)
                deny("Select a server from this authorization.");
              const jwt = await adminToken();
              active();
              attempts.delete(key);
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
                deny(
                  "Cask could not reach that Plex address. Check your network or choose another address.",
                );
              await api("catalog/connections", jwt, body);
              return ctx.json({ connected: true });
            }
            if (a.servers) deny("Choose a server to continue.");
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
            if (a.purpose === "servers") {
              const servers = serversFor(
                await plex("resources?includeHttps=1&includeRelay=0", token),
              );
              active();
              if (!servers.length)
                deny(
                  "No owned Plex server with a secure address was found. You can still connect manually.",
                );
              a.servers = servers;
              return ctx.json({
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
              deny("Plex did not return an account with an email address.");
            const { uuid, username, email } = profile.data;
            const adapter = ctx.context.internalAdapter;
            const account = { providerId: "plex", accountId: uuid };
            const linked = await adapter.findAccountByKey(account);
            if (a.purpose === "link") {
              if (!current) deny("Sign in to continue.");
              if (linked && linked.userId !== current.user.id)
                deny("This Plex account is linked to another Cask user.");
              if (!linked) {
                const accounts = await adapter.findAccountByUserId(
                  current.user.id,
                );
                if (accounts.some((a) => a.providerId === "plex"))
                  deny("A Plex account is already linked.");
                await adapter.linkAccount({
                  ...account,
                  userId: current.user.id,
                });
              }
              return ctx.json({ linked: true });
            }
            validateLogin(ctx.headers);
            let user = linked
              ? await adapter.findUserById(linked.userId)
              : null;
            if (!user) {
              if (linked || (!cfg.setupRequired() && !cfg.registrationAllowed))
                deny(
                  "Sign in locally and link Plex from your Cask account first.",
                );
              if (await adapter.findUserByEmail(email))
                deny("Sign in locally to link Plex to your existing account.");
              user = (
                await adapter.createOAuthUser(
                  { name: username, email, emailVerified: false },
                  account,
                )
              ).user;
            }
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
