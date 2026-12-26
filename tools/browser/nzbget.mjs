import assert from "node:assert/strict";
import {readFile,stat} from "node:fs/promises";
import {chromium} from "playwright";
import {video,run,startCask,button,row,session,configure,request,restart,playback,shutdown} from "./transfer-setup.mjs";
import {release,seasonTitle,firstTitle,episodeName,serveNews} from "./nntp.mjs";
import {choose} from "./select.mjs";
import {setTimeout as sleep} from "node:timers/promises";

const series=process.argv.includes("--series");
const automatic=process.argv.includes("--automatic");
const fixture=await serveNews(video,series,automatic);
// Only this isolated operator fixture controls the client. Cask gets no
// pause/resume action and must keep following the original job.
async function clientRPC(method,params=[]){
  const res=await fetch("http://127.0.0.1:6789/jsonrpc",{
    method:"POST",signal:AbortSignal.timeout(3000),
    headers:{"Content-Type":"application/json",Authorization:"Basic "+Buffer.from("fixture:fixture").toString("base64")},
    body:JSON.stringify({id:1,method,params}),
  });
  assert.equal(res.status,200);
  const reply=await res.json();
  assert.equal(reply.id,1);
  assert.ok(!reply.error);
  return reply.result;
}
let browser;
let owner;
try{
  run("node",["arr-fixture.mjs"]);
  run("nzbget",["-n","-s",...[
    "MainDir=/tmp/nzbget","DestDir=/data/usenet/complete","InterDir=/tmp/inter",
    "TempDir=/tmp/tmp","QueueDir=/tmp/queue","NzbDir=/tmp/nzb",
    "ControlIP=127.0.0.1","ControlUsername=fixture","ControlPassword=fixture",
    "Server1.Host=127.0.0.1","Server1.Port=8119","Server1.Connections=1",
    "Server1.JoinGroup=no","Server1.Encryption=no","ArticleTimeout=150",
    "ConfigTemplate=/etc/nzbget.conf",
    "Unpack=no","ParCheck=manual","DiskSpace=0","OutputMode=log",
    ...(automatic?["HealthCheck=none","ArticleRetries=1"]:[]),
  ].flatMap(opt=>["-o",opt])]);
  const app=await startCask();
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  owner=await session(browser,true);
  await configure(owner,"nzbget");
  console.log("Configured local Newznab, opt-in NZBGet and automatic movie imports");
  const member=await session(browser,false);
  if(series)await checkSeason(app,member);
  else await checkMovie(app,member);
}catch(error){
  console.error("Fixture counts",fixture.stats);
  if(series){
    console.error("History statuses",(await clientRPC("history",[false])).map(j=>j.Status));
    if(owner)console.error(await owner.locator("article.monitor-row").allTextContents());
  }
  if(owner)console.error(await row(owner).locator(".fulfillment-state").allTextContents());
  throw error;
}finally{
  shutdown();
  fixture.close();
  await browser?.close();
}

