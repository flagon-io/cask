import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { readFile, writeFile } from "node:fs/promises";

const base = process.env.CASK_SMOKE_URL ?? "http://localhost:8080";
const origin = new URL(base).origin;
const statePath = process.env.CASK_SMOKE_STATE_FILE;
const restarting = process.env.CASK_SMOKE_RESTART === "true";
const state = restarting ? JSON.parse(await readFile(statePath,"utf8")) : {email:`smoke-${randomUUID()}@example.test`,password:randomUUID()};
const {email,password}=state;
const jar = new Map();

async function request(path, {method = "GET", body, token, setupCode, expected = 200} = {}) {
  const headers = { Origin: origin };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (jar.size) headers.Cookie = [...jar].map(([k,v]) => `${k}=${v}`).join("; ");
  if (token) headers.Authorization = `Bearer ${token}`;
  if (setupCode) headers["X-Cask-Setup-Token"]=setupCode;
  const response = await fetch(new URL(path,base), {
    method, headers, body: body === undefined ? undefined : JSON.stringify(body),
    signal: AbortSignal.timeout(25000), redirect: "error",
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
assert.equal(health.services.discovery,"ok");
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
await request("/api/v1/requests",{expected:401});
await request("/api/v1/discovery/search?kind=movie",{expected:401});
await request("/api/v1/me",{token:"invalid.token.value",expected:401});
if(restarting) {
  assert.equal((await request("/api/auth/cask/setup")).setupRequired,false);
  await request("/api/auth/sign-in/email",{method:"POST",body:{email,password}});
  const {token}=await request("/api/auth/token");
  assert.equal((await request("/api/v1/me",{token})).admin,true);
  const list=await request("/api/v1/catalog/connections",{token});
  assert.ok(list.connections.some(c=>c.id===state.connectionId && c.name==="Renamed fixture" && c.hasApiKey));
  if(process.env.CASK_SMOKE_FIXTURE==="true"){
    assert.equal((await request("/api/v1/discovery/settings",{token})).configured,true);
    const savedRequests=await request("/api/v1/requests",{token});
    assert.equal(savedRequests.items.find(r=>r.id===state.requestId)?.status,"approved");
  }
  await request("/api/v1/catalog/connections/"+state.connectionId,{method:"DELETE",token});
  if(process.env.CASK_SMOKE_MEMBERS==="true"){
    await request("/api/auth/sign-out",{method:"POST"});
    await request("/api/auth/sign-up/email",{method:"POST",body:{name:"Member",email:`member-${randomUUID()}@example.test`,password}});
    const {token:memberToken}=await request("/api/auth/token");
    const member=await request("/api/v1/me",{token:memberToken});
    assert.equal(member.admin,false);
    assert.equal(member.catalogAccess,false);
    await request("/api/v1/catalog/connections",{token:memberToken,expected:403});
    await request("/api/v1/catalog/inventory",{token:memberToken,expected:403});
    if(process.env.CASK_SMOKE_FIXTURE==="true"){
      assert.equal((await request("/api/v1/requests",{token:memberToken})).total,0);
      await request("/api/v1/discovery/settings",{method:"PUT",token:memberToken,body:{token:"forbidden"},expected:403});
      await request("/api/v1/requests/"+state.requestId,{method:"PATCH",token:memberToken,body:{status:"cancelled"},expected:404});
      const own=await request("/api/v1/requests",{method:"POST",token:memberToken,body:{kind:"series",tmdbId:2000}});
      await request("/api/v1/requests/"+own.id,{method:"PATCH",token:memberToken,body:{status:"approved"},expected:403});
      assert.equal((await request("/api/v1/requests/"+own.id,{method:"PATCH",token:memberToken,body:{status:"cancelled"}})).status,"cancelled");
    }
    await request("/api/v1/catalog/connections",{method:"POST",token:memberToken,body:{kind:"radarr",name:"Forbidden",url:"http://localhost",apiKey:"not-a-secret"},expected:403});
  }
  console.log("PASS: owner, session signing keys and connections persisted across restart");
  process.exit(0);
}
assert.equal((await request("/api/auth/cask/setup")).setupRequired,true);
await request("/api/auth/sign-up/email", {method:"POST",body:{name:"Cask smoke test",email,password},expected:403});
const setupCode=(await readFile(process.env.CASK_SMOKE_SETUP_TOKEN_FILE ?? "./config/setup-token","utf8")).trim();
await request("/api/auth/sign-up/email", {method:"POST",body:{name:"Cask smoke test",email,password},setupCode});
assert.equal((await request("/api/auth/cask/setup")).setupRequired,false);
await request("/api/auth/sign-up/email", {method:"POST",body:{name:"Replay",email:`replay-${randomUUID()}@example.test`,password},setupCode,expected:403});
const session = await request("/api/auth/get-session");
assert.equal(session.user.email,email);
const {token} = await request("/api/auth/token");
assert.ok(token);
const me=await request("/api/v1/me",{token});
assert.equal(me.subject,session.user.id);
assert.equal(me.admin,true);
assert.equal(me.catalogAccess,true);
await request("/api/v1/catalog/connections",{expected:401});
if (process.env.CASK_SMOKE_FIXTURE === "true") {
  assert.equal((await request("/api/v1/discovery/settings",{token})).configured,false);
  await request("/api/v1/discovery/search?kind=movie",{token,expected:503});
  const settings=await request("/api/v1/discovery/settings",{method:"PUT",token,body:{token:"fixture-tmdb-token"}});
  assert.equal(settings.configured,true);assert.ok(!JSON.stringify(settings).includes("fixture-tmdb-token"));
  const search=await request("/api/v1/discovery/search?kind=movie&query=Discovery",{token});
  assert.equal(search.items[0].title,"Fixture Discovery Movie");
  const mediaRequest=await request("/api/v1/requests",{method:"POST",token,body:{kind:"movie",tmdbId:1000}});
  assert.equal(mediaRequest.status,"pending");
  await request("/api/v1/requests",{method:"POST",token,body:{kind:"movie",tmdbId:1000},expected:409});
  assert.equal((await request("/api/v1/requests/"+mediaRequest.id,{method:"PATCH",token,body:{status:"approved"}})).status,"approved");
  const inventory = await request("/api/v1/catalog/inventory",{token});
  assert.equal(inventory.total,3);
  assert.equal(inventory.sources.filter(s=>s.status==="connected").length,2);
  assert.equal(inventory.sources.filter(s=>s.status==="unavailable").length,1);
  assert.equal(inventory.items.find(i=>i.id==="shows:1")?.fileCount,12);
  const filtered = await request("/api/v1/catalog/inventory?kind=movie&query=Missing&limit=1",{token});
  assert.equal(filtered.total,1);
  assert.equal(filtered.items[0].fileState,"no_files");
  assert.ok(!JSON.stringify(inventory).includes("fixture-only-not-a-real-secret"));
  const fixtureBase=process.env.CASK_FIXTURE_BASE ?? "http://arr-fixture:7878";
  const body={kind:"radarr",name:"New fixture",url:fixtureBase+"/radarr",apiKey:"fixture-only-not-a-real-secret"};
  const tested=await request("/api/v1/catalog/connections/test",{method:"POST",token,body});
  assert.equal(tested.connected,true);
  assert.equal(tested.records,2);
  const saved=await request("/api/v1/catalog/connections",{method:"POST",token,body});
  assert.equal(saved.hasApiKey,true);
  assert.ok(!JSON.stringify(saved).includes(body.apiKey));
  let list=await request("/api/v1/catalog/connections",{token});
  assert.ok(list.connections.some(c=>c.id===saved.id));
  assert.ok(!JSON.stringify(list).includes(body.apiKey));
  assert.equal((await request("/api/v1/catalog/inventory",{token})).total,5);
  await request("/api/v1/catalog/connections/"+saved.id,{method:"PUT",token,body:{kind:"radarr",name:"Renamed fixture",url:fixtureBase+"/radarr"}});
  await request("/api/v1/catalog/connections/"+saved.id,{method:"PUT",token,body:{kind:"radarr",name:"Wrong destination",url:fixtureBase+"/other"},expected:400});
  if (statePath){
    await writeFile(statePath,JSON.stringify({...state,connectionId:saved.id,requestId:mediaRequest.id}),{mode:0o600});
  } else {
    assert.equal((await request("/api/v1/catalog/connections/"+saved.id,{method:"DELETE",token})).removed,true);
    assert.equal((await request("/api/v1/catalog/inventory",{token})).total,3);
  }
} else {
  assert.ok((await request("/api/v1/catalog/inventory",{token})).items);
}
const parts = token.split(".");
const signature = parts[2];
parts[2] = (signature[0] === "A" ? "B" : "A") + signature.slice(1);
await request("/api/v1/me",{token:parts.join("."),expected:401});
await request("/api/auth/sign-out",{method:"POST"});
assert.equal(await request("/api/auth/get-session"),null);
await request("/api/auth/sign-in/email",{method:"POST",body:{email,password}});
assert.equal((await request("/api/auth/get-session")).user.id,session.user.id);

console.log("PASS: owner bootstrap, setup-token replay rejection, JWT, read-only inventory, connection management, access controls and sessions");
