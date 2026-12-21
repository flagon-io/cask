import createClient from "openapi-fetch";
import type { paths } from "./generated/api";
import { authClient } from "@/lib/auth-client";

// All domain calls use the public Go API on the same origin. Keep access
// tokens in memory and acquire a fresh token for authenticated requests.
export const apiClient = createClient<paths>({baseUrl: ""});

export async function authenticatedApiClient() {
  const {data,error} = await authClient.token();
  if (error || !data?.token) throw new Error("Unable to obtain an API access token");
  return createClient<paths>({
    baseUrl:"",
    headers:{Authorization:`Bearer ${data.token}`},
  });
}
