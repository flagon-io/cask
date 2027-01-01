// Run only in the isolated transfer image. Only the first and last pieces
// are available until Chromium has decoded and played the generated video.
import assert from "node:assert/strict";
import {setTimeout as sleep} from "node:timers/promises";
import {chromium} from "playwright";
import {indexer,torrent,seed} from "./torrent-peer.mjs";
import {video,run,startCask,button,row,session,configure,shutdown} from "./transfer-setup.mjs";

const title="Fixture.Automatic.Movie.2024.1080p.WEB";
const movie={query:"Fixture Automatic Movie 2024",title,tmdb:1003,...torrent(title+".webm",[{bytes:video}])};
const server=await indexer([movie]);
let browser,peer;
async function waitForRequest(page,pattern){
  for(let i=0;i<55;i++){
    await page.reload();
    await row(page).waitFor();
    if(await row(page).getByText(pattern).first().isVisible())return;
    await sleep(1000);
  }
  throw new Error("Missing "+pattern+" in "+await row(page).innerText());
}

try {
  run("node",["arr-fixture.mjs"]);
  run("/torrent",[],{CASK_TORRENT_OFFLINE:"true"});
  let app=await startCask(3);
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  const owner=await session(browser,true);
  await configure(owner,"cask_torrent");
  const member=await session(browser,false);
  await button(row(member),"Request").click();
  await button(member.getByRole("dialog"),"Request and watch").click();
  await member.getByText("Waiting for approval",{exact:true}).waitFor();
  assert.equal(movie.fetches??0,0);
  await owner.bringToFront();
  await button(owner,"View requests").click();
  await button(row(owner),"Approve").click();
  await member.bringToFront();
  await member.getByText("Buffering start and index",{exact:true}).waitFor({timeout:45000});
  assert.equal(movie.fetches,1);
  assert.equal(await button(member,"Watch while downloading").count(),0);
  peer=await seed(movie,true);
  assert.equal(await member.locator("video").count(),0);
  await member.waitForFunction(()=>{
    const v=document.querySelector("video");
    return v?.videoHeight===1080&&v.currentTime>1;
  });
  const url=await member.locator("video").evaluate(v=>{v.pause();return v.currentSrc});
  assert.match(url,/\/api\/v1\/playback\/transfers\/[0-9a-f]{64}\/stream$/);
  assert.equal((await fetch(url)).status,401);
  assert.ok(movie.bytesSent>0&&movie.bytesSent<video.length);
  console.log("PASS: approved member preview decoded with only header and tail available",movie.bytesSent,video.length);
  await member.keyboard.press("Escape");
  await member.locator("video").waitFor({state:"detached"});
  await button(member,"View requests").click();
  await button(member,"Watch while downloading").click();
  await member.waitForFunction(()=>document.querySelector("video")?.currentTime>=1);
  const player=await member.locator("video").elementHandle();
  await player.evaluate(v=>v.pause());
  peer.finish();
  await waitForRequest(owner,/^Imported$/);
  assert.equal(await player.evaluate(v=>v.isConnected),true);
  const base="http://127.0.0.1:8080";
  const {token}=await (await member.request.get(base+"/api/auth/token")).json();
  const progress=url.replace(/stream$/,"progress");
  const {token:other}=await (await owner.request.get(base+"/api/auth/token")).json();
  const read=async jwt=>{
    const res=await member.request.get(progress,{headers:{Authorization:"Bearer "+jwt}});
    assert.equal(res.status(),200);
    return res.json();
  };
  let saved;
  for(let i=0;i<25;i++){
    saved=await read(token);
    if(saved.video)break;
    await sleep(500);
  }
  assert.ok(saved.video && saved.progress?.seconds>=1);
  assert.equal((await read(other)).progress,undefined);
  await player.evaluate(v=>{v.currentTime=5;return v.play()});
  await member.waitForFunction(()=>document.querySelector("video")?.currentTime>5);
  await member.keyboard.press("Escape");
  await member.locator("video").waitFor({state:"detached"});
  assert.ok((await read(token)).progress.seconds>=5);
  await waitForRequest(member,/^Imported$/);
  await button(row(member),"Playback").click();
  await member.getByRole("button",{name:/Resume at 0:0[5-9]/}).click();
  await member.waitForFunction(()=>document.querySelector("video")?.currentTime>=5);
  await button(member,"Close player").click();
  console.log("PASS: saved position followed a playing transfer into the imported file for this viewer alone");
  const denied=await member.request.get(base+"/api/v1/playback/analytics",{headers:{Authorization:"Bearer "+token}});
  assert.equal(denied.status(),403);
  await owner.goto(base+"/#automation");
  await owner.reload();
  const report=owner.locator(".viewing-report");
  await button(report,"View analytics").click();
  await report.getByText("1 Unique viewers",{exact:true}).waitFor();
  await button(report,"Starts · 1").click();
  await report.getByLabel("Viewing day").press("ArrowLeft");
  await report.getByText(/0 starts/).waitFor();
  const cleanup=owner.locator("details").filter({has:owner.locator("summary",{hasText:"Library cleanup"})}).last();
  await cleanup.locator("summary").last().click();
  const watch=cleanup.getByLabel("Require requester to finish watching");
  assert.equal(await watch.isChecked(),false);
  await watch.check();
  await cleanup.getByLabel("Days since last saved viewing").fill("7");
  await button(cleanup,"Preview cleanup").click();
  await cleanup.getByText("Preview only. No files changed.").waitFor();
  await button(cleanup,"Save cleanup rules").click();
  await cleanup.getByText("Cleanup settings saved.").waitFor();
  await owner.reload();
  await cleanup.locator("summary").last().click();
  assert.equal(await cleanup.getByLabel("Days since last saved viewing").inputValue(),"7");
  assert.equal(await cleanup.getByLabel("Enable automatic removal").isChecked(),false);
  console.log("PASS: server aggregates count normal playback, restrict members and preserve opt-in watch rules");

  const shared=page=>page.locator(".library-rules").filter({hasText:"Household collections"});
  const openCollections=async page=>{
    await page.goto(base+"/#library");
    await page.reload();
    await shared(page).locator("summary").click();
  };
  await openCollections(owner);
  await button(owner,"Movies").first().click();
  await shared(owner).getByLabel("Household collection name").fill("Family night");
  await button(shared(owner),"Share collection").click();
  await button(shared(owner),"Family night").waitFor();
  await openCollections(member);
  await button(shared(member),"Family night").click();
  await member.locator('button[aria-pressed="true"]').filter({hasText:"Movies"}).first().waitFor();
  assert.equal(await button(shared(member),"Share collection").count(),0);
  const revoke=await member.request.put(base+"/api/v1/catalog/household-rules",{
    headers:{Authorization:"Bearer "+token},data:{revision:1,rules:[]}
  });
  assert.equal(revoke.status(),403);
  await button(shared(owner),"Remove collection Family night").click();
  await button(shared(owner),"Family night").waitFor({state:"detached"});
  console.log("PASS: household collection applied the movie filter without granting member edits");

  // Advance only the ages in stopped disposable fixture storage. Preserve
  // the serialized receipt and 64-bit file identity without a JSON rewrite.
  const {once}=await import('node:events');
  const {readFile,writeFile}=await import("node:fs/promises");
  const {DatabaseSync}=await import("node:sqlite");
  const headers=async p=>({Authorization:"Bearer "+(await (await p.request.get(base+"/api/auth/token")).json()).token});
  async function ageFixture() {
    const done=once(app,"exit",{signal:AbortSignal.timeout(15000)});
    app.kill("SIGTERM");
    assert.deepEqual(await done,[0,null]);
    const filename="/config/discovery/state.json";
    const text=await readFile(filename,"utf8");
    const job=Object.values(JSON.parse(text).fulfillment_jobs).find(j=>j.display.status==="imported");
    assert.ok(job?.display.updated_at);
    await writeFile(filename,text.replaceAll(job.display.updated_at,new Date(Date.now()-45*86400000).toISOString()));
    const db=new DatabaseSync("/config/integrations/playback.sqlite",{allowExtension:false});
    assert.equal(db.prepare("UPDATE playback_progress SET updated_at=?").run(new Date(Date.now()-8*86400000).toISOString()).changes,1);
    db.close();
    app=await startCask(3);
  }
  async function review(reason,ok){
    const url=base+"/api/v1/storage/retention";
    const auth=await headers(owner);
    const {policy}=await (await owner.request.get(url,{headers:auth})).json();
    assert.equal(policy.watch_days,7);
    assert.equal(policy.enabled,false);
    const res=await owner.request.post(url,{headers:auth,data:{policy:{...policy,threshold:1},confirm:false}});
    assert.equal(res.status(),200);
    const report=await res.json();
    assert.equal(report.items.length,1);
    const item=report.items[0];
    console.log("Cleanup preview",item.reason,item.eligible);
    assert.equal(item.reason,reason);
    assert.equal(item.eligible,ok);
  }
  await ageFixture();
  await review("Viewing requirement not met",false);
  const viewer=await headers(member);
  const list=await (await member.request.get(base+"/api/v1/playback/titles/movie-1003",{headers:viewer})).json();
  const track=list.tracks[0];
  const finish=await member.request.put(base+"/api/v1/playback/files/"+track.id+"/progress",{headers:viewer,data:{revision:track.progress.revision,seconds:track.progress.duration,duration:track.progress.duration,completed:true}});
  assert.equal(finish.status(),200);
  await review("Viewing requirement not met",false);
  await ageFixture();
  await review("Viewing requirement met, pending ownership check",true);
  console.log("PASS: two cold restarts, unfinished view blocked, recent finish blocked, older completed view eligible for review only");
} finally {
  peer?.close();
  server.close();
  await browser?.close();
  shutdown();
}
