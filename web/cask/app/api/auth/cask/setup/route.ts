import { getSetupStatus } from "@/lib/auth";
export const runtime = "nodejs";
export const dynamic = "force-dynamic";
export async function GET() {
  return Response.json(await getSetupStatus(), { headers: { "Cache-Control": "no-store" } });
}
