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
} finally {
  peer?.close();
  server.close();
  await browser?.close();
  shutdown();
}
