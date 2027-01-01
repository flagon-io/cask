import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { readFile, writeFile } from "node:fs/promises";

const base = process.env.CASK_SMOKE_URL ?? "http://localhost:8080";
const origin = new URL(base).origin;
const playback=process.env.CASK_SMOKE_PLAYBACK==="true";
const playlist="/api/v1/playback/titles/series-82462";
async function checkPlayback(token){
  const {tracks}=await request(playlist,{token});
  assert.deepEqual(tracks.map(t=>[t.season,t.episode]),[[1,1],[1,2],[2,1]]);
  assert.ok(!JSON.stringify(tracks).includes("/TV/"));
  const queueInventory = await request("/api/v1/playback/subtitle-inventory",{token});
  assert.ok(queueInventory.videos.some(v=>v.track.id===tracks[2].id && v.searchable));
  assert.ok(!JSON.stringify(queueInventory).includes("/TV/"));
  const path="/api/v1/playback/files/"+tracks[2].id;
  if (!queueInventory.configured) {
    await request(path+"/subtitle-download",{method:"POST",token,body:{language:"en",kind:"full",selection:"0".repeat(64)},expected:403});
  }
  assert.equal((await request(path+"/format",{token})).video,"vp9");
  const url=base+path+"/stream";
  assert.equal((await fetch(url)).status,401);
  const headers={Authorization:"Bearer "+token};
  const first="/api/v1/playback/files/"+tracks[0].id;
  const {subtitles}=await request(first+"/format",{token});
  assert.equal(subtitles.length,2);
  const second="/api/v1/playback/files/"+tracks[1].id;
  const embedded=(await request(second+"/format",{token})).subtitles;
  assert.equal(embedded.length,1);
  assert.equal(embedded[0].embedded,true);
  assert.equal(embedded[0].language,"fra");
  const streamPath="/subtitles/"+embedded[0].id;
  assert.equal((await fetch(base+second+streamPath)).status,401);
  const cues=await fetch(base+second+streamPath,{headers});
  assert.equal(cues.status,200);
  assert.match(await cues.text(),/^WEBVTT[\s\S]*Bonjour/);
  assert.equal((await fetch(base+first+streamPath,{headers})).status,404);
  assert.equal(subtitles[0].variant,"sdh");
  const sub=base+first+"/subtitles/"+subtitles[0].id;
  assert.equal((await fetch(sub)).status,401);
  const caption=await fetch(sub,{headers});
  assert.equal(caption.status,200);
  assert.match(caption.headers.get("content-type"),/^text\/vtt/);
  assert.match(await caption.text(),/00:00:12\.300\n\[Music playing\]/);
  assert.equal((await fetch(base+path+"/subtitles/"+subtitles[0].id,{headers})).status,404);
  const uploads=path+"/subtitles";
  const upload={language:"es",variant:"forced",text:"1\n00:00:01,000 --> 00:00:08,000\n<i>Hola</i>"};
  if(!restarting){
    await request(uploads,{method:"POST",body:upload,expected:401});
    await request(uploads,{method:"POST",token,body:{...upload,text:"no cues"},expected:422});
    const added=await request(uploads,{method:"POST",token,body:upload});
    assert.ok(added.imported);
    assert.equal((await request(uploads,{method:"POST",token,body:upload})).id,added.id);
    await request(uploads,{method:"POST",token,body:{...upload,text:upload.text+"!"},expected:409});
  }
  const managed=(await request(path+"/format",{token})).subtitles;
  assert.equal(managed.length,1);
  const imported=managed[0];
  assert.ok(imported.imported && imported.language==="es" && imported.variant==="forced");
  const importedURL=uploads+"/"+imported.id;
  assert.equal(await request(importedURL,{token}),"WEBVTT\n\n00:00:01.000 --> 00:00:08.000\nHola\n\n");
  assert.equal((await request(first+"/subtitles/"+imported.id,{method:"DELETE",token})).removed,false);
  assert.equal((await request(first+"/subtitles/"+subtitles[0].id,{method:"DELETE",token})).removed,false);
  if(restarting){
    const replacement={...upload,replace_id:imported.id,text:upload.text.replace("Hola","Replacement")};
    await request(uploads,{method:"POST",token,body:{...replacement,text:"invalid"},expected:422});
    assert.match(await request(importedURL,{token}),/Hola/);
    const fresh=await request(uploads,{method:"POST",token,body:replacement});
    assert.equal((await request(uploads,{method:"POST",token,body:replacement})).id,fresh.id);
    await request(uploads,{method:"POST",token,body:{...replacement,text:upload.text},expected:409});
    assert.match(await request(uploads+"/"+fresh.id,{token}),/Replacement/);
    assert.equal((await request(uploads+"/"+fresh.id,{method:"DELETE",token})).removed,true);
    assert.equal((await request(importedURL,{method:"DELETE",token})).removed,false);
    await request(importedURL,{token,expected:404});
    console.log("PASS: subtitle import survived restart, scoped removal preserved local subtitles");
  }
  const head=await fetch(url,{method:"HEAD",headers});
  assert.equal(head.status,200);
  assert.equal(Number(head.headers.get("content-length")),tracks[2].bytes);
  const partial=await fetch(url,{headers:{...headers,Range:"bytes=0-15"}});
  assert.equal(partial.status,206);
  assert.equal(partial.headers.get("content-range"),"bytes 0-15/"+tracks[2].bytes);
  assert.equal((await partial.arrayBuffer()).byteLength,16);
  assert.equal((await fetch(url,{headers:{...headers,Range:"bytes=999999999-"}})).status,416);
  const body={seconds:5,duration:16,completed:false,revision:0};
  const inventory="/api/v1/catalog/inventory";
  const shelf=inventory+"?continue_watching=true";
  async function checkShelf(){
    const {continue_watching:entries}=await request(shelf,{token,extraHeaders:{"X-Cask-Subject":"other-viewer"}});
    assert.equal(entries.length,1);
    assert.equal(entries[0].track.id,tracks[2].id);
    assert.equal(entries[0].track.progress.seconds,5);
    for(const path of [inventory,shelf+"&kind=series",shelf+"&offset=1"])
      assert.equal((await request(path,{token})).continue_watching,undefined);
  }
  if(restarting){
    await checkShelf();
    assert.equal(tracks[2].progress.seconds,5);
    await request(path+"/progress",{method:"PUT",token,body:{...body,seconds:6},expected:409});
    await request(path+"/progress",{method:"PUT",token,body:{...body,seconds:0,revision:1}});
    assert.equal((await request(shelf,{token})).continue_watching,undefined);
  }else{
    const saved=await request(path+"/progress",{method:"PUT",token,body});
    assert.equal(saved.revision,1);
    await checkShelf();
    assert.deepEqual(await request(path+"/progress",{method:"PUT",token,body}),saved);
  }
  console.log("PASS: authenticated direct play, range seeking, private progress and revision checks");
}
const statePath = process.env.CASK_SMOKE_STATE_FILE;
const restarting = process.env.CASK_SMOKE_RESTART === "true";
const state = restarting ? JSON.parse(await readFile(statePath,"utf8")) : {email:`smoke-${randomUUID()}@example.test`,password:randomUUID()};
const {email,password}=state;
const jar = new Map();
function uuidV7(){
 const bytes=crypto.getRandomValues(new Uint8Array(16));let ts=Date.now();
 for(let i=5;i>=0;i--){bytes[i]=ts%256;ts=Math.floor(ts/256);}
 bytes[6]=(bytes[6]&15)|112;bytes[8]=(bytes[8]&63)|128;
 const h=Buffer.from(bytes).toString("hex");return h.slice(0,8)+"-"+h.slice(8,12)+"-"+h.slice(12,16)+"-"+h.slice(16,20)+"-"+h.slice(20);
}
async function waitNotifications(token, predicate){
 for(let attempt=0;attempt<40;attempt++){
  const overview=await request("/api/v1/notifications",{token});
  if(predicate(overview))return overview;
  if(overview.deliveries.some(d=>d.status==="failed"))throw Error("Unexpected failed fixture delivery");
  await new Promise(resolve=>setTimeout(resolve,500));
 }
 throw Error("Notification delivery did not complete");
}


