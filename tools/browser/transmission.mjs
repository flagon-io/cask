import assert from "node:assert/strict";
import {mkdir,readFile,stat,writeFile} from "node:fs/promises";
import {chromium} from "playwright";
import {split,video,run,startCask,button,row,session,configure,request,restart,reopen,playback,shutdown,interruptSubmission} from "./transfer-setup.mjs";
import {setTimeout as sleep} from "node:timers/promises";
import {once} from "node:events";
import {indexer,readBack,seed,torrent} from "./torrent-peer.mjs";
import {choose} from "./select.mjs";

const title="Fixture.Automatic.Movie.2024.1080p.WEB";
const movie={query:"Fixture Automatic Movie 2024",title,tmdb:1003,...torrent(title+".webm",[{bytes:video}])};
const series=process.argv.includes("--series");
const packTitle="Fixture.Discovery.Series.S02.COMPLETE.1080p.WEB";
const episodes=series?await Promise.all([1,2,3].map(async n=>({
  name:"Fixture.Discovery.Series.S02E0"+n+".webm",bytes:await readFile("/tmp/episode"+n+".webm"),
}))):[];
const pack=series?{query:"Fixture Discovery Series S02",title:packTitle,tmdb:2000,...torrent(packTitle,episodes)}:null;
const listen=split?"0.0.0.0":"127.0.0.1";
const server=await indexer([pack??movie],listen);
const interruption=await interruptSubmission();

