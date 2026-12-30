import { existsSync } from "node:fs";
// Test-only preload for a disposable Next.js subprocess. No production URL overrides.
const original = globalThis.fetch;
const pins = new Map();
let next = 0;
globalThis.fetch = async (input, init) => {
  const url = new URL(input.url ?? input);
  const headers = new Headers(init?.headers ?? input.headers);
  if (url.hostname === "jellyfin.invalid" || url.hostname === "emby.invalid") {
    const emby = url.hostname === "emby.invalid";
    const auth = headers.get(emby ? "X-Emby-Authorization" : "Authorization");
    if (init?.method !== "POST" || init.redirect !== "error" || !auth?.startsWith(emby ? "Emby " : "MediaBrowser ") || url.search)
      return new Response(null,{status:400});
    if (url.pathname === "/server/Sessions/Logout" && auth.includes('Token="fixture-media-token"'))
      return new Response(null,{status:204});
    if (url.pathname !== "/server/Users/AuthenticateByName") return new Response(null,{status:404});
    const data=JSON.parse(init.body);
    if(data.Pw!=="fixture-password")return new Response("private",{status:401});
    if(data.Username==="offline")return new Response("private",{status:503});
    return Response.json({ServerId:data.Username==="changed"?"other":"fixture",
      User:{Id:data.Username==="unlinked"?"other":"same-id",HasPassword:data.Username!=="passwordless",
        Policy:{IsDisabled:data.Username==="disabled"}},AccessToken:"fixture-media-token"});
  }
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
    if (url.pathname === "/api/users" && existsSync(process.env.CASK_CONFIG_DIR+"/unshared"))
      return new Response("<MediaContainer/>");
    if (url.pathname === "/api/users")
      return new Response(
        '<MediaContainer><User id="42" username="Sam &amp; Co"/><User id="44" restricted="1" title="Managed"/><User title="No ID"/></MediaContainer>',
      );
    if (
      url.pathname === "/api/v2/user" &&
      existsSync(process.env.CASK_CONFIG_DIR + "/guest")
    ) {
      const id = existsSync(process.env.CASK_CONFIG_DIR + "/other") ? 43 : 42;
      return Response.json({
        id,
        uuid: "guest-" + id,
        username: "Sam & Co",
        email: "sam" + id + "@example.test",
      });
    }
    if (url.pathname === "/api/v2/user" && existsSync(process.env.CASK_CONFIG_DIR + "/minimal"))
      return Response.json({uuid:"fixture-plex-id", username:null});
    if (url.pathname === "/api/v2/user" && existsSync(process.env.CASK_CONFIG_DIR + "/offline"))
      return new Response(null, {status:503});
    if (url.pathname === "/api/v2/user")
      return Response.json({
        uuid: "fixture-plex-id",
        username: "Plex User",
        email: "fixture-plex@example.test",
      });
    const scenario = (name) => existsSync(process.env.CASK_CONFIG_DIR + "/" + name);
    if (url.pathname === "/api/resources" && url.hostname === "plex.tv" &&
        url.searchParams.get("includeHttps") === "1" && headers.get("Accept") === "application/xml") {
      if (scenario("invalid")) return new Response("<!DOCTYPE MediaContainer><MediaContainer/>");
      return new Response(`<MediaContainer>
        <Device name="Shared" owned="0" provides="server" accessToken="fixture-plex-server">
          <Connection uri="https://shared.example.plex.direct"/>
        </Device>
        ${scenario("shared") ? "" : `
        <Device name="TV &amp; Movies" owned="1" provides="player, server" clientIdentifier="machine" accessToken="fixture-plex-server">
          <Connection local="1" uri="http://192.168.1.42:32400" />
          <Connection local="1" relay="1" uri="http://192.168.1.43:32400" />
          <Connection local="0" uri="http://192.168.1.44:32400" />
        </Device>
        <Device name="Secure only" owned="1" httpsRequired="1" clientIdentifier="machine" provides="server">
          <Connection local="1" uri="http://192.168.1.45:32400" />
        </Device>`}
      </MediaContainer>`);
    }
    if (url.pathname === "/api/v2/resources") {
      if (scenario("invalid")) return new Response(null, { status: 503 });
      if (scenario("legacy") || scenario("shared")) return Response.json([]);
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
      const local = {
        ...server,
        owned: 1,
        provides: ["server"],
        clientIdentifier: "machine",
        name: "Home",
        connections: [
          { local: "1", relay: 0, uri: "http://192.168.1.42:32400" },
          { local: true, uri: "http://169.254.1.1:32400" },
          { local: true, uri: "http://example.com:32400" },
          { local: true, relay: true, uri: "http://10.1.2.3:32400" },
        ],
      };
      return Response.json([
        server,
        local,
        {
          ...local,
          httpsRequired: true,
          connections: [{ local: true, uri: "http://192.168.1.45:32400" }],
        },
        {
          ...local,
          owned: false,
          connections: [{ local: true, uri: "http://192.168.1.43:32400" }],
        },
      ]);
    }
    throw Error("Unexpected Plex endpoint");
  }
  if (
    url.origin === "http://192.168.1.42:32400" &&
    url.pathname === "/identity" &&
    !headers.has("X-Plex-Token")
  )
    return Response.json({ MediaContainer: { machineIdentifier: "machine" } });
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
      ![
        "https://127-0-0-1.example.plex.direct:32400",
        "http://192.168.1.42:32400",
      ].includes(body.url) ||
      body.kind !== "plex"
    )
      return new Response(null, { status: 400 });
    if (url.pathname === "/api/v1/catalog/connections" &&
        existsSync(process.env.CASK_CONFIG_DIR + "/save-failed"))
      return new Response(null, {status:503});
    return Response.json({ connected: true });
  }
  return original(input, init);
};
