import createClient from "openapi-fetch";
import type { paths } from "./generated/api";
import { authClient } from "@/lib/auth-client";

export const apiClient = createClient<paths>({ baseUrl: "" });

// Share one token request across concurrent reads and short bursts of UI
// activity. The server issues five-minute JWTs. Keep them in tab memory only
// and refresh well before expiry, including during steady background polling.
const reuseMs = 20_000;
type Lease = { session: string; until: number; token: Promise<string> };
let current: Lease | undefined;

function sessionID(): string | undefined {
  return authClient.$store.atoms.session.get()?.data?.session?.id;
}

function invalidate() {
  current = undefined;
}

if (typeof window !== "undefined") {
  authClient.$store.listen("$sessionSignal", invalidate);
  window.addEventListener("pagehide", invalidate);
  document.addEventListener("visibilitychange", invalidate);
}

async function issue() {
  const { data, error } = await authClient.token();
  if (error || !data?.token)
    throw new Error("Unable to obtain an API access token");
  return data.token;
}

export async function authenticatedApiClient(page?: string) {
  const id = sessionID();
  const now = Date.now();
  if (!id || current?.session !== id || current.until <= now) {
    current = undefined;
    if (id) current = { session: id, until: now + reuseMs, token: issue() };
  }
  const lease = current;
  let token: string;
  try {
    token = await (lease?.token ?? issue());
    if (id !== sessionID()) throw new Error("Session changed");
  } catch (error) {
    if (current === lease) invalidate();
    throw error;
  }
  const client = createClient<paths>({
    baseUrl: "",
    headers: { Authorization: `Bearer ${token}` },
  });
  client.use({
    onRequest({ request }) {
      if (!page) return;
      const url = new URL(page, window.location.origin);
      if (
        request.method !== "GET" ||
        url.origin !== window.location.origin ||
        url.pathname !== new URL(request.url).pathname ||
        url.username ||
        url.password
      )
        throw new Error("Invalid pagination link");
      return new Request(url, {
        headers: request.headers,
        signal: request.signal,
        cache: "no-store",
        redirect: "error",
      });
    },
    onResponse({ response }) {
      if (response.status === 401 && current === lease) invalidate();
    },
  });
  return client;
}

export type PageLinks = { next?: string; prev?: string };

// Only consume the RFC 8288 relations emitted by Cask. Leave cursors opaque.
export function pageLinks(response: Response): PageLinks {
  const links: PageLinks = {};
  for (const match of (response.headers.get("Link") ?? "").matchAll(
    /<([^>]+)>;\s*rel="(prev|next)"/g,
  )) {
    links[match[2] as keyof PageLinks] = match[1];
  }
  return links;
}
