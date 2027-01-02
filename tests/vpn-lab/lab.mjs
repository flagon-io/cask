import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { randomBytes } from "node:crypto";
import { once } from "node:events";
import { readFileSync, writeFileSync } from "node:fs";
import { connect } from "node:net";
import { createServer } from "node:https";
import { createServer as httpServer, get } from "node:http";
import { createServer as tlsServer } from "node:tls";
import { setTimeout as sleep } from "node:timers/promises";
import { torrent, seed } from "./torrent-peer.mjs";

const credentials = {
  cert: readFileSync("/setup/cert.pem"),
  key: readFileSync("/tmp/server.pem"),
};
const peer = "10.2.0.2";
let exits = 0;
const dns = tlsServer(credentials, (socket) => {
  assert.equal(socket.remoteAddress, peer);
  const upstream = connect(53, "127.0.0.1");
  socket.on("error", () => upstream.destroy());
  upstream.on("error", () => socket.destroy());
  socket.pipe(upstream).pipe(socket);
});
await once(dns.listen(853, "0.0.0.0"), "listening");
const exit = createServer(credentials, (req, res) => {
  assert.equal(req.socket.remoteAddress, peer);
  if (req.headers.host === "api.ipify.org") exits++;
  res.end("203.0.113.1");
});
await once(exit.listen(443, "0.0.0.0"), "listening");
const feed = httpServer((req, res) => {
  assert.equal(req.socket.remoteAddress, peer);
  res.end("feed");
});
await once(feed.listen(80, "203.0.113.1"), "listening");
async function checkProxy(name) {
  const hostname = name + ".example.org";
  const req = get({
    host: "198.51.100.8",
    port: 8888,
    path: "http://" + hostname + "/rss",
    headers: { Host: hostname },
    signal: AbortSignal.timeout(5000),
  });
  const [response] = await once(req, "response");
  let result = "";
  for await (const chunk of response) result += chunk;
  assert.equal(response.statusCode, 200);
  assert.equal(result, "feed");
  assert.ok(readFileSync("/tmp/dns.log", "utf8").includes(hostname));
  console.log("PASS proxy and DNS through the tunnel", name);
}
const protocol = process.env.PROTOCOL;
console.log("Testing", protocol);
writeFileSync(
  "/setup/gateway.json",
  JSON.stringify({
    provider: "custom",
    revision: 1,
    protocol,
    routes: { torrents: "vpn", sources: true, feeds: true, metadata: true },
    profile: readFileSync("/tmp/profile", "utf8"),
  }),
);
writeFileSync("/setup/ready", "");
const gateway = "http://198.51.100.8";
const headers = {
  Authorization: "Bearer " + process.env.CASK_VPN_TOKEN,
  "X-Cask-Admin": "true",
};
const control = (path) =>
  fetch(gateway + ":8094/v1/" + path, {
    headers,
    signal: AbortSignal.timeout(1500),
  });
async function until(label, check, seconds = 45) {
  for (let i = 0; i < seconds * 2; i++) {
    if (await check()) return console.log("PASS", label);
    await sleep(500);
  }
  throw Error("Timeout waiting for " + label);
}
async function healthy() {
  const response = await control("vpn").catch(() => null);
  if (!response?.ok) return false;
  const s = await response.json();
  return (
    s.state === "connected" &&
    s.exit_ip === "203.0.113.1" &&
    s.kill_switch === "blocked"
  );
}
const root = gateway + ":8091/v1/torrents/";
await until("healthy tunnel exit and firewall", healthy);
await checkProxy("before");
assert.ok(exits > 0);
await until(
  "VPN worker starts",
  async () => (await fetch(root).catch(() => null))?.status === 401,
);
const auth = {
  Authorization: "Bearer " + readFileSync("/state/token", "utf8"),
};
const release = torrent("Fixture.webm", [
  { bytes: randomBytes(4 * 1024 * 1024) },
]);
release.incoming = async () => {
  const socket = connect({
    host: peer,
    port: 42069,
    localAddress: "203.0.113.1",
  });
  await once(socket, "connect");
  return socket;
};
const path = root + release.hash;
assert.equal(
  (await fetch(path, { method: "POST", headers: auth, body: release.metainfo }))
    .status,
  201,
);
const status = async () => (await fetch(path, { headers: auth })).json();
const first = await seed(release, true);
const partial = async () => {
  const s = await status();
  return !s.complete && s.ready > 0 && s.ready === s.required;
};
await until("front and tail received over the tunnel", partial);
const range = await fetch(path + "/stream", {
  headers: { ...auth, Range: "bytes=0-32767" },
});
assert.equal(range.status, 206);
assert.ok(
  Buffer.from(await range.arrayBuffer()).equals(
    release.data.subarray(0, 32768),
  ),
);
console.log("PASS streaming before completion");
// Blackhole the tunnel while the seed has more data to offer.
const block = (op) =>
  execFileSync("iptables", [
    op,
    "INPUT",
    "-p",
    "udp",
    "--dport",
    "51820",
    "-j",
    "DROP",
  ]);
const outage = Date.now();
block("-I");
first.finish();
await until(
  "tunnel loss blocks routes",
  async () => (await control("routes/torrents")).status === 503,
);
for (const scope of ["sources", "feeds", "metadata"])
  assert.equal((await control("routes/" + scope)).status, 503);
await until("peer guard stopped engine", async () => {
  try {
    await fetch(root, { signal: AbortSignal.timeout(1000) });
    return false;
  } catch (error) {
    return error.cause?.code === "ECONNREFUSED";
  }
});
console.log("Stopped after", Date.now() - outage, "ms");
first.close();
block("-D");
await until("automatic tunnel recovery", healthy, 65);
await until("same incomplete job restored", async () => {
  const rows = await fetch(root, { headers: auth }).catch(() => null);
  if (!rows?.ok) return false;
  assert.deepEqual(
    (await rows.json()).map((r) => r.hash),
    [release.hash],
  );
  return partial();
});
await checkProxy("after");
const second = await seed(release);
second.finish();
await until("completed original job", async () => (await status()).complete);
const stream = await fetch(path + "/stream", { headers: auth });
assert.equal(stream.status, 200);
assert.ok(Buffer.from(await stream.arrayBuffer()).equals(release.data));
console.log("PASS verified all bytes after recovery");
second.close();
const packets = execFileSync("iptables", ["-nvxL", "OUTSIDE"], {
  encoding: "utf8",
});
assert.match(packets, /^\s*0\s+0\s+DROP/m);
console.log("PASS no new direct connections to lab outside the tunnel");
process.exit(0);