async function waitFulfillment(token,id,predicate){
 for(let attempt=0;attempt<60;attempt++){
   const list=await request("/api/v1/requests",{token});
   const job=list.items.find(r=>r.id===id)?.fulfillment;
   if(job&&predicate(job))return job;
   if(job&&["blocked","needs_review"].includes(job.status))throw Error("Unexpected fulfillment status: "+JSON.stringify(job));
   await new Promise(resolve=>setTimeout(resolve,500));
 }
 throw Error("Fulfillment did not reach expected state: "+id);
}
async function enableRoute(token,kind,id,search=false){
 const options=await request("/api/v1/catalog/connections/"+id+"/delegation-options",{token});
 const root=options.root_folders[0], profile=options.quality_profiles[0];
 const body={is_enabled:true,target:{source_id:id,binding:options.binding,quality_profile_id:profile.id,root_folder_id:root.id,root_folder_path:root.path,search_on_add:search}};
 const path="/api/v1/fulfillment-routes/"+kind;
 await request(path,{method:"PUT",token,body,expected:428});
 await request(path,{method:"PUT",token,body:{...body,target:{...body.target,root_folder_path:"/not-a-real-root"}},extraHeaders:{"If-Match":'"rev-0"'},expected:409});
 const saved=await request(path,{method:"PUT",token,body,extraHeaders:{"If-Match":'"rev-0"'}});
 assert.equal(saved.is_enabled,true);assert.equal(saved.revision,1);
 await request(path,{method:"PUT",token,body,extraHeaders:{"If-Match":'"rev-0"'},expected:412});
 return saved;
}

