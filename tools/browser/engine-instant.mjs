// Entirely offline. The fixture provides only the start and index pieces.
import assert from "node:assert/strict";
import {readdir} from "node:fs/promises";
import {chromium} from "playwright";
import {indexer,torrent,seed} from "./torrent-peer.mjs";
import {video,run,startCask,button,row,session,configure,shutdown} from "./transfer-setup.mjs";
import {choose} from "./select.mjs";

const temporaryEpisode=process.argv.includes("--stream-episode");
const base="http://127.0.0.1:8080";
const release=(query,title,tmdb)=>({query,title,tmdb,...torrent(title+".webm",[{bytes:video}])});
const movie=release("Fixture Automatic Movie 2024","Fixture.Automatic.Movie.2024.1080p.WEB",1003);
const episode=release("Fixture Discovery Series S02E03","Fixture.Discovery.Series.S02E03.1080p.WEB",2000);
const server=await indexer([movie,episode]);
let browser,peer,member;
async function auth(page){
  const {token}=await (await page.request.get(base+"/api/auth/token")).json();
  return {Authorization:"Bearer "+token};
}
async function play(item,clicked,retained=false){
  await member.getByText("Buffering start and index",{exact:true}).waitFor({timeout:35000});
  await member.getByText("Looking for peers",{exact:true}).waitFor();
  assert.equal(item.fetches,1);
  assert.equal(await member.locator("video").count(),0);
  const peerStarted=performance.now();
  peer=await seed(item,true);
  await member.waitForFunction(()=>document.querySelector("video")?.currentTime>0.4,null,{timeout:25000});
  const moving=performance.now();
  console.log("Offline playback at 0.4s",{
    path:retained?"request episode":item===movie?"stream movie":temporaryEpisode?"stream episode":"approve episode",
    action_to_peer_ms:Math.round(peerStarted-clicked),
    peer_to_playing_ms:Math.round(moving-peerStarted),
    total_ms:Math.round(moving-clicked),bytes_sent:item.bytesSent,file_bytes:video.length
  });
  assert.ok(item.bytesSent>0 && item.bytesSent<video.length);
  assert.equal(await member.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  assert.equal((await readdir("/state")).filter(f=>f.endsWith(".torrent")).length,retained?1:0);
  const src=await member.locator("video").evaluate(v=>v.currentSrc);
  if(temporaryEpisode)await recoverPeer(item,src);
  await member.keyboard.press("Escape");
  await member.locator("video").waitFor({state:"detached"});
  peer.close();
  return src;
}
try{
  run("node",["arr-fixture.mjs"]);
  run("/torrent",[],{CASK_TORRENT_OFFLINE:"true"});
  await startCask(3);
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  const owner=await session(browser,true);
  await configure(owner,"cask_torrent");
  const panel=owner.locator(".series-rule");
  await button(panel,"Configure series downloads").click();
  await panel.getByLabel("Min MiB",{exact:true}).fill("1");
  await panel.getByLabel("Import completed episodes to the library").check();
  await button(panel,"Enable series downloads").click();
  await button(panel,"Confirm series rule").click();
  await panel.getByText("Automatic series downloads enabled for new approvals.").waitFor();
  member=await session(browser,false);
  const headers=await auth(owner);
  const policy=await (await owner.request.get(base+"/api/v1/requests/policy",{headers})).json();
  assert.equal(policy.stream_policy,"auto_approve");
  assert.equal(policy.memberDefault,"auto_approve");
  assert.equal(policy.adminAutoApprove,true);
  if(process.argv.includes("--keep-episode")||temporaryEpisode)await watchEpisode();
  else await temporaryStreams(owner,headers);
} catch(error) {
  if(member)console.log("Player",await member.locator(".watch-session").allInnerTexts());
  throw error;
} finally{
  peer?.close();
  server.close();
  await browser?.close();
  shutdown();
}

// Disconnect the only peer, then seek past the opening into the missing
// middle. The video and a second authorized range read must both recover.
async function recoverPeer(item,src){
  const player=member.locator("video");
  const node=await player.elementHandle();
  // Wait for a real position update even on a heavily loaded runner.
  await node.evaluate(v=>new Promise(resolve=>v.addEventListener("timeupdate",()=>resolve(),{once:true})));
  const account=await auth(member);
  const offset=Math.floor(video.length/2);
  const size=4096;
  assert.ok(offset>1024*1024 && offset+size<video.length-576*1024);
  peer.close();
  const target=await node.evaluate(v=>{
    const t=v.duration/2;
    for(let i=0;i<v.buffered.length;i++){
      if(t>=v.buffered.start(i)&&t<v.buffered.end(i))throw Error("Seek target already buffered");
    }
    v.currentTime=t;
    return t;
  });
  await member.getByText("Waiting for verified pieces…",{exact:true}).waitFor();
  const progress=src.replace(/stream$/,"progress");
  const paused=member.waitForResponse(r=>r.url()===progress && r.request().method()==="PUT");
  await node.evaluate(v=>v.pause());
  const response=await paused;
  assert.ok(response.ok());
  const saved=(await response.json()).seconds;
  assert.ok(saved>0 && saved<target,"unplayed seek target saved as watched at "+saved+"s");
  await node.evaluate(v=>{void v.play()});
  await member.getByText("Looking for peers",{exact:true}).waitFor({timeout:18000});
  let released=false;
  const range=fetch(src,{headers:{...account,Range:"bytes="+offset+"-"+(offset+size-1)},signal:AbortSignal.timeout(22000)})
    .then(async res=>{
      assert.equal(res.status,206);
      const chunks=[];
      for await(const chunk of res.body){
        assert.ok(released,"received bytes from a missing piece");
        chunks.push(chunk);
      }
      assert.ok(Buffer.concat(chunks).equals(video.subarray(offset,offset+size)));
    });
  assert.equal(await Promise.race([range.then(()=>true),member.waitForTimeout(800).then(()=>false)]),false,
    "missing range returned before any peer supplied it");
  assert.ok(await node.evaluate(v=>v.seeking || v.readyState<3));
  peer=await seed(item,true);
  released=true;
  peer.finish();
  await range;
  await member.waitForFunction(({v,t})=>v.isConnected && !v.seeking && v.currentTime>t+0.3,
    {v:node,t:target},{timeout:22000});
  assert.equal(await player.evaluate(v=>v.currentSrc),src);
  assert.equal(item.fetches,1);
  console.log("PASS: peer loss blocked the missing middle, verified exact bytes and resumed the same episode after reconnect");
}

async function watchEpisode(){
  const account=await auth(member);
  await button(member,"Series").click();
  await button(member,"Details for Fixture Discovery Series").click();
  await button(member,"Stream an episode").click();
  await choose(member.getByRole("combobox",{name:"Streaming season"}),"2");
  const clicked=performance.now();
  await button(member.getByRole("dialog"),temporaryEpisode?"Stream now":"Request season and watch").nth(2).click();
  await member.getByRole("heading",{name:/Fixture Discovery Series.*S02E03/}).waitFor();
  const src=await play(episode,clicked,!temporaryEpisode);
  const list=await (await member.request.get(base+"/api/v1/requests",{headers:account})).json();
  if(temporaryEpisode){
    assert.equal(list.total,0);
    assert.equal(episode.fetches,1);
    console.log("PASS: automatic watch-only episode without a season request");
    return;
  }
  assert.equal(list.total,1);
  assert.equal(list.items[0].season,2);
  const state=base+"/api/v1/requests/"+list.items[0].id+"/watch";
  assert.equal((await member.request.get(state+"?season=1&episode=1",{headers:account})).status(),404);
  assert.equal((await member.request.get(state+"?episode=1",{headers:account})).status(),400);
  const watch=await (await member.request.get(state+"?season=2&episode=3",{headers:account})).json();
  assert.ok(src.endsWith("/"+watch.transfer+"/stream"));
  assert.ok((await readdir("/state")).includes(episode.hash+".torrent"));
  await member.goto(base+"/#requests");
  await member.reload();
  await button(member,"Episode history").click();
  await member.locator("summary").filter({hasText:"S02E03"}).first().click();
  await button(member,"Watch S02E03 when ready").click();
  await member.locator("video").waitFor({timeout:15000});
  await member.keyboard.press("Escape");
  await member.locator("video").waitFor({state:"detached"});
  const ticket=await (await member.request.post(base+"/api/v1/streams",{headers:account,data:{kind:"series",tmdb_id:2000,season:2,episode:3}})).json();
  const joined=await (await member.request.post(base+"/api/v1/streams/"+ticket.id+"/start",{headers:account})).json();
  assert.equal(joined.retained,true);
  assert.equal(joined.transfer,watch.transfer);
  assert.equal(episode.fetches,1);
  console.log("PASS: requested episode plays before completion, reopens from Requests and reuses the same transfer");
}

async function temporaryStreams(owner,headers){
  const search=member.waitForRequest(r=>r.url().endsWith("/start"));
  const clicked=performance.now();
  await button(row(member),"Stream Fixture Automatic Movie now").click();
  await search;
  const url=await play(movie,clicked);
  assert.equal((await owner.request.get(url.replace(/\/stream$/,""),{headers,maxRedirects:0})).status()!==200,true);
  const account=await auth(member);
  const requests=await (await member.request.get(base+"/api/v1/requests",{headers:account})).json();
  assert.equal(requests.total,0);
  console.log("PASS: instant stream, peer status, isolated cache, no persistent torrent or request");
  await owner.goto(base+"/#members");
  await owner.reload();
  await button(owner,"Manage Fixture member").click();
  await choose(owner.getByRole("combobox",{name:"Stream approval"}),"approval_required");
  await button(owner,"Save changes").click();
  await owner.getByText("Request settings saved for Fixture member.").waitFor();
  assert.equal((await member.request.get(url,{headers:{...account,Range:"bytes=0-511"}})).status(),403);
  await member.reload();
  await button(member,"Series").click();
  await button(member,"Details for Fixture Discovery Series").click();
  await button(member,"Stream an episode").click();
  await choose(member.getByRole("combobox",{name:"Streaming season"}),"2");
  await button(member,"Request stream").nth(2).click();
  await member.getByText("Waiting for approval",{exact:true}).waitFor();
  const pending=(await (await member.request.get(base+"/api/v1/streams",{headers:account})).json()).items.find(t=>t.state==="pending");
  assert.equal(pending.episode,3);
  assert.equal(pending.season,2);
  const target=base+"/api/v1/streams/"+pending.id;
  assert.equal((await member.request.post(target+"/start",{headers:account})).status(),403);
  assert.equal((await member.request.put(target,{headers:account,data:{status:"approved"}})).status(),403);
  assert.equal(episode.fetches,0);
  await owner.goto(base+"/#requests");
  await owner.reload();
  const approved=performance.now();
  await button(owner,"Approve stream").click();
  await member.bringToFront();
  await play(episode,approved);
  assert.equal((await (await member.request.get(base+"/api/v1/requests",{headers:account})).json()).total,0);
  console.log("PASS: per-member stream approval, exact episode, no season download");
  const permanent=await member.request.post(base+"/api/v1/requests",{headers:account,data:{tmdbId:1003,kind:"movie"}});
  assert.ok(permanent.ok());
  assert.equal((await permanent.json()).status,"approved");
  for(let i=0;i<40;i++){
    if((await readdir("/state")).includes(movie.hash+".torrent"))break;
    await member.waitForTimeout(500);
  }
  assert.ok((await readdir("/state")).includes(movie.hash+".torrent"));
  assert.ok(!(await readdir("/state")).includes(episode.hash+".torrent"));
  console.log("PASS: stream-only override retains automatic downloads for explicit library requests");
}