async function checkMovie(app,member){
  await request(owner,member);
  assert.equal(fixture.stats.fetches,0);
  assert.equal(await clientRPC("pausedownload"),true);
  await button(row(owner),"Approve").click();
  await row(owner).getByText(/Paused in the download client/).waitFor({timeout:45000});
  assert.deepEqual(fixture.stats,{fetches:1,articles:[0,0]});
  const queued=await clientRPC("listgroups");
  assert.equal(queued.length,1);
  const id=queued[0].NZBID;
  assert.ok(id>0);
  console.log("PASS: Cask recognized NZBGet's global pause and left the queue paused");
  assert.equal(await clientRPC("resumedownload"),true);
  await row(owner).getByText(/Download progress .* (49|50)%/).waitFor({timeout:85000});
  assert.deepEqual(fixture.stats,{fetches:1,articles:[1,1]});
  const source="/data/usenet/complete/"+release+"/"+release+".webm";
  const title="Fixture Automatic Movie (2024) {tmdb-1003}";
  const target="/data/media/movies/"+title+"/"+title+".webm";
  for(const path of [source,target])await assert.rejects(stat(path),{code:"ENOENT"});
  console.log("PASS: member request and owner approval reached NZBGet and held an incomplete movie outside the library");
  await restart(app);
  await owner.reload();
  await row(owner).getByText(/Download progress .* (49|50)%/).waitFor();
  assert.deepEqual((await clientRPC("listgroups")).map(job=>job.NZBID),[id]);
  assert.deepEqual(fixture.stats,{fetches:1,articles:[1,1]});
  console.log("PASS: Cask restarted mid-transfer with the original session and active NZBGet job");
  fixture.release();
  await member.bringToFront();
  await member.reload();
  await row(member).getByText("Imported",{exact:true}).waitFor({timeout:85000});
  assert.deepEqual((await clientRPC("history",[false])).map(job=>job.NZBID),[id]);
  assert.equal((await clientRPC("listgroups")).length,0);
  assert.deepEqual(fixture.stats,{fetches:1,articles:[1,1]});
  const a=await stat(source,{bigint:true}),b=await stat(target,{bigint:true});
  assert.ok(a.ino===b.ino&&a.dev===b.dev);
  assert.ok(video.equals(await readFile(target)));
  await button(row(member),"Discussion").click();
  const thread=member.getByRole("dialog",{name:"Request discussion"});
  await thread.getByText("Request history",{exact:true}).click();
  const timeline=thread.getByRole("list",{name:"Fulfillment history"});
  await timeline.getByRole("listitem").filter({hasText:/^Imported/}).waitFor();
  assert.equal(await timeline.getByRole("listitem").filter({hasText:/^Tracking download/}).count(),1);
  assert.ok(!(await timeline.innerText()).includes(release));
  await button(thread,"Done").click();
  const base="http://127.0.0.1:8080";
  const {token}=await (await member.request.get(base+"/api/auth/token")).json();
  assert.equal((await member.request.get(base+"/api/v1/fulfillment-history",{headers:{Authorization:"Bearer "+token}})).status(),403);
  console.log("PASS: requester saw the movie timeline across restart and could not read administrator history");
  await playback(member);
  console.log("PASS: NZBGet completed the original job, Cask hardlinked the matching WebM and the member played and resumed it in 1080p");
}

