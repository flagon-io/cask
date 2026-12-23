import { SaxesParser } from "saxes";

async function readPlexXML(
  path: "users" | "resources?includeHttps=1",
  token: string,
  clientID: string,
  configure: (parser: SaxesParser<{ xmlns: false }>) => void,
) {
  const res = await fetch("https://plex.tv/api/" + path, {
    headers: {
      "X-Plex-Product": "Cask",
      "X-Plex-Client-Identifier": clientID,
      "X-Plex-Token": token,
      Accept: "application/xml",
    },
    cache: "no-store",
    redirect: "error",
    signal: AbortSignal.timeout(9000),
  });
  if (!res.ok || !res.body) throw Error();
  const parser = new SaxesParser({ xmlns: false } as const);
  parser.on("doctype", () => {
    throw Error();
  });
  configure(parser);
  let total = 0;
  const reader = res.body.getReader(),
    decoder = new TextDecoder();
  try {
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      total += value.length;
      if (total > 2 * 1024 * 1024) throw Error();
      parser.write(decoder.decode(value, { stream: true }));
    }
    parser.write(decoder.decode()).close();
  } finally {
    await reader.cancel().catch(() => {});
  }
}

// Keep server credentials scoped to their Device. Never associate an
// unrecognized or nested device's address with a different owner.
export async function xmlResources(token: string, clientID: string) {
  const devices: Record<string, unknown>[] = [];
  let connections: Record<string, string>[] | undefined;
  let depth = 0;
  await readPlexXML("resources?includeHttps=1", token, clientID, (parser) => {
    parser.on("opentag", ({ name, attributes }) => {
      depth++;
      if (depth === 1 && name !== "MediaContainer") throw Error();
      if (depth === 2 && name === "Device") {
        connections = [];
        devices.push({ ...attributes, connections });
      }
      if (depth === 3 && name === "Connection") connections?.push(attributes);
    });
    parser.on("closetag", () => {
      if (depth === 2) connections = undefined;
      depth--;
    });
  });
  return devices;
}

export { readPlexXML };
