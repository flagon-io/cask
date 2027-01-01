import assert from "node:assert/strict";
import {execFileSync} from "node:child_process";
import {chmod, mkdir, readFile, writeFile} from "node:fs/promises";
import {setTimeout as sleep} from "node:timers/promises";
import {chromium} from "playwright";
import {button,run,session,shutdown,video} from "./transfer-setup.mjs";

const base="http://127.0.0.1:8080";
const title="Standalone Feature";
const dir="/data/media/Movies/"+title+" (2025)";
const path=dir+"/"+title+" (2025).mkv";
let browser, owner;
try {
  await mkdir(dir,{recursive:true});
  execFileSync("ffmpeg",["-nostdin","-loglevel","error","-f","lavfi","-i","testsrc2=size=480x270:rate=24",
    "-f","lavfi","-i","anullsrc=r=48000:cl=stereo","-t","60","-c:v","mpeg4","-threads","2","-c:a","ac3",path]);
  const hevc=dir+"/../Second Feature (2024).mkv";
  execFileSync("ffmpeg",["-nostdin","-loglevel","error","-f","lavfi","-i","testsrc2=size=640x360:rate=24000/1001",
    "-f","lavfi","-i","anullsrc=r=48000:cl=5.1","-t","16","-c:v","libx265","-preset","ultrafast",
    "-x265-params","pools=1:frame-threads=1:log-level=error","-pix_fmt","yuv420p10le","-c:a","eac3",hevc]);
  await writeFile(dir+"/../Direct Feature (2024).webm",video,{flag:"wx"});
  const original=await readFile(path);
  await chmod(path,0o444);
  await chmod(dir,0o555);
  run("/opt/cask/entrypoint.sh",[],{
    CASK_LIBRARY_DIR:"/data/media",CASK_BASE_URL:base,CASK_ALLOW_SIGNUP:"true",CASK_CATALOG_VIEWERS:"*",
    CASK_CLIENTS_READ_ONLY:"true",CASK_MANAGERS_READ_ONLY:"true",
  });
  for(let i=0;i<80;i++){
    if((await fetch(base+"/api/auth/cask/setup",{signal:AbortSignal.timeout(1500)}).catch(()=>null))?.ok)break;
    await sleep(250);
  }
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  owner=await session(browser,true);
  const member=await session(browser,false);
  await owner.bringToFront();
  const segments=[];
  owner.on("response",res=>{
    const url=new URL(res.url());
    if(url.searchParams.has("segment")){
      segments.push({path:url.pathname,index:Number(url.searchParams.get("segment")),status:res.status()});
      console.log("Video segment",segments.at(-1).index,res.status());
    }
  });
  await owner.goto(base+"/#library");
  await owner.reload();
  await button(owner,title).click();
  await owner.getByText(/Server conversion · up to/).waitFor();
  await button(owner,"Watch in Cask").click();
  const player=owner.getByRole("dialog",{name:"Playing "+title});
  const film=player.locator("video");
  const running=seconds=>owner.waitForFunction(start=>{
    const v=document.querySelector("video");
    return v?.videoWidth>0 && !v.paused && v.currentTime>start && Number.isFinite(v.duration);
  },seconds,{timeout:22000});
  await running(0.5);
  assert.equal(segments[0].status,200);
  const stream=base+segments[0].path;
  assert.equal((await member.request.get(stream+"?segment=0")).status(),403);
  assert.equal((await owner.request.get(stream+"?segment=99")).status(),416);
  assert.equal((await owner.request.get(stream+"?segment=invalid")).status(),422);
  await film.evaluate(v=>{v.currentTime=7.6});
  await running(8.4);
  console.log("PASS: independent local sign-in, incompatible MKV playback across segments and member denial");
  await film.evaluate(v=>{v.currentTime=42});
  await running(42.5);
  await button(player,"Close player").click();
  await player.waitFor({state:"detached"});
  await button(owner,"Close details").click();
  await owner.reload();
  const before=segments.length;
  await owner.getByRole("button",{name:/Resume Standalone Feature Movie at/}).click();
  await running(42);
  assert.equal(segments[before].index,5);
  await film.evaluate(v=>{v.currentTime=2});
  await running(2.4);
  assert.ok(await film.evaluate(v=>v.currentTime<8));
  await film.evaluate(v=>{v.currentTime=v.duration-1});
  await player.getByText("Finished",{exact:true}).waitFor();
  assert.ok(original.equals(await readFile(path)));
  console.log("PASS: long seek, resume without encoding earlier segments, backward seek, completion and unchanged source");
  async function close() {
    await button(owner,"Close player").click();
    await button(owner,"Close details").click();
  }
  await close();
  await button(owner,"Second Feature").click();
  await owner.getByLabel("Watch without saving progress").check();
  let progress=0;
  owner.on("request",r=>{if(r.method()==="PUT" && r.url().endsWith("/progress"))progress++});
  await owner.route(/\/stream\?segment=0$/,route=>route.fulfill({status:503}),{times:1});
  await button(owner,"Watch in Cask").click();
  await button(owner,"Retry conversion").click();
  await running(0.5);
  await owner.locator("video").evaluate(v=>{v.currentTime=7.5});
  await running(8.5);
  await owner.locator("video").evaluate(v=>{v.currentTime=15});
  await owner.getByRole("dialog",{name:"Playing Second Feature"}).getByText("Finished",{exact:true}).waitFor();
  await close();
  assert.equal(progress,0);
  console.log("PASS: HEVC 10-bit and E-AC-3, interrupted server conversion, manual retry and private viewing");
  const prior=segments.length;
  await button(owner,"Direct Feature").click();
  await button(owner,"Watch in Cask").click();
  await running(0.4);
  assert.equal(segments.length,prior);
  await close();
  console.log("PASS: compatible WebM plays directly without any conversion requests");
} catch (error) {
  if(owner) console.log("Player diagnostics",await owner.evaluate(()=>{
    const v=document.querySelector("video");
    return {width:v?.videoWidth,state:v?.readyState,time:v?.currentTime,duration:v?.duration,paused:v?.paused,
      code:v?.error?.code,ranges:Array.from({length:v?.buffered.length??0},(_,i)=>[v.buffered.start(i),v.buffered.end(i)]),
      controls:[...document.querySelectorAll("dialog button")].slice(-8).map(b=>b.textContent.slice(0,40))};
  }));
  throw error;
} finally {
  shutdown();
  await browser?.close();
}
