import { cookies } from "next/headers";
import Home from "./home";

// This hint only selects a placeholder. Better Auth still checks the session
// and the API decides access before we render any protected content.
export default async function Page() {
  const jar = await cookies();
  const returning =
    jar.has("better-auth.session_token") ||
    jar.has("__Secure-better-auth.session_token");
  return <Home returning={returning} />;
}
