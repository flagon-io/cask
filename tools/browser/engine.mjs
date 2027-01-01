// Run only in the isolated transfer image. Only the first and last pieces
// are available until Chromium has decoded and played the generated video.
import assert from "node:assert/strict";
import {setTimeout as sleep} from "node:timers/promises";
import {chromium} from "playwright";
import {indexer,torrent,seed} from "./torrent-peer.mjs";
import {video,run,startCask,button,row,session,configure,request,playback,shutdown} from "./transfer-setup.mjs";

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
  await startCask(3);
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  const owner=await session(browser,true);
  await configure(owner,"cask_torrent");
  const member=await session(browser,false);
  await request(owner,member);
  await button(row(owner),"Approve").click();
  await waitForRequest(member,/Buffering start and index · 0\//);
  assert.equal(movie.fetches,1);
  assert.equal(await button(member,"Watch while downloading").count(),0);
  peer=await seed(movie,true);
  await button(member,"Watch while downloading").click();
  await member.waitForFunction(()=>{
    const v=document.querySelector("video");
    return v?.videoHeight===1080&&v.currentTime>0;
  });
  const url=await member.locator("video").evaluate(v=>v.currentSrc);
  assert.match(url,/\/api\/v1\/playback\/transfers\/[0-9a-f]{64}\/stream$/);
  assert.equal((await fetch(url)).status,401);
  assert.ok(movie.bytesSent>0&&movie.bytesSent<video.length);
  console.log("PASS: approved member preview decoded with only header and tail available",movie.bytesSent,video.length);
  await member.keyboard.press("Escape");
  await member.locator("video").waitFor({state:"detached"});
  peer.finish();
  await waitForRequest(member,/^Imported$/);
  await playback(member);
  console.log("PASS: completed transfer imported and played with saved progress");
  const base="http://127.0.0.1:8080";
  const {token}=await (await member.request.get(base+"/api/auth/token")).json();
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
} finally {
  peer?.close();
  server.close();
  await browser?.close();
  shutdown();
}
