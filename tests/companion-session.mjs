// Injected over stdin by tests/companion.mjs only, with fresh test credentials.
import assert from "node:assert/strict";
import {once} from "node:events";
import {readFile} from "node:fs/promises";
import {createServer} from "node:http";

async function verify({email,password,apiKey},first) {
  const origin="http://127.0.0.1:18081";
  assert.equal(process.env.CASK_BASE_URL,origin);
  const cookies=new Map();
  let token;
  async function request(path,body,headers={},expected=200) {
    const res=await fetch("http://127.0.0.1:8080"+path,{
      method:body?"POST":"GET",body:JSON.stringify(body),
      headers:{Origin:origin,"Content-Type":"application/json",Cookie:[...cookies.values()].join("; "),
        ...(token && {Authorization:"Bearer "+token}),...headers},
      signal:AbortSignal.timeout(15000),redirect:"error",
    });
    assert.equal(res.status,expected,path);
    for(const cookie of res.headers.getSetCookie()) cookies.set(cookie.split("=")[0],cookie.split(";")[0]);
    return res.json();
  }
  if(first){
    const setup=(await readFile("/config/setup-token","utf8")).trim();
    await request("/api/auth/sign-up/email",{name:"Owner",email,password},{"X-Cask-Setup-Token":setup});
  } else await request("/api/auth/sign-in/email",{email,password});
  token=(await request("/api/auth/token")).token;
  assert.ok(token);
  assert.equal((await request("/api/v1/acquisition/connections")).clients_read_only,true);
  const calls=new Set(),pages=new Set();
  const totalSize=1201;
  const fixture=createServer((req,res)=>{
    const url=new URL(req.url,"http://localhost");
    const path=url.pathname;
    const plex=path.startsWith("/plex/");
    calls.add(req.method);
    if(req.method!=="GET" || req.headers[plex?"x-plex-token":"x-api-key"]!==apiKey) return res.writeHead(403).end();
    let body;
    if(path==="/radarr/api/v3/movie") body=[{id:1,title:"Film",tmdbId:100,monitored:true,hasFile:true}];
    if(path==="/sonarr/api/v3/series") body=[{id:2,title:"Series",tmdbId:200,tvdbId:300,monitored:true}];
    if(path==="/plex/identity") body={MediaContainer:{machineIdentifier:"fixture"}};
    if(path==="/plex/library/sections") body={MediaContainer:{size:1,Directory:[{key:"1",type:"movie"}]}};
    if(path==="/plex/library/sections/1/all" && url.searchParams.get("includeGuids")==="1"){
      const offset=Number(req.headers["x-plex-container-start"]);
      const size=Math.min(totalSize-offset,Number(req.headers["x-plex-container-size"]));
      pages.add(offset);
      const Metadata=Array.from({length:size},(_,i)=>({ratingKey:String(1000+offset+i),type:"movie",
        title:"Movie "+(offset+i),Guid:[{id:"tmdb://"+(1000+offset+i)}]}));
      body={MediaContainer:{size,totalSize,offset,Metadata}};
    }
    if(!body) return res.writeHead(404).end();
    res.setHeader("Content-Type","application/json");
    res.end(JSON.stringify(body));
  });
  fixture.listen(17861,"127.0.0.1");
  await once(fixture,"listening");
  try {
    const path="/api/v1/catalog/connections";
    if(first) for(const kind of ["plex","radarr","sonarr"])
      await request(path,{kind,name:kind,url:"http://127.0.0.1:17861/"+kind,apiKey});
    const list=await request(path);
    assert.equal(list.managers_read_only,true);
    assert.equal(list.connections.length,3);
    assert.ok(!JSON.stringify(list).includes(apiKey));
    for(const conn of list.connections.filter(c=>c.kind!=="plex"))
      await request(path+"/"+conn.id+"/delegation-options",undefined,{},400);
    const inventory=await request("/api/v1/catalog/inventory");
    assert.equal(inventory.total,totalSize+3);
    assert.equal(inventory.sources.filter(s=>s.status==="connected").length,4);
    assert.deepEqual([...pages].sort((a,b)=>a-b),[0,500,1000]);
    const {tracks}=await request("/api/v1/playback/titles/movie-9845");
    assert.equal(tracks.length,1);
    const video="/api/v1/playback/files/"+tracks[0].id;
    const headers={Authorization:"Bearer "+token};
    const stream=await fetch("http://127.0.0.1:8080"+video+"/stream",{
      headers:{...headers,Range:"bytes=0-15"},signal:AbortSignal.timeout(10000),redirect:"error",
    });
    assert.equal(stream.status,206);
    assert.equal((await stream.arrayBuffer()).byteLength,16);
    if(first){
      const save=await fetch("http://127.0.0.1:8080"+video+"/progress",{
        method:"PUT",headers:{...headers,"Content-Type":"application/json"},
        body:JSON.stringify({seconds:5,duration:16,completed:false,revision:0}),
        signal:AbortSignal.timeout(10000),redirect:"error",
      });
      assert.equal(save.status,200);
      assert.equal((await save.json()).revision,1);
    } else {
      assert.equal(tracks[0].progress?.seconds,5);
      assert.equal(tracks[0].progress?.revision,1);
    }
    assert.deepEqual([...calls],["GET"]);
    console.log("PASS: local owner, 1,201 Plex movies, Radarr, Sonarr, manager guard and GET-only inventory");
  } finally {fixture.close()}
}