// Independent read-only assertions against the disposable daemon.
let sid="";
async function transfers(){
  const res=await fetch("http://127.0.0.1:9091/transmission/rpc",{
    method:"POST",signal:AbortSignal.timeout(3000),
    headers:{"X-Transmission-Session-Id":sid,Authorization:"Basic "+Buffer.from("fixture:fixture").toString("base64")},
    body:JSON.stringify({method:"torrent-get",arguments:{fields:["hashString","percentDone","status","downloadDir","downloadedEver","leftUntilDone","addedDate","uploadedEver","uploadRatio"]}}),
  });
  if(res.status===409&&!sid){
    sid=res.headers.get("X-Transmission-Session-Id");
    assert.ok(sid);
    return transfers();
  }
  assert.equal(res.status,200);
  return (await res.json()).arguments.torrents;
}
async function waitForTorrent(release){
  for(let i=0;i<60;i++){
    const job=(await transfers()).find(j=>j.hashString===release.hash);
    if(job?.status===4)return job;
    await sleep(500);
  }
  throw new Error("Transmission did not begin downloading");
}
function startDaemon(){
  sid="";
  return run("transmission-daemon",["-f","-g","/tmp/transmission"]);
}
async function restartDaemon(daemon){
  const stopped=once(daemon,"exit",{signal:AbortSignal.timeout(20000)});
  daemon.kill("SIGTERM");
  assert.deepEqual(await stopped,[0,null]);
  const next=startDaemon();
  for(let i=0;i<60;i++){
    assert.equal(next.exitCode,null);
    if(await transfers().catch(()=>null))return;
    await sleep(250);
  }
  throw new Error("Transmission failed to return after restart");
}
async function checkPack(app,member,daemon){
  const season=p=>p.locator(".request-row").filter({hasText:/Fixture Discovery Series .* Season 2/});
  const monitor=n=>owner.locator("article.monitor-row").filter({hasText:"S02E0"+n});
  const destination=n=>"/data/media/tv/Fixture Discovery Series (2024) {tmdb-2000}/Season 02/Fixture Discovery Series (2024) {tmdb-2000} - S02E0"+n+".webm";
  async function checkEpisode(n){
    await monitor(n).getByText("Imported",{exact:true}).waitFor({timeout:85000});
    const episode=episodes[n-1];
    const source=await stat("/data/torrents/"+packTitle+"/"+episode.name,{bigint:true});
    const copy=await stat(destination(n),{bigint:true});
    assert.ok(source.ino===copy.ino&&source.dev===copy.dev);
    assert.ok(episode.bytes.equals(await readFile(destination(n))));
  }
  await button(member,"Series").click();
  await button(member,"Details for Fixture Discovery Series").click();
  await choose(member.getByLabel("Request scope"),"2");
  await button(member,"Request season 2").click();
  await button(member,"View requests").click();
  await season(member).getByText("pending",{exact:true}).waitFor();
  await owner.bringToFront();
  await button(owner,"View requests").click();
  await button(season(owner),"Approve").click();
  await button(season(owner),"Monitor season 2").click();
  const dialog=owner.getByRole("dialog");
  await dialog.getByText("Departure",{exact:true}).waitFor();
  await button(dialog,"Select all").click();
  await dialog.getByRole("checkbox",{name:/Unselected/}).uncheck();
  await dialog.getByLabel("Search for a season pack").check();
  await dialog.getByLabel("Hardlink completed videos into the library").check();
  await dialog.getByLabel("Min MiB",{exact:true}).fill("1");
  await button(dialog,"Preview season pack").click();
  await dialog.getByText(packTitle,{exact:true}).waitFor();
  assert.equal(pack.fetches,0);
  await button(dialog,"Start monitoring").click();
  const initial=await waitForTorrent(pack);
  peer=await seed(pack);
  for(const n of [1,2])await monitor(n).getByText(/4[5-9]%|50%/).waitFor({timeout:85000});
  await restart(app,monitor(1));
  await owner.reload();
  // Episode two follows its own retry schedule even when the first
  // episode has been checked manually. Both should recover on one pack.
  await Promise.all([1,2].map(n=>monitor(n).getByText(/4[5-9]%|50%/).waitFor({timeout:85000})));
  for(const n of [1,2,3])await assert.rejects(stat(destination(n)),{code:"ENOENT"});
  console.log("PASS: approved season resumed both selected episodes from one incomplete transfer after restart");
  const before=await waitForTorrent(pack);
  assert.ok(before.percentDone>0&&before.percentDone<1);
  peer.close();
  await restartDaemon(daemon);
  const recovered=await waitForTorrent(pack);
  assert.equal(recovered.addedDate,initial.addedDate);
  assert.equal(recovered.leftUntilDone,before.leftUntilDone);
  assert.equal(recovered.downloadedEver,before.downloadedEver);
  peer=await seed(pack);
  peer.finish();
  for(const n of [1,2])await checkEpisode(n);
  await assert.rejects(stat(destination(3)),{code:"ENOENT"});
  await member.reload();
  await season(member).getByText("2 of 2 tracked episodes available").waitFor();
  await button(monitor(1),"Add from pack").click();
  const extra=owner.getByRole("dialog",{name:"Add from season pack"});
  await extra.getByRole("checkbox",{name:/Unselected/}).check();
  await button(extra,"Add 1 episode").click();
  await checkEpisode(3);
  const jobs=await transfers();
  assert.equal(jobs.length,1);
  assert.equal(jobs[0].hashString,pack.hash);
  assert.equal(jobs[0].downloadedEver,pack.data.length);
  assert.equal(pack.bytesSent,pack.data.length);
  assert.equal(jobs[0].status,6);
  assert.equal(pack.fetches,1);
  console.log("PASS: selected hardlinks matched both files, the third was added later and Transmission kept seeding one pack");
  await member.bringToFront();
  await reopen(member);
  await season(member).getByText("3 of 3 tracked episodes available").waitFor();
  await button(season(member),"Playback").click();
  await button(member,"Watch in Cask").click();
  for(const n of [1,2,3]){
    const player=member.getByRole("dialog",{name:/Playing Fixture Discovery Series/});
    await player.getByText("S02E0"+n,{exact:true}).waitFor();
    await member.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
    if(n<3)await button(player,"Next S02E0"+(n+1)).click();
  }
  await button(member,"Close player").click();
  console.log("PASS: requesting member played all three episodes in order");
}

