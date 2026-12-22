// Test-only preload for a disposable Next.js subprocess. No production URL overrides.
const original = globalThis.fetch;
const pins = new Map();
let next = 0;
globalThis.fetch = async (input, init) => {
  const url = new URL(input.url ?? input);
  const headers = new Headers(init?.headers ?? input.headers);
  if (url.hostname === "plex.tv" || url.hostname === "clients.plex.tv") {
    if (
      headers.get("X-Plex-Product") !== "Cask" ||
      !headers.get("X-Plex-Client-Identifier")
    )
      return new Response(null, { status: 400 });
    if (
      url.pathname === "/api/v2/pins" &&
      init.method === "POST" &&
      url.searchParams.get("strong") === "true"
    ) {
      const id = ++next;
      const value = { id, code: "testing-strong-pin-" + id };
      pins.set(id, value);
      return Response.json(value);
    }
    if (url.pathname.startsWith("/api/v2/pins/")) {
      const pin = pins.get(+url.pathname.split("/").pop());
      const reply = Response.json(pin);
      pin.authToken = "fixture-plex-session";
      return reply;
    }
    if (headers.get("X-Plex-Token") !== "fixture-plex-session")
      return new Response(null, { status: 401 });
    if (url.pathname === "/api/v2/user")
      return Response.json({
        uuid: "fixture-plex-id",
        username: "Plex User",
        email: "fixture-plex@example.test",
      });
    if (url.pathname === "/api/v2/resources") {
      const server = {
        name: "Cinema",
        owned: true,
        provides: "server",
        accessToken: "fixture-plex-server",
        connections: [
          { uri: "https://127-0-0-1.example.plex.direct:32400", local: true },
          { uri: "http://127.0.0.1:32400", local: true },
          { uri: "https://plex.direct.example.test", local: false },
        ],
      };
      return Response.json([server, { ...server, owned: false }]);
    }
    throw Error("Unexpected Plex endpoint");
  }
  if (url.hostname === "gateway.invalid") {
    const bearer = headers.get("Authorization");
    if (!bearer?.startsWith("Bearer "))
      return new Response(null, { status: 401 });
    const claims = JSON.parse(Buffer.from(bearer.split(".")[1], "base64url"));
    if (url.pathname === "/api/v1/me")
      return Response.json({
        subject: claims.sub,
        admin: claims.caskRole === "owner",
      });
    const body = JSON.parse(init.body);
    if (
      body.apiKey !== "fixture-plex-server" ||
      body.url !== "https://127-0-0-1.example.plex.direct:32400" ||
      body.kind !== "plex"
    )
      return new Response(null, { status: 400 });
    return Response.json({ connected: true });
  }
  return original(input, init);
};
