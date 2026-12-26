// Executed only by tests/nzbget-browser.Dockerfile, without external networking.
import assert from "node:assert/strict";
import {spawn} from "node:child_process";
import {randomUUID} from "node:crypto";
import {once} from "node:events";
import {mkdir,readFile,stat} from "node:fs/promises";
import {networkInterfaces} from "node:os";
import {setTimeout as sleep} from "node:timers/promises";
import {chromium} from "playwright";
import {choose} from "./select.mjs";
import {release,serveMovie} from "./nntp.mjs";

assert.ok(Object.values(networkInterfaces()).flat().every(a=>a.internal));
assert.equal(process.cwd(),"/test");
const base="http://127.0.0.1:8080";
const video=await readFile("/tmp/movie.webm");
assert.ok(video.length>1024*1024);
for(const dir of ["/data/media","/data/torrents","/data/usenet/complete"])await mkdir(dir,{recursive:true});
const fixture=await serveMovie(video);
const children=new Set();
function run(command,args,env={}){
  const child=spawn(command,args,{stdio:"ignore",env:{...process.env,...env}});
  children.add(child);
  child.once("exit",()=>children.delete(child));
  return child;
}
async function startCask(){
  const app=run("/opt/cask/entrypoint.sh",[],{
    CASK_SHARED_DATA_DIR:"/data",CASK_TMDB_READ_TOKEN:"fixture-tmdb-token",
    CASK_TMDB_URL:"http://127.0.0.1:7878/tmdb",CASK_BASE_URL:base,
    CASK_MANAGERS_READ_ONLY:"true",CASK_ALLOW_SIGNUP:"true",CASK_PLAYBACK_VIEWERS:"*",CASK_CATALOG_VIEWERS:"*",
  });
  for(let i=0;i<80;i++){
    assert.equal(children.size,3,"fixture exited during startup");
    const response=await fetch(base+"/api/auth/cask/setup",{signal:AbortSignal.timeout(1500)}).catch(()=>null);
    if(response?.ok)return app;
    await sleep(250);
  }
  throw new Error("Cask did not become ready");
}
const button=(page,name)=>page.getByRole("button",{name,exact:true});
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
const row=page=>page.locator("article",{has:page.getByRole("heading",{name:"Fixture Automatic Movie",exact:true})});
let browser;
async function session(owner){
  const page=await browser.newPage({viewport:{width:390,height:800}});
  page.setDefaultTimeout(12000);
  const headers={Origin:base};
  if(owner)headers["x-cask-setup-token"]=(await readFile("/config/setup-token","utf8")).trim();
  const data={email:randomUUID()+"@example.test",name:owner?"Fixture owner":"Fixture member",password:randomUUID()};
  const result=await page.request.post(base+"/api/auth/sign-up/email",{headers,data});
  assert.ok(result.ok(),"sign up failed "+result.status());
  await page.goto(base);
  return page;
}
async function configure(page){
  await button(page,"Settings").click();
  await page.getByRole("button",{name:/^Sources & clients External/}).click();
  for(const [kind,name,url] of [
    ["newznab","Local indexer","http://127.0.0.1:8120/api"],
    ["nzbget","Local NZBGet","http://127.0.0.1:6789"],
  ]){
    await button(page,kind==="newznab"?"Add search source":"Add download client").click();
    await choose(page.getByLabel("Type",{exact:true}),kind);
    await page.getByLabel("Name",{exact:true}).fill(name);
    await page.getByLabel("Endpoint URL").fill(url);
    if(kind==="newznab"){
      await page.getByLabel("API key",{exact:true}).fill("fixture-key");
    }else{
      await page.getByLabel("Username",{exact:true}).fill("fixture");
      await page.getByLabel("Password",{exact:true}).fill("fixture");
      const grant=page.getByLabel("Allow new downloads");
      assert.equal(await grant.isChecked(),false);
      await grant.check();
    }
    await button(page,"Save connection").click();
    await page.getByRole("heading",{name,exact:true}).waitFor();
  }
  await page.goto(base+"/#automation");
  await page.reload();
  const rule=page.locator(".movie-rule");
  await rule.getByLabel("Min MiB",{exact:true}).fill("1");
  await rule.getByLabel("Import completed movies to the library").check();
  await button(rule,"Enable automatic downloads").click();
  await button(rule,"Confirm").click();
  await rule.getByText("Automatic downloads enabled for new movie approvals.",{exact:true}).waitFor();
}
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
  owner=await session(true);
  await configure(owner);
  console.log("Configured local Newznab, opt-in NZBGet and automatic movie imports");
  const member=await session(false);
  await button(row(member),"Request").click();
  await button(member.getByRole("dialog"),"Request movie").click();
  await button(member,"View requests").click();
  await row(member).getByText("pending",{exact:true}).waitFor();
  assert.equal(await button(row(member),"Approve").count(),0);
  assert.equal(fixture.stats.fetches,0);
  await owner.bringToFront();
  await button(owner,"View requests").click();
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
  const stopped=once(app,"exit",{signal:AbortSignal.timeout(15000)});
  app.kill("SIGTERM");
  assert.deepEqual(await stopped,[0,null]);
  await startCask();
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
  await button(row(member),"Playback").click();
  await button(member,"Watch in Cask").click();
  await member.waitForFunction(()=>{
    const v=document.querySelector("video");
    return v?.videoHeight===1080&&v.currentTime>0;
  });
  await member.locator("video").evaluate(v=>{v.currentTime=5;});
  await member.waitForFunction(()=>document.querySelector("video")?.currentTime>5);
  await button(member,"Close player").click();
  await member.getByRole("button",{name:/Resume at 0:0[5-9]/}).waitFor();
  await member.reload();
  await button(row(member),"Playback").click();
  await member.getByRole("button",{name:/Resume at 0:0[5-9]/}).click();
  await member.waitForFunction(()=>document.querySelector("video")?.currentTime>=5,null,{timeout:4000});
  await button(member,"Close player").click();
  console.log("PASS: NZBGet completed the original job, Cask hardlinked the matching WebM and the member played and resumed it in 1080p");
}catch(error){
  console.error("Fixture counts",fixture.stats);
  if(owner)console.error(await row(owner).locator(".fulfillment-state").allTextContents());
  throw error;
}finally{
  for(const child of children)child.kill();
  fixture.close();
  await browser?.close();
}
