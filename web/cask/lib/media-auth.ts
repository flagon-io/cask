import { APIError, createAuthEndpoint, getSessionFromCtx } from "better-auth/api";
import { setSessionCookie } from "better-auth/cookies";
import { createHash, randomUUIDv7 } from "node:crypto";
import { z } from "zod";

const providers = ["jellyfin", "emby"] as const;
type Provider = (typeof providers)[number];

const request = z.object({
  action: z.enum(["link", "login"]),
  provider: z.enum(providers),
  username: z.string().trim().min(1).max(128),
  password: z.string().min(1).max(256),
}).strict();

// The operator sets the identity provider independently of catalog servers.
// An edited library connection must never redirect a member's password.
function endpoint(provider: Provider) {
  try {
    const url = new URL(process.env[provider === "jellyfin" ? "CASK_JELLYFIN_SIGN_IN_URL" : "CASK_EMBY_SIGN_IN_URL"] ?? "");
    if (url.protocol === "https:" && !url.username && !url.password && !url.search && !url.hash)
      return url.href.replace(/\/+$/, "");
  } catch { /* Not configured. */ }
}

export function signInServers(base: string) {
  const url = new URL(base);
  if (url.protocol !== "https:" && !["localhost", "127.0.0.1", "[::1]"].includes(url.hostname)) return [];
  return providers.filter(p => !!endpoint(p));
}

function denied(): never {
  throw new APIError("FORBIDDEN", { message: "Could not verify a linked account. Check the server password or link the account in Cask first." });
}
function unavailable(): never {
  throw new APIError("SERVICE_UNAVAILABLE", { message: "The sign-in server is unavailable. Try another sign-in method." });
}

async function authenticate(base: string, input: z.infer<typeof request>) {
  const emby = input.provider === "emby";
  const header = emby ? "X-Emby-Authorization" : "Authorization";
  const client = (emby ? "Emby" : "MediaBrowser") +
    ' Client="Cask", Device="Cask", DeviceId="' + randomUUIDv7() + '", Version="1.0"';
  const post = (path: string, options: RequestInit) => fetch(base + path, {
    method: "POST", redirect: "error", cache: "no-store", signal: AbortSignal.timeout(8000), ...options,
  });
  const res = await post("/Users/AuthenticateByName", {
    headers: { [header]: client, "Content-Type": "application/json" },
    body: JSON.stringify({ Username: input.username, Pw: input.password }),
  }).catch(unavailable);
  if (!res.ok) {
    await res.body?.cancel();
    if (res.status >= 500 || res.status === 429) unavailable();
    denied();
  }
  const reader = res.body?.getReader();
  if (!reader) unavailable();
  const chunks: Buffer[] = [];
  let bytes = 0;
  while (true) {
    const { value, done } = await reader.read().catch(unavailable);
    if (done) break;
    bytes += value.byteLength;
    if (bytes > 128 * 1024) {
      await reader.cancel();
      unavailable();
    }
    chunks.push(Buffer.from(value));
  }
  let profile;
  try { profile = JSON.parse(Buffer.concat(chunks).toString("utf8")); }
  catch { unavailable(); }
  const token = profile?.AccessToken;
  if (typeof token !== "string" || !/^[a-zA-Z0-9._~-]{8,1024}$/.test(token)) unavailable();
  // Each attempt has its own device ID. End only that temporary session.
  const logout = await post("/Sessions/Logout", {
    headers: { [header]: client + ', Token="' + token + '"', ...(emby ? {"X-Emby-Token": token} : {}) },
  }).catch(unavailable);
  await logout.body?.cancel();
  if (!logout.ok) unavailable();
  const identity = z.object({
    ServerId: z.string().min(1).max(128),
    User: z.object({
      Id: z.string().min(1).max(128),
      HasPassword: z.literal(true),
      Policy: z.object({ IsDisabled: z.literal(false) }),
    }),
  }).safeParse(profile);
  if (!identity.success) denied();
  return createHash("sha256").update(JSON.stringify([base, identity.data.ServerId, identity.data.User.Id])).digest("hex");
}

export function mediaAuth(base: string) {
  return {
    id: "cask-media",
    rateLimit: [{ pathMatcher: (path: string) => path === "/media-server", window: 60, max: 10 }],
    endpoints: {
      mediaServer: createAuthEndpoint("/media-server",
        { method: "POST", body: request, requireHeaders: true },
        async (ctx) => {
          ctx.setHeader("Cache-Control", "no-store");
          const { provider: providerId, action } = ctx.body;
          const server = endpoint(providerId);
          if (ctx.headers.get("origin") !== new URL(base).origin || !server || !signInServers(base).includes(providerId)) denied();
          const current = await getSessionFromCtx(ctx);
          if ((action === "link") !== !!current) denied();
          const accountId = await authenticate(server, ctx.body);
          const adapter = ctx.context.internalAdapter;
          const linked = await adapter.findAccountByKey({ providerId, accountId });
          if (current) {
            if (linked && linked.userId !== current.user.id) denied();
            if (!linked) {
              const accounts = await adapter.findAccountByUserId(current.user.id);
              if (accounts.some(a => a.providerId === providerId)) denied();
              try { await adapter.linkAccount({ providerId, accountId, userId: current.user.id }); }
              catch { denied(); }
            }
            return ctx.json({ linked: true });
          }
          if (!linked) denied();
          const user = await adapter.findUserById(linked.userId);
          if (!user) denied();
          const session = await adapter.createSession(user.id);
          await setSessionCookie(ctx, { session, user });
          return ctx.json({ signed_in: true });
        }),
    },
  };
}
