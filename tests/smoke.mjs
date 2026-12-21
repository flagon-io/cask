import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";

const base = process.env.CASK_SMOKE_URL ?? "http://localhost:8080";
const origin = new URL(base).origin;
const email = `smoke-${randomUUID()}@example.test`;
const password = randomUUID();
const jar = new Map();

async function request(path, {method = "GET", body, token, expected = 200} = {}) {
  const headers = { Origin: origin };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (jar.size) headers.Cookie = [...jar].map(([k,v]) => `${k}=${v}`).join("; ");
  if (token) headers.Authorization = `Bearer ${token}`;
  const response = await fetch(new URL(path,base), {
    method, headers, body: body === undefined ? undefined : JSON.stringify(body),
    signal: AbortSignal.timeout(10000), redirect: "error",
  });
  for (const cookie of response.headers.getSetCookie()) {
    const [pair] = cookie.split(";");
    const equals = pair.indexOf("=");
    if (equals < 0) continue;
    const name = pair.slice(0,equals);
    const value = pair.slice(equals+1);
    if (value) jar.set(name,value); else jar.delete(name);
  }
  assert.equal(response.status, expected, `${method} ${path}: expected ${expected}, got ${response.status}`);
  return response.headers.get("content-type")?.includes("json") ? response.json() : response.text();
}

const health = await request("/healthz");
assert.equal(health.status,"ok");
assert.equal(health.services.catalog,"ok");
assert.equal((await request("/api/v1/status")).name,"Cask");
assert.match(await request("/"), /Cask/);
const spec = await request("/api/v1/openapi.json");
assert.ok(spec.paths["/api/v1/me"]);
assert.ok(spec.paths["/api/v1/catalog/inventory"]);
assert.equal(spec.components.securitySchemes.bearerAuth.scheme,"bearer");
await request("/api/v1/docs");
await request("/api/v1/not-a-route",{expected:404});
await request("/api/v1/me",{expected:401});
await request("/api/v1/catalog/inventory",{expected:401});
await request("/api/v1/me",{token:"invalid.token.value",expected:401});
await request("/api/auth/sign-up/email", {method:"POST",body:{name:"Cask smoke test",email,password}});
const session = await request("/api/auth/get-session");
assert.equal(session.user.email,email);
const {token} = await request("/api/auth/token");
assert.ok(token);
assert.equal((await request("/api/v1/me",{token})).subject,session.user.id);
if (process.env.CASK_SMOKE_FIXTURE === "true") {
  const inventory = await request("/api/v1/catalog/inventory",{token});
  assert.equal(inventory.total,3);
  assert.equal(inventory.sources.filter(s=>s.status==="connected").length,2);
  assert.equal(inventory.sources.filter(s=>s.status==="unavailable").length,1);
  assert.equal(inventory.items.find(i=>i.id==="shows:1")?.fileCount,12);
  const filtered = await request("/api/v1/catalog/inventory?kind=movie&query=Missing&limit=1",{token});
  assert.equal(filtered.total,1);
  assert.equal(filtered.items[0].fileState,"no_files");
  assert.ok(!JSON.stringify(inventory).includes("fixture-only-not-a-real-secret"));
} else {
  await request("/api/v1/catalog/inventory",{token,expected:403});
}
const parts = token.split(".");
const signature = parts[2];
parts[2] = (signature[0] === "A" ? "B" : "A") + signature.slice(1);
await request("/api/v1/me",{token:parts.join("."),expected:401});
await request("/api/auth/sign-out",{method:"POST"});
assert.equal(await request("/api/auth/get-session"),null);
await request("/api/auth/sign-in/email",{method:"POST",body:{email,password}});
assert.equal((await request("/api/auth/get-session")).user.id,session.user.id);
console.log("PASS: gateway, catalog, web, OpenAPI, sign-up, session, JWT verification, tamper rejection, inventory authorization, sign-out and sign-in");
