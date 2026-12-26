import assert from "node:assert/strict";
import {readFile,stat} from "node:fs/promises";
import {chromium} from "playwright";
import {video,run,startCask,button,row,session,configure,request,restart,playback,shutdown} from "./transfer-setup.mjs";
import {release,serveMovie} from "./nntp.mjs";

const fixture=await serveMovie(video);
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
  ].flatMap(opt=>["-o",opt])]);
  const app=await startCask();
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  owner=await session(browser,true);
  await configure(owner,"nzbget");
  console.log("Configured local Newznab, opt-in NZBGet and automatic movie imports");
  const member=await session(browser,false);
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
  await playback(member);
  console.log("PASS: NZBGet completed the original job, Cask hardlinked the matching WebM and the member played and resumed it in 1080p");
}catch(error){
  console.error("Fixture counts",fixture.stats);
  if(owner)console.error(await row(owner).locator(".fulfillment-state").allTextContents());
  throw error;
}finally{
  shutdown();
  fixture.close();
  await browser?.close();
}
