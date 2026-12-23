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

export async function authenticatedApiClient() {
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
    onResponse({ response }) {
      if (response.status === 401 && current === lease) invalidate();
    },
  });
  return client;
}