let browser,owner,peer;
async function test(){
  await mkdir("/tmp/transmission");
  await writeFile("/tmp/transmission/settings.json",JSON.stringify({
    "rpc-bind-address":listen,"rpc-authentication-required":true,
    "rpc-whitelist-enabled":!split,"rpc-host-whitelist":"fixture",
    "rpc-username":"fixture","rpc-password":"fixture","rpc-port":9091,
    "download-dir":"/data/torrents","peer-port":51413,"bind-address-ipv4":"127.0.0.1",
    "encryption":0,"port-forwarding-enabled":false,"dht-enabled":false,"pex-enabled":false,
    "lpd-enabled":false,"utp-enabled":false,"incomplete-dir-enabled":false,
  }));
  run("node",["arr-fixture.mjs"]);
  const daemon=startDaemon();
  const app=await startCask();
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  owner=await session(browser,true);
  await configure(owner,"transmission");
  const member=await session(browser,false);
  if(series)return checkPack(app,member,daemon);
  await request(owner,member);
  assert.equal(movie.fetches,0);
  assert.deepEqual(await transfers(),[]);
  await button(row(owner),"Approve").click();
  const job=await waitForTorrent(movie);
  assert.equal(job.percentDone,0);
  assert.equal(movie.fetches,1);
  console.log("PASS: Transmission accepted the verified movie torrent after approval");
  peer=await seed(movie);
  await row(owner).getByText(/Download progress .* (4[5-9]|50)%/).waitFor({timeout:85000});
  const name="Fixture Automatic Movie (2024) {tmdb-1003}";
  const target="/data/media/movies/"+name+"/"+name+".webm";
  await assert.rejects(stat(target),{code:"ENOENT"});
  await restart(app,row(owner),member);
  await owner.reload();
  await row(owner).getByText(/Download progress .* (4[5-9]|50)%/).waitFor({timeout:85000});
  console.log("PASS: Cask restarted with an incomplete movie and retained progress");
  peer.finish();
  await member.bringToFront();
  await member.reload();
  await row(member).getByText("Imported",{exact:true}).waitFor({timeout:85000});
  const jobs=await transfers();
  assert.equal(jobs.length,1);
  const [done]=jobs;
  assert.equal(done.hashString,movie.hash);
  assert.equal(done.status,6);
  assert.equal(done.leftUntilDone,0);
  assert.equal(done.downloadedEver,video.length);
  assert.equal(movie.bytesSent,video.length);
  assert.equal(movie.fetches,1);
  const source="/data/torrents/"+title+".webm";
  const a=await stat(source,{bigint:true}),b=await stat(target,{bigint:true});
  assert.ok(a.ino===b.ino&&a.dev===b.dev);
  assert.ok(video.equals(await readFile(target)));
  await playback(member);
  console.log("PASS: the member played and resumed the imported movie while Transmission kept seeding");
  peer.close();
  const sent=await readBack(movie);
  const [seeding]=await transfers();
  // Transmission 3 includes the four 13-byte piece message headers in
  // uploadedEver. The peer verifies the payload separately, byte for byte.
  assert.ok(seeding.uploadedEver>=sent);
  assert.ok(seeding.uploadRatio>0);
  await owner.bringToFront();
  await button(owner,"Activity").click();
  await owner.getByText("Ratio "+seeding.uploadRatio.toFixed(2),{exact:true}).waitFor();
  await owner.getByText("Uploaded "+(seeding.uploadedEver/1000).toFixed(1)+" KB",{exact:true}).waitFor();
  await owner.getByText(/^Up .*\/s$/).waitFor();
  assert.ok(await owner.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  console.log("PASS: Transmission served a verified piece after import and mobile Activity showed its upload and share ratio");
}
try{
  await test();
  interruption?.verify();
}catch(error){
  const release=pack??movie;
  console.error("Fixture counts",release.fetches,release.bytesSent,await transfers().catch(()=>null));
  if(owner)console.error(await row(owner).locator(".fulfillment-state").allTextContents());
  if(owner&&pack)console.error(await owner.locator("article.monitor-row small").allTextContents());
  throw error;
}finally{
  peer?.close();
  server.close();
  interruption?.close();
  shutdown();
  await browser?.close();
}
