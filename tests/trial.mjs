// Run only inside a new compose.trial.yml container with no host storage.
import assert from "node:assert/strict";
import {randomUUID} from "node:crypto";
import {once} from "node:events";
import {readFile} from "node:fs/promises";
import {createServer} from "node:http";

const mounts = (await readFile("/proc/mounts","utf8")).split("\n").map(line => line.split(" "));
for (const dir of ["/","/config","/library","/downloads","/data"]) {
  const mount = mounts.find(([,path]) => path === dir);
  assert.ok(mount, dir);
  if (dir !== "/") assert.equal(mount[2],"tmpfs",dir);
  assert.ok(mount[3].split(",").includes(dir === "/config" ? "rw" : "ro"),dir);
}
const origin = "http://127.0.0.1:18080";
assert.equal(process.env.CASK_BASE_URL,origin);
assert.equal(process.env.CASK_MANAGERS_READ_ONLY,"true");
const cookies = new Map();
let token;
async function request(path, body, expected = 200, headers = {}) {
  const response = await fetch("http://127.0.0.1:8080"+path,{
    method: body ? "POST" : "GET",
    headers: {Origin:origin, "Content-Type":"application/json", ...headers,
      ...(token && {Authorization:"Bearer "+token}),
      Cookie:[...cookies.values()].join("; ")},
    body: JSON.stringify(body), redirect:"error", signal:AbortSignal.timeout(15000),
  });
  for (const cookie of response.headers.getSetCookie())
    cookies.set(cookie.split("=")[0],cookie.split(";")[0]);
  assert.equal(response.status,expected,path);
  return response.json();
}

const setup = (await readFile("/config/setup-token","utf8")).trim();
await request("/api/auth/sign-up/email",{
  name:"Trial owner", email:randomUUID()+"@example.test", password:randomUUID(),
},200,{"X-Cask-Setup-Token":setup});
token = (await request("/api/auth/token")).token;
assert.ok(token);
assert.equal((await request("/api/v1/catalog/connections")).managers_read_only,true);
assert.equal((await request("/api/v1/acquisition/connections")).clients_read_only,true);
const apiKey = randomUUID();
const inventories = {
  "/radarr/api/v3/movie":[{id:1,title:"Film",tmdbId:100,monitored:true,hasFile:false}],
  "/sonarr/api/v3/series":[{id:2,title:"Series",tmdbId:200,tvdbId:300,monitored:true}],
};
const calls = [];
const fixture = createServer((req,res)=>{
  calls.push(req.method+" "+req.url);
  if (!inventories[req.url] || req.method !== "GET" || req.headers["x-api-key"] !== apiKey) {
    res.writeHead(403).end();
    return;
  }
  res.setHeader("Content-Type","application/json");
  res.end(JSON.stringify(inventories[req.url]));
});
fixture.listen(0,"127.0.0.1");
await once(fixture,"listening");
try {
  for (const kind of ["radarr","sonarr"]) {
    const url = "http://127.0.0.1:"+fixture.address().port+"/"+kind;
    const {id} = await request("/api/v1/catalog/connections",{kind,name:kind,url,apiKey});
    assert.ok(id);
    await request("/api/v1/catalog/connections/"+id+"/delegation-options",undefined,400);
  }
  const report = await request("/api/v1/catalog/comparison");
  assert.equal(report.managers_read_only,true);
  assert.deepEqual(report.groups.map(g=>g.kind).sort(),["movie","series"]);
  assert.equal(report.groups.find(g=>g.kind==="movie").records[0].file_count,0);
  assert.equal(report.groups.find(g=>g.kind==="series").records[0].tvdb_id,300);
  assert.deepEqual([...new Set(calls)].sort(),Object.keys(inventories).map(path=>"GET "+path).sort());
  console.log("PASS: isolated storage, owner setup, both manager inventories, blocked delegation and GET-only traffic");
} finally {
  fixture.close();
}
