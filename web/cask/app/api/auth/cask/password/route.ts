import { getAuth } from "@/lib/auth";
import { MIN_PASSWORD_LENGTH } from "@/lib/password-policy";
import { z } from "zod";

export const runtime = "nodejs";
const input = z
  .object({ newPassword: z.string().min(MIN_PASSWORD_LENGTH).max(128) })
  .strict();

export async function POST(request: Request) {
  const reply = (message: string, status: number) =>
    Response.json(
      { message },
      { status, headers: { "Cache-Control": "no-store" } },
    );
  const headers = request.headers;
  if (
    headers.get("origin") !==
      new URL(process.env.CASK_BASE_URL ?? "http://localhost:8080").origin ||
    headers.get("content-type")?.split(";")[0] !== "application/json"
  )
    return reply("Open Cask at its configured address.", 403);
  const auth = await getAuth();
  const session = await auth.api.getSession({
    headers,
    query: { disableCookieCache: true },
  });
  if (
    !session ||
    Date.now() - session.session.createdAt.getTime() > 15 * 60 * 1000
  )
    return reply("Sign in again before adding a password.", 401);
  const parsed = input.safeParse(await request.json().catch(() => null));
  if (!parsed.success) return reply("Check the password length.", 400);
  try {
    await auth.api.setPassword({ headers, body: parsed.data });
    return reply("Password added. You can still sign in with Plex.", 200);
  } catch {
    return reply(
      "Could not add a password. Existing passwords cannot be replaced here.",
      400,
    );
  }
}