async function request(path, {method = "GET", body, token, setupCode, extraHeaders = {}, expected = 200} = {}) {
  const headers = { Origin: origin, ...extraHeaders };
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
assert.equal(health.services.notifications,"ok");
assert.equal(health.services.acquisition,"ok");
assert.equal((await request("/api/v1/status")).name,"Cask");
assert.match(await request("/"), /Cask/);
const spec = await request("/api/v1/openapi.json");
assert.ok(spec.paths["/api/v1/me"]);
assert.ok(spec.paths["/api/v1/catalog/inventory"]);
assert.ok(spec.paths["/api/v1/notifications"]);
assert.ok(spec.paths["/api/v1/fulfillment-routes/{kind}"]);
assert.equal(spec.components.securitySchemes.bearerAuth.scheme,"bearer");
await request("/api/v1/docs");
await request("/api/v1/not-a-route",{expected:404});
await request("/api/v1/me",{expected:401});
await request("/api/v1/catalog/inventory",{expected:401});
await request("/api/v1/catalog/comparison",{expected:401});
await request("/api/v1/requests",{expected:401});
await request("/api/v1/notifications",{expected:401});
await request("/api/v1/acquisition/connections",{expected:401});
await request("/api/v1/acquisition/adapters",{expected:401});
await request("/api/v1/fulfillment-routes",{expected:401});
await request("/api/v1/discovery/search?kind=movie",{expected:401});
await request("/api/v1/me",{token:"invalid.token.value",expected:401});
const subtitleURL="/api/v1/subtitle-profiles";
const subtitlePreset={name:"Cinema captions",rules:[{language:"en",kind:"accessible"},{language:"fr",kind:"forced"}]};
await request(subtitleURL,{expected:401});
const profilesURL="/api/v1/quality-profiles";
const limits={name:"Cinema",quality:"2160p",fallback:"1080p",last_choice:"720p",codec:"h265",min_seeders:5,min_mib:512,max_gib:30,require_tmdb:true};
await request(profilesURL,{expected:401});
await request(profilesURL+"/presets",{expected:401});
if(restarting) {
  assert.equal((await request("/api/auth/cask/setup")).setupRequired,false);
  await request("/api/auth/sign-in/email",{method:"POST",body:{email,password}});
  const {token}=await request("/api/auth/token");
  if(playback)await checkPlayback(token);
  assert.equal((await request("/api/v1/me",{token})).admin,true);
  assert.deepEqual((await request(subtitleURL,{token})).items,[subtitlePreset]);
  const savedProfiles=await request(profilesURL,{token});
  assert.deepEqual(savedProfiles.items,[limits]);
  assert.equal(savedProfiles.revision,1);
  const list=await request("/api/v1/catalog/connections",{token});
  for(const kind of ["plex","jellyfin","emby"])assert.ok(list.connections.some(c=>c.kind===kind&&c.hasApiKey));
  const combined=await request("/api/v1/catalog/inventory",{token});
  for(const kind of ["plex","jellyfin","emby"])assert.ok(combined.sources.some(s=>s.kind===kind&&s.status==="connected"));
  const grouped=await request("/api/v1/catalog/inventory?group_titles=true",{token});
  const auth={headers:{Authorization:"Bearer "+token}};
  const titles="/api/v1/catalog/titles";
  const pageOne=await fetch(base+titles+"?group_titles=true&genre=Adventure&sort=recent&limit=1",auth);
  assert.equal(pageOne.status,200);
  const records=await pageOne.json();
  assert.equal(records.length,1);
  const next=pageOne.headers.get("link")?.match(/<([^>]+)>; rel="next"/)?.[1];
  assert.ok(next?.startsWith(titles+"?") && next.includes("genre=Adventure") && next.includes("limit=1"));
  const pageTwo=await fetch(base+next,auth);
  assert.equal(pageTwo.status,200);
  assert.notEqual((await pageTwo.json())[0].id,records[0].id);
  assert.ok(pageTwo.headers.get("link")?.includes('rel="prev"'));
  assert.ok(!pageTwo.headers.get("link")?.includes('rel="next"'));
  assert.equal((await fetch(base+next.replace("Adventure","Drama"),auth)).status,422);
  assert.equal((await fetch(base+titles+"?limit=101",auth)).status,422);
  const poster="/api/v1/catalog/posters/"+grouped.items.find(i=>i.tmdbId===1002).poster_id;
  assert.equal((await fetch(base+poster)).status,401);
  const art=await fetch(base+poster,auth);
  assert.equal(art.headers.get("content-type"),"image/png");
  assert.match(art.headers.get("cache-control"),/private/);
  console.log("PASS: bare title lists, cursor scope checks, limit and poster authorization");
  assert.equal(grouped.items.filter(i=>i.tmdbId===100).length,1);
  assert.equal(grouped.items.find(i=>i.tmdbId===100).other_sources.length,2);
  assert.equal(combined.items.filter(i=>i.tmdbId===100).length,3);
  assert.ok(combined.items.some(i=>i.tmdbId===100&&i.sourceRecordId==="42"));
  assert.equal(combined.items.find(i=>i.tmdbId===100&&i.sourceRecordId==="42").players[0].url,"https://watch.example/emby/web/index.html#!/item?id=42&context=home&serverId=fixture");
  assert.ok(combined.items.some(i=>i.players?.some(p=>p.url==="https://watch.example/jellyfin/web/index.html#!/details?id=0123456789abcdef0123456789abcdef&context=home&serverId=fixture")));
  assert.ok(!JSON.stringify(combined).includes("fixture-emby-token"));
  assert.ok(!JSON.stringify(list).includes("fixture-emby-token"));
  assert.ok(list.connections.some(c=>c.id===state.connectionId && c.name==="Renamed fixture" && c.hasApiKey));
  if(process.env.CASK_SMOKE_FIXTURE==="true"){
    assert.equal((await request("/api/v1/discovery/settings",{token})).configured,true);
    const acquisition=await request("/api/v1/acquisition/connections",{token});
    const sourceHealth=acquisition.items.find(c=>c.kind==="torznab")?.health;
    assert.ok(sourceHealth?.search?.last_success && sourceHealth?.probe?.last_success);
    assert.equal(sourceHealth.search.consecutive_failures,0);
    assert.equal(acquisition.items.length,6);assert.ok(acquisition.items.some(c=>c.kind==="torznab"&&c.has_secret));
    assert.ok(!JSON.stringify(acquisition).includes("fixture-indexer-key"));
    assert.equal((await request("/api/v1/acquisition/transfers",{token})).items.length,4);
    const savedRequests=await request("/api/v1/requests",{token});
    assert.equal(savedRequests.items.find(r=>r.id===state.requestId)?.status,"approved");
    assert.equal(savedRequests.items.find(r=>r.id===state.requestId)?.fulfillment?.status,"delegated");
    assert.equal((await request("/api/v1/fulfillment-routes/movie",{token})).is_enabled,true);
    const policy=await request("/api/v1/requests/policy",{token});
    assert.equal(policy.memberDefault,"approval_required");
    assert.equal(policy.grants[0].subject,"fixture-override");
    const notifications=await request("/api/v1/notifications",{token});
    assert.ok(notifications.destinations.some(d=>d.id===state.destinationId&&d.has_webhook&&d.media_kind==="movie"&&d.approval_filter==="manual"));
    assert.ok(notifications.deliveries.some(d=>d.event_type==="request.approved"&&d.status==="delivered"));
    assert.equal((await request("/api/v1/discovery/media/movie/1002",{token})).availability,"on_server");
    assert.equal((await request("/api/v1/discovery/media/series/2001",{token})).availability,"on_server");
  }
  await request("/api/v1/catalog/connections/"+state.connectionId,{method:"DELETE",token});
  if(process.env.CASK_SMOKE_MEMBERS==="true"){
    await request("/api/auth/sign-out",{method:"POST"});
    await request("/api/auth/sign-up/email",{method:"POST",body:{name:"Member",email:`member-${randomUUID()}@example.test`,password}});
    const {token:memberToken}=await request("/api/auth/token");
    if(playback)await request("/api/v1/playback/files/"+"1".repeat(64)+"/subtitles/"+"2".repeat(64),{token:memberToken,expected:403});
    if(playback){
      await request("/api/v1/playback/subtitle-inventory",{token:memberToken,expected:403});
      await request("/api/v1/playback/files/"+"1".repeat(64)+"/subtitle-search?language=en&kind=full",{token:memberToken,expected:403});
      await request("/api/v1/playback/files/"+"1".repeat(64)+"/subtitle-download",{method:"POST",token:memberToken,body:{language:"en",kind:"full",selection:"0".repeat(64)},expected:403});
      const blocked="/api/v1/playback/files/"+"1".repeat(64)+"/subtitles";
      const memberOptions={token:memberToken,extraHeaders:{"X-Cask-Admin":"true"},expected:403};
      await request(blocked,{...memberOptions,method:"POST",body:{language:"fr",text:"00:00.100 --> 00:01.000\nHi"}});
      await request(blocked+"/"+"2".repeat(64),{...memberOptions,method:"DELETE"});
    }
    if(playback)await request(playlist,{token:memberToken,extraHeaders:{"X-Cask-Admin":"true"},expected:403});
    await request(profilesURL+"/presets",{token:memberToken,expected:403});
    await request(profilesURL+"/presets",{method:"PUT",token:memberToken,extraHeaders:{"If-Match":'"rev-1"'},body:{digest:"a".repeat(64),choices:[{name:"Cinema"}]},expected:403});
    const member=await request("/api/v1/me",{token:memberToken});
    assert.equal(member.admin,false);
    await request("/api/v1/members/access",{method:"POST",token:memberToken,body:{subjects:["test"]},expected:403});
    await request("/api/v1/members/request-grant",{method:"PUT",token:memberToken,body:{subject:"test"},expected:403});
    assert.equal(member.catalogAccess,false);
    await request("/api/v1/catalog/connections",{token:memberToken,expected:403});
    await request("/api/v1/acquisition/connections",{token:memberToken,extraHeaders:{"X-Cask-Admin":"true"},expected:403});
    await request("/api/v1/acquisition/adapters",{token:memberToken,expected:403});
    await request("/api/v1/catalog/inventory",{token:memberToken,expected:403});
    await request("/api/v1/monitors",{token:memberToken,expected:403});
    await request("/api/v1/monitors/file-checks/schedule",{method:"PUT",token:memberToken,extraHeaders:{"If-Match":'"rev-0"'},body:{frequency:"daily",hour:6,weekday:0},expected:403});
    await request("/api/v1/monitors/batch",{method:"POST",token:memberToken,body:{action:"pause",targets:[{id:uuidV7(),revision:1}]},expected:403});
    await request("/api/v1/monitors/"+uuidV7()+"/pack",{token:memberToken,expected:403});
    await request("/api/v1/monitors/"+uuidV7()+"/pack",{method:"PUT",token:memberToken,extraHeaders:{"If-Match":'"rev-1"'},body:{episodes:[1]},expected:403});
    await request("/api/v1/monitors/"+uuidV7()+"/versions",{token:memberToken,expected:403});
    await request("/api/v1/monitors/"+uuidV7()+"/versions",{method:"PUT",token:memberToken,extraHeaders:{"If-Match":'"rev-1"'},body:{action:"adopt",version_id:"version",target:"1080p"},expected:403});
    await request("/api/v1/monitors/check-files",{method:"POST",token:memberToken,expected:403});
    await request("/api/v1/catalog/matches",{method:"PUT",token:memberToken,body:{changes:[{item_id:"cask:library:"+"a".repeat(64),token:"b".repeat(64),kind:"movie",tmdb_id:1000}]},expected:403});
    await request("/api/v1/storage/reserve",{token:memberToken,expected:403});
    await request("/api/v1/storage/reserve",{method:"PUT",token:memberToken,extraHeaders:{"If-Match":'"rev-0"'},body:{gib:20},expected:403});
    await request("/api/v1/storage/check",{method:"POST",token:memberToken,expected:403});
    const previewRule={...limits,source_binding:"a".repeat(64),client_binding:"b".repeat(64),copy_to_library:false};
    delete previewRule.name;
    const upgradeTarget={id:uuidV7(),revision:1};
    await request("/api/v1/monitors/upgrades/review",{method:"POST",token:memberToken,body:{targets:[upgradeTarget]},expected:403});
    await request("/api/v1/monitors/upgrades",{method:"PUT",token:memberToken,body:{targets:[{...upgradeTarget,version_id:"a".repeat(64),target:"1080p"}]},expected:403});
    await request("/api/v1/monitors/preview",{method:"POST",token:memberToken,body:{kind:"movie",tmdb_id:1,rule:previewRule},expected:403});
    await request("/api/v1/monitors/"+uuidV7()+"/rule",{method:"PUT",token:memberToken,extraHeaders:{"If-Match":'"rev-1"'},body:{rule:previewRule},expected:403});
    await request(subtitleURL,{token:memberToken,expected:403});
    await request(subtitleURL,{method:"PUT",token:memberToken,extraHeaders:{"If-Match":'"rev-1"',"X-Cask-Admin":"true"},body:{items:[]},expected:403});
    await request(profilesURL,{token:memberToken,expected:403});
    await request(profilesURL,{method:"PUT",token:memberToken,extraHeaders:{"If-Match":'"rev-1"',"X-Cask-Admin":"true"},body:{items:[]},expected:403});
    if(process.env.CASK_SMOKE_FIXTURE==="true"){
      assert.equal((await request("/api/v1/requests",{token:memberToken})).total,0);
      await request("/api/v1/discovery/settings",{method:"PUT",token:memberToken,body:{token:"forbidden"},expected:403});
      await request("/api/v1/requests/"+state.requestId,{method:"PATCH",token:memberToken,body:{status:"cancelled"},expected:404});
      await request("/api/v1/requests/policy",{token:memberToken,expected:403});
      await request("/api/v1/notifications",{token:memberToken,extraHeaders:{"X-Cask-Admin":"true"},expected:403});
      const forgedHeaders={"If-Match":'"rev-0"',"X-Cask-Admin":"true"};
      await request("/api/v1/movie-automation",{token:memberToken,extraHeaders:forgedHeaders,expected:403});
      await request("/api/v1/movie-automation",{method:"PUT",token:memberToken,extraHeaders:forgedHeaders,body:{is_enabled:false},expected:403});
      for(const action of ["start-search","stop-search","import","download"]){
        const body=action==="start-search"?{rule_revision:1}:action==="import"?{mode:"transcode"}:action==="download"?{quality:"1080p",client_id:uuidV7(),client_revision:1,release_id:"1".repeat(64)}:undefined;
        await request("/api/v1/requests/"+state.requestId+"/"+action,{method:"PUT",token:memberToken,body,extraHeaders:forgedHeaders,expected:403});
      }
      await request("/api/v1/fulfillment-routes",{token:memberToken,extraHeaders:{"X-Cask-Admin":"true"},expected:403});
      await request("/api/v1/catalog/connections/movies/delegation-options",{token:memberToken,expected:403});
      await request("/api/v1/requests/"+state.requestId+"/fulfillment",{method:"PUT",token:memberToken,extraHeaders:{"If-Match":'"rev-0"',"X-Cask-Admin":"true"},expected:403});
      await request("/api/v1/notification-tests/"+uuidV7(),{method:"PUT",token:memberToken,body:{destination_id:state.destinationId},expected:403});
      await request("/api/v1/notification-destinations/"+state.destinationId,{method:"DELETE",token:memberToken,expected:403});
      await request("/api/v1/requests/policy",{method:"PUT",token:memberToken,body:{memberDefault:"auto_approve",adminAutoApprove:true,grants:[]},expected:403});
      const privateDetail=await request("/api/v1/discovery/media/movie/1002",{token:memberToken,extraHeaders:{"X-Cask-Catalog-Access":"true","X-Cask-Admin":"true"}});
      assert.equal(privateDetail.availability,undefined);
      assert.equal(privateDetail.players,undefined);
      const hidden=await request("/api/v1/discovery/collections/77",{token:memberToken});
      assert.ok(hidden.items.every(v=>!v.media.players&&!v.media.availability));
      // The first approval was manual. Switch this destination to automatic
      // approvals before exercising household policy and series exclusion.
      const autoDestination=await request("/api/v1/notification-destinations/"+state.destinationId,{
        method:"PUT",token,extraHeaders:{"If-Match":'"rev-1"'},
        body:{name:"Fixture Discord",media_kind:"movie",approval_filter:"automatic",is_enabled:true,events:["request.submitted","request.approved","request.cancelled"]},
      });
      assert.equal(autoDestination.revision,2);
      assert.equal(autoDestination.approval_filter,"automatic");
      const own=await request("/api/v1/requests",{method:"POST",token:memberToken,body:{kind:"series",tmdbId:2000}});
      await request("/api/v1/requests/"+own.id,{method:"PATCH",token:memberToken,body:{status:"approved"},expected:403});
      assert.equal((await request("/api/v1/requests/"+own.id,{method:"PATCH",token:memberToken,body:{status:"cancelled"}})).status,"cancelled");
      const updatePolicy=mode=>request("/api/v1/requests/policy",{method:"PUT",token,body:{memberDefault:"approval_required",adminAutoApprove:false,grants:[{subject:member.subject,policy:mode,quota:{days:7,movies:1,series:1}}]}});
      await updatePolicy("disabled");
      assert.equal((await request("/api/v1/discovery/settings",{token:memberToken})).requestPolicy,"disabled");
      await request("/api/v1/requests",{method:"POST",token:memberToken,body:{kind:"movie",tmdbId:1003},expected:403});
      await updatePolicy("auto_approve");
      const approved=await request("/api/v1/requests",{method:"POST",token:memberToken,body:{kind:"movie",tmdbId:1003}});
      assert.equal(approved.status,"approved");assert.equal(approved.approvalMode,"automatic");assert.equal(approved.fulfillment.status,"queued");
      await waitFulfillment(memberToken,approved.id,j=>j.status==="delegated");
      const filtered=await request("/api/v1/requests?status=approved",{token:memberToken});
      assert.equal(filtered.quotas.find(q=>q.kind==="movie").used,1);
      assert.ok(filtered.quotas.find(q=>q.kind==="movie").next_slot);
      assert.equal(filtered.quotas.find(q=>q.kind==="series").used,0);
      assert.equal((await request("/api/v1/requests",{token})).quotas,undefined);
      await request("/api/v1/requests",{method:"POST",token:memberToken,body:{kind:"movie",tmdbId:1001},expected:409});
      assert.equal(filtered.total,1);assert.equal(filtered.items[0].id,approved.id);
      const routed=await waitNotifications(token,v=>v.deliveries.some(d=>d.event_type==="request.approved"&&d.title==="Fixture Automatic Movie"&&d.status==="delivered"));
      assert.ok(!routed.deliveries.some(d=>d.title===own.media.title),"movie-only destination excluded series");
    }
    await request("/api/v1/catalog/connections",{method:"POST",token:memberToken,body:{kind:"radarr",name:"Forbidden",url:"http://localhost",apiKey:"not-a-secret"},expected:403});
  }
  console.log("PASS: persisted sessions, connections, routes, fulfillment and notifications; member auto-approval delegation");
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
if(playback)await checkPlayback(token);
assert.ok(token);
const me=await request("/api/v1/me",{token});
assert.equal(me.subject,session.user.id);
assert.equal(me.admin,true);
assert.equal(me.catalogAccess,true);
assert.deepEqual((await request(profilesURL,{token})).items,[]);
const subtitleWrite={method:"PUT",token,body:{items:[subtitlePreset]}};
await request(subtitleURL,{...subtitleWrite,expected:428});
subtitleWrite.extraHeaders={"If-Match":'"rev-0"'};
await request(subtitleURL,{...subtitleWrite,body:{items:[subtitlePreset,subtitlePreset]},expected:400});
assert.equal((await request(subtitleURL,subtitleWrite)).revision,1);
await request(subtitleURL,{...subtitleWrite,expected:412});
const profileWrite={method:"PUT",token,body:{items:[limits]}};
await request(profilesURL,{...profileWrite,expected:428});
profileWrite.extraHeaders={"If-Match":'"rev-0"'};
await request(profilesURL,{...profileWrite,body:{items:[{...limits,fallback:"2160p"}]},expected:400});
const saved=await request(profilesURL,profileWrite);
assert.equal(saved.revision,1);
assert.deepEqual(saved.items,[limits]);
await request(profilesURL,{...profileWrite,body:{items:[]},expected:412});
console.log("PASS: profile limits, revision checks and owner access");
await request("/api/v1/catalog/connections",{expected:401});
if (process.env.CASK_SMOKE_FIXTURE === "true") {
  assert.equal((await request("/api/v1/discovery/settings",{token})).configured,false);
  await request("/api/v1/discovery/search?kind=movie",{token,expected:503});
  const settings=await request("/api/v1/discovery/settings",{method:"PUT",token,body:{token:"fixture-tmdb-token"}});
  assert.equal(settings.configured,true);assert.ok(!JSON.stringify(settings).includes("fixture-tmdb-token"));
  const providers=await request("/api/v1/discovery/watch-providers?kind=movie&region=US",{token});
  const seriesOptions=await request("/api/v1/discovery/series/2000/search-options",{token});
  assert.deepEqual(seriesOptions.titles,["Serie Original","Alternate Series"]);
  assert.deepEqual(seriesOptions.numbering.map(n=>n.first),[1,3,6]);
  assert.ok(providers.items.some(p=>p.name==="Netflix"));
  const streaming=await request("/api/v1/discovery/search?kind=movie&region=US&provider_id=8",{token});
  assert.deepEqual(streaming.items.map(m=>m.tmdbId),[1000]);
  await request("/api/v1/discovery/search?kind=movie&region=US&provider_id=8&query=Fixture",{token,expected:400});
  const acquisitionBase=process.env.CASK_FIXTURE_BASE??"http://arr-fixture:7878";
  const adapters=await request("/api/v1/acquisition/adapters",{token});
  assert.ok(adapters.items.some(a=>a.id==="deluge"&&a.authentication.includes("password")&&a.capabilities.includes("observe_transfers")));
  assert.ok(adapters.items.some(a=>a.id==="torznab"&&a.capabilities.includes("search")));
  assert.ok(adapters.items.some(a=>a.id==="qbittorrent"&&a.capabilities.includes("submit_magnet")&&a.capabilities.includes("submission_opt_in")));
  const plugin=adapters.items.find(a=>a.id==="cask_torrent");
  assert.ok(plugin.capabilities.includes("submit_torrent")&&plugin.capabilities.includes("submission_opt_in"));
  assert.ok(!plugin.capabilities.includes("submit_magnet"));
  const nzbget=adapters.items.find(a=>a.id==="nzbget");
  for(const capability of ["observe_transfers","submission_opt_in","submit_nzb","download_mapping"]){
    assert.ok(nzbget.capabilities.includes(capability));
  }
  const transmission=adapters.items.find(a=>a.id==="transmission");
  for(const capability of ["observe_transfers","submission_opt_in","submit_magnet","download_mapping","download_folders"]){
    assert.ok(transmission.capabilities.includes(capability));
  }
  for(const [kind,path,secret] of [["torznab","/torznab/api","fixture-indexer-key"],["newznab","/newznab/api","fixture-indexer-key"],["qbittorrent","/qbittorrent","qbt_1234567890123456789012345678"],["transmission","/transmission/rpc",""],["sabnzbd","/sabnzbd","fixture-sab-key"],["deluge","/deluge","deluge"]]){
    const id=uuidV7(),pathAPI="/api/v1/acquisition/connections/"+id;
    const body={kind,name:"Fixture "+kind,url:acquisitionBase+path,is_enabled:true,secret};
    if(kind==="deluge"||kind==="torznab"){
      const invalid={...body,remote_download_root:"/completed",download_subfolder:kind==="deluge"?"../escape":"folder"};
      await request(pathAPI,{method:"PUT",body:invalid,token,extraHeaders:{"If-None-Match":"*"},expected:400});
    }
    const saved=await request(pathAPI,{method:"PUT",body,token,extraHeaders:{"If-None-Match":"*"}});
    assert.equal(saved.revision,1);assert.equal(saved.has_secret,!!secret);if(secret&&kind!=="deluge")assert.ok(!JSON.stringify(saved).includes(secret));
    assert.equal("secret" in saved,false);
    const schemaPath="/api/v1/schemas/AcquisitionConnection.json";
    assert.equal(new URL(saved.$schema,base).pathname,schemaPath);
    const current=await request(pathAPI,{token});
    assert.equal(current.$schema,saved.$schema);
    if(kind==="transmission")assert.ok(!current.allow_submissions);
    assert.equal("secret" in current,false);
    if(kind==="deluge"){
      const schema=await request(schemaPath);
      for(const field of ["remote_download_root","download_subfolder","movie_folder","series_folder"]){
        assert.equal(schema.properties[field].type,"string");
      }
      assert.equal("secret" in schema.properties,false);
    }
    await request(pathAPI,{method:"PUT",body,token,extraHeaders:{"If-None-Match":"*"},expected:412});
    const probe=await request(pathAPI+"/probe",{token});
    assert.equal(probe.reachable,true,JSON.stringify(probe));
  }
  const automation=await request("/api/v1/movie-automation",{token});
  assert.deepEqual(automation.endpoints.clients.map(c=>c.name),["Fixture deluge"]);
  const releases=await request("/api/v1/acquisition/releases?query=Fixture%20Linux",{token});
  assert.equal(releases.items.length,2);assert.ok(releases.items.every(r=>r.title==="Fixture Linux ISO"));
  assert.ok(!JSON.stringify(releases).includes("fixture-indexer-key"));
  const queue=await request("/api/v1/acquisition/transfers",{token});
  assert.equal(queue.items.length,4);assert.ok(queue.items.some(r=>r.title==="Fixture Transmission"&&r.status==="seeding"));
  assert.ok(queue.items.some(r=>r.title==="Fixture Usenet"&&r.progress===0.25));
  assert.ok(queue.items.some(r=>r.title==="Fixture Deluge"&&r.progress===0.375));
  const search=await request("/api/v1/discovery/search?kind=movie&query=Discovery",{token});
  assert.equal(search.items[0].title,"Fixture Discovery Movie");
  const destinationId=uuidV7();
  const webhook="https://discord.com/api/webhooks/123456789012345678/fixture-secret-not-a-real-token";
  const destinationBody={name:"Fixture Discord",media_kind:"movie",approval_filter:"manual",is_enabled:true,webhook_url:webhook,events:["request.submitted","request.approved","request.cancelled"]};
  const destination=await request("/api/v1/notification-destinations/"+destinationId,{method:"PUT",token,body:destinationBody,extraHeaders:{"If-None-Match":"*"}});
  assert.equal(destination.has_webhook,true);assert.ok(!JSON.stringify(destination).includes("fixture-secret"));
  await request("/api/v1/notification-destinations/"+destinationId,{method:"PUT",token,body:destinationBody,extraHeaders:{"If-None-Match":"*"},expected:412});
  assert.equal((await request("/api/v1/notification-destinations/"+destinationId,{method:"PUT",token,body:{...destinationBody,webhook_url:""},extraHeaders:{"If-Match":'"rev-1"'}})).revision,1);
  await request("/api/v1/notification-destinations/"+destinationId,{method:"PUT",token,body:{...destinationBody,name:"Stale edit"},extraHeaders:{"If-Match":'"rev-2"'},expected:412});
  await request("/api/v1/notification-destinations/"+uuidV7(),{method:"PUT",token,body:{...destinationBody,webhook_url:"http://127.0.0.1/internal"},extraHeaders:{"If-None-Match":"*"},expected:422});
  const testId=uuidV7();
  for(let i=0;i<2;i++)await request("/api/v1/notification-tests/"+testId,{method:"PUT",token,body:{destination_id:destinationId},expected:202});
  const mediaRequest=await request("/api/v1/requests",{method:"POST",token,body:{kind:"movie",tmdbId:1000}});
  assert.equal(mediaRequest.status,"pending");
  await request("/api/v1/requests",{method:"POST",token,body:{kind:"movie",tmdbId:1000},expected:409});
  assert.equal((await request("/api/v1/requests/"+mediaRequest.id,{method:"PATCH",token,body:{status:"approved"}})).status,"approved");
  const deliveries=await waitNotifications(token,v=>v.deliveries.filter(d=>d.status==="delivered").length>=3);
  assert.equal(deliveries.deliveries.filter(d=>d.event_type==="notification.test").length,1);
  assert.equal(deliveries.deliveries.filter(d=>d.event_type==="request.submitted").length,1);
  assert.equal(deliveries.deliveries.filter(d=>d.event_type==="request.approved").length,1);
  assert.ok(!JSON.stringify(deliveries).includes("fixture-secret"));
  const inventory = await request("/api/v1/catalog/inventory",{token});
  assert.equal(inventory.total,playback?4:3);
  assert.equal(inventory.sources.filter(s=>s.status==="connected").length,playback?3:2);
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
  assert.equal((await request("/api/v1/catalog/inventory",{token})).total,playback?6:5);
  const comparison="/api/v1/catalog/comparison";
  const headers={Authorization:"Bearer "+token};
  const firstGroup=await fetch(base+comparison+"?kind=movie&status=duplicate&limit=1",{headers});
  assert.equal(firstGroup.status,200);
  const report=await firstGroup.json();
  assert.equal(report.counts.duplicate,2);
  assert.equal(report.groups.length,1);
  assert.equal(report.groups[0].records.length,2);
  assert.ok(report.groups[0].records.every(r=>r.monitored && r.file_count===0));
  assert.ok(!JSON.stringify(report).includes(body.apiKey));
  const nextGroup=firstGroup.headers.get("link")?.match(/<([^>]+)>; rel="next"/)?.[1];
  assert.ok(nextGroup?.startsWith(comparison+"?"));
  const secondGroup=await request(nextGroup,{token});
  assert.ok(secondGroup.groups[0].records.every(r=>r.tmdb_id===100 && r.file_count===1));
  assert.notEqual(report.groups[0].id,secondGroup.groups[0].id);
  console.log("PASS: comparison duplicate evidence and filtered cursor navigation");
  await request("/api/v1/catalog/connections/"+saved.id,{method:"PUT",token,body:{kind:"radarr",name:"Renamed fixture",url:fixtureBase+"/radarr"}});
  await request("/api/v1/catalog/connections/"+saved.id,{method:"PUT",token,body:{kind:"radarr",name:"Wrong destination",url:fixtureBase+"/other"},expected:400});
  if (statePath){
    for(const [kind,name,apiKey] of [["plex","Plex fixture","fixture-plex-token"],["jellyfin","Jellyfin fixture","fixture-jellyfin-token"],["emby","Emby fixture","fixture-emby-token"]]){
      const body={kind,name,apiKey,url:fixtureBase+"/"+kind,player_url:kind==="plex"?undefined:"https://watch.example/"+kind};
      assert.equal((await request("/api/v1/catalog/connections/test",{method:"POST",token,body})).connected,true);
      await request("/api/v1/catalog/connections",{method:"POST",token,body});
    }
    const detail=await request("/api/v1/discovery/media/movie/1002",{token});
    assert.equal(detail.availability,"on_server");
    assert.equal(detail.players[0].url,"https://app.plex.tv/desktop#!/server/cinema/details?key=%2Flibrary%2Fmetadata%2F42");
    await request("/api/v1/requests",{method:"POST",token,body:{kind:"movie",tmdbId:1002},expected:409});
    assert.equal((await request("/api/v1/discovery/media/series/2001",{token})).seasonCount,3);
    await request("/api/v1/requests/policy",{method:"PUT",token,body:{memberDefault:"approval_required",adminAutoApprove:false,grants:[{subject:"fixture-override",policy:"disabled"}]}});
    // Enable delegation only after the passive inventory assertions.
    assert.ok((await request("/api/v1/fulfillment-routes",{token})).routes.every(r=>!r.is_enabled));
    await enableRoute(token,"movie","movies");
    assert.equal((await request("/api/v1/requests",{token})).items.find(r=>r.id===mediaRequest.id).fulfillment,undefined);
    await request("/api/v1/requests/"+mediaRequest.id+"/fulfillment",{method:"PUT",token,extraHeaders:{"If-Match":'"rev-0"'},expected:202});
    await waitFulfillment(token,mediaRequest.id,j=>j.status==="retrying");
    // The unavailable peer must block writes until the operator resolves it.
    assert.equal((await request("/api/v1/catalog/connections/unavailable",{method:"DELETE",token})).removed,true);
    await waitFulfillment(token,mediaRequest.id,j=>j.status==="delegated");
    await enableRoute(token,"series","shows",true);
    const tv=await request("/api/v1/requests",{method:"POST",token,body:{kind:"series",tmdbId:2002}});
    assert.equal(tv.fulfillment,undefined);
    const approvedTV=await request("/api/v1/requests/"+tv.id,{method:"PATCH",token,body:{status:"approved"}});
    assert.equal(approvedTV.fulfillment.status,"queued");
    await waitFulfillment(token,tv.id,j=>j.status==="delegated");
    await writeFile(statePath,JSON.stringify({...state,connectionId:saved.id,requestId:mediaRequest.id,destinationId}),{mode:0o600});
  } else {
    assert.equal((await request("/api/v1/catalog/connections/"+saved.id,{method:"DELETE",token})).removed,true);
    assert.equal((await request("/api/v1/catalog/inventory",{token})).total,playback?4:3);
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

console.log("PASS: owner bootstrap, JWT, inventory, access controls, notifications, movie and series delegation");