async function checkSeason(app,member){
  const requestRow=p=>p.locator(".request-row").filter({hasText:/Fixture Discovery Series .* Season 2/});
  const monitor=n=>owner.locator("article.monitor-row").filter({hasText:"S02E0"+n});
  const dest=n=>"/data/media/tv/Fixture Discovery Series (2024) {tmdb-2000}/Season 02/Fixture Discovery Series (2024) {tmdb-2000} - S02E0"+n+".webm";
  const complete="/data/usenet/complete/";
  await button(member,"Series").click();
  await button(member,"Details for Fixture Discovery Series").click();
  await choose(member.getByLabel("Request scope"),"2");
  await button(member,"Request season 2").click();
  await button(member,"View requests").click();
  await requestRow(member).getByText("pending",{exact:true}).waitFor();
  await owner.bringToFront();
  await button(owner,"View requests").click();
  await button(requestRow(owner),"Approve").click();
  await button(requestRow(owner),"Monitor season 2").click();
  const dialog=owner.getByRole("dialog");
  await dialog.getByText("Departure",{exact:true}).waitFor();
  await button(dialog,"Select all").click();
  await dialog.getByRole("checkbox",{name:/Unselected/}).uncheck();
  await dialog.getByLabel("Search for a season pack").check();
  await dialog.getByLabel("Hardlink completed videos into the library").check();
  const retry=dialog.getByLabel(/Try up to two other packs/);
  assert.equal(await retry.isChecked(),false);
  if(automatic)await retry.check();
  await dialog.getByLabel("Min MiB",{exact:true}).fill("1");
  await button(dialog,"Preview season pack").click();
  await dialog.getByText(firstTitle,{exact:true}).waitFor();
  await button(dialog,"Start monitoring").click();
  for(const n of [1,2]){
    const expected=automatic?/Trying alternative 1 of 2/:"Import failed";
    await monitor(n).getByText(expected,{exact:true}).waitFor({timeout:85000});
    await assert.rejects(stat(dest(n)),{code:"ENOENT"});
  }
  const old=await clientRPC("history",[false]);
  assert.equal(old.length,1);
  assert.equal(fixture.stats.fetches,1);
  if(automatic){
    assert.match(old[0].Status,/^FAILURE\//);
    app=await restart(app);
    await owner.reload();
    console.log("PASS: confirmed client failure scheduled one automatic retry before restart");
  }else{
    await button(monitor(1),"Replace pack").click();
    const review=owner.getByRole("dialog",{name:"Replace season pack"});
    await review.getByText("Search together for E01, E02").waitFor();
    await button(review,"Search for another pack").click();
    await review.waitFor({state:"detached"});
  }
  for(let i=0;i<480&&fixture.stats.articles[5]===0;i++)await sleep(250);
  assert.deepEqual(fixture.stats,{fetches:2,articles:[1,1,1,1,1,1]});
  const queued=await clientRPC("listgroups");
  assert.equal(queued.length,1);
  const id=queued[0].NZBID;
  assert.notEqual(id,old[0].NZBID);
  console.log("PASS: unusable NZB remained in history and two failed episodes shared one replacement job");
  await restart(app);
  await owner.reload();
  assert.deepEqual((await clientRPC("listgroups")).map(j=>j.NZBID),[id]);
  for(const n of [1,2])await assert.rejects(stat(dest(n)),{code:"ENOENT"});
  fixture.release();
  for(const n of [1,2]){
    await monitor(n).getByText("Imported",{exact:true}).waitFor({timeout:85000});
    const source=await stat(complete+seasonTitle+"/"+episodeName(n),{bigint:true});
    const copy=await stat(dest(n),{bigint:true});
    assert.ok(source.ino===copy.ino&&source.dev===copy.dev);
    assert.ok(video.equals(await readFile(dest(n))));
  }
  if(!automatic)assert.ok(video.equals(await readFile(complete+firstTitle+"/"+firstTitle+".bin")));
  assert.deepEqual((await clientRPC("history",[false])).map(j=>j.NZBID),[id,old[0].NZBID]);
  assert.deepEqual(fixture.stats,{fetches:2,articles:[1,1,1,1,1,1]});
  await button(owner,"Job history").click();
  const history=owner.getByRole("dialog",{name:"Job history"});
  const events=history.getByRole("list",{name:"Job changes"});
  await events.getByText("Imported",{exact:true}).first().waitFor();
  assert.ok(await history.evaluate(el=>el.scrollWidth<=el.clientWidth));
  await button(history,"Next").click();
  await events.getByText(firstTitle,{exact:true}).first().waitFor();
  await button(history,"Previous").click();
  await events.getByText("Imported",{exact:true}).first().waitFor();
  await history.getByLabel("Failures and interruptions only").check();
  await history.getByLabel("Filter job history").fill("S02E02");
  await events.getByText(firstTitle,{exact:true}).first().waitFor();
  const changes=await events.innerText();
  assert.ok(changes.includes("S02E02")&&!changes.includes("S02E01")&&!changes.includes("Imported"));
  assert.match(changes,automatic?/Download failed/:/Import failed/);
  await button(history,"Done").click();
  console.log("PASS: mobile job history retained the original failure after recovery, including paging and episode filtering");
  await member.bringToFront();
  await member.reload();
  await requestRow(member).getByText("2 of 2 tracked episodes available").waitFor();
  await button(requestRow(member),"Playback").click();
  await button(member,"Watch in Cask").click();
  for(const n of [1,2]){
    const player=member.getByRole("dialog",{name:/Playing Fixture Discovery Series/});
    await player.getByText("S02E0"+n,{exact:true}).waitFor();
    await member.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
    if(n===1)await button(player,"Next S02E02").click();
  }
  await button(member,"Close player").click();
  console.log("PASS: one multi-file NZB survived restart, both hardlinks matched and the member played both episodes");
}
