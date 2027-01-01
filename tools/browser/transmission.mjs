import {crc32} from "node:zlib";
import {execFileSync} from "node:child_process";
import assert from "node:assert/strict";
import {link,mkdir,readFile,readdir,rename,stat,symlink,unlink,writeFile} from "node:fs/promises";
import {chromium} from "playwright";
import {chooseUpgradeOrder,split,video,run,startCask,button,row,session,configure,request,restart,reopen,playback,shutdown,interruptSubmission} from "./transfer-setup.mjs";
import {setTimeout as sleep} from "node:timers/promises";
import {once} from "node:events";
import {createServer,request as forward} from "node:http";
import {buffer} from "node:stream/consumers";
import {indexer,readBack,seed,torrent} from "./torrent-peer.mjs";
import {choose} from "./select.mjs";

const irc=process.argv.includes("--irc")?await (await import("./irc-fixture.mjs")).ircFixture():null;
const sourceUpgrade=process.argv.includes("--source-upgrade");
const scoreUpgrade=process.argv.includes("--score-upgrade");
const upgradeImport=process.argv.includes("--upgrade-import");
const originalVideo=upgradeImport?await readFile("/tmp/fallback.webm"):video;
const qualityRequest=process.argv.includes("--household-quality");
const stagedLabels=process.argv.includes("--stage-wanted")&&!process.argv.includes("--sonarr-wanted")?".JPN.ENG-FixtureTeam":"";
const splitEdition=process.argv.includes("--existing-parts")&&process.argv.includes("--direct-import");
const title=qualityRequest?"Fixture.Automatic.Movie.2024.2160p.WEB":upgradeImport?scoreUpgrade?"Fixture.Automatic.Movie.2024.1080p.HDTV":"Fixture.Automatic.Movie.2024.720p.WEB":"Fixture.Automatic.Movie.2024.1080p.WEB"+stagedLabels+(splitEdition?".Extended":"");
const solidSeason=process.argv.includes("--solid-season");
const archive=solidSeason||process.argv.includes("--archive");
const lockedZIP=process.argv.includes("--zip-password");
const packExtension=solidSeason?".rar":".zip";
const volumes=process.argv.includes("--rar-parts");
// Stored RAR4 blocks with a continuation across two torrent files.
function rarMovie(){
  const member=Buffer.from(title+".webm");
  function block(type,flags,body=Buffer.alloc(0)){
    const header=Buffer.alloc(7+body.length);
    header[2]=type;
    header.writeUInt16LE(flags,3);
    header.writeUInt16LE(header.length,5);
    body.copy(header,7);
    header.writeUInt16LE(crc32(header.subarray(2))&0xffff);
    return header;
  }
  const middle=Math.floor(video.length/2);
  const files=[video.subarray(0,middle),video.subarray(middle)].map((bytes,i)=>{
    const file=Buffer.alloc(25);
    file.writeUInt32LE(bytes.length);
    file.writeUInt32LE(video.length,4);
    file[8]=3;
    file.writeUInt32LE(crc32(i?video:bytes),9);
    file[17]=20;
    file[18]=0x30;
    file.writeUInt16LE(member.length,19);
    file.writeUInt32LE(0o100644,21);
    return {name:"film.part0"+(i+1)+".rar",bytes:Buffer.concat([
      Buffer.from("526172211a0700","hex"),block(0x73,0x11,Buffer.alloc(6)),
      block(0x74,i?0x8001:0x8002,Buffer.concat([file,member])),bytes,block(0x7b,i?0:1),
    ])};
  });
  return torrent(title,files);
}
function archived(name,files){
  // Package only generated fixture videos. Deluge still fetches every piece.
  const bytes=execFileSync("python3",["-c",`
import json,sys,zipfile,subprocess,pathlib,tempfile
files=json.loads(sys.argv[1])
if sys.argv[2]=="locked":
    with tempfile.TemporaryDirectory() as folder:
        for source,member in files:
            path=pathlib.Path(folder,member)
            path.parent.mkdir(parents=True,exist_ok=True)
            path.write_bytes(pathlib.Path("/tmp",source).read_bytes())
        subprocess.run(["7zz","a","-tzip","-mem=AES256","-pfixture","show.zip",*[member for _,member in files]],cwd=folder,stdout=subprocess.DEVNULL,check=True)
        sys.stdout.buffer.write(pathlib.Path(folder,"show.zip").read_bytes())
else:
    with zipfile.ZipFile(sys.stdout.buffer,"w",zipfile.ZIP_DEFLATED) as out:
        for source,member in files:
            out.write("/tmp/"+source,member)
`,JSON.stringify(files),lockedZIP?"locked":"plain"],{maxBuffer:32<<20});
  if(process.argv.includes("--missing-zip-footer")){
    assert.equal(bytes.readUInt32LE(bytes.length-22),0x06054b50);
    return torrent(name+".zip",[{bytes:bytes.subarray(0,-22)}]);
  }
  return torrent(name+".zip",[{bytes}]);
}
async function checkArchive(file,release){
  const bytes=volumes?Buffer.concat([await readFile(file),await readFile(file.replace("part01.rar","part02.rar"))]):await readFile(file);
  assert.deepEqual(bytes,release.data);
  assert.deepEqual((await readdir("/data/media")).filter(n=>n.endsWith(".partial")),[]);
}
const deriveHash=process.argv.includes("--derive-hash");
const chooseVideo=process.argv.includes("--choose-video");
const movieSet=process.argv.includes("--movie-parts");
const convertDiscs=movieSet&&process.argv.includes("--restore-conversion");
const existingParts=process.argv.includes("--existing-parts");
const partSuffix=n=>process.argv.includes("--watch-queue")?".Disc."+n+".of.2":".CD"+n;
const extras=existingParts||movieSet||chooseVideo||process.argv.includes("--with-extras");
const movieFiles=extras?[
  {name:"sample.webm",bytes:await readFile("/tmp/episode1.webm")},
  {name:title+".webm",bytes:video},
  {name:title+".Trailer.webm",bytes:await readFile("/tmp/episode2.webm")},
]:[{bytes:originalVideo}];
if(movieSet||existingParts)movieFiles.splice(1,1,{name:title+partSuffix(2)+".webm",bytes:await readFile("/tmp/episode3.webm")},{name:title+partSuffix(1)+".webm",bytes:video});
if(chooseVideo)movieFiles.unshift({name:title+".Alternate.webm",bytes:await readFile("/tmp/episode3.webm")});
const movie={magnet:process.argv.includes("--magnet"),query:"Fixture Automatic Movie 2024",title,tmdb:1003,...(volumes?rarMovie():archive?archived(title,[["episode1.webm","Sample/sample.webm"],["movie.webm",title+".webm"]]):torrent(extras?title:title+".webm",movieFiles))};
const subscription=process.argv.includes("--subscription");
const trackerGoals=process.argv.includes("--tracker-goals");
const protectSeeding=trackerGoals||process.argv.includes("--protect-seeding");
const inheritRatio=process.argv.includes("--inherit-ratio");
const partial=process.argv.includes("--sonarr-wanted");
const staging=process.argv.includes("--stage-wanted");
const household=process.argv.includes("--household");
const series=process.argv.includes("--series");
const upgradeEpisode=process.argv.includes("--upgrade-episode");
const multi=process.argv.includes("--multi");
const box=process.argv.includes("--box-set");
const lateBatch=process.argv.includes("--ordered-batch");
const nestedSeason=!existingParts&&["--watch-queue","--assign-files","--scan-deluge"].some(arg=>process.argv.includes(arg));
const packTitle=nestedSeason?"Fixture Discovery Series (2024)":sourceUpgrade?"Fixture.Discovery.Series.S02.COMPLETE.1080p.HDTV":lateBatch?"Fixture.Discovery.Series.-.013-016.Batch.720p.WEB":box?"Fixture.Discovery.Series.Complete.Series.1080p.WEB":"Fixture.Discovery.Series."+(multi?"S02-S04":"S02")+".COMPLETE."+(upgradeEpisode?"720p":"1080p")+".WEB"+stagedLabels;
const matchTitles=process.argv.includes("--request-import")&&!process.argv.includes("--combined-request")&&!existingParts;
const matchDates=matchTitles||existingParts&&(process.argv.includes("--direct-import")||process.argv.includes("--scan-deluge"));
const assignFiles=process.argv.includes("--assign-files");
const watchBatch=process.argv.includes("--watch-batch");
const episodes=series?await Promise.all([1,2,3].map(async n=>({
  name:matchDates&&n===2?"2025.01.08.1080p.WEB.webm":matchTitles&&n!==2?(n===1?"Return.webm":"Unselected.webm"):assignFiles?["","blue.webm","amber.webm","green.webm"][n]:lateBatch?"Fixture.Discovery.Series.-.0"+[14,15,13,16][n]+".webm":(process.argv.includes("--scan-deluge")?"":"Fixture.Discovery.Series.")+"S02E0"+n+".webm",bytes:await readFile("/tmp/episode"+n+".webm"),
}))):[];
if(watchBatch)for(let n=4;n<=14;n++){
  episodes.push({name:"Fixture.Discovery.Series.S02E"+String(n).padStart(2,"0")+".webm",bytes:episodes[0].bytes});
}
if(nestedSeason){
  if(matchTitles)episodes[0].name="01 - Return.webm";
  for(const ep of episodes)ep.name="Season 02/"+ep.name;
  if(matchTitles)episodes[2].name="03 - Unselected.webm";
}
const selective=process.argv.includes("--selective");
if(selective)episodes.push({name:"Fixture.Discovery.Series.S02E02.Alternate.webm",bytes:video});
const combinedRequest=process.argv.includes("--combined-request");
if(combinedRequest)episodes.push({name:"Fixture.Discovery.Series.S02E01-E02.webm",bytes:await readFile("/tmp/fallback.webm")});
if(lateBatch)episodes.push({name:"Fixture.Discovery.Series.-.014.webm",bytes:await readFile("/tmp/fallback.webm")});
if(multi)for(const code of ["S03E01","S03E02","S04E01"]){
  episodes.push({name:"Fixture.Discovery.Series."+code+".webm",bytes:await readFile("/tmp/"+code+".webm")});
}
if(box){
  const names={S02E01:"Season 02/Return",S02E03:"S02/Unselected",S03E02:"Season 03/E02 - Finale",S04E01:"Season 4/Return"};
  for(const ep of episodes){
    ep.code=ep.name.match(/S\d\dE\d\d/)[0];
    if(names[ep.code])ep.name=names[ep.code]+".webm";
  }
}
// Put the requested files after the former 50-video cutoff. The watch
// must skip earlier seasons. Manual review must retain all aired matches.
const largePack=process.argv.includes("--large-pack");
const extraFiles=[];
if(largePack||process.argv.includes("--large-watch")){
  const bytes=await readFile("/tmp/short.webm");
  for(let n=4;n<=60;n++){
    const code="S0"+(largePack?2:1)+"E"+String(n).padStart(2,"0");
    extraFiles.push({name:"Fixture.Discovery.Series."+code+".webm",bytes});
  }
}
const pack=series?{query:lateBatch?"Fixture Discovery Series 13-16":box?"Fixture Discovery Series":multi?"Fixture Discovery Series S02-S04":"Fixture Discovery Series S02",title:packTitle,tmdb:2000,...(solidSeason?torrent(packTitle+packExtension,[{bytes:await readFile("/tmp/season.rar")}]):archive?archived(packTitle,episodes.map((ep,i)=>["episode"+(i+1)+".webm","Season/"+ep.name])):torrent(packTitle,[...extraFiles,...episodes]))}:null;
if(solidSeason||(lockedZIP&&series)){
  assert.ok(series&&process.argv.includes("--series-rule"));
  const folder="/config/discovery/archive-passwords";
  await mkdir(folder,{recursive:true,mode:0o700});
  await writeFile(folder+"/"+pack.hash,"fixture\n",{mode:0o600,flag:"wx"});
}
// A better seeded box is missing one deliberately unselected episode.
const incompleteTitle="Fixture.Discovery.Series.Box.Set.1080p.WEB";
// The better seeded WEB releases lose on group or on one missing language.
const stagedListings=staging&&!partial?[movie,pack].flatMap(item=>[item,...["BluRay.JPN.ENG-FixtureTeam","HDTV.JPN.ENG-FixtureTeam","WEB.JPN.ENG-RivalTeam","WEB.JPN-FixtureTeam","WEB.ENG-FixtureTeam","WEB.JPN.FRA-FixtureTeam"].map((source,i)=>{
  const name=item.title.replace(/WEB\.JPN\.ENG-FixtureTeam$/,source);
  return {...item,title:name,seeders:500-i,...(item===movie?torrent(name+".webm",[{bytes:video}]):torrent(name,episodes))};
})]):[];
const incomplete=box?{query:pack.query,title:incompleteTitle,tmdb:pack.tmdb,seeders:250,
  ...torrent(incompleteTitle,episodes.filter(ep=>!ep.name.includes("S03E01")))}:null;
const nextTitle="Fixture.Discovery.Series.S03.COMPLETE.1080p.WEB";
const nextEpisodes=subscription?await Promise.all([1,2].map(async n=>({
  name:"Fixture.Discovery.Series.S03E0"+n+".webm",bytes:await readFile("/tmp/S03E0"+n+".webm"),
}))):[];
const nextPack=subscription?{query:"Fixture Discovery Series S03",title:nextTitle,tmdb:2000,...torrent(nextTitle,nextEpisodes)}:null;
const episodeTitle=lateBatch?"Fixture.Discovery.Series.-.015.1080p.WEB":"Fixture.Discovery.Series.S02E01.1080p.WEB";
const chooseEpisode=process.argv.includes("--choose-episode");
const episodePayload=chooseEpisode?torrent(episodeTitle,[
  {name:episodeTitle+".Alternate.webm",bytes:episodes[2].bytes},
  {name:episodeTitle+".webm",bytes:video},
  episodes[1],
]):null;
const replacement=upgradeEpisode||partial?{query:lateBatch?"Fixture Discovery Series 15":"Fixture Discovery Series S02E01",title:episodeTitle,tmdb:pack.tmdb,...(episodePayload??torrent(episodeTitle+".webm",[{bytes:video}]))}:null;
const futureTitle="Fixture.Discovery.Series.S02E04.1080p.WEB";
const futureGap=partial&&!chooseEpisode?{query:"Fixture Discovery Series S02E04",title:futureTitle,tmdb:pack.tmdb,
  ...torrent(futureTitle+".webm",[{bytes:episodes[0].bytes}])}:null;
const thirdTitle="Fixture.Discovery.Series.S03E01.1080p.WEB";
const thirdGap=partial&&!chooseEpisode?{query:"Fixture Discovery Series S03E01",title:thirdTitle,tmdb:pack.tmdb,
  ...torrent(thirdTitle+".webm",[{bytes:episodes[2].bytes}])}:null;
const firstTitle=packTitle+".First";
const followRetry=process.argv.includes("--follow-retry");
const rejected=followRetry?{query:pack.query,title:firstTitle,tmdb:pack.tmdb,seeders:100,...torrent(firstTitle,episodes)}:null;
const failedPack=series&&process.argv.includes("--replace-pack")?{
  query:pack.query,title:firstTitle,tmdb:2000,seeders:100,
  ...torrent(firstTitle,episodes.map((ep,i)=>i?{...ep,name:ep.name+".bin"}:ep)),
}:null;
const cross=process.argv.includes("--cross-seed");
const crossName="Fixture.Renamed.Movie.1080p";
const otherRelease=corrupt=>{
  const files=movieFiles.map(f=>({...f,bytes:Buffer.from(f.bytes)})).reverse();
  if(corrupt)files[0].bytes[0]^=1;
  return {query:corrupt?"Changed":"Second",title:crossName+(corrupt?".Bad":""),tmdb:movie.tmdb,...torrent(crossName,files,8444)};
};
const second=cross?otherRelease(false):null;
const otherTracker=cross?await (await import("./tracker.mjs")).tracker([second],8444):null;
const privateMode=process.argv.includes("--private-tracker");
const trackerReleases=household?[movie,pack]:failedPack?[failedPack,pack]:[movie];
const tracker=privateMode?await (await import("./tracker.mjs")).tracker(trackerReleases):null;
const listen=split?"0.0.0.0":"127.0.0.1";
const stall=process.argv.includes("--stall");
const bad=stall?{query:movie.query,title:title+".First",tmdb:movie.tmdb,...torrent(title+".First.webm",[{bytes:video}])}:process.argv.includes("--skip")?{query:movie.query,title:title+".First",tmdb:movie.tmdb,...torrent(title+".bin",[{bytes:video}])}:null;
const autoExtension=process.argv.includes("--auto-extension");
const fallbackExt=autoExtension?".mkv":".webm";
const fallbackTitle=sourceUpgrade?title.replace("WEB","HDTV"):title.replace("1080p","720p");
const fallback=process.argv.includes("--upgrade")?{
  query:movie.query,title:fallbackTitle,tmdb:movie.tmdb,
  ...torrent(fallbackTitle+fallbackExt,[{bytes:await readFile("/tmp/fallback"+fallbackExt)}]),
}:null;
const householdListings=household?[movie,pack]:null;
const listings=fallback?[fallback]:null;
// The upgrade only appears once Cask polls recent releases.
const stalledListings=stall?[bad]:null;
const libraryRecovery=process.argv.includes("--recover-library");
const libraryEpisode=process.argv.includes("--library-episode");
const episodeListing=libraryEpisode||upgradeImport?{title:episodeTitle,tmdb:2000,query:"Fixture Discovery Series S02E01",...torrent(episodeTitle+".webm",[{bytes:video}])}:null;
const existingDeluge=process.argv.includes("--existing-deluge");
const packUpgrades=process.argv.includes("--auto-pack-upgrade");
const adoptionListings=packUpgrades?[pack]:upgradeImport?[episodeListing]:existingDeluge?[]:libraryEpisode?[episodeListing]:process.argv.includes("--library-upgrade")?[movie]:null;
const standardTitle=title.replace("2160p","1080p");
const popularHD=qualityRequest?{query:movie.query,tmdb:movie.tmdb,title:standardTitle,seeders:999,...torrent(standardTitle+".webm",[{bytes:await readFile("/tmp/movie.webm")}])}:null;
const server=fallback?await indexer(listings,listen,8120,()=>{
  if(listings.length===1&&!process.argv.includes("--restore-fallback"))listings.push(movie);
}):await indexer(adoptionListings??(popularHD?[popularHD,movie]:box?[incomplete,pack]:stall?stalledListings:partial?[replacement,thirdGap,futureGap].filter(Boolean):subscription?[pack,nextPack]:household?householdListings:staging?stagedListings:rejected?[rejected,pack]:replacement?[pack,replacement]:failedPack?[failedPack,pack]:[bad??pack??movie]),listen);
const relisted=bad&&{...bad,title:title+".Relisted",seeders:100};
const alternate=cross?await indexer([otherRelease(true),second],listen,8122):bad&&!stall?await indexer([relisted,movie],listen,8122):null;
const interruption=await interruptSubmission();
const client=process.argv.includes("--deluge")?"deluge":"transmission";
let acceptedAdds=0;
const upstreamPort=8112;
function acceptedAdd(req,body,data){
  if(req.method!=="POST"||JSON.parse(body).method!=="core.add_torrent_file")return false;
  const expected=failedPack?(acceptedAdds?pack:failedPack):movie;
  assert.equal(JSON.parse(data).result,expected.hash);
  return true;
}
const proxy=process.argv.includes("--lose-client-reply")&&createServer(async(req,res)=>{
  const body=await buffer(req);
  const headers={...req.headers,host:"127.0.0.1:"+upstreamPort,"accept-encoding":"identity"};
  for(const key of ["origin","referer"])if(headers[key])headers[key]=headers[key].replace(":9093",":"+upstreamPort);
  const upstream=forward({host:"127.0.0.1",port:upstreamPort,path:req.url,method:req.method,headers},async reply=>{
    const data=await buffer(reply);
    if(reply.statusCode===200&&acceptedAdd(req,body,data)){
      if(++acceptedAdds===1){
        res.destroy();
        return;
      }
    }
    res.writeHead(reply.statusCode,reply.headers);
    res.end(data);
  });
  upstream.on("error",()=>res.destroy());
  upstream.end(body);
});
if(proxy)await once(proxy.listen(9093,"127.0.0.1"),"listening");

async function chooseTorrentVideo(member,release,container){
  await owner.bringToFront();
  await owner.reload();
  const choose=button(container,"Choose video");
  await choose.waitFor({timeout:85000});
  const [response]=await Promise.all([
    owner.waitForResponse(r=>r.url().endsWith("/videos")&&r.request().method()==="GET"),
    choose.click(),
  ]);
  assert.equal(response.status(),200);
  const review=await response.json();
  assert.equal(review.videos.length,movieSet?1:2);
  if(movieSet)assert.deepEqual(review.videos[0].parts,[title+".CD1.webm",title+".CD2.webm"]);
  assert.ok(!JSON.stringify(review).includes(release.hash));
  for(const file of review.videos){
    assert.deepEqual(Object.keys(file).sort(),movieSet?["key","name","parts","size"]:["key","name","size"]);
    assert.ok(!file.name.includes("/"));
  }
  const url=response.url();
  const revision={"If-Match":response.request().headers()["if-match"]};
  const access=async page=>{
    const {token}=await (await page.request.get("http://127.0.0.1:8080/api/auth/token")).json();
    return {...revision,Authorization:"Bearer "+token};
  };
  const headers=await access(member);
  const selected=movieSet?review.videos[0]:review.videos.find(v=>v.name===release.title+".webm");
  assert.ok(selected);
  assert.equal((await member.request.get(url,{headers})).status(),403);
  assert.equal((await member.request.put(url,{headers,data:{key:selected.key}})).status(),403);
  const admin=await access(owner);
  assert.equal((await owner.request.put(url,{headers:admin,data:{key:"0".repeat(64)}})).status(),409);
  const dialog=owner.getByRole("dialog",{name:"Choose a torrent video"});
  if(convertDiscs){
    assert.equal(review.conversion?.mode,"selective");
    assert.equal(review.conversion.max_output_gib,1);
    assert.equal(review.conversion.keep_subtitles,true);
    await dialog.getByText(/Selective MKV for every disc.*Limit the whole movie to 1 GiB/).waitFor();
  }
  const submit=button(dialog,movieSet?"Import all parts":"Import selected video");
  assert.ok(await submit.isDisabled());
  await dialog.getByRole("radio",{name:movieSet?/Movie set.*CD1.*CD2/:new RegExp(release.title+"[.]webm")}).check();
  assert.ok(await dialog.evaluate(d=>d.scrollWidth<=d.clientWidth));
  const [saved]=await Promise.all([
    owner.waitForResponse(r=>r.url()===url&&r.request().method()==="PUT"),
    submit.click(),
  ]);
  assert.equal(saved.status(),200);
  assert.equal((await owner.request.put(url,{headers:admin,data:{key:selected.key}})).status(),412);
  console.log("PASS: only the administrator could approve a selection and stale approval was rejected");
}

async function reviewTorrent(app,member){
  const review=button(row(owner),"Review torrent");
  await review.waitFor();
  assert.equal(acceptedAdds,1);
  app=await restart(app);
  await owner.reload();
  await member.reload();
  await review.waitFor();
  await row(member).getByText(/client did not confirm/).waitFor();
  assert.equal(await button(row(member),"Review torrent").count(),0);
  const base="http://127.0.0.1:8080";
  async function auth(page){
    const {token}=await (await page.request.get(base+"/api/auth/token")).json();
    return {Authorization:"Bearer "+token};
  }
  const headers=await auth(owner);
  const {items}=await (await owner.request.get(base+"/api/v1/requests",{headers})).json();
  assert.ok(!JSON.stringify(items).includes(movie.hash));
  const [{fulfillment}]=items;
  const url=base+"/api/v1/fulfillments/"+fulfillment.id+"/follow-torrent";
  const revision={"If-Match":'"rev-'+fulfillment.revision+'"'};
  assert.equal((await member.request.put(url,{headers:{...await auth(member),...revision}})).status(),403);
  await review.click();
  const [response]=await Promise.all([owner.waitForResponse(r=>r.url()===url&&r.request().method()==="PUT"),
    button(owner,"Follow torrent").click()]);
  assert.equal(response.status(),200);
  assert.equal((await owner.request.put(url,{headers:{...headers,...revision}})).status(),412);
  assert.equal(acceptedAdds,1);
  console.log("PASS: only the administrator could recover a lost "+client+" reply across restart without another add");
  return app;
}

// Independent read-only assertions against the disposable daemon.
const mapping=client==="deluge"?{
  remote:"/tmp/client downloads",local:"clients/deluge",movies:"finished/Feature Films",tv:"finished/TV Shows",
}:null;
const route=mapping&&(series||libraryEpisode?mapping.tv:mapping.movies);
const downloadRoot=mapping?"/data/torrents/"+mapping.local+"/"+route:"/data/torrents";
function checkRouting(jobs){
  if(!mapping)return;
  for(const job of jobs)assert.equal(job.downloadDir.replace(/\/$/,""),mapping.remote+"/"+route);
  console.log("PASS: Deluge reported the routed "+(series||libraryEpisode?"TV":"movie")+" folder under its own mount");
}
let observe;
let sid="";
async function transfers(){
  if(observe)return observe.transfers();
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
async function waitForTorrent(release,attempts=60){
  for(let i=0;i<attempts;i++){
    const job=(await transfers()).find(j=>j.hashString===release.hash);
    if(job?.status===4)return job;
    await sleep(500);
  }
  throw new Error(client+" did not begin downloading");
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
  const code=n=>"S02E"+(lateBatch?1088+n:"0"+n);
  const monitor=n=>owner.locator("article.monitor-row").filter({hasText:code(n)});
  const destination=n=>"/data/media/tv/Fixture Discovery Series (2024) {tmdb-2000}/Season 02/Fixture Discovery Series (2024) {tmdb-2000} - "+code(n)+".webm";
  async function checkEpisode(n,folder=packTitle){
    await monitor(n).getByText("Imported",{exact:true}).waitFor({timeout:85000});
    const episode=episodes[n-1];
    const source=await stat(downloadRoot+"/"+folder+(archive?packExtension:"/"+episode.name),{bigint:true});
    const copy=await stat(destination(n),{bigint:true});
    assert.equal(source.ino===copy.ino&&source.dev===copy.dev,!archive);
    assert.ok(episode.bytes.equals(await readFile(destination(n))));
  }
  async function checkPackUpgrades(){
    await waitForTorrent(pack,120);
    peer=await seed(pack);
    peer.finish();
    const original=async n=>{
      const file=episodes[n-1];
      const src=downloadRoot+"/"+packTitle+"/"+file.name;
      assert.equal((await stat(destination(n),{bigint:true})).ino,(await stat(src,{bigint:true})).ino);
      assert.ok(file.bytes.equals(await readFile(src)));
    };
    for(const n of [1,2,3]){
      await button(monitor(n),"Search now").waitFor({timeout:85000});
      await original(n);
    }
    peer.close();
    assert.equal((await transfers()).length,1);
    if(lateBatch){
      const names=await readdir(destination(1).split("/").slice(0,-1).join("/"));
      assert.equal(names.filter(n=>n.endsWith(".webm")).length,3);
      assert.ok(episodes[3].bytes.equals(await readFile(downloadRoot+"/"+packTitle+"/"+episodes[3].name)));
      console.log("PASS: 15, 13 and 16 became S02E1089 through S02E1091 and special 14 stayed in Deluge");
    }
    console.log("PASS: the pack became three independent upgrade monitors");
    app=await restart(app);
    await owner.reload();
    await button(monitor(2),"Search now").waitFor();
    // Only remove the disposable library link, never a seeding file.
    await unlink(destination(2));
    await button(owner,"Check files").click();
    await button(monitor(2),"Restore file").click();
    await button(monitor(2),"Confirm restore").click();
    await button(monitor(2),"Search now").waitFor({timeout:85000});
    await original(2);
    assert.equal(pack.fetches,1);
    console.log("PASS: restored the exact episode from the seeding fallback pack after restart");
    // Bring the three saved 30-minute deadlines forward in the offline
    // fixture. Leave file identities, revisions and job state unchanged.
    const stopped=once(app,"exit",{signal:AbortSignal.timeout(15000)});
    app.kill("SIGTERM");
    assert.deepEqual(await stopped,[0,null]);
    const state="/config/discovery/state.json";
    let raw=await readFile(state,"utf8");
    const watching=Object.values(JSON.parse(raw).fulfillment_jobs).filter(j=>j.upgrade&&j.installed);
    assert.equal(watching.length,3);
    for(const j of watching){
      assert.equal(j.display.status,"monitoring");
      if(sourceUpgrade){
        assert.equal(j.installed.quality,"1080p");
        assert.equal(j.installed.quality_tier,3);
        assert.equal(j.rule.quality_cutoff,2);
      }
      assert.ok(Date.parse(j.next_attempt)>Date.now());
      const next='"next_attempt":"'+j.next_attempt+'"';
      assert.ok(raw.includes(next));
      raw=raw.replace(next,'"next_attempt":"'+new Date(Date.now()-1000).toISOString()+'"');
    }
    await writeFile(state,raw);
    adoptionListings.push(replacement);
    app=await startCask();
    await owner.reload();
    await waitForTorrent(replacement,120);
    await original(1);
    peer=await seed(replacement);
    peer.finish();
    await monitor(1).getByText(/Target reached/).first().waitFor({timeout:85000});
    peer.close();
    await restart(app);
    await owner.reload();
    await button(monitor(1),"Versions").waitFor();
    assert.ok(video.equals(await readFile(destination(1))));
    for(const n of [2,3])await original(n);
    const jobs=await transfers();
    assert.equal(jobs.length,2);
    for(const item of [pack,replacement]){
      assert.equal(item.fetches,1);
      assert.ok(await readBack(item)>0);
    }
    console.log("PASS: a 1080p release replaced just episode one and both Deluge torrents kept seeding");
    return;
  }
  const seriesRule=process.argv.includes("--series-rule");
  if(seriesRule){
    const panel=owner.locator(".series-rule");
    await button(panel,"Configure series downloads").click();
    await panel.getByLabel("Min MiB",{exact:true}).fill("1");
    await panel.getByLabel("Import completed episodes to the library").check();
    await panel.getByLabel("Prefer season packs").check();
    if(packUpgrades){
      await chooseUpgradeOrder(panel);
      await panel.getByLabel("Automatically upgrade approved downloads").check();
    }
    await button(panel,"Enable series downloads").click();
    const saved=owner.waitForResponse(r=>r.url().endsWith("/series-automation")&&r.request().method()==="PUT");
    await button(panel,"Confirm series rule").click();
    const response=await saved;
    assert.equal(response.status(),200);
    await panel.getByText("Automatic series downloads enabled for new approvals.").waitFor();
    for(const page of [member,owner]){
      const {token}=await (await page.request.get("http://127.0.0.1:8080/api/auth/token")).json();
      const headers={Authorization:"Bearer "+token,"If-Match":'"rev-0"'};
      if(page===member)assert.equal((await page.request.get(response.url(),{headers})).status(),403);
      assert.equal((await page.request.put(response.url(),{headers,data:{is_enabled:false}})).status(),page===member?403:412);
    }
    await owner.reload();
    await panel.getByText(/prefer season packs/).waitFor();
  }
  let moviePeer;
  if(household){
    await request(owner,member);
    await button(row(owner),"Approve").click();
    await waitForTorrent(movie);
    // Answer the tracker peer before the season review can outlast its handshake.
    moviePeer=await seed(movie);
    for(const page of [member,owner])await page.goto("http://127.0.0.1:8080/");
  }
  await button(member,"Series").click();
  await button(member,"Details for Fixture Discovery Series").click();
  if(subscription){
    const seriesRow=p=>p.locator(".request-row").filter({hasText:"Fixture Discovery Series"});
    await button(member,"Request series").click();
    await button(member,"View requests").click();
    await seriesRow(member).getByText("pending",{exact:true}).waitFor();
    await owner.bringToFront();
    await button(owner,"View requests").click();
    await button(seriesRow(owner),"Review and monitor").click();
    const dialog=owner.getByRole("dialog");
    await button(dialog,"Start from").click();
    await choose(dialog.getByLabel("Season",{exact:true}),2);
    await dialog.getByRole("radio",{name:/Return/}).check();
    await dialog.getByLabel("Hardlink completed videos into the library").check();
    await dialog.getByLabel("Min MiB",{exact:true}).fill("1");
    await dialog.getByLabel("Prefer season packs").check();
    await button(dialog,"Approve and monitor").click();
    await waitForTorrent(pack,180);
    await waitForTorrent(nextPack,180);
    await restart(app);
    await owner.reload();
    await owner.locator(".follow-row").filter({hasText:"From S02E01"}).waitFor();
    assert.equal(await owner.locator("article.monitor-row").filter({hasText:/S0[01]E/}).count(),0);
    for(const release of [nextPack,pack]){
      peer=await seed(release);
      peer.finish();
      if(release===pack){
        for(const n of [1,2,3])await checkEpisode(n);
      }else{
        for(const ep of nextEpisodes){
          const code=ep.name.match(/S03E0[12]/)[0];
          const monitor=owner.locator("article.monitor-row").filter({hasText:code});
          await monitor.getByText("Imported",{exact:true}).waitFor({timeout:85000});
          const name="Fixture Discovery Series (2024) {tmdb-2000}";
          const target="/data/media/tv/"+name+"/Season 03/"+name+" - "+code+".webm";
          const source=await stat(downloadRoot+"/"+nextTitle+"/"+ep.name,{bigint:true});
          const copy=await stat(target,{bigint:true});
          assert.ok(source.ino===copy.ino&&source.dev===copy.dev);
          assert.ok(ep.bytes.equals(await readFile(target)));
        }
      }
      peer.close();
      assert.equal(release.fetches,1);
      assert.ok(await readBack(release)>0);
    }
    const jobs=await transfers();
    assert.equal(jobs.length,2);
    checkRouting(jobs);
    await member.reload();
    await seriesRow(member).getByText("5 of 5 tracked episodes available").waitFor();
    await button(seriesRow(member),"Playback").click();
    await button(member,"Watch in Cask").click();
    for(const code of ["S02E01","S02E02","S02E03","S03E01","S03E02"]){
      const player=member.getByRole("dialog",{name:/Playing Fixture Discovery Series/});
      if(code!=="S02E01")await button(player,"Next "+code).click();
      await player.getByText(code,{exact:true}).waitFor();
      await member.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
    }
    await button(member,"Close player").click();
    console.log("PASS: a requested series started at S02E01 and played across both Deluge packs after restart");
    return;
  }
  await choose(member.getByLabel("Request scope"),"2");
  if(failedPack){
    const request=member.getByRole("dialog");
    await request.getByText("Request subtitles (optional)").click();
    await button(request,"Add requirement").click();
    await choose(request.getByLabel("Language 1"),"fr");
  }
  await button(member,"Request season 2").click();
  await button(member,"View requests").click();
  await season(member).getByText("pending",{exact:true}).waitFor();
  await owner.bringToFront();
  await button(owner,"View requests").click();
  if(seriesRule){
    await season(owner).getByText(/Approve starts automatic episode/).waitFor();
    await button(season(owner),"Approve").click();
    await waitForTorrent(pack,240);
    if(packUpgrades){
      await owner.goto("http://127.0.0.1:8080/#wanted");
      await owner.reload();
      return checkPackUpgrades();
    }
    await restart(app);
    await owner.goto("http://127.0.0.1:8080/#wanted");
    await owner.reload();
    await owner.locator("summary").filter({hasText:"Following 1 season"}).click();
    await owner.locator(".follow-row").filter({hasText:"Created by series approval"}).waitFor();
    peer=await seed(pack);
    peer.finish();
    try{
      for(const n of [1,2,3])await checkEpisode(n);
    }finally{peer.close();}
    assert.equal(pack.fetches,1);
    const jobs=await transfers();
    assert.equal(jobs.length,1);
    checkRouting(jobs);
    assert.ok(await readBack(pack)>0);
    if(archive)await checkArchive(downloadRoot+"/"+packTitle+packExtension,pack);
    await playSeason();
    console.log("PASS: one approval automatically followed season 2, imported one Deluge pack and played all three episodes after restart");
    return;
  }
  if(household){
    assert.equal(await button(season(member),"Review and monitor").count(),0);
    await button(season(owner),"Review and monitor").click();
  }else{
    await button(season(owner),"Approve").click();
    await button(season(owner),"Monitor season 2").click();
  }
  const dialog=owner.getByRole("dialog");
  await dialog.getByText("Departure",{exact:true}).waitFor();
  if(client==="deluge" && failedPack && !privateMode && !proxy){
    // Preview a partial response, then repeat against the real empty fixture library.
    await owner.route("**/series/2000/seasons/2?coverage=true",async route=>{
      const response=await route.fetch();
      const data=await response.json();
      data.episodes[0].availability="on_server";
      data.episodes[2].tracked=true;
      await route.fulfill({response,json:data});
    },{times:1});
    await button(dialog,"Check library").click();
    await button(dialog,"Select missing (1)").click();
    assert.equal(await dialog.getByRole("checkbox",{name:/E01/}).isChecked(),false);
    assert.equal(await dialog.getByRole("checkbox",{name:/E02/}).isChecked(),true);
    assert.equal(await dialog.getByRole("checkbox",{name:/E03/}).isChecked(),false);
    assert.ok(await dialog.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
    await button(dialog,"Recheck library").click();
    await button(dialog,"Select missing (3)").click();
    assert.equal(await dialog.getByRole("checkbox",{name:/S02E0[123]|E0[123]/,checked:true}).count(),3);
    assert.equal(pack.fetches,0);
    console.log("PASS: selected only aired gaps in the empty Cask library without submitting a torrent");
  }else await button(dialog,"Select all").click();
  if(lateBatch){
    await dialog.getByLabel("Match absolute episode numbers").check();
    await dialog.getByRole("combobox",{name:"TMDB absolute order"}).click();
    await dialog.getByRole("option",{name:/Include specials/}).click();
    const sequence=dialog.getByRole("combobox",{name:"TMDB numbering sequence"});
    await sequence.waitFor();
    assert.equal(await button(dialog,"Use TMDB episode numbers").count(),0);
    await sequence.click();
    await dialog.getByRole("option",{name:/Original broadcast/}).click();
    await dialog.getByText(/E1089 . 13,/).waitFor();
    await sequence.click();
    await dialog.getByRole("option",{name:/Home video/}).click();
    await dialog.getByText(/E1089 . 15,/).waitFor();
    await button(dialog,"Use TMDB episode numbers").click();
    await dialog.getByText(/TMDB absolute order selected.*Home video/).waitFor();
    await dialog.getByLabel("Search for a season pack").check();
    await dialog.getByText(/Cask checks the air date of each special/).waitFor();
  }else if(followRetry||packUpgrades){
    await dialog.getByLabel(/Follow new episodes announced/).check();
  }else{
    if(!failedPack&&!household)await dialog.getByRole("checkbox",{name:/Unselected/}).uncheck();
    await dialog.getByLabel("Search for a season pack").check();
  }
  await dialog.getByLabel("Hardlink completed videos into the library").check();
  await dialog.getByLabel("Min MiB",{exact:true}).fill("1");
  if(process.argv.includes("--rss"))await dialog.getByLabel("Require an exact TMDB ID").uncheck();
  if(replacement)await choose(dialog.getByRole("combobox",{name:"Fallback",exact:true}),"720p");
  if(packUpgrades){
    if(!lateBatch)await dialog.getByLabel("Prefer season packs").check();
    await dialog.getByLabel(/Automatically upgrade each episode/).check();
    const [created]=await Promise.all([
      owner.waitForResponse(r=>r.url().endsWith("/monitors")&&r.request().method()==="POST"),
      button(dialog,"Start monitoring").click(),
    ]);
    assert.equal(created.status(),200);
    const body=created.request().postDataJSON();
    if(lateBatch){
      assert.ok(body.season_pack&&body.upgrade&&!body.follow_season);
      assert.deepEqual(body.absolute_positions,[15,13,16]);
      assert.equal(body.absolute_pack_end,16);
    }else assert.ok(body.prefer_packs&&body.upgrade&&body.follow_season);
    return checkPackUpgrades();
  }
  if(followRetry){
    await dialog.getByLabel("Prefer season packs").check();
    const retry=dialog.getByLabel(/Try up to two other packs or individual releases/);
    assert.equal(await retry.isChecked(),false);
    const packStall=process.argv.includes("--pack-stall");
    if(!packStall)await retry.check();
    await button(dialog,"Start monitoring").click();
    await waitForTorrent(rejected,120);
    if(packStall){
      await button(monitor(2),"Set pack stall recovery").click({timeout:85000});
      const review=owner.getByRole("dialog",{name:"Set pack stall recovery"});
      await review.getByText(/S02E01, S02E02, S02E03/).waitFor();
      assert.ok(await review.evaluate(el=>el.scrollWidth<=el.clientWidth));
      const [approval]=await Promise.all([
        owner.waitForResponse(r=>r.request().method()==="PUT"&&r.url().endsWith("/pack/replacement")),
        button(review,"Allow one pack replacement").click(),
      ]);
      assert.equal(approval.status(),200);
      const data=approval.request().postDataJSON();
      assert.equal(data.on_stall,true);
      for(const page of [member,owner]){
        const {token}=await (await page.request.get("http://127.0.0.1:8080/api/auth/token")).json();
        const headers={Authorization:"Bearer "+token,"If-Match":approval.request().headers()["if-match"]};
        const response=await page.request.put(approval.url(),{headers,data});
        assert.ok(page===member?response.status()===403:[409,412].includes(response.status()));
      }
      for(const n of [1,2,3])await button(monitor(n),"Cancel pack recovery").waitFor();
      const state="/config/discovery/state.json";
      for(let i=0;i<100;i++){
        if((await readFile(state,"utf8")).split('"transfer_watch":').length===4)break;
        await sleep(500);
      }
      const stopped=once(app,"exit",{signal:AbortSignal.timeout(15000)});
      app.kill("SIGTERM");
      assert.deepEqual(await stopped,[0,null]);
      let raw=await readFile(state,"utf8");
      const waiting=Object.values(JSON.parse(raw).fulfillment_jobs).filter(j=>j.replace_stall);
      assert.equal(waiting.length,3);
      for(const j of waiting){
        assert.equal(j.transfer_watch.progress,0);
        assert.ok(!j.auto_replace);
        // Advance only the beginning of the observation window. Live
        // progress, the polling deadline and all file identities stay intact.
        raw=raw.replace('"since":"'+j.transfer_watch.since+'"','"since":"'+new Date(Date.now()-7300000).toISOString()+'"');
      }
      await writeFile(state,raw);
      // A library file appears after the approval but before the final poll.
      await mkdir(destination(1).split("/Season 02/")[0]+"/Season 02",{recursive:true});
      await writeFile(destination(1),episodes[0].bytes,{flag:"wx"});
      const original=await stat(destination(1),{bigint:true});
      await startCask();
      await owner.reload();
      await waitForTorrent(pack,360);
      peer=await seed(pack);
      peer.finish();
      for(const n of [2,3])await checkEpisode(n);
      peer.close();
      const kept=await stat(destination(1),{bigint:true});
      assert.equal(kept.ino,original.ino);
      assert.equal(kept.ctimeNs,original.ctimeNs);
      const jobs=await transfers();
      assert.equal(jobs.length,2);
      assert.equal(jobs.find(j=>j.hashString===rejected.hash).percentDone,0);
      assert.equal(rejected.fetches,1);
      assert.equal(pack.fetches,1);
      assert.ok(await readBack(pack)>0);
      console.log("PASS: one replacement after a shared Deluge stall kept the original torrent, preserved an arriving episode and imported only the two missing files");
      return playSeason();
    }
    // Permission failures can leave libtorrent retrying in upload-only mode.
    // Force a path type conflict after the initial file check, before any peer sends data.
    for(const ep of episodes)await mkdir(downloadRoot+"/"+firstTitle+"/"+ep.name,{recursive:true});
    peer=await seed(rejected);
    // Offer every piece so any request can trigger the filesystem failure.
    peer.finish();
    const failedState=async()=>(await transfers()).find(j=>j.hashString===rejected.hash)?.state;
    for(let i=0;i<90&&await failedState()!=="Error";i++)await sleep(1000);
    assert.equal(await failedState(),"Error","Deluge did not report the failed write after "+rejected.bytesSent+" bytes");
    peer.close();
    console.log("PASS: Deluge reported a real write failure on the preferred season pack");
    await monitor(1).getByText(/Trying alternative 1 of 2/).waitFor({timeout:90000});
    app=await restart(app);
    await owner.reload();
    await waitForTorrent(pack,270);
    peer=await seed(pack);
    peer.finish();
    for(const n of [1,2,3])await checkEpisode(n);
    peer.close();
    const jobs=await transfers();
    checkRouting(jobs);
    assert.equal(jobs.length,2);
    assert.equal(jobs.find(j=>j.hashString===rejected.hash)?.state,"Error");
    assert.equal(jobs.find(j=>j.hashString===pack.hash)?.status,6);
    assert.equal(rejected.fetches,1);
    assert.equal(pack.fetches,1);
    assert.ok(await readBack(pack)>0);
    console.log("PASS: subscription resumed after restart and one automatic replacement supplied all three episodes");
    return playSeason();
  }
  if(multi){
    await button(dialog,"Include season 3").click();
    await button(dialog,"Include season 4").click();
    await dialog.getByRole("checkbox",{name:/S04E01/}).check();
    if(box){
      await button(dialog,"Preview S02-S04").click();
      await dialog.getByText("No matching release.",{exact:true}).waitFor();
      assert.equal(incomplete.fetches+pack.fetches,0);
      await dialog.getByLabel("Include box sets without season labels").check();
      await button(dialog,"Preview S02-S04").click();
      await dialog.getByText("Could not verify every episode in the torrent",{exact:true}).waitFor();
      assert.equal(pack.fetches,1);
      assert.deepEqual(await transfers(),[]);
      await dialog.getByLabel("Match episode titles in season folders").check();
    }
  }
  await button(dialog,multi?"Preview S02-S04":"Preview season pack").click();
  await dialog.getByText(failedPack?firstTitle:packTitle,{exact:true}).waitFor();
  assert.equal(pack.fetches,box?2:deriveHash?1:0);
  if(box){
    await dialog.getByText("Verified every episode in the box set",{exact:true}).waitFor();
    await dialog.getByText("Could not verify every episode in the torrent",{exact:true}).waitFor();
    assert.equal(incomplete.fetches,2);
    assert.deepEqual(await transfers(),[]);
  }
  if(household){
    await member.reload();
    await season(member).getByText("pending",{exact:true}).waitFor();
    assert.equal((await transfers()).length,1);
    await button(dialog,"Approve and monitor").click();
    await waitForTorrent(pack,120);
    peer=await seed(pack);
    try{
      const partial=jobs=>jobs.length===2&&jobs.every(j=>j.percentDone>0&&j.percentDone<1);
      for(let i=0;i<60&&!partial(await transfers());i++)await sleep(500);
      const before=await transfers();
      assert.ok(partial(before));
      app=await restart(app);
      await owner.reload();
      assert.ok(partial(await transfers()));
      const name="Fixture Automatic Movie (2024) {tmdb-1003}";
      const target="/data/media/movies/"+name+"/"+name+".webm";
      await assert.rejects(stat(target),{code:"ENOENT"});
      moviePeer.finish();
      await member.reload();
      await row(member).getByText("Imported",{exact:true}).waitFor({timeout:85000});
      const movies="/data/torrents/"+mapping.local+"/"+mapping.movies+"/";
      const original=await stat(movies+title+(volumes?"/film.part01.rar":".webm"),{bigint:true});
      const copy=await stat(target,{bigint:true});
      assert.equal(original.ino===copy.ino&&original.dev===copy.dev,!volumes);
      assert.ok(video.equals(await readFile(target)));
      for(const n of [1,2,3])await assert.rejects(stat(destination(n)),{code:"ENOENT"});
      if(autoSubtitles)await autoSubtitles.enable(owner,member);
      peer.finish();
      for(const n of [1,2,3])await checkEpisode(n);
      const jobs=await transfers();
      assert.equal(jobs.length,2);
      moviePeer.close();
      peer.close();
      for(const [release,folder] of [[movie,mapping.movies],[pack,mapping.tv]]){
        const job=jobs.find(j=>j.hashString===release.hash);
        assert.equal(job.status,6);
        if(protectSeeding){
          assert.equal(job.stopAtRatio,false);
          assert.equal(job.removeAtRatio,false);
          await observe.verifyRatioDefaults();
        }
        assert.equal(job.addedDate,before.find(j=>j.hashString===release.hash).addedDate);
        assert.equal(job.downloadDir.replace(/\/$/,""),mapping.remote+"/"+folder);
        assert.equal(release.fetches,deriveHash?(release===pack?4:3):1);
        assert.ok(await readBack(release)>0);
      }
      if(autoSubtitles){
        app=await restart(app);
        await autoSubtitles.verify(owner,member,async()=>{
          for(const path of [target,destination(1),destination(2),destination(3)]){
            await rename(path,path.replace(/\.webm$/,".1080p.webm"));
          }
          app=await restart(app);
        });
        await member.reload();
      }else if(!privateMode){
        // Exercise a missed scheduled check at startup on the disposable volume.
        const schedule=owner.getByRole("dialog",{name:"File check schedule"});
        const option=schedule.getByLabel("Restore missing videos from original torrents");
        await button(owner,"File check schedule").click();
        await choose(schedule.getByLabel("Frequency"),"daily");
        assert.equal(await option.isChecked(),false);
        await option.check();
        const permit=schedule.getByLabel("Allow new Deluge downloads when both files are missing");
        assert.equal(await permit.isChecked(),false);
        await permit.check();
        await choose(schedule.getByLabel("New searches per check"),"2");
        await button(schedule,"Save schedule").click();
        await owner.getByText(/Next file check/).waitFor();
        const sibling=await stat(destination(1),{bigint:true});
        async function overdue(n){
          const stopped=once(app,"exit",{signal:AbortSignal.timeout(15000)});
          app.kill("SIGTERM");
          assert.deepEqual(await stopped,[0,null]);
          await unlink(destination(n));
          await unlink(target);
          const state="/config/discovery/state.json";
          const raw=await readFile(state,"utf8");
          const {file_checks:checks}=JSON.parse(raw);
          assert.equal(checks.schedule.restore_torrents,true);
          assert.equal(checks.schedule.deluge_replacements,2);
          // Replace only the deadline so 64-bit filesystem identities stay exact.
          const deadline='"next":"'+checks.next+'"';
          assert.equal(raw.split(deadline).length,2);
          await writeFile(state,raw.replace(deadline,'"next":"2020-01-01T00:00:00Z"'));
          app=await startCask();
          await owner.reload();
        }
        await overdue(2);
        for(let i=0;i<120;i++){
          if(await stat(target).catch(()=>null)&&await stat(destination(2)).catch(()=>null))break;
          await sleep(500);
        }
        const restored=await stat(target,{bigint:true});
        assert.equal(restored.ino===original.ino&&restored.dev===original.dev,!volumes);
        assert.ok(video.equals(await readFile(target)));
        if(volumes)await checkArchive(movies+title+"/film.part01.rar",movie);
        await checkEpisode(2);
        assert.equal((await stat(destination(1),{bigint:true})).ctimeNs,sibling.ctimeNs);
        await button(owner,"File check schedule").click();
        assert.ok(await option.isChecked());
        await schedule.getByText(/2 queued for restoration from torrents/).first().waitFor();
        await schedule.getByText(/Checks included 1 requested movie/).first().waitFor();
        const recovered=await transfers();
        assert.equal(recovered.length,2);
        for(const job of jobs){
          const after=recovered.find(v=>v.hashString===job.hashString);
          assert.equal(after.addedDate,job.addedDate);
          assert.equal(after.status,6);
        }
        assert.equal(movie.fetches,1);
        assert.equal(pack.fetches,1);
        await member.reload();
        await row(member).getByText("Imported",{exact:true}).waitFor();
        console.log("PASS: scheduled recovery restored a movie and one pack episode after restart, preserving both Deluge transfers and the sibling file");

        // Simulate retention by retiring both fixture jobs and moving the
        // two originals aside. Keep the other episodes at their original paths.
        const kept=await stat(destination(2),{bigint:true});
        await observe.retire(movie.hash);
        await observe.retire(pack.hash);
        await rename(movies+title+(volumes?"":".webm"),"/data/saved-movie");
        await rename(downloadRoot+"/"+packTitle+(archive?".zip":"/"+episodes[0].name),"/data/saved-episode");
        const newTitle=title+".REPACK";
        const newMovie={query:movie.query,title:newTitle,tmdb:movie.tmdb,...torrent(newTitle+".webm",[{bytes:episodes[2].bytes}])};
        const single={query:"Fixture Discovery Series S02E01",title:episodeTitle,tmdb:pack.tmdb,...torrent(episodeTitle+".webm",[{bytes:video}])};
        householdListings.splice(0,2,newMovie,single);
        await overdue(1);
        // The UI can be ready while the scheduled check is still asking
        // Deluge to confirm the old jobs are absent. Wait for its commit.
        let report;
        for(let i=0;i<120;i++){
          const checks=JSON.parse(await readFile("/config/discovery/state.json","utf8")).file_checks;
          if(checks.next!=="2020-01-01T00:00:00Z"){
            report=checks.report;
            break;
          }
          await sleep(500);
        }
        assert.ok(report,"Scheduled file check did not finish");
        assert.equal(report.replacement_searches,2,JSON.stringify(report));
        await button(owner,"File check schedule").click();
        await schedule.getByText(/New Deluge searches started 2/).first().waitFor();
        await Promise.all([waitForTorrent(newMovie,150),waitForTorrent(single,150)]);
        app=await restart(app);
        const secondMovie=await seed(newMovie);
        const secondEpisode=await seed(single);
        try{
          secondMovie.finish();
          secondEpisode.finish();
          await member.reload();
          await row(member).getByText("Imported",{exact:true}).waitFor({timeout:85000});
          await owner.reload();
          await monitor(1).getByText("Imported",{exact:true}).waitFor({timeout:85000});
        }finally{secondMovie.close();secondEpisode.close();}
        for(const [release,path,folder] of [[single,destination(1),downloadRoot+"/"],[newMovie,target,movies]]){
          assert.equal(release.fetches,1);
          assert.ok(release.data.equals(await readFile(path)));
          const from=await stat(folder+release.title+".webm",{bigint:true});
          const to=await stat(path,{bigint:true});
          assert.ok(from.ino===to.ino&&from.dev===to.dev);
          assert.ok(await readBack(release)>0);
        }
        assert.equal((await stat(destination(2),{bigint:true})).ctimeNs,kept.ctimeNs);
        assert.equal((await transfers()).length,2);
        assert.equal(pack.fetches,1);
        assert.equal(movie.fetches,1);
        console.log("PASS: one fresh movie and one individual episode replaced lost Deluge downloads across restart, preserving the other episodes");
      }
    }finally{moviePeer.close();peer.close();}
    console.log("PASS: one Deluge queue survived restart and seeded both releases from separate mapped folders");
    await playback(member);
    return playSeason();
  }
  await button(dialog,"Start monitoring").click();
  if(failedPack){
    await waitForTorrent(failedPack);
    if(proxy){
      await owner.getByText("Waiting for administrator review of the shared season pack",{exact:false}).first().waitFor();
      await button(owner,"Review torrent").click();
      const [response]=await Promise.all([
        owner.waitForResponse(r=>r.url().endsWith("/follow-torrent")&&r.request().method()==="PUT"),
        button(owner,"Follow torrent").click(),
      ]);
      assert.equal(response.status(),200);
      assert.equal(acceptedAdds,1);
      console.log("PASS: the administrator verified the unconfirmed season pack from Wanted");
    }
    peer=await seed(failedPack);
    peer.finish();
    await checkEpisode(1,firstTitle);
    // Only the preserved episode has a matching sidecar. A title-level
    // subtitle flag would incorrectly mark the replacement episodes ready.
    const sidecar=destination(1).replace(/\.webm$/,".fr.srt");
    const caption="1\n00:00:01,000 --> 00:00:02,000\nBonjour\n";
    await writeFile(sidecar,caption,{flag:"wx"});
    const original=await stat(destination(1),{bigint:true});
    for(const n of [2,3]){
      await monitor(n).getByText("Import failed",{exact:true}).waitFor({timeout:85000});
      await assert.rejects(stat(destination(n)),{code:"ENOENT"});
    }
    peer.close();
    await button(monitor(2),"Replace pack").click();
    const review=owner.getByRole("dialog",{name:"Replace season pack"});
    await review.getByText("Search together for E02, E03").waitFor();
    await review.getByText("Keep existing files for E01").waitFor();
    assert.ok(await review.evaluate(el=>el.scrollWidth<=el.clientWidth));
    assert.equal(pack.fetches,0);
    const base="http://127.0.0.1:8080";
    const auth=await (await owner.request.get(base+"/api/auth/token")).json();
    const monitors=await (await owner.request.get(base+"/api/v1/monitors",{headers:{Authorization:"Bearer "+auth.token}})).json();
    const id=monitors.items.find(m=>m.media.episode_number===2).id;
    const url=base+"/api/v1/monitors/"+id+"/pack/replacement";
    const plan=await (await owner.request.get(url,{headers:{Authorization:"Bearer "+auth.token}})).json();
    const {token}=await (await member.request.get(base+"/api/auth/token")).json();
    const change=access=>({headers:{Authorization:"Bearer "+access,"If-Match":'"rev-'+plan.revision+'"'},data:{review:plan.review}});
    assert.equal((await member.request.get(url,{headers:{Authorization:"Bearer "+token}})).status(),403);
    assert.equal((await member.request.put(url,change(token))).status(),403);
    await button(review,"Search for another pack").click();
    await review.waitFor({state:"detached"});
    assert.ok([409,412].includes((await owner.request.put(url,change(auth.token))).status()));
    await waitForTorrent(pack);
    peer=await seed(pack);
    await monitor(2).getByText(/4[5-9]%|50%/).waitFor({timeout:85000});
    app=await restart(app);
    await owner.reload();
    await monitor(3).getByText(/4[5-9]%|50%/).waitFor({timeout:85000});
    peer.finish();
    await checkEpisode(2);
    await checkEpisode(3);
    await checkEpisode(1,firstTitle);
    const preserved=await stat(destination(1),{bigint:true});
    assert.equal(preserved.ino,original.ino);
    assert.equal(preserved.dev,original.dev);
    assert.equal(preserved.ctimeNs,original.ctimeNs);
    assert.equal(await readFile(sidecar,"utf8"),caption);
    if(client==="deluge"&&!proxy&&!privateMode){
      const root=destination(1).split("/Season 02/")[0];
      await rename(root,"/data/saved-deluge-series");
      await button(owner,"Check files").click();
      await button(monitor(1),"Review folder").click();
      const review=owner.getByRole("dialog",{name:"Repair library folder"});
      await review.getByText(/updates 3 monitors/).waitFor();
      await button(review,"Recreate folder").click();
      await monitor(3).getByText("File missing",{exact:true}).waitFor();
      assert.deepEqual(await readdir(root+"/Season 02"),[]);
      app=await restart(app);
      await owner.reload();
      for(const n of [1,2,3]){
        await button(monitor(n),"Restore file").click();
        await button(monitor(n),"Confirm restore").click();
        await checkEpisode(n,n===1?firstTitle:packTitle);
      }
      assert.equal(await readFile(sidecar.replace(root,"/data/saved-deluge-series"),"utf8"),caption);
      await writeFile(sidecar,caption,{flag:"wx"});
      console.log("PASS: restored all three episode hardlinks from two Deluge jobs after losing the series folder and restarting Cask");
    }
    await addSubtitle(2,"fr.forced");
    for(const lang of "ar bg cs da de el en es fi he hi hu it ja ko nl".split(" "))await addSubtitle(3,lang);
    const jobs=await transfers();
    assert.equal(jobs.length,2);
    assert.deepEqual(jobs.map(j=>j.hashString).sort(),[failedPack.hash,pack.hash].sort());
    checkRouting(jobs);
    assert.ok(jobs.every(j=>j.status===6&&j.leftUntilDone===0));
    assert.equal(failedPack.fetches,1);
    assert.equal(pack.fetches,1);
    assert.equal(failedPack.bytesSent,failedPack.data.length);
    assert.equal(pack.bytesSent,pack.data.length);
    if(client==="deluge"&&!proxy&&!privateMode){
      const link=n=>monitor(n).getByRole("link",{name:"View transfer"});
      const originalLink=await link(1).getAttribute("href");
      const replacementLink=await link(2).getAttribute("href");
      assert.match(replacementLink,/^#activity\/[a-f0-9]{64}$/);
      assert.notEqual(replacementLink,originalLink);
      assert.equal(await link(3).getAttribute("href"),replacementLink);
      await link(2).click();
      await owner.getByText("1 to 1 of 1 transfer",{exact:true}).waitFor();
      const replacementRow=owner.locator("tbody tr").filter({hasText:"ID "+replacementLink.split("/")[1].slice(0,12)});
      await replacementRow.getByText("seeding",{exact:true}).waitFor();
      console.log("PASS: both recovered episodes opened the shared replacement job while the first retained its original transfer");
    }
    await button(owner,"Blocklist").click();
    await button(owner,"Skipped releases").click();
    await owner.getByText("Season 2 · Season pack").waitFor();
    await owner.getByText(firstTitle,{exact:true}).waitFor();
    console.log("PASS: one alternate pack recovered two failed episodes after restart, preserved episode one and both seeding jobs, and rejected unauthorized and stale replacements");
    return playSeason();
  }
  if(multi){
    await waitForTorrent(pack);
    peer=await seed(pack);
    peer.finish();
    const target=code=>destination(1).replace("Season 02","Season "+code.slice(1,3)).replace("S02E01",code);
    const extraRow=code=>owner.locator("article.monitor-row").filter({hasText:code});
    const linked=async code=>{
      await extraRow(code).getByText("Imported",{exact:true}).waitFor({timeout:85000});
      const ep=episodes.find(e=>box?e.code===code:e.name.includes(code));
      const src=await stat(downloadRoot+"/"+packTitle+"/"+ep.name,{bigint:true});
      const dst=await stat(target(code),{bigint:true});
      assert.ok(src.ino===dst.ino&&src.dev===dst.dev);
      assert.ok(ep.bytes.equals(await readFile(target(code))));
    };
    for(const code of ["S02E01","S02E02","S04E01"])await linked(code);
    for(const code of ["S02E03","S03E01","S03E02"])await assert.rejects(stat(target(code)),{code:"ENOENT"});
    peer.close();
    app=await restart(app);
    await owner.reload();
    await button(extraRow("S04E01"),"Add from pack").click();
    const add=owner.getByRole("dialog",{name:"Add from season pack"});
    await button(add,"Season 3").click();
    await add.getByRole("checkbox",{name:/Finale/}).check();
    await button(add,"Season 2").click();
    await add.getByRole("checkbox",{name:/Unselected/}).check();
    await add.getByText("Season 3 / E02",{exact:true}).waitFor();
    await button(add,"Season 3").click();
    await add.getByRole("checkbox",{name:/Finale/,checked:true}).waitFor();
    assert.ok(await add.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
    await button(add,"Add 2 episodes").click();
    await add.waitFor({state:"detached"});
    for(const code of ["S02E03","S03E02"])await linked(code);
    await assert.rejects(stat(target("S03E01")),{code:"ENOENT"});
    const jobs=await transfers();
    checkRouting(jobs);
    assert.deepEqual(jobs.map(j=>j.hashString),[pack.hash]);
    assert.equal(pack.fetches,box?4:1);
    assert.ok(await readBack(pack)>0);
    if(box)console.log("PASS: verified mixed numbered and title-only episodes, separated identical titles across seasons, rejected incomplete sets, added late episodes after restart and kept seeding");
    else console.log("PASS: one Deluge S02-S04 pack supplied two late selections across seasons after restart and kept seeding");
    return playSeason();
  }
  if(replacement){
    await waitForTorrent(pack);
    peer=await seed(pack);
    peer.finish();
    for(const n of [1,2])await checkEpisode(n);
    peer.close();
    assert.equal(replacement.fetches,0);
    const original=await stat(destination(1),{bigint:true});
    await button(monitor(1),"Upgrade file").click();
    await choose(dialog.getByRole("combobox",{name:"Upgrade to"}),"1080p");
    assert.ok(await button(dialog,"Start upgrades").isDisabled());
    await dialog.getByLabel(/Let Cask manage and replace/).check();
    await button(dialog,"Start upgrades").click();
    await waitForTorrent(replacement);
    assert.equal((await stat(destination(1),{bigint:true})).ino,original.ino);
    peer=await seed(replacement);
    peer.finish();
    await button(monitor(1),"Versions").waitFor({timeout:85000});
    peer.close();
    await restart(app);
    await owner.reload();
    await button(monitor(1),"Versions").waitFor();
    await checkEpisode(2);
    await assert.rejects(stat(destination(3)),{code:"ENOENT"});
    assert.ok(video.equals(await readFile(destination(1))));
    const source=downloadRoot+"/"+packTitle+"/"+episodes[0].name;
    assert.equal((await stat(source,{bigint:true})).ino,original.ino);
    assert.ok(episodes[0].bytes.equals(await readFile(source)));
    assert.equal(pack.fetches,1);
    assert.equal(replacement.fetches,1);
    assert.equal((await transfers()).length,2);
    for(const item of [pack,replacement])assert.ok(await readBack(item)>0);
    console.log("PASS: upgraded one episode after pack import, preserved its sibling and unselected gap, and served both torrents after restart");
    return;
  }
  const initial=await waitForTorrent(pack);
  peer=await seed(pack);
  for(const n of [1,2])await monitor(n).getByText(/4[5-9]%|50%/).waitFor({timeout:85000});
  await restart(app,monitor(1));
  // Leave the original browser path unmodified and recover a second tab
  // through a transient permissions outage on the same incomplete pack.
  if (split) {
    await owner.reload();
  } else {
    const second=await owner.context().newPage();
    traceAccess(second,"recovery");
    let interrupted=0;
    await second.route("**/api/v1/me",route=>{
      interrupted++;
      return route.fulfill({status:503,json:{detail:"Fixture outage"}});
    },{times:1});
    try {
      await Promise.all([owner.reload(),second.goto(owner.url())]);
      for (const n of [1,2]) {
        await second.locator("article.monitor-row").filter({hasText:"S02E0"+n})
          .getByText(/4[5-9]%|50%/).waitFor({timeout:85000});
      }
      assert.equal(interrupted,1);
      console.log("PASS: second Wanted tab recovered both episodes after a transient permissions failure");
    } finally {
      await second.close();
    }
  }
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
  await playSeason();

  async function addSubtitle(n,lang){
    const file=destination(n).replace(/\.webm$/,"."+lang+".srt");
    await writeFile(file,"1\n00:00:00,000 --> 00:00:01,000\nFixture\n",{flag:"wx"});
  }

  async function playSeason(){
    await member.bringToFront();
    await reopen(member);
    await season(member).getByText("3 of 3 tracked episodes available").waitFor();
    if(failedPack){
      await button(season(member),"Episode history").click();
      const timeline=member.getByRole("dialog",{name:"Episode history"});
      const summary=n=>timeline.locator("summary").filter({hasText:"S02E0"+n});
      await button(timeline,"Check requested subtitles").click();
      await summary(1).getByText("Requested subtitles available",{exact:true}).waitFor();
      await summary(2).getByText(/Missing .*French .*Full dialogue/).waitFor();
      await summary(3).getByText(/Could not verify .*French .*Full dialogue/).waitFor();
      assert.equal(await timeline.getByLabel("Choose episode subtitles").count(),0);
      await owner.bringToFront();
      await owner.goto("http://127.0.0.1:8080/#requests");
      await owner.reload();
      await button(season(owner),"Episode history").click();
      const report=owner.getByRole("dialog",{name:"Episode history"});
      await button(report,"Check requested subtitles").click();
      const upload=report.getByLabel("Choose episode subtitles");
      const caption=n=>({name:"S02E0"+n+".fr.srt",mimeType:"text/plain",
        buffer:Buffer.from("1\n00:00:00,000 --> 00:00:02,000\nFixture "+n+"\n")});
      await upload.setInputFiles([1,2,3].map(caption));
      const review=owner.getByRole("dialog",{name:"Review episode subtitles"});
      await review.getByText(/0 imported .*2 skipped/).waitFor();
      assert.equal(await review.getByRole("checkbox").count(),1);
      assert.ok(await review.getByLabel("Import S02E02.fr.srt").isChecked());
      const submit=async()=>{
        const [response]=await Promise.all([
          owner.waitForResponse(r=>r.url().endsWith("/subtitles")&&r.request().method()==="POST"),
          button(review,"Import selected (1)").click(),
        ]);
        return response;
      };
      await addSubtitle(2,"fr");
      const conflict=await submit();
      assert.equal(conflict.status(),409);
      const token=await (await member.request.get("http://127.0.0.1:8080/api/auth/token")).json();
      assert.equal((await member.request.post(conflict.url(),{headers:{Authorization:"Bearer "+token.token},
        data:conflict.request().postDataJSON()})).status(),403);
      await unlink(destination(2).replace(/\.webm$/,".fr.srt"));
      assert.ok((await submit()).ok());
      await review.getByText(/1 imported .*2 skipped/).waitFor();
      await button(review,"Done").click();
      await report.locator("summary").filter({hasText:"S02E02"}).getByText("Requested subtitles available").waitFor();
      assert.equal(await upload.count(),0);
      app=await restart(app);
      await member.bringToFront();
      await button(timeline,"Recheck subtitles").click();
      await summary(2).getByText("Requested subtitles available",{exact:true}).waitFor();
      await summary(3).getByText(/Could not verify .*French/).waitFor();
      console.log("PASS: only the confirmed gap was imported, a late sidecar prevented a duplicate, and the member saw the repaired episode after restart");
      for(const n of [1,2,3]){
        const code="S02E0"+n;
        await timeline.locator("summary").filter({hasText:code}).click();
        const changes=await timeline.getByRole("list",{name:code+" history"}).innerText();
        assert.match(changes,/Imported/);
        assert.equal(changes.includes("Import failed"),n!==1);
        assert.equal(changes.includes("Release skipped"),n!==1);
      }
      await button(timeline,"Done").click();
      console.log("PASS: the first episode retained its own clean history while the other two showed failure and recovery");
    }
    await button(season(member),"Playback").click();
    if(failedPack){
      const dialog=member.getByRole("dialog",{name:"Request playback"});
      const coverage=dialog.getByRole("region",{name:"Requested subtitles"});
      const episode=dialog.getByLabel("Episode to play");
      await coverage.getByText(/Available .*French .*Full dialogue/).waitFor();
      await choose(episode,"2");
      await coverage.getByText(/Could not verify .*French .*Full dialogue/).waitFor();
      await choose(episode,"1");
      await coverage.getByText(/Available .*French .*Full dialogue/).waitFor();
      await choose(episode,"0");
      await coverage.getByText(/Available .*French .*Full dialogue/).waitFor();
      console.log("PASS: requester saw French dialogue on the preserved episode and the repaired episode, with incomplete coverage on the third");
    }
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
}

async function checkSkips(app,member){
  const monitor=owner.locator("article.monitor-row").filter({hasText:"Fixture Automatic Movie"});
  const base="http://127.0.0.1:8080";
  const start=async second=>{
    await button(owner,"Discover").click();
    await button(owner,"Details for Fixture Automatic Movie").first().click();
    await button(owner,"Monitor movie").click();
    const dialog=owner.getByRole("dialog");
    if(second)await choose(dialog.getByLabel("Search source"),{label:"Alternate indexer"});
    await dialog.getByLabel("Hardlink completed videos into the library").check();
    await dialog.getByLabel("Min MiB",{exact:true}).fill("1");
    await button(dialog,"Preview releases").click();
    await dialog.getByText(second?movie.title:bad.title,{exact:true}).waitFor();
    if(second)await dialog.getByText("Previously skipped release").waitFor();
    await button(dialog,"Start monitoring").click();
    await waitForTorrent(second?movie:bad);
    if(stall)return;
    peer=await seed(second?movie:bad);
    peer.finish();
  };
  const remove=async()=>{
    await button(monitor,"Remove").click();
    await button(monitor,"Remove monitor").click();
    await monitor.waitFor({state:"detached"});
  };
  const review=async()=>{
    await button(owner,"Blocklist").click();
    await button(owner,"Skipped releases").click();
    await owner.getByText("Monitor removed",{exact:true}).waitFor();
    await owner.getByText(bad.title,{exact:true}).waitFor();
    assert.ok(await owner.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  };
  await start(false);
  if(stall){
    await button(monitor,"Set stall recovery").click({timeout:80000});
    const [result]=await Promise.all([
      owner.waitForResponse(r=>r.request().method()==="PUT"&&r.request().postDataJSON()?.action==="replace_stall"),
      button(monitor,"Allow one automatic skip").click(),
    ]);
    assert.equal(result.status(),200);
    await button(monitor,"Cancel automatic skip").waitFor();
    for(const page of [member,owner]){
      const {token}=await (await page.request.get(base+"/api/auth/token")).json();
      const headers={Authorization:"Bearer "+token,"If-Match":result.request().headers()["if-match"]};
      const replay=await page.request.put(result.url(),{headers,data:{action:"review_stall"}});
      assert.equal(replay.status(),page===member?403:412);
    }
    // Age only the first observation on the stopped disposable volume.
    // The next sample must come from the still-running Deluge daemon.
    const state="/config/discovery/state.json";
    for(let i=0;i<80;i++){
      if((await readFile(state,"utf8")).includes('"transfer_watch":'))break;
      await sleep(500);
    }
    const stopped=once(app,"exit",{signal:AbortSignal.timeout(15000)});
    app.kill("SIGTERM");
    assert.deepEqual(await stopped,[0,null]);
    const raw=await readFile(state,"utf8");
    const [job]=Object.values(JSON.parse(raw).fulfillment_jobs);
    assert.equal(job.replace_stall,true);
    assert.equal(job.transfer_watch.progress,0);
    const since='"since":"'+job.transfer_watch.since+'"';
    assert.equal(raw.split(since).length,2);
    await writeFile(state,raw.replace(since,'"since":"'+new Date(Date.now()-7300000).toISOString()+'"'));
    stalledListings.push(movie);
    await startCask();
    await owner.reload();
    await monitor.getByText(/Skipped releases 1/).waitFor({timeout:90000});
    await waitForTorrent(movie,320);
    peer=await seed(movie);
    peer.finish();
    await monitor.getByText("Imported",{exact:true}).waitFor({timeout:90000});
    const jobs=await transfers();
    assert.equal(jobs.length,2);
    assert.equal(jobs.find(j=>j.hashString===bad.hash).percentDone,0);
    assert.equal(bad.fetches,1);
    assert.equal(movie.fetches,1);
    assert.ok(await readBack(movie)>0);
    assert.equal(await button(monitor,"Cancel automatic skip").count(),0);
    console.log("PASS: one approved stall replacement survived restart, skipped the original torrent without removing it and imported a seeding alternative");
    return;
  }
  await monitor.getByText("Import failed",{exact:true}).waitFor({timeout:85000});
  peer.close();
  await button(monitor,"Skip release").click();
  await button(monitor,"Search for another").click();
  await monitor.getByText(/Skipped releases 1/).waitFor();
  // The skip is visible before the worker finishes its immediate search.
  // Pause the revision that includes the result, then verify it before removal.
  await monitor.getByText(/previously skipped releases/).waitFor({timeout:45000});
  const paused=owner.waitForResponse(r=>r.url().includes("/api/v1/monitors/")&&
    r.request().method()==="PUT"&&r.request().postDataJSON()?.action==="pause");
  await button(monitor,"Pause").click();
  assert.equal((await paused).status(),200);
  await monitor.getByText("Paused",{exact:true}).waitFor();
  await remove();
  await restart(app);
  await owner.reload();
  await review();
  const {token}=await (await member.request.get(base+"/api/auth/token")).json();
  const denied=await member.request.get(base+"/api/v1/skipped-releases",{headers:{Authorization:"Bearer "+token}});
  assert.equal(denied.status(),403);
  const auth=await (await owner.request.get(base+"/api/auth/token")).json();
  const history=await owner.request.get(base+"/api/v1/skipped-releases",{headers:{Authorization:"Bearer "+auth.token}});
  const {items}=await history.json();
  assert.equal(items.length,1);
  const [entry]=items;
  assert.equal(entry.removed,true);
  const restoreURL=base+"/api/v1/skipped-releases/"+entry.id+"/allow";
  const allow=access=>({headers:{Authorization:"Bearer "+access,"If-Match":'"rev-'+entry.revision+'"'},data:{position:1}});
  assert.equal((await member.request.put(restoreURL,allow(token))).status(),403);
  console.log("PASS: owner retained the skip across monitor removal and restart, member denied history");
  await button(owner,"Settings").click();
  await owner.getByRole("button",{name:/^Sources & clients External/}).click();
  await button(owner,"Add search source").click();
  await choose(owner.getByLabel("Type",{exact:true}),"torznab");
  await owner.getByLabel("Name",{exact:true}).fill("Alternate indexer");
  await owner.getByLabel("Endpoint URL").fill("http://127.0.0.1:8122/api");
  await owner.getByLabel("API key",{exact:true}).fill("fixture-key");
  await button(owner,"Save connection").click();
  await owner.getByRole("heading",{name:"Alternate indexer",exact:true}).waitFor();
  await start(true);
  assert.equal((await owner.request.put(restoreURL,allow(auth.token))).status(),409);
  await monitor.getByText("Imported",{exact:true}).waitFor({timeout:85000});
  assert.equal(bad.fetches,1);
  assert.equal(relisted.fetches,0);
  assert.equal(movie.fetches,1);
  const jobs=await transfers();
  assert.equal(jobs.length,2);
  assert.ok(jobs.every(j=>j.status===6));
  assert.ok(video.equals(await readFile("/data/torrents/"+title+".bin")));
  const name="Fixture Automatic Movie (2024) {tmdb-1003}";
  const library="/data/media/movies/"+name+"/"+name+".webm";
  assert.ok(video.equals(await readFile(library)));
  const source=await stat("/data/torrents/"+title+".webm",{bigint:true});
  const imported=await stat(library,{bigint:true});
  assert.ok(source.dev===imported.dev&&source.ino===imported.ino);
  await remove();
  await review();
  await button(owner,"Allow again").click();
  await button(owner,"Confirm allow").click();
  await owner.getByText("No skipped releases",{exact:true}).waitFor();
  assert.equal((await transfers()).length,2);
  console.log("PASS: skipped the relisted torrent on another source, imported the alternative and allowed the original without a new download");
}

let browser,owner,peer;
const accessTrace=[];
function traceAccess(page,tab="owner"){
  function record(request,status){
    const {pathname}=new URL(request.url());
    if(pathname.startsWith("/api/v1/playback/")) {
      const stage=pathname.includes("/titles/")?"playlist":pathname.endsWith("/format")?"format":"";
      if(stage) {
        accessTrace.push([tab,stage,status]);
        if(accessTrace.length>32)accessTrace.shift();
      }
      return;
    }
    if(!["/api/auth/get-session","/api/auth/token","/api/v1/me","/api/v1/monitors"].includes(pathname))return;
    accessTrace.push([tab,pathname,status]);
    if(accessTrace.length>32)accessTrace.shift();
  }
  page.on("response",response=>record(response.request(),response.status()));
  page.on("requestfailed",request=>record(request,"network failure"));
}
async function setupDaemon(){
  if(client==="deluge"){
    // Simulate a different client mount. Cask must resolve the normal local directory.
    const local="/data/torrents/"+mapping.local;
    await mkdir(local,{recursive:true});
    await symlink(local,mapping.remote);
    const {deluge}=await import("./deluge.mjs");
    observe=await deluge();
    return;
  }
  await mkdir("/tmp/transmission");
  await writeFile("/tmp/transmission/settings.json",JSON.stringify({
    "rpc-bind-address":listen,"rpc-authentication-required":true,
    "rpc-whitelist-enabled":!split,"rpc-host-whitelist":"fixture",
    "rpc-username":"fixture","rpc-password":"fixture","rpc-port":9091,
    "download-dir":"/data/torrents","peer-port":51413,"bind-address-ipv4":"127.0.0.1",
    "encryption":0,"port-forwarding-enabled":false,"dht-enabled":false,"pex-enabled":false,
    "lpd-enabled":false,"utp-enabled":false,"incomplete-dir-enabled":false,
  }));
  return startDaemon();
}
async function checkPolicyDuringTransfer(app){
  const base="http://127.0.0.1:8080";
  const name="Household HD";
  const selectProfile=scope=>choose(scope.getByRole("combobox",{name:"Quality profile",exact:true}),{label:name});
  const open=async tab=>{
    await owner.evaluate(tab=>history.replaceState(null,"","#"+tab),tab);
    await owner.reload();
  };
  const inspect=async(saved,assigned)=>{
    const {token}=await (await owner.request.get(base+"/api/auth/token")).json();
    const get=async path=>{
      const response=await owner.request.get(base+"/api/v1/"+path,{headers:{Authorization:"Bearer "+token}});
      assert.equal(response.status(),200);
      return response.json();
    };
    const profiles=await get("quality-profiles");
    assert.equal(profiles.items.find(p=>p.name===name).min_seeders,saved);
    const {items}=await get("monitors");
    const film=items.find(m=>m.media.kind==="movie");
    assert.equal(film.rule.min_seeders,5);
    assert.equal(film.rule.fallback,"720p");
    const episodes=items.filter(m=>m.media.kind==="series");
    assert.equal(episodes.length,2);
    for(const e of episodes)assert.equal(e.rule.min_seeders,assigned);
    const jobs=await transfers();
    assert.equal(jobs.length,1);
    assert.equal(jobs[0].hashString,fallback.hash);
    assert.ok(jobs[0].percentDone>0 && jobs[0].percentDone<1);
    return profiles;
  };
  await button(owner,"Discover").click();
  await button(owner,"Series").click();
  await button(owner,"Details for Fixture Discovery Series").click();
  await button(owner,"Monitor series").click();
  const dialog=owner.getByRole("dialog");
  await button(dialog,"Select episodes").click();
  await choose(dialog.getByLabel("Season",{exact:true}),"2");
  await button(dialog,"Select all").click();
  await dialog.getByRole("checkbox",{name:/Unselected/}).uncheck();
  await selectProfile(dialog);
  await button(dialog,"Start monitoring").click();
  const rows=owner.locator("article.monitor-row").filter({hasText:/S02E0[12]/});
  // The first search changes the revision used by Pause. Wait until each
  // search has finished, then check its write and refreshed row separately.
  for(const n of [1,2]){
    const episode=rows.filter({hasText:"S02E0"+n});
    await button(episode,"Search now").waitFor({timeout:85000});
    const [pause]=await Promise.all([
      owner.waitForResponse(r=>r.request().method()==="PUT" && /\/api\/v1\/monitors\/[^/]+$/.test(r.url())),
      button(episode,"Pause").click(),
    ]);
    assert.equal(pause.status(),200,"pause episode "+n);
    await episode.getByText("Paused",{exact:true}).waitFor();
  }
  await inspect(5,5);
  await open("automation");
  const rule=owner.locator(".movie-rule");
  await selectProfile(rule);
  await rule.getByLabel("Min seeders").fill("25");
  await button(rule,"Update").click();
  await button(rule,"Confirm update").click();
  await rule.getByText(/Profile saved/).waitFor();
  await inspect(25,5);
  await open("wanted");
  await button(owner,"Bulk actions").click();
  await choose(owner.getByRole("combobox",{name:"Bulk action"}),"profile");
  for(const n of [1,2])await rows.filter({hasText:"S02E0"+n}).getByRole("checkbox").check();
  await button(owner,"Review (2)").click();
  await choose(dialog.getByLabel("Saved quality profile"),name);
  const changes=dialog.locator(".profile-diff");
  await changes.nth(1).waitFor();
  for(const diff of await changes.all()){
    assert.deepEqual(await diff.locator("dt").allTextContents(),["Min seeders"]);
    assert.deepEqual(await diff.locator("dd").allTextContents(),["Current5","New25"]);
  }
  await button(dialog,"Apply profile").click();
  await dialog.waitFor({state:"detached"});
  await inspect(25,25);
  await open("automation");
  await rule.locator("summary").filter({hasText:"Profile history"}).click();
  await rule.getByRole("button",{name:/Review Household HD version/}).first().click();
  await button(rule,"Confirm restore").click();
  await rule.getByText(/Profile restored/).waitFor();
  await inspect(5,25);
  const sync=async(codec,first)=>{
    const saved=await inspect(5,25);
    const profile=saved.items.find(p=>p.name===name);
    const pack={format:"cask.quality.v1",items:[{...profile,min_seeders:40,codec}]};
    await writeFile("/config/discovery/quality-presets.json",JSON.stringify(pack));
    await open("profiles");
    await button(owner,"Review shared presets").click();
    await owner.getByLabel("Sync Household HD",{exact:true}).check();
    const pin=owner.getByLabel("Keep Min seeders",{exact:true});
    assert.equal(await pin.isChecked(),!first);
    if(first)await pin.check();
    const [result]=await Promise.all([
      owner.waitForResponse(r=>r.request().method()==="PUT"&&r.url().endsWith("/quality-profiles/presets")),
      button(owner,"Sync selected (1)").click(),
    ]);
    assert.equal(result.status(),200);
    const after=await inspect(5,25);
    assert.equal(after.items.find(p=>p.name===name).codec,codec);
    assert.deepEqual(after.overrides,[{name,keep:["min_seeders"]}]);
  };
  await sync("av1",true);
  const restarted=await restart(app);
  await sync("h265",false);
  console.log("PASS: two shared preset syncs retained local seeders across restart without retargeting active work");
  await open("wanted");
  await inspect(5,25);
  await rows.getByText("Paused",{exact:true}).nth(1).waitFor();
  console.log("PASS: profile update, two reviewed assignments and rollback left the active Deluge movie pinned and both episodes paused after restart");
  return restarted;
}

const libraryUpgrade=process.argv.includes("--library-upgrade");
const libraryName="Fixture Automatic Movie (2024) {tmdb-1003}";
const discName=n=>libraryName+" - Disc "+n+" of 2"+(splitEdition?" {edition-Extended}":"")+".webm";
const libraryDir="/data/media/movies/"+libraryName;
const libraryFile=libraryDir+"/"+libraryName+".webm";
const taggedMovie=libraryDir+"/"+libraryName+(sourceUpgrade||scoreUpgrade?" [HDTV-1080p]":" [WEBDL-720p]")+"[VP9]-Archive.webm";

async function checkReporting(app,member){
  const base="http://127.0.0.1:8080";
  const posts=[];
  const receiver=createServer(async (req,res)=>{
    posts.push(JSON.parse((await buffer(req)).toString()));
    res.writeHead(200,{"Content-Type":"application/json"});
    res.end('{"id":"42"}');
  });
  await new Promise(resolve=>receiver.listen(8186,"127.0.0.1",resolve));
  const call=async(page,path,method="GET",data,extra={})=>{
    const {token}=await (await page.request.get(base+"/api/auth/token")).json();
    return page.request.fetch(base+"/api/v1/"+path,{method,headers:{Authorization:"Bearer "+token,...extra},data});
  };
  try{
    const saved=await call(owner,"notification-destinations/01944444-3333-7777-8888-555555555555","PUT",{
      name:"Operator alerts",provider:"discord",is_enabled:true,events:["request.failed"],
      webhook_url:"https://discord.com/api/webhooks/123456789012345678/fixture-secret-not-a-real-token"
    },{"If-None-Match":"*"});
    assert.equal(saved.status(),200);
    await request(owner,member);
    await member.bringToFront();
    await member.getByText("My request alerts",{exact:true}).click();
    await member.getByLabel("Failure or stall",{exact:true}).check();
    await button(member,"Save alerts").click();
    await member.getByText("Alert preferences saved.").waitFor();
    const prefs=async page=>(await call(page,"browser-alerts")).json();
    assert.deepEqual((await prefs(member)).events,["request.failed"]);
    assert.deepEqual((await prefs(owner)).events,[]);
    await member.context().grantPermissions(["notifications"],{origin:base});
    // Chromium's push service has no network here. Exercise the installed
    // worker with the same PushEvent shape used by the browser.
    const sw=await member.evaluate(async()=>{
      await navigator.serviceWorker.register("/alerts-sw.js");
      return (await navigator.serviceWorker.ready).active.scriptURL;
    });
    const worker=member.context().serviceWorkers().find(w=>w.url()===sw);
    assert.ok(worker);
    await worker.evaluate(()=>self.dispatchEvent(new PushEvent("push",{data:JSON.stringify({id:"fixture",title:"Request needs attention"})})));
    await member.waitForFunction(async()=> (await (await navigator.serviceWorker.ready).getNotifications()).some(n=>n.body==="Request needs attention"));
    await owner.bringToFront();
    await button(row(owner),"Approve").click();
    await waitForTorrent(movie);
    const path="/config/discovery/state.json";
    for(let i=0;i<100;i++){
      if((await readFile(path,"utf8")).includes('"transfer_watch":'))break;
      await sleep(500);
    }
    const stopped=once(app,"exit",{signal:AbortSignal.timeout(15000)});
    app.kill("SIGTERM");
    assert.deepEqual(await stopped,[0,null]);
    const raw=await readFile(path,"utf8");
    const [job]=Object.values(JSON.parse(raw).fulfillment_jobs);
    assert.equal(job.transfer_watch.progress,0);
    const since='"since":"'+job.transfer_watch.since+'"';
    assert.equal(raw.split(since).length,2);
    // Leave the previous sample just below the threshold. Only the next
    // live Deluge observation can create the stall transition and alert.
    const start=Date.parse(job.transfer_watch.checked)-7199999;
    await writeFile(path,raw.replace(since,'"since":"'+new Date(start).toISOString()+'"'));
    await startCask();
    await owner.reload();
    await row(owner).getByText(/No progress for two hours/).first().waitFor({timeout:90000});
    await row(owner).getByRole("link",{name:"View transfer"}).click();
    await owner.locator("tr").filter({hasText:"Local Deluge"}).filter({hasText:movie.title}).first().waitFor();
    await member.reload();
    assert.equal((await call(member,"notifications")).status(),403);
    assert.equal((await call(member,"acquisition/transfers")).status(),403);
    assert.equal((await call(member,"acquisition/connections")).status(),403);
    assert.equal(await row(member).getByRole("link",{name:"View transfer"}).count(),0);
    assert.ok(!(await row(member).innerText()).includes("Local Deluge"));
    assert.deepEqual((await prefs(member)).events,["request.failed"]);
    await owner.goto(base+"/#health");
    await owner.reload();
    await owner.getByText(/acquisition \/ Online/).waitFor();
    for(let i=0;i<40&&!posts.length;i++)await sleep(250);
    assert.equal(posts.length,1);
    assert.ok(JSON.stringify(posts[0]).includes("Fixture Automatic Movie"));
    await owner.goto(base+"/#notifications");
    await owner.reload();
    owner.once("dialog",d=>d.accept());
    await button(owner,"Replay event").click();
    for(let i=0;i<40&&posts.length<2;i++)await sleep(250);
    assert.equal(posts.length,2);
    assert.deepEqual(posts[0],posts[1]);
    console.log("PASS: the owner traced a stalled request to Deluge, saw service history and replayed one alert. Chromium displayed a private push and the member could not access connection details.");
  }finally{receiver.close();}
}

const showName="Fixture Discovery Series (2024) {tmdb-2000}";
const seasonDir="/data/media/tv/"+showName+"/Season 02";
const episodeFile=seasonDir+"/"+showName+" - S02E01.webm";
const taggedEpisode=seasonDir+"/"+showName+" - S02E01.720p.WEB-DL.VP9-Archive.webm";
const siblingFile=seasonDir+"/"+showName+" - S02E02-E03.webm";

const preMovieDir=mapping&&"/data/torrents/"+mapping.local+"/"+mapping.movies;
const prePackDir=mapping&&"/data/torrents/"+mapping.local+"/"+mapping.tv;
async function checkConvertedDiscs(app,member,dir){
  const parts=[1,2].map(n=>libraryName+" - Disc "+n+" of 2.mkv");
  const verify=async()=>{
    assert.deepEqual((await readdir(dir)).sort(),parts);
    for(const [i,part] of parts.entries()){
      const output=dir+"/"+part;
      const original=await stat(downloadRoot+"/"+title+"/"+title+".CD"+(i+1)+".webm",{bigint:true});
      const installed=await stat(output,{bigint:true});
      assert.ok(original.ino!==installed.ino||original.dev!==installed.dev);
      const {streams}=JSON.parse(execFileSync("ffprobe",["-v","error","-show_entries","stream=codec_name","-of","json",output],{encoding:"utf8"}));
      assert.deepEqual(streams.map(stream=>stream.codec_name),["h264","aac"]);
    }
    for(const file of movieFiles)assert.ok((await readFile(downloadRoot+"/"+title+"/"+file.name)).equals(file.bytes));
    assert.equal((await transfers())[0].status,6);
  };
  await verify();
  app=await restart(app,row(owner),member);
  await owner.bringToFront();
  await owner.reload();
  const survivor=await stat(dir+"/"+parts[0],{bigint:true});
  await unlink(dir+"/"+parts[1]);
  await button(row(owner),"Check movie parts").click();
  const dialog=owner.getByRole("dialog",{name:"Check movie parts"});
  assert.ok(await dialog.getByRole("checkbox",{name:/Disc 1/}).isDisabled());
  await dialog.getByRole("checkbox",{name:/Disc 2/}).check();
  await button(dialog,"Restore selected disc").click();
  await dialog.waitFor({state:"hidden"});
  for(let i=0;i<300;i++){
    if((await readdir(dir)).includes(parts[1]))break;
    await sleep(250);
  }
  await owner.reload();
  await row(owner).getByText("Imported",{exact:true}).first().waitFor({timeout:65000});
  app=await restart(app);
  await verify();
  const kept=await stat(dir+"/"+parts[0],{bigint:true});
  assert.deepEqual([kept.ino,kept.mtimeNs],[survivor.ino,survivor.mtimeNs]);
  return app;
}

async function repairMovieDiscs(app,member,container){
  const base="http://127.0.0.1:8080/api";
  const auth=async page=>{
    const {token}=await (await page.request.get(base+"/auth/token")).json();
    return {Authorization:"Bearer "+token};
  };
  const tracks=async page=>{
    const result=await page.request.get(base+"/v1/playback/titles/movie-1003",{headers:await auth(page)});
    assert.equal(result.status(),200);
    return (await result.json()).tracks;
  };
  const before=await tracks(member);
  assert.equal(before[0].next_part_id,before[1].id);
  if(splitEdition)assert.deepEqual(before.map(t=>t.edition),["Extended","Extended"]);
  const pos=await member.request.put(base+"/v1/playback/files/"+before[1].id+"/progress",{
    headers:await auth(member),data:{revision:0,seconds:5,duration:12,completed:false},
  });
  assert.equal(pos.status(),200);
  const disc=n=>libraryDir+"/"+discName(n);
  const identity=async n=>{
    const {dev,ino,mtimeNs,size}=await stat(disc(n),{bigint:true});
    return {dev,ino,mtimeNs,size};
  };
  const complete=async()=>{
    const files=await readdir(libraryDir);
    return [1,2].every(n=>files.includes(discName(n)));
  };
  const originals=await Promise.all([1,2].map(identity));
  const streamURL=base+"/v1/monitors/check-streams";
  assert.equal((await member.request.post(streamURL,{headers:await auth(member)})).status(),403);
  await owner.bringToFront();
  await owner.goto("http://127.0.0.1:8080/#wanted");
  await owner.reload();
  const [inspected]=await Promise.all([
    owner.waitForResponse(r=>r.url()===streamURL),
    button(owner,"Check streams now").click()
  ]);
  assert.equal(inspected.status(),200);
  const report=await inspected.json();
  assert.ok(report.stream_check && report.streams_ok>=2 && !report.restores_queued);
  await owner.getByText("File and stream check",{exact:true}).waitFor();
  if(movieSet){
    assert.ok(report.request_movies>=1);
    const memberList=await member.request.get(base+"/v1/requests",{headers:await auth(member)});
    assert.equal(memberList.status(),200);
    assert.ok((await memberList.json()).items.every(item=>!item.fulfillment?.inspections));
    await owner.goto("http://127.0.0.1:8080/#requests");
    await owner.reload();
  }
  await container.getByText("Import checks",{exact:true}).click();
  for(const number of [1,2])await container.getByText("Disc "+number+" / Video and audio recognized",{exact:true}).waitFor();
  assert.deepEqual(await Promise.all([1,2].map(identity)),originals);
  console.log("PASS: administrator inspected both discs without restoration, original identities preserved");
  // Review both discs on Requests and a single gap on Wanted. Reverse
  // the cases for the scheduled recovery below.
  if(movieSet)await unlink(disc(1));
  await unlink(disc(2));
  await owner.bringToFront();
  await owner.reload();
  if(existingParts){
    await button(owner,"Check files").click();
    await container.getByText("File missing",{exact:true}).first().waitFor();
    await assert.rejects(stat(disc(2)),{code:"ENOENT"});
  }
  const [review]=await Promise.all([
    owner.waitForResponse(r=>r.url().endsWith("/movie-parts")&&r.request().method()==="GET"),
    button(container,"Check movie parts").click(),
  ]);
  assert.equal(review.status(),200);
  const checked=await review.json();
  assert.deepEqual(checked.parts,[
    {number:1,library:movieSet?"missing":"verified",download:"verified",can_restore:movieSet},
    {number:2,library:"missing",download:"verified",can_restore:true},
  ],checked.message);
  const url=review.url(),revision={"If-Match":review.request().headers()["if-match"]};
  const headers={...revision,...await auth(member)},admin={...revision,...await auth(owner)};
  const data=movieSet?{number:2,additional_numbers:[1]}:{number:2};
  assert.equal((await member.request.get(url,{headers})).status(),403);
  assert.equal((await member.request.put(url,{headers,data})).status(),403);
  for(const invalid of [2,3,...(movieSet?[]:[1])]){
    const attempt={number:2,additional_numbers:[invalid]};
    assert.equal((await owner.request.put(url,{headers:admin,data:attempt})).status(),409);
  }
  const dialog=owner.getByRole("dialog",{name:"Check movie parts"});
  assert.ok(await button(dialog,"Restore selected disc").isDisabled());
  const first=dialog.getByRole("checkbox",{name:/Disc 1/});
  if(movieSet){
    const all=dialog.getByLabel("Select all missing discs");
    await all.check();
    assert.ok(await first.isChecked());
    await first.uncheck();
    assert.ok(!await all.isChecked());
    await first.check();
  }else{
    assert.ok(await first.isDisabled());
    await dialog.getByRole("checkbox",{name:/Disc 2/}).check();
  }
  const submit=button(dialog,movieSet?"Restore selected discs (2)":"Restore selected disc");
  const [queued]=await Promise.all([
    owner.waitForResponse(r=>r.url()===url&&r.request().method()==="PUT"),
    submit.click(),
  ]);
  assert.equal(queued.status(),200);
  assert.equal((await queued.json()).count,movieSet?2:1);
  assert.equal((await owner.request.put(url,{headers:admin,data})).status(),412);
  await dialog.waitFor({state:"hidden"});
  for(let i=0;i<120;i++){
    if(await complete())break;
    await sleep(250);
  }
  assert.deepEqual(await Promise.all([1,2].map(identity)),originals);
  await owner.reload();
  await container.getByText("Imported",{exact:true}).first().waitFor();
  app=await restart(app);
  const after=await tracks(member);
  assert.deepEqual(after.map(t=>t.id),before.map(t=>t.id));
  assert.equal(after[0].next_part_id,after[1].id);
  assert.equal(after[1].progress.seconds,5);
  assert.equal((await tracks(owner))[1].progress,undefined);
  console.log("PASS: admin restored selected Deluge discs with original identities and private resume progress across restart");

  // A missed daily check runs on startup. Change only the next deadline
  // in the disposable volume, preserving 64-bit file identities.
  await owner.goto("http://127.0.0.1:8080/#wanted");
  await owner.reload();
  const schedule=owner.getByRole("dialog",{name:"File check schedule"});
  await button(owner,"File check schedule").click();
  await choose(schedule.getByLabel("Frequency"),"daily");
  const restore=schedule.getByLabel("Restore missing videos from original torrents");
  assert.equal(await restore.isChecked(),false);
  await restore.check();
  await schedule.getByLabel("Inspect video and audio streams").check();
  const multiple=schedule.getByLabel("Restore multiple missing discs in a split movie");
  assert.equal(await multiple.isChecked(),false);
  if(!movieSet)await multiple.check();
  await button(schedule,"Save schedule").click();
  await owner.getByText(/Next file check/).waitFor();
  const stopped=once(app,"exit",{signal:AbortSignal.timeout(15000)});
  app.kill("SIGTERM");
  assert.deepEqual(await stopped,[0,null]);
  await unlink(disc(1));
  if(!movieSet)await unlink(disc(2));
  const state="/config/discovery/state.json";
  const raw=await readFile(state,"utf8");
  const {file_checks:checks}=JSON.parse(raw);
  assert.equal(checks.schedule.restore_torrents,true);
  assert.equal(!!checks.schedule.restore_movie_sets,!movieSet);
  const deadline='"next":"'+checks.next+'"';
  assert.equal(raw.split(deadline).length,2);
  await writeFile(state,raw.replace(deadline,'"next":"2020-01-01T00:00:00Z"'));
  app=await startCask();
  for(let i=0;i<120;i++){
    if(await complete())break;
    await sleep(500);
  }
  if(!await complete()){
    const saved=JSON.parse(await readFile(state,"utf8"));
    const jobs=Object.values(saved.fulfillment_jobs).filter(j=>j.movie_set);
    assert.fail("Scheduled repair did not complete: "+JSON.stringify({
      report:saved.file_checks.report,
      jobs:jobs.map(j=>[j.display.status,j.display.message,j.poll_errors]),
    }));
  }
  assert.deepEqual(await Promise.all([1,2].map(identity)),originals);
  assert.equal((await tracks(member))[1].progress.seconds,5);
  await owner.reload();
  await button(owner,"File check schedule").click();
  await schedule.getByText(movieSet?/1 queued for restoration from torrents/:/2 queued for restoration from torrents/).first().waitFor();
  if(movieSet){
    await schedule.getByText(/Checks included 1 requested movie/).first().waitFor();
    const saved=JSON.parse(await readFile(state,"utf8"));
    assert.equal(saved.file_checks.report.streams_ok,1);
    assert.equal(saved.file_checks.report.missing,1);
  }
  await button(schedule,"Cancel").click();
  console.log("PASS: scheduled Deluge repair completed after restart and history counted the restored discs");
  return app;
}

async function checkExistingParts(){
  const folder=preMovieDir+"/"+movie.title;
  assert.deepEqual((await readdir(libraryDir)).sort(),[1,2].map(n=>discName(n)));
  for(const n of [1,2]){
    const file=movieFiles.find(v=>v.name===movie.title+partSuffix(n)+".webm");
    const src=await stat(folder+"/"+file.name,{bigint:true});
    const dest=libraryDir+"/"+discName(n);
    const saved=await stat(dest,{bigint:true});
    assert.equal(saved.ino,src.ino);
    assert.equal(saved.dev,src.dev);
    assert.ok((await readFile(dest)).equals(file.bytes));
  }
  assert.equal(movie.fetches,0);
  console.log("PASS: both ordered movie parts hardlinked from the pre-existing read-only Deluge queue without a submission");
}
async function watchApprovedQueue(app,member,season){
  const endpoint="/api/v1/monitors/deluge-imports/follow";
  const dialog=owner.getByRole("dialog",{name:"Watch Deluge"});
  const save=async label=>{
    const [res]=await Promise.all([
      owner.waitForResponse(r=>r.url().endsWith(endpoint)&&r.request().method()==="PUT"),
      button(dialog,label).click(),
    ]);
    assert.equal(res.status(),200,"watch action "+label);
    await dialog.waitFor({state:"detached"});
    return res;
  };
  assert.equal(await button(member,"Watch Deluge").count(),0);
  await button(season(owner),"Watch Deluge").click();
  await dialog.getByRole("combobox",{name:"Deluge queue"}).getByText("Local Deluge").waitFor();
  const named=dialog.getByLabel("Match episode titles in season folders");
  assert.equal(await named.isChecked(),false);
  if(matchTitles)await named.check();
  const loose=dialog.getByLabel("Match episode titles without season folders");
  assert.equal(await loose.isChecked(),false);
  if(matchTitles)await loose.check();
  const dated=dialog.getByLabel("Match episodes by air date");
  assert.equal(await dated.isChecked(),false);
  if(matchDates)await dated.check();
  const started=await save("Start watching");
  assert.equal(!!started.request().postDataJSON().match_titles,matchTitles);
  assert.equal(!!started.request().postDataJSON().match_loose_titles,matchTitles);
  assert.equal(!!started.request().postDataJSON().match_dates,matchDates);
  const {token}=await (await member.request.get("http://127.0.0.1:8080/api/auth/token")).json();
  const headers={Authorization:"Bearer "+token};
  assert.equal((await member.request.put(started.url(),{headers,data:started.request().postDataJSON()})).status(),403);
  const list=await member.request.get("http://127.0.0.1:8080/api/v1/requests",{headers});
  assert.equal(list.status(),200);
  assert.ok((await list.json()).items.every(r=>!r.deluge_follow));
  await season(owner).getByText(/Waiting for a completed video/).waitFor({timeout:30000});
  await button(row(owner),"Watch Deluge").click();
  assert.equal(await named.count(),0);
  await save("Start watching");
  await row(owner).getByText("Imported",{exact:true}).waitFor({timeout:85000});
  assert.equal((await transfers()).length,1);
  if(existingParts)await checkExistingParts();
  else assert.equal((await stat(libraryFile,{bigint:true})).ino,(await stat(preMovieDir+"/"+movie.title+".webm",{bigint:true})).ino);
  console.log("PASS: an administrator watched a read-only Deluge queue and imported a movie without a search or a second torrent");

  app=await restart(app);
  const earlier=process.argv.includes("--large-watch")?65:0;
  for(let n=1;n<=earlier;n++){
    const title="Fixture.Discovery.Series.S01E"+String(n).padStart(2,"0")+".webm";
    await link("/tmp/episode1.webm",prePackDir+"/"+title);
    await observe.addExisting({title,...torrent(title,[{bytes:episodes[0].bytes}])},mapping.remote+"/"+mapping.tv);
  }
  await observe.addExisting(pack,mapping.remote+"/"+mapping.tv);
  await owner.reload();
  await button(season(owner),"Manage Deluge watch").click();
  if(matchDates)await dialog.getByText("Matching episodes by air date.").waitFor();
  if(matchTitles)await dialog.getByText("Matching unique episode titles in season folders.").waitFor();
  if(matchTitles)await dialog.getByText("Matching episode titles unique across regular seasons.").waitFor();
  await save("Check queue now");
  const progress=episodes.length+" of "+episodes.length+" tracked episodes available";
  if(watchBatch){
    await season(owner).getByText(/Queued 12 videos.*Checking for more episodes shortly/).waitFor({timeout:45000});
  }
  await season(owner).getByText(progress).waitFor({timeout:85000});
  await button(season(owner),"Manage Deluge watch").click();
  await save("Stop watching");
  await button(season(owner),"Watch Deluge").waitFor();
  await restart(app);
  await owner.reload();
  await button(season(owner),"Watch Deluge").waitFor();
  await member.reload();
  await season(member).getByText(progress).waitFor();
  if(matchTitles){
    await owner.goto("http://127.0.0.1:8080/#wanted");
    await owner.reload();
    // Remove just the library hardlinks. A stopped watch cannot rematch
    // these videos. Recovery must still use each original proof.
    for(const code of ["S02E01","S02E02","S02E03"]){
      const row=owner.locator("article.monitor-row").filter({hasText:code});
      await row.getByText("Imported",{exact:true}).first().waitFor();
      await unlink(seasonDir+"/"+showName+" - "+code+".webm");
      await button(owner,"Check files").click();
      await button(row,"Restore file").click();
      await button(row,"Confirm restore").click();
      await row.getByText("Imported",{exact:true}).first().waitFor({timeout:65000});
    }
    console.log("PASS: restored numbered, dated and loose title matches from Deluge after restart");
  }
  for(const [i,ep] of episodes.entries()){
    const dst=seasonDir+"/"+showName+" - S02E"+String(i+1).padStart(2,"0")+".webm";
    assert.equal((await stat(dst,{bigint:true})).ino,(await stat(prePackDir+"/"+pack.title+"/"+ep.name,{bigint:true})).ino);
  }
  if(watchBatch){
    assert.equal((await readdir(seasonDir)).length,14);
    console.log("PASS: one queue check imported all 14 episodes in consecutive batches and preserved all original links after restart");
  }
  assert.equal(movie.fetches+pack.fetches,0);
  const jobs=await transfers();
  assert.equal(jobs.length,earlier+2);
  if(earlier){
    assert.ok(jobs.every(j=>j.status===6&&j.percentDone===1));
    assert.deepEqual(await readdir("/data/media/tv/"+showName),["Season 02"]);
    console.log("PASS: the season watch scanned 66 completed series torrents and left 65 prior episodes seeding outside Library");
  }
  for(const release of [movie,pack])assert.ok(await readBack(release)>0);
  await member.bringToFront();
  await button(season(member),"Playback").click();
  await button(member,"Watch in Cask").click();
  const player=member.getByRole("dialog",{name:/Playing Fixture Discovery Series/});
  for(const code of ["S02E01","S02E02","S02E03"]){
    if(code!=="S02E01")await button(player,"Next "+code).click();
    await player.getByText(code,{exact:true}).waitFor();
    await member.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
  }
  await button(member,"Close player").click();
  await member.reload();
  await playback(member);
  console.log("PASS: the saved watch picked up a later season pack after restart. Stopping it preserved all episodes, seeding and member playback");
}

// Discovery allows 30s to scan and 40s to revalidate a selected batch.
// Allow five seconds for browser authentication and request handling.
function waitForDelugeScan(method){
  return owner.waitForResponse(
    r=>r.url().endsWith("/api/v1/monitors/deluge-imports/scan")&&r.request().method()===method,
    {timeout:method==="POST"?35000:45000},
  );
}

async function checkRequestedDelugeImports(app,member){
  const settings=member.getByRole("dialog",{name:"Import TMDB list"});
  const privateList=member.getByRole("region",{name:"Your TMDB Watchlist"});
  await button(member,"Import TMDB list").click();
  await button(settings,"Connect TMDB watchlist").click();
  const approve=settings.getByRole("link",{name:"Approve on TMDB"});
  assert.equal(await approve.getAttribute("href"),"https://www.themoviedb.org/auth/access?request_token=temporary-fixture");
  const endpointAccount="/api/v1/discovery/watchlist/account";
  const [linked]=await Promise.all([
    member.waitForResponse(r=>r.url().endsWith(endpointAccount)&&r.request().method()==="PUT"),
    button(settings,"Finish connection").click(),
  ]);
  assert.equal(linked.status(),200);
  assert.doesNotMatch(await linked.text(),/fixture-watch-|temporary-fixture/);
  await button(settings,"Sync now").waitFor();
  await member.keyboard.press("Escape");
  await owner.reload();
  const adminToken=(await (await owner.request.get("http://127.0.0.1:8080/api/auth/token")).json()).token;
  const own=await owner.request.get(linked.url(),{headers:{Authorization:"Bearer "+adminToken}});
  assert.equal((await own.json()).total,0);
  const policy=await owner.request.put("http://127.0.0.1:8080/api/v1/requests/policy",{
    headers:{Authorization:"Bearer "+adminToken},
    data:{memberDefault:"approval_required",adminAutoApprove:false,grants:[],quota:{days:7,movies:1,series:2}},
  });
  assert.equal(policy.status(),200);
  await button(privateList,"Details for Fixture Automatic Movie").click();
  await button(member.getByRole("dialog"),"Request movie").click();
  await button(member,"View requests").click();
  await row(member).getByText("pending",{exact:true}).waitFor();
  assert.equal(await button(row(member),"Approve").count(),0);
  await owner.bringToFront();
  await button(owner,"View requests").click();
  await button(row(owner),"Approve").click();
  await row(owner).getByText("approved",{exact:true}).waitFor();
  const season=p=>p.locator(".request-row").filter({hasText:/Fixture Discovery Series .* Season 2/});
  await member.goto("http://127.0.0.1:8080/");
  await member.reload();
  await button(privateList,"Details for Fixture Second Movie").click();
  const limit=member.getByText(/Your movie request limit applies/);
  await limit.waitFor();
  const next=Date.parse(await limit.locator("time").getAttribute("datetime"));
  assert.ok(Math.abs(next-Date.now()-7*86400000)<120000);
  assert.ok(await button(member.getByRole("dialog"),"Request movie").isDisabled());
  await button(member,"Close details").click();
  console.log("PASS: a member sees the next rolling movie slot and can still request a season");
  await button(privateList,"Details for Fixture Discovery Series").click();
  await choose(member.getByLabel("Request scope"),"2");
  await button(member,"Request season 2").click();
  await button(member,"View requests").click();
  await season(member).getByText("pending",{exact:true}).waitFor();
  await owner.bringToFront();
  await owner.reload();
  await button(season(owner),"Approve").click();
  await season(owner).getByText("approved",{exact:true}).waitFor();
  assert.equal(await button(member,"Find in Deluge").count(),0);
  if(process.argv.includes("--watch-queue"))return watchApprovedQueue(app,member,season);
  const [response]=await Promise.all([
    waitForDelugeScan("POST"),
    button(owner,"Find in Deluge").click(),
  ]);
  assert.equal(response.status(),200);
  const page=await response.json();
  assert.equal(page.options.length,combinedRequest?5:4+extraFiles.length);
  assert.ok(page.options.every(v=>v.approved_request));
  assert.equal(new Set(page.options.filter(v=>v.requested_episode).map(v=>v.id)).size,3+extraFiles.length);
  for(const secret of [movie.hash,mapping.remote,"/data/"])assert.ok(!JSON.stringify(page).includes(secret));
  const dialog=owner.getByRole("dialog",{name:"Import from Deluge"});
  if(matchTitles){
    assert.equal(page.options.find(v=>v.title.includes("S02E02")).air_date,"2025-01-08");
    await dialog.getByRole("checkbox",{name:/S02E02.*Matched by air date.*2025-01-08/}).waitFor();
    assert.deepEqual(page.options.filter(v=>v.episode_title).map(v=>v.episode_title).sort(),["Return","Unselected"]);
    await dialog.getByRole("checkbox",{name:/S02E01.*Matched by episode title.*Return/}).waitFor();
  }
  if(existingParts){
    const set=page.options.find(v=>!v.requested_episode);
    assert.deepEqual(set.parts,[1,2].map(n=>movie.title+partSuffix(n)+".webm"));
    assert.equal(set.size,movieFiles[1].bytes.length+movieFiles[2].bytes.length);
    await dialog.getByRole("checkbox",{name:/approved movie request.*CD1.*CD2/}).waitFor();
    assert.ok(await dialog.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  }
  await dialog.getByRole("checkbox",{name:/approved movie request/}).check();
  if(largePack){
    const filter=dialog.getByRole("searchbox",{name:"Filter Deluge matches"});
    await filter.fill("s02e60");
    await button(dialog,"Select unique matches").click();
    await button(dialog,"Queue imports (2)").waitFor();
    await filter.fill("s02e01");
    assert.ok(await dialog.getByRole("checkbox",{name:/approved movie request/}).isChecked());
    // Removing the pin also removes this filtered-out checkbox.
    const last=dialog.getByRole("checkbox",{name:/S02E60/});
    assert.ok(await last.isChecked());
    await last.click();
    await last.waitFor({state:"detached"});
    await button(dialog,"Queue imports (1)").waitFor();
    await filter.fill("s02e0");
    console.log("PASS: filtered 60 aired episodes and kept earlier selections visible across searches");
  }
  if(combinedRequest){
    const combined=dialog.getByRole("checkbox",{name:/S02E01-E02.*requested episode/});
    const singles=dialog.getByRole("checkbox",{name:/S02E0[12] .*requested episode/});
    assert.equal(await singles.count(),2);
    await button(dialog,"Select unique matches").click();
    assert.equal(await combined.isChecked(),false);
    for(const single of await singles.all())assert.equal(await single.isChecked(),false);
    await dialog.getByRole("checkbox",{name:/S02E03.*requested episode/}).uncheck();
    await combined.check();
    for(const single of await singles.all())assert.equal(await single.isDisabled(),true);
    const choices=page.options.filter(o=>/S02E01-E02|S02E02/.test(o.title)).map(({id,key,revision,client_id,transfer_id})=>({id,key,revision,client_id,transfer_id}));
    assert.equal(choices.length,2);
    const {token}=await (await owner.request.get("http://127.0.0.1:8080/api/auth/token")).json();
    const conflict=await owner.request.put(response.url(),{headers:{Authorization:"Bearer "+token},data:{choices,confirm:true}});
    assert.equal(conflict.status(),412);
  }else{
    for(const code of ["S02E01","S02E02"])await dialog.getByRole("checkbox",{name:new RegExp(code+".*requested episode")}).check();
  }
  await dialog.getByLabel(/I verified these matches/).check();
  const [saved]=await Promise.all([
    waitForDelugeScan("PUT"),
    button(dialog,combinedRequest?"Queue imports (2)":"Queue imports (3)").click(),
  ]);
  assert.equal(saved.status(),200);
  const {token}=await (await member.request.get("http://127.0.0.1:8080/api/auth/token")).json();
  const data=saved.request().postDataJSON();
  assert.equal((await member.request.put(response.url(),{headers:{Authorization:"Bearer "+token},data})).status(),403);
  await button(dialog,"Done").click();
  await row(owner).getByText("Imported",{exact:true}).waitFor({timeout:85000});
  await season(owner).getByText("2 of 2 tracked episodes available").waitFor({timeout:85000});
  await restart(app);
  await member.reload();
  await row(member).getByText("Imported",{exact:true}).waitFor();
  await season(member).getByText("2 of 2 tracked episodes available").waitFor();
  for(const [i,ep] of episodes.entries()){
    const dst=seasonDir+"/"+showName+" - "+(i===3?"S02E01-E02":"S02E0"+(i+1))+".webm";
    if(i===2||combinedRequest&&i<2){await assert.rejects(stat(dst),{code:"ENOENT"});continue;}
    assert.equal((await stat(dst,{bigint:true})).ino,(await stat(prePackDir+"/"+pack.title+"/"+ep.name,{bigint:true})).ino);
  }
  await owner.reload();
  const [remaining]=await Promise.all([
    waitForDelugeScan("POST"),
    button(owner,"Find in Deluge").click(),
  ]);
  assert.equal(remaining.status(),200);
  const available=(await remaining.json()).options;
  assert.equal(available.length,1+extraFiles.length);
  const third=available.find(v=>v.title.includes("S02E03"));
  assert.ok(third);
  if(matchTitles)assert.equal(third.episode_title,"Unselected");
  if(largePack){
    assert.ok(available.some(v=>v.title.includes("S02E60")));
    assert.equal((await readdir(seasonDir)).length,2);
  }
  assert.equal(pack.fetches,0);
  assert.ok(await readBack(pack)>0);
  await member.bringToFront();
  await member.goto("http://127.0.0.1:8080/");
  await member.reload();
  await privateList.waitFor();
  await button(member,"Import TMDB list").click();
  await button(settings,"Disconnect TMDB").click();
  await button(settings,"Connect TMDB watchlist").waitFor();
  await member.keyboard.press("Escape");
  await privateList.waitFor({state:"detached"});
  await button(member,"View requests").click();
  console.log("PASS: private movie and series shelf survived restart, excluded the owner and disconnected without deleting requests");
  await button(season(member),"Playback").click();
  await button(member,"Watch in Cask").click();
  const player=member.getByRole("dialog",{name:/Playing Fixture Discovery Series/});
  for(const code of combinedRequest?["S02E01-E02"]:["S02E01","S02E02"]){
    if(code==="S02E02")await button(player,"Next "+code).click();
    await player.getByText(code,{exact:true}).waitFor();
    await member.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
  }
  assert.equal(await button(player,"Next S02E03").count(),0);
  await button(member,"Close player").click();
  await member.reload();
  console.log("PASS: member played the two reviewed episodes after restart and only unselected episodes were offered for import");
  if(existingParts)await checkExistingParts();
  else{
    const before=await stat(preMovieDir+"/"+movie.title+".webm",{bigint:true});
    const savedFile=await stat(libraryFile,{bigint:true});
    assert.equal(savedFile.ino,before.ino);
    assert.equal(savedFile.dev,before.dev);
  }
  assert.equal(movie.fetches,0);
  assert.ok(await readBack(movie)>0);
  assert.equal((await transfers()).length,2);
  console.log("PASS: approved movie imported from a read-only Deluge connection without an indexer, monitor or submission");
  await playback(member);
  console.log("PASS: member played and resumed the fulfilled request after restart");
}

async function checkExistingDeluge(app,member){
  const direct=upgradeImport||process.argv.includes("--direct-import");
  const before=await transfers();
  assert.equal(before.length,2);
  await owner.bringToFront();
  const dialog=owner.getByRole("dialog");
  if(!direct)for(const tv of [false,true]){
    await owner.goto("http://127.0.0.1:8080/");
    await owner.reload();
    if(tv)await button(owner,"Series").click();
    await button(owner,tv?"Details for Fixture Discovery Series":"Details for Fixture Automatic Movie").first().click();
    await button(owner,tv?"Monitor series":"Monitor movie").click();
    if(!tv&&assignFiles)await choose(dialog.getByLabel("Movie edition",{exact:true}),"extended");
    if(tv){
      await button(dialog,"Select episodes").click();
      await choose(dialog.getByLabel("Season",{exact:true}),"2");
      await button(dialog,"Select all").click();
    }
    await dialog.getByLabel("Hardlink completed videos into the library").check();
    await dialog.getByLabel(/Start paused for an existing Deluge import/).check();
    await button(dialog,"Start monitoring").click();
    await owner.locator("article.monitor-row").filter({hasText:tv?"S02E01":"Fixture Automatic Movie"}).getByText("Paused",{exact:true}).waitFor();
  }
  app=await restart(app);
  await owner.reload();
  const {token}=await (await member.request.get("http://127.0.0.1:8080/api/auth/token")).json();
  if(process.argv.includes("--scan-deluge")){
    const [review]=await Promise.all([
      waitForDelugeScan("POST"),
      button(owner,"Find in Deluge").click(),
    ]);
    assert.equal(review.status(),200);
    const page=await review.json();
    assert.equal(page.complete,2);
    assert.equal(page.options.length,4);
    if(matchDates)assert.equal(page.options.find(v=>v.title.includes("S02E02")).air_date,"2025-01-08");
    for(const secret of [movie.hash,pack.hash,mapping.remote,"/data/"])assert.ok(!JSON.stringify(page).includes(secret));
    const headers={Authorization:"Bearer "+token};
    assert.equal((await member.request.post(review.url(),{headers,data:{}})).status(),403);
    await button(dialog,"Select unique matches").click();
    await button(dialog,"Queue imports (4)").waitFor();
    await dialog.getByRole("checkbox",{name:/S02E03/}).uncheck();
    const queue=button(dialog,"Queue imports (3)");
    assert.ok(await queue.isDisabled());
    await dialog.getByLabel(/I verified these matches/).check();
    const ownerToken=(await (await owner.request.get("http://127.0.0.1:8080/api/auth/token")).json()).token;
    const choices=page.options.filter(v=>!v.title.includes("S02E03")).map(({id,key,revision,client_id,transfer_id})=>({id,key,revision,client_id,transfer_id}));
    const data={choices,confirm:true};
    assert.equal((await member.request.put(review.url(),{headers,data})).status(),403);
    const admin={Authorization:"Bearer "+ownerToken};
    choices[2].revision++;
    assert.equal((await owner.request.put(review.url(),{headers:admin,data})).status(),412);
    const [saved]=await Promise.all([
      waitForDelugeScan("PUT"),
      queue.click(),
    ]);
    assert.equal(saved.status(),200);
    assert.equal((await saved.json()).count,3);
    await button(dialog,"Done").click();
    console.log("PASS: Wanted matched both Deluge transfers and rejected a stale batch before importing the reviewed selection");
  }else{
    await button(owner,"Activity").click();
    for(const release of [movie,pack]){
      const count=release===movie?1:2;
      const row=owner.locator("tbody tr").filter({hasText:release.title});
      await button(row,"Import to Wanted").waitFor();
      const review=owner.waitForResponse(r=>r.url().endsWith("/deluge-imports/review"));
      await button(row,"Import to Wanted").click();
      let result=await review;
      assert.equal(result.status(),200);
      if(direct){
        assert.equal((await result.json()).options.length,0);
        await button(dialog,"Import a new title").click();
        if(release===pack)await button(dialog,"Series").click();
        else if(assignFiles||splitEdition)await choose(dialog.getByLabel("Movie edition",{exact:true}),"extended");
        await dialog.getByLabel("Find a title").fill(release===movie?"Fixture Automatic Movie":"#2000");
        const again=owner.waitForResponse(r=>r.url().endsWith("/deluge-imports/review"));
        await dialog.getByRole("button",{name:release===movie?/Fixture Automatic Movie.*TMDB 1003/:/Fixture Discovery Series.*TMDB 2000/}).click();
        result=await again;
        assert.equal(result.status(),200);
        assert.equal(result.request().postDataJSON().title.tmdb_id,release===movie?1003:2000);
      }
      const body=await result.json(),options=body.options;
      assert.equal(options.length,assignFiles?0:release===movie?1:3);
      if(splitEdition&&release===movie)assert.match(options[0].title,/Extended/);
      if(matchDates&&release===pack){
        assert.equal(options.find(v=>v.title.includes("S02E02")).air_date,"2025-01-08");
        assert.equal(body.assignments?.length||0,0);
      }
      for(const secret of [release.hash,mapping.remote,"/data/"])assert.ok(!JSON.stringify(body).includes(secret));
      if(assignFiles){
        const group=body.assignments[0];
        assert.equal(group.files.length,release===movie?1:3);
        await button(dialog,"Queue imports (0)").waitFor();
        for(const [file,code] of release===movie?[[movie.title+".webm","Extended"]]:[["amber.webm","S02E02"],["blue.webm","S02E01"]]){
          await button(dialog,"Assign "+file).click();
          await dialog.getByRole("combobox",{name:"Target for "+file}).click();
          if(code==="S02E01")assert.equal(await dialog.getByRole("option",{name:/S02E02/}).count(),0);
          await dialog.getByRole("option",{name:new RegExp(code)}).click();
        }
      }
      assert.equal((await member.request.post(result.url(),{headers:{Authorization:"Bearer "+token},data:result.request().postDataJSON()})).status(),403);
      for(const option of options){
        if(option.title.includes("S02E03"))continue;
        await dialog.getByRole("checkbox",{name:option.parts?/Movie set.*CD1.*CD2/:new RegExp(option.name)}).check();
      }
      const queue=button(dialog,"Queue imports ("+count+")");
      assert.ok(await queue.isDisabled());
      await dialog.getByLabel(/I verified these matches/).check();
      const saved=owner.waitForResponse(r=>r.url().endsWith("/monitors/deluge-imports")&&r.request().method()==="PUT");
      await queue.click();
      const response=await saved;
      assert.equal(response.status(),200);
      assert.equal((await response.json()).count,count);
      const data=response.request().postDataJSON();
      assert.equal((await member.request.put(response.url(),{headers:{Authorization:"Bearer "+token},data})).status(),403);
      if(direct){
        const admin=(await (await owner.request.get("http://127.0.0.1:8080/api/auth/token")).json()).token;
        const replay=await owner.request.put(response.url(),{headers:{Authorization:"Bearer "+admin},data});
        assert.ok([409,412].includes(replay.status()));
      }
      await button(dialog,"Done").click();
    }
  }
  await owner.goto("http://127.0.0.1:8080/#wanted");
  await owner.reload();
  const monitor=label=>owner.locator("article.monitor-row").filter({hasText:label});
  for(const label of ["Fixture Automatic Movie","S02E01","S02E02"]){
    await monitor(label).getByText("Imported",{exact:true}).first().waitFor({timeout:65000});
  }
  app=await restart(app);
  await owner.reload();
  if(direct){
    await monitor("S02E02").getByText("Imported",{exact:true}).first().waitFor();
    assert.equal(await monitor("S02E03").count(),0);
    assert.equal(await owner.locator("article.monitor-row").count(),3);
  }else await monitor("S02E03").getByText("Paused",{exact:true}).waitFor();
  if(existingParts){
    if(direct)app=await repairMovieDiscs(app,member,monitor("Fixture Automatic Movie"));
    await checkExistingParts();
  }
  const files=existingParts?[]:[[assignFiles?libraryDir+"/"+libraryName+" {edition-Extended}.webm":libraryFile,preMovieDir+"/"+movie.title+".webm",originalVideo]];
  for(const [i,ep] of episodes.entries()){
    const dst=seasonDir+"/"+showName+" - S02E0"+(i+1)+".webm";
    if(i>=2){await assert.rejects(stat(dst),{code:"ENOENT"});continue;}
    files.push([dst,prePackDir+"/"+pack.title+"/"+ep.name,ep.bytes]);
  }
  if(assignFiles||selective){
    // Remove only the disposable library links. Recovery must reuse the
    // reviewed identities even after the in-memory review has gone away.
    await unlink(files[0][0]);
    await unlink(files[1][0]);
    await button(owner,"Check files").click();
    for(const label of ["Fixture Automatic Movie","S02E01"]){
      const row=monitor(label);
      await button(row,"Restore file").click();
      await button(row,"Confirm restore").click();
      await row.getByText("Imported",{exact:true}).first().waitFor({timeout:65000});
    }
    if(selective){
      await observe.verifySelection(pack.hash);
      console.log("PASS: imported and restored selected episodes without changing the skipped alternative in Deluge");
    }else console.log("PASS: restored the assigned edition and episode from Deluge after restart");
  }
  for(const [dst,src,bytes] of files){
    assert.equal((await stat(dst,{bigint:true})).ino,(await stat(src,{bigint:true})).ino);
    assert.ok((await readFile(src)).equals(bytes));
  }
  const after=await transfers();
  assert.equal(after.length,2);
  for(const release of [movie,pack]){
    const prev=before.find(t=>t.hashString===release.hash);
    const job=after.find(t=>t.hashString===release.hash);
    assert.equal(job.addedDate,prev.addedDate);
    assert.equal(job.downloadDir,prev.downloadDir);
    assert.equal(job.status,6);
    assert.equal(release.fetches,0);
    assert.ok(await readBack(release)>0);
  }
  if(upgradeImport)return upgradeImportedVideos(app,member,monitor,files);
  if(direct){
    await member.bringToFront();
    for(const title of ["Fixture Automatic Movie","Fixture Discovery Series"]){
      await member.goto("http://127.0.0.1:8080/#library");
      await member.reload();
      await button(member,title).first().click();
      if(existingParts&&title==="Fixture Automatic Movie"){
        await member.getByRole("button",{name:/^Resume at /}).waitFor();
        await choose(member.getByRole("combobox",{name:"Movie part to play"}),0);
      }
      await button(member,"Watch in Cask").click();
      await member.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
      if(existingParts&&title==="Fixture Automatic Movie"){
        const player=member.getByRole("dialog",{name:/Playing Fixture Automatic Movie/});
        const second=splitEdition?"Extended / Part 2 of 2":"Part 2 of 2";
        await button(player,"Next "+second).click();
        await player.getByText(second,{exact:true}).waitFor();
        await member.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
      }
      if(title==="Fixture Discovery Series"){
        const player=member.getByRole("dialog",{name:/Playing Fixture Discovery Series/});
        await button(player,"Next S02E02").click();
        await player.getByText("S02E02",{exact:true}).waitFor();
        await member.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
        assert.equal(await button(player,"Next S02E03").count(),0);
      }
      await button(member,"Close player").click();
    }
    console.log("PASS: a member played the newly imported files directly from Library after restart");
  }
  console.log(direct
    ?"PASS: imported a new movie and two episodes without requests, monitors or indexers, rejected replays, skipped the third file and verified seeding after restart"
    :"PASS: manually imported an existing Deluge movie and two pack episodes, left the third paused, restarted, verified hardlinks and read pieces from both original torrents");
}

async function upgradeImportedVideos(app,member,monitor,files){
  const movieName=title.replace("720p","1080p").replace("HDTV","WEB");
  const better={title:movieName,query:movie.query,tmdb:movie.tmdb,...torrent(movieName+".webm",[{bytes:video}])};
  adoptionListings.push(better);
  const dialog=owner.getByRole("dialog");
  const token=async user=>(await (await user.request.get("http://127.0.0.1:8080/api/auth/token")).json()).token;
  for(const bulk of [false,true]){
    const release=bulk?episodeListing:better;
    const row=monitor(bulk?"S02E01":"Fixture Automatic Movie");
    const path=bulk?"/monitors/upgrades":"/versions";
    if(bulk){
      await button(owner,"Bulk actions").click();
      await choose(owner.getByRole("combobox",{name:"Bulk action"}),"adopt");
      await button(owner,"Select page").click();
      await button(owner,"Review (2)").click();
      if(scoreUpgrade){
        const targets=dialog.getByRole("combobox",{name:/Upgrade Fixture Discovery Series .* to/});
        await targets.first().waitFor();
        assert.equal(await targets.count(),2);
        for(const target of await targets.all())await choose(target,"score");
      }else await button(dialog,"720p to 1080p").click();
    }else{
      await button(row,"Upgrade file").click();
      await choose(dialog.getByRole("combobox",{name:"Upgrade to"}),scoreUpgrade?"score":"1080p");
    }
    const consent=dialog.getByLabel(/Let Cask .*replace/);
    const start=button(dialog,bulk?"Start upgrades (2)":"Start upgrades");
    await consent.check();
    assert.ok(await start.isDisabled());
    await choose(dialog.getByRole("combobox",{name:"Upgrade source"}),{label:"Local indexer"});
    assert.ok(!await consent.isChecked());
    await choose(dialog.getByRole("combobox",{name:"Upgrade client"}),{label:"Local Deluge"});
    await dialog.getByText("Release filters and profiles").click();
    await dialog.getByLabel("Min MiB",{exact:true}).fill("1");
    if(scoreUpgrade){
      await dialog.locator("summary").filter({hasText:"Release scoring"}).click();
      await dialog.getByLabel("WEB",{exact:true}).fill("20");
      for(const input of await dialog.getByLabel("Current release labels",{exact:true}).all())await input.fill("1080p.HDTV");
      for(const check of await button(dialog,"Check current score").all())await check.click();
      await dialog.getByText(/Current score 0 points/).nth(bulk?1:0).waitFor();
      for(const input of await dialog.getByLabel("Target score",{exact:true}).all())await input.fill("20");
    }
    const bySource=process.argv.includes("--review-import-source");
    if(bySource){
      await consent.check();
      await chooseUpgradeOrder(dialog,"WEBDL-720p");
      assert.ok(!await consent.isChecked());
      if(bulk)await button(dialog,"Start upgrades (0)").waitFor();
      else assert.ok(await start.isDisabled());
      const current=dialog.getByRole("combobox",{name:/Current source for/});
      assert.equal(await current.count(),bulk?2:1);
      for(const option of await current.all())await choose(option,"WEBDL");
    }
    await consent.check();
    const saved=owner.waitForResponse(r=>r.request().method()==="PUT"&&r.url().endsWith(path));
    await start.click();
    const res=await saved;
    assert.equal(res.status(),200);
    const data=res.request().postDataJSON();
    assert.notEqual(data.import_rule.source_binding,data.import_rule.client_binding);
    if(scoreUpgrade)for(const item of bulk?data.targets:[data]){
      assert.equal(item.target,"score");
      assert.deepEqual(item.baseline,{suffix:"1080p.HDTV",score:0});
    }
    if(bySource)for(const item of bulk?data.targets:[data]){
      assert.equal(item.target,"source_order");
      assert.equal(item.installed_source,"WEBDL");
    }
    const headers={Authorization:"Bearer "+await token(member)};
    if(!bulk)headers["If-Match"]=res.request().headers()["if-match"];
    assert.equal((await member.request.put(res.url(),{headers,data})).status(),403);
    await waitForTorrent(release,120);
    peer=await seed(release);
    peer.finish();
    await button(row,"Versions").waitFor({timeout:85000});
    peer.close();
    const upgraded=files[bulk?1:0][0];
    const source=(bulk?prePackDir:preMovieDir)+"/"+release.title+".webm";
    assert.equal((await stat(upgraded,{bigint:true})).ino,(await stat(source,{bigint:true})).ino);
    assert.ok(await readBack(release)>0);
  }
  await restart(app);
  await owner.reload();
  for(const label of ["S02E01","Fixture Automatic Movie"]){
    await button(monitor(label),"Versions").click();
    await dialog.getByRole("radio",{name:scoreUpgrade?/Protected from automatic cleanup.*1080p.*0 pts/:/Protected from automatic cleanup.*720p/}).waitFor();
    await button(dialog,"Close").click();
  }
  // S02E02 is still waiting for an upgrade. Recover the original
  // from the pack without restarting the transfer or abandoning the search.
  const pending=monitor("S02E02");
  await button(pending,"Search now").waitFor();
  await unlink(files[2][0]);
  await button(owner,"Check files").click();
  await button(pending,"Restore file").click();
  await button(pending,"Confirm restore").click();
  await button(pending,"Search now").waitFor({timeout:85000});
  assert.equal((await stat(files[2][0],{bigint:true})).ino,(await stat(files[2][1],{bigint:true})).ino);
  console.log("PASS: restored the waiting episode from the seeding pack and resumed its upgrade search");
  for(const [,src,bytes] of files)assert.deepEqual(await readFile(src),bytes);
  assert.equal((await transfers()).length,4);
  for(const transfer of [pack,movie])assert.ok(await readBack(transfer)>0);
  console.log("PASS: selected upgrade sources after one-time movie and season imports, verified two new 1080p hardlinks and protected backups after restart with originals seeding");
}

const matchedRecovery=process.argv.includes("--matched-recovery");
const looseRecovery=process.argv.includes("--loose-recovery");
const localTitle=libraryEpisode?"Fixture Discovery Series":"Fixture Automatic Movie";
const localFolder=localTitle+" (2024)";
const watchedDir=!matchedRecovery?(libraryEpisode?seasonDir:libraryDir):libraryEpisode?
  "/data/media/tv/"+localFolder+"/Season 02":"/data/media/movies"+(looseRecovery?"":"/"+localFolder);
const recoveredFile=matchedRecovery?watchedDir+"/"+(libraryEpisode?localTitle+" - S02E01":localFolder)+".webm":libraryEpisode?episodeFile:libraryFile;
const watchedFile=looseRecovery?recoveredFile:recoveredFile.replace(/\.webm$/,libraryEpisode?".1080p.WEB-DL.VP9-Archive.webm":" [WEBDL-1080p][VP9]-Archive.webm");
const watchedSubtitle=watchedFile.replace(/\.webm$/,".fr.srt");

async function checkLibraryRecovery(app){
  const file=recoveredFile;
  const release=libraryEpisode?episodeListing:movie;
  const original=await stat(watchedFile,{bigint:true});
  await owner.bringToFront();
  await owner.goto("http://127.0.0.1:8080/#library");
  await owner.reload();
  if(matchedRecovery){
    await button(owner,"Match local titles").click();
    const panel=owner.locator(".match-panel");
    await panel.getByRole("button",{name:new RegExp(localTitle)}).click();
    const id=libraryEpisode?"2000":"1003";
    await panel.getByLabel("Search TMDB by title or #ID").fill("#"+id);
    await panel.getByText("TMDB "+id,{exact:true}).click();
    await button(panel,"Review (1)").click();
    await button(panel,"Save changes").click();
    await panel.getByText("1 title updated.").waitFor();
    await button(panel,"Done").click();
  }
  await button(owner,"Upgrade library videos").click();
  const dialog=owner.getByRole("dialog",{name:"Upgrade library videos"});
  if(libraryEpisode){
    await button(dialog,"Episodes").click();
    await dialog.getByRole("button",{name:/Fixture Discovery Series/}).click();
    await button(dialog,"Select season (1)").click();
  }else await button(dialog,"Select movie page (1)").click();
  await button(dialog,"Inspect selected (1)").click();
  await choose(dialog.getByRole("combobox",{name:/Upgrade target for Fixture/}),"recover");
  if(matchedRecovery)await dialog.getByText(/Recovery requires this .* to stay linked/).waitFor();
  if(looseRecovery){
    await dialog.getByText(/directly in the movies root/).waitFor();
  }else{
    await dialog.getByText(/If lost, the replacement will use/).waitFor();
    await dialog.getByText(/If lost, the replacement will use/).getByText(file.split("/").pop().replace(/\.webm$/,""),{exact:true}).waitFor();
  }
  await dialog.getByText("Release filters and profiles").click();
  await dialog.getByLabel("Min MiB",{exact:true}).fill("1");
  await dialog.getByLabel(/Watch recovery selections/).check();
  const saved=owner.waitForResponse(r=>r.url().endsWith("/monitors/library-upgrades")&&r.request().method()==="PUT");
  await button(dialog,"Start monitoring (1)").click();
  assert.equal((await saved).status(),200);
  await dialog.getByRole("link",{name:"Open Wanted"}).click();
  await owner.getByText(/Watching for loss/).waitFor();
  await button(owner,"File check schedule").click();
  const schedule=owner.getByRole("dialog",{name:"File check schedule"});
  await choose(schedule.getByLabel("Frequency"),"daily");
  const allow=schedule.getByLabel("Recover missing videos watched from Library");
  assert.equal(await allow.isChecked(),false);
  await allow.check();
  await button(schedule,"Save schedule").click();
  await owner.getByText(/Next file check/).waitFor();
  assert.equal((await transfers()).length,0);
  const stopped=once(app,"exit",{signal:AbortSignal.timeout(15000)});
  app.kill("SIGTERM");
  assert.deepEqual(await stopped,[0,null]);
  const path="/config/discovery/state.json";
  const raw=await readFile(path,"utf8");
  const checks=JSON.parse(raw).file_checks;
  assert.equal(checks.schedule.library_replacements,1);
  assert.ok(!checks.schedule.restore_torrents);
  const deadline='"next":"'+checks.next+'"';
  assert.equal(raw.split(deadline).length,2);
  await rename(watchedFile,"/data/original.webm");
  await writeFile(path,raw.replace(deadline,'"next":"2020-01-01T00:00:00Z"'));
  app=await startCask();
  await owner.reload();
  await waitForTorrent(release,120);
  peer=await seed(release);
  peer.finish();
  for(let i=0;i<160&&!await stat(file).catch(()=>null);i++)await sleep(500);
  const source=await stat(downloadRoot+"/"+release.title+".webm",{bigint:true});
  assert.equal((await stat(file,{bigint:true})).ino,source.ino);
  assert.deepEqual(await readFile(file),video);
  assert.equal((await stat("/data/original.webm",{bigint:true})).ino,original.ino);
  if(!looseRecovery)await assert.rejects(stat(watchedFile),{code:"ENOENT"});
  assert.equal(await readFile(watchedSubtitle,"utf8"),originalCaption);
  assert.equal(JSON.parse(await readFile(path,"utf8")).file_checks.report.library_searches,1);
  peer.close();
  app=await restart(app);
  assert.equal((await transfers()).length,1);
  assert.ok(await readBack(release)>0);
  if(matchedRecovery){
    const base="http://127.0.0.1:8080";
    const {token}=await (await owner.request.get(base+"/api/auth/token")).json();
    const headers={Authorization:"Bearer "+token};
    const titleID=libraryEpisode?"series-2000":"movie-1003";
    const list=await owner.request.get(base+"/api/v1/playback/titles/"+titleID,{headers});
    assert.equal(list.status(),200);
    const {tracks}=await list.json();
    assert.equal(tracks.length,1);
    if(libraryEpisode)assert.deepEqual([tracks[0].season,tracks[0].episode],[2,1]);
    console.log("PASS: linked playback retained the correct title and track after restart");
    await owner.goto("http://127.0.0.1:8080/#wanted");
    await owner.reload();
    const monitor=owner.locator("article.monitor-row").filter({hasText:localTitle});
    await monitor.waitFor();
    await rename(file,"/data/second-loss.webm");
    await button(owner,"Check files").click();
    await button(monitor,"Restore file").click();
    await button(monitor,"Confirm restore").click();
    for(let i=0;i<120&&!await stat(file).catch(()=>null);i++)await sleep(500);
    assert.equal((await stat(file,{bigint:true})).ino,source.ino);
    if(looseRecovery)assert.deepEqual(await readFile(watchedDir+"/Neighbor (2023).webm"),video);
    assert.equal((await transfers()).length,1);
    assert.equal(await readFile(watchedSubtitle,"utf8"),originalCaption);
    console.log("PASS: restored a second loss from the same torrent in the manually linked "+(libraryEpisode?"series":looseRecovery?"movies root":"movie folder"));
  }
  console.log("PASS: recovered a missing library "+(libraryEpisode?"episode":"movie")+" at the same resolution after restart and verified the seeding hardlink");
}

async function checkLibraryEpisode(app,member){
  const original=await stat(taggedEpisode,{bigint:true});
  const sibling=await stat(siblingFile,{bigint:true});
  await owner.bringToFront();
  await owner.goto("http://127.0.0.1:8080/#library");
  await owner.reload();
  await button(owner,"Upgrade library videos").click();
  const dialog=owner.getByRole("dialog",{name:"Upgrade library videos"});
  await button(dialog,"Episodes").click();
  await dialog.getByRole("button",{name:/Fixture Discovery Series/}).click();
  await button(dialog,"Select season (13)").click();
  await button(dialog,"Inspect first (12)").click();
  const first=dialog.getByRole("combobox",{name:"Upgrade target for Fixture Discovery Series S02E01"});
  const second=dialog.getByRole("combobox",{name:"Upgrade target for Fixture Discovery Series S02E02-E03"});
  await second.waitFor();
  await dialog.getByText(taggedEpisode.split("/").pop(),{exact:true}).waitFor();
  await dialog.getByText(showName+" - S02E01",{exact:true}).waitFor();
  assert.equal((await transfers()).length,0);
  const batch=dialog.getByRole("combobox",{name:"Set targets for this batch"});
  await choose(batch,"1080p");
  await button(dialog,"Start upgrades (12)").waitFor();
  const consent=dialog.getByLabel(/Allow Cask to download upgrades/);
  await consent.check();
  await choose(batch,"2160p");
  assert.ok(!await consent.isChecked());
  await choose(batch,"skip");
  await button(dialog,"Start upgrades (0)").waitFor();
  await choose(first,"1080p");
  await dialog.getByText("Release filters and profiles").click();
  await dialog.getByLabel("Min MiB",{exact:true}).fill("1");
  await dialog.getByLabel(/Allow Cask to download upgrades/).check();
  const saved=owner.waitForResponse(r=>r.url().endsWith("/monitors/library-upgrades")&&r.request().method()==="PUT");
  await button(dialog,"Start upgrades (1)").click();
  const result=await saved;
  assert.equal(result.status(),200);
  const data=result.request().postDataJSON();
  assert.deepEqual(data.targets.map(p=>[p.season,p.episode]),[[2,1]]);
  assert.equal(data.targets[0].replacement_stem,showName+" - S02E01");
  const {token}=await (await member.request.get("http://127.0.0.1:8080/api/auth/token")).json();
  assert.equal((await member.request.put(result.url(),{headers:{Authorization:"Bearer "+token},data})).status(),403);
  await dialog.getByText(/11 skipped/).waitFor();
  await button(dialog,"Inspect next (1)").click();
  await dialog.getByRole("combobox",{name:"Upgrade target for Fixture Discovery Series S02E14"}).waitFor();
  await button(dialog,"Start upgrades (0)").waitFor();
  await button(dialog,"Close").click();
  await owner.goto("http://127.0.0.1:8080/#wanted");
  console.log("PASS: selected 13 files, reset batch consent, enrolled only the confirmed episode and inspected the remaining file separately");
  await waitForTorrent(episodeListing,120);
  peer=await seed(episodeListing);
  peer.finish();
  const monitor=owner.locator("article.monitor-row").filter({hasText:"Fixture Discovery Series"});
  await monitor.getByText(/Target reached/).waitFor({timeout:85000});
  peer.close();
  const download=downloadRoot+"/"+episodeTitle+".webm";
  const source=await stat(download,{bigint:true});
  assert.equal((await stat(episodeFile,{bigint:true})).ino,source.ino);
  await assert.rejects(stat(taggedEpisode),{code:"ENOENT"});
  assert.equal((await stat(siblingFile,{bigint:true})).ino,sibling.ino);
  app=await restart(app);
  await owner.reload();
  await button(monitor,"Versions").click();
  const versions=owner.getByRole("dialog",{name:"Previous versions"});
  await versions.getByRole("radio",{name:/Protected from automatic cleanup.*720p/}).check();
  await versions.getByRole("checkbox",{name:/Switch to this version/}).check();
  await button(versions,"Switch version").click();
  await button(monitor,"Resume").waitFor({timeout:35000});
  assert.equal((await stat(episodeFile,{bigint:true})).ino,original.ino);
  assert.equal((await stat(siblingFile,{bigint:true})).ino,sibling.ino);
  for(const path of [episodeFile,siblingFile])assert.deepEqual(await readFile(path),await readFile("/tmp/fallback.webm"));
  const jobs=await transfers();
  assert.equal(jobs.length,1);
  checkRouting(jobs);
  assert.equal(jobs[0].status,6);
  assert.equal(episodeListing.fetches,1);
  assert.ok(await readBack(episodeListing)>0);
  console.log("PASS: upgraded an existing episode directly from Library, skipped a combined sibling and rolled back after restart with Deluge seeding");
}

const taggedSidecar=taggedMovie.replace(/\.webm$/,".fr.srt");
const originalCaption="1\n00:00:01,000 --> 00:00:04,000\n<i>Bonjour Cask</i>\n";
async function checkUpgradeCaption(member,tagged){
  const base="http://127.0.0.1:8080";
  const {token}=await (await member.request.get(base+"/api/auth/token")).json();
  const headers={Authorization:"Bearer "+token};
  const playback=base+"/api/v1/playback";
  const list=await member.request.get(playback+"/titles/movie-1003",{headers});
  assert.equal(list.status(),200);
  const {tracks}=await list.json();
  assert.equal(tracks.length,1);
  const file=playback+"/files/"+tracks[0].id;
  const format=await member.request.get(file+"/format",{headers});
  assert.equal(format.status(),200);
  const subs=(await format.json()).subtitles.filter(s=>s.language==="fr");
  assert.equal(subs.length,1);
  assert.equal(!!subs[0].release_tagged,tagged);
  const url=file+"/subtitles/"+subs[0].id;
  const result=await member.request.get(url,{headers});
  assert.equal(result.status(),200);
  assert.match(await result.text(),/Bonjour Cask/);
  assert.equal(await readFile(taggedSidecar,"utf8"),originalCaption);
  return url;
}

async function checkLibraryUpgrade(app,member){
  const originalTrack=await checkUpgradeCaption(member,false);
  const original=await stat(taggedMovie,{bigint:true});
  const verifyOriginal=async path=>{
    assert.equal((await stat(path,{bigint:true})).ino,original.ino);
    assert.deepEqual(await readFile(path),await readFile("/tmp/fallback.webm"));
  };
  await owner.bringToFront();
  await owner.goto("http://127.0.0.1:8080/#library");
  await owner.reload();
  await button(owner,"Upgrade library videos").click();
  const dialog=owner.getByRole("dialog",{name:"Upgrade library videos"});
  await button(dialog,"Select movie page (1)").click();
  await button(dialog,"Inspect selected (1)").click();
  await dialog.getByText(sourceUpgrade||scoreUpgrade?/1080p/:/720p/).first().waitFor();
  assert.equal((await transfers()).length,0);
  await dialog.getByText(taggedMovie.split("/").pop(),{exact:true}).waitFor();
  await dialog.getByText(libraryName,{exact:true}).waitFor();
  if(sourceUpgrade){
    await dialog.getByLabel("Use source groups for upgrades").check();
    await dialog.getByText("Filename source: HDTV").waitFor();
    await chooseUpgradeOrder(dialog);
    await choose(dialog.getByRole("combobox",{name:"Current source for Fixture Automatic Movie"}),"HDTV");
  }else{
    await choose(dialog.getByRole("combobox",{name:"Upgrade target for Fixture Automatic Movie"}),scoreUpgrade?"score":"2160p_via_1080p");
    await dialog.getByText("Release filters and profiles").click();
  }
  await dialog.getByLabel("Min MiB",{exact:true}).fill("1");
  await dialog.locator("summary").filter({hasText:"Release scoring"}).click();
  await dialog.getByLabel(scoreUpgrade?"WEB":"Proper / repack",{exact:true}).fill("20");
  if(scoreUpgrade){
    const labels=dialog.getByLabel("Current release labels",{exact:true});
    await labels.fill("1080p.WEB-DL");
    await button(dialog,"Check current score").click();
    await dialog.getByText(/Enter the measured resolution/).waitFor();
    await labels.fill("1080p.HDTV");
    await button(dialog,"Check current score").click();
    await dialog.getByText(/Current score 0 points/).waitFor();
    await dialog.getByLabel("WEB",{exact:true}).fill("30");
    assert.equal(await dialog.getByText(/Current score 0 points/).count(),0);
    await dialog.getByLabel("WEB",{exact:true}).fill("21");
    await button(dialog,"Check current score").click();
    await dialog.getByText(/Current score 0 points/).waitFor();
  }
  const cutoff=dialog.getByLabel("Target score",{exact:true});
  await cutoff.fill(scoreUpgrade?"22":"21");
  const start=button(dialog,"Start upgrades (1)");
  await dialog.getByLabel(/Allow Cask to download upgrades/).check();
  assert.ok(await start.isDisabled());
  await cutoff.fill(sourceUpgrade?"":"20");
  assert.ok(await start.isDisabled());
  await dialog.getByLabel(/Allow Cask to download upgrades/).check();
  const saved=owner.waitForResponse(r=>r.url().endsWith("/monitors/library-upgrades")&&r.request().method()==="PUT");
  await start.click();
  const result=await saved;
  assert.equal(result.status(),200);
  const data=result.request().postDataJSON();
  const {token}=await (await member.request.get("http://127.0.0.1:8080/api/auth/token")).json();
  assert.equal((await member.request.put(result.url(),{headers:{Authorization:"Bearer "+token},data})).status(),403);
  await dialog.getByRole("link",{name:"Open Wanted"}).click();
  await waitForTorrent(movie,120);
  assert.equal(data.targets[0].replacement_stem,libraryName);
  await verifyOriginal(taggedMovie);
  await assert.rejects(stat(libraryFile),{code:"ENOENT"});
  peer=await seed(movie);
  peer.finish();
  const monitor=owner.locator("article.monitor-row").filter({hasText:"Fixture Automatic Movie"});
  await button(monitor,"Versions").waitFor({timeout:85000});
  peer.close();
  const download=downloadRoot+"/"+movie.title+".webm";
  const source=await stat(download,{bigint:true});
  assert.equal((await stat(libraryFile,{bigint:true})).ino,source.ino);
  await assert.rejects(stat(taggedMovie),{code:"ENOENT"});
  const backups=(await readdir(libraryDir)).filter(n=>n.endsWith(".previous"));
  assert.equal(backups.length,1);
  const backup=libraryDir+"/"+backups[0];
  await verifyOriginal(backup);
  app=await restart(app);
  await owner.reload();
  assert.notEqual(await checkUpgradeCaption(member,true),originalTrack);
  console.log("PASS: the original external SRT still serves timed cues to a member after the upgrade changed the video name and Cask restarted");
  await button(monitor,"Versions").click();
  const versions=owner.getByRole("dialog",{name:"Previous versions"});
  if(scoreUpgrade){
    assert.equal(data.targets[0].target,"score");
    await versions.getByText(/Current.*1080p.*21 pts/).waitFor();
    await versions.getByRole("radio",{name:/Protected from automatic cleanup.*1080p.*0 pts/}).check();
    await versions.getByRole("checkbox",{name:/Switch to this version/}).check();
    await button(versions,"Switch version").click();
    await button(monitor,"Resume").waitFor({timeout:35000});
    await restart(app);
    await owner.reload();
    await verifyOriginal(libraryFile);
    assert.equal((await stat(backup,{bigint:true})).ino,source.ino);
    assert.equal((await transfers())[0].status,6);
    assert.equal(movie.fetches,1);
    assert.ok(await readBack(movie)>0);
    console.log("PASS: upgraded an existing 1080p original by score and restored it after restart while Deluge kept seeding");
    return;
  }
  if(sourceUpgrade){
    assert.equal(data.targets[0].installed_source,"HDTV");
    await versions.getByText(/Current.*1080p .*group 2/).waitFor();
    await versions.getByRole("radio",{name:/Protected from automatic cleanup.*1080p .*group 3/}).check();
    await versions.getByRole("checkbox",{name:/Switch to this version/}).check();
    await button(versions,"Switch version").click();
    await button(monitor,"Resume").waitFor({timeout:35000});
    await restart(app);
    await owner.reload();
    await monitor.getByText(/installed in group 3/).first().waitFor();
    await verifyOriginal(libraryFile);
    assert.equal((await stat(backup,{bigint:true})).ino,source.ino);
    assert.equal((await transfers())[0].status,6);
    assert.equal(movie.fetches,1);
    assert.ok(await readBack(movie)>0);
    console.log("PASS: reviewed HDTV-1080p upgraded to preferred WEB at 1080p, preserved captions and original, rolled back across restart while Deluge kept seeding");
    return;
  }
  await versions.getByRole("radio",{name:/Protected from automatic cleanup.*720p/}).waitFor();
  await versions.getByRole("radio",{name:"Backup retention"}).check();
  await choose(versions.getByLabel("Previous versions to keep"),"1");
  assert.ok(await button(versions,"Save retention").isDisabled());
  await versions.getByLabel(/Allow permanent deletion of the oldest eligible backup/).check();
  await button(versions,"Save retention").click();
  await monitor.getByText("Backup limit 1",{exact:true}).waitFor();
  await verifyOriginal(backup);
  const feeds=owner.locator(".release-feeds");
  await feeds.locator("summary").waitFor({timeout:65000});
  await feeds.locator("summary").click();
  await button(feeds,"Edit subscription").click();
  const subscription=owner.getByRole("dialog",{name:"Release announcements"});
  if(irc){
    await irc.subscribe(owner);
    await choose(subscription.getByLabel("IRC announcements"),"movies");
    for(const [i,phrase,action] of [[1,"1080p","notify"],[2,"2160p","both"]]){
      await button(subscription,"Add announcement rule").click();
      await choose(subscription.getByLabel("Input for rule "+i),"irc");
      await subscription.getByLabel("Phrases for rule "+i).fill(phrase);
      await choose(subscription.getByLabel("Action for rule "+i),action);
    }
  }
  await subscription.getByLabel("Pause polling this feed").check();
  await subscription.getByLabel("Require a matching TMDB ID").check();
  await subscription.getByLabel("Require any phrase").fill("2160p, WEB-DL");
  await subscription.getByLabel("Exclude any phrase").fill("CAM");
  await subscription.getByLabel("Search delay in minutes").fill("10");
  const write=owner.waitForResponse(r=>r.url().endsWith("/monitors/announcements")&&r.request().method()==="PUT");
  await button(subscription,"Save subscription").click();
  const policy=await write;
  assert.equal(policy.status(),200);
  const draft=policy.request().postDataJSON();
  assert.equal((await member.request.put(policy.url(),{headers:{Authorization:"Bearer "+token},data:draft})).status(),403);
  await feeds.getByText("Feed paused",{exact:true}).waitFor();
  app=await restart(app);
  await owner.reload();
  await monitor.getByText("Backup limit 1",{exact:true}).waitFor();
  await feeds.locator("summary").click();
  await feeds.getByText("Feed paused",{exact:true}).waitFor();
  await button(feeds,"Edit subscription").click();
  assert.equal(await subscription.getByLabel("Require any phrase").inputValue(),"2160p, WEB-DL");
  assert.equal(await subscription.getByLabel("Search delay in minutes").inputValue(),"10");
  if(irc){
    assert.equal(await subscription.getByLabel("Phrases for rule 2").inputValue(),"2160p");
    await subscription.getByLabel("Search delay in minutes").fill("0");
  }
  await subscription.getByLabel("Pause polling this feed").uncheck();
  await button(subscription,"Save subscription").click();
  await subscription.waitFor({state:"hidden"});
  await feeds.getByText("Feed paused",{exact:true}).waitFor({state:"hidden"});
  console.log("PASS: owner-only feed subscription survived restart and resumed without changing the movie rule");
  const uhdTitle=title.replace("1080p","2160p");
  const uhd={title:uhdTitle,tmdb:movie.tmdb,query:movie.query,...torrent(uhdTitle+".webm",[{bytes:await readFile("/tmp/uhd.webm")}])};
  assert.ok(uhd.data.length>1024*1024);
  adoptionListings.push(uhd);
  if(irc){
    await feeds.getByText("IRC movies / connected",{exact:true}).waitFor();
    irc.send(uhdTitle,"Other");
    irc.send(uhdTitle,"Announce",1001);
    irc.send(uhdTitle+".CAM");
    irc.send(title+".WEB-DL");
    irc.send(title+".WEB-DL");
    await irc.check(1);
    await sleep(1500);
    assert.equal(uhd.fetches,0);
    await button(monitor,"Search now").waitFor();
    irc.send(uhdTitle);
    await irc.check(2);
    console.log("PASS: TLS IRC subscription survived restart, filtered wrong bot and ID, ignored duplicates, alerted without searching, then advanced a real upgrade");
  }else await button(monitor,"Search now").click();
  await waitForTorrent(uhd,120);
  peer=await seed(uhd);
  peer.finish();
  await monitor.getByText(/Imported 2160p.*Watching for upgrades/).waitFor({timeout:85000});
  peer.close();
  const firstUhd=await stat(downloadRoot+"/"+uhdTitle+".webm",{bigint:true});
  assert.equal((await stat(libraryFile,{bigint:true})).ino,firstUhd.ino);
  assert.deepEqual((await readdir(libraryDir)).filter(n=>n.endsWith(".previous")),backups);
  await verifyOriginal(backup);
  app=await restart(app);
  await owner.reload();
  const properTitle=uhdTitle+".PROPER";
  const proper={title:properTitle,tmdb:movie.tmdb,query:movie.query,...torrent(properTitle+".webm",[{bytes:await readFile("/tmp/proper.webm")}])};
  adoptionListings.push(proper);
  await button(monitor,"Search now").click();
  await waitForTorrent(proper,120);
  peer=await seed(proper);
  peer.finish();
  await monitor.getByText(/20 points.*Target reached/).waitFor({timeout:85000});
  peer.close();
  const final=await stat(downloadRoot+"/"+properTitle+".webm",{bigint:true});
  assert.notEqual(final.ino,firstUhd.ino);
  assert.equal((await stat(libraryFile,{bigint:true})).ino,final.ino);
  assert.deepEqual((await readdir(libraryDir)).filter(n=>n.endsWith(".previous")),backups);
  await verifyOriginal(backup);
  assert.equal((await stat(download,{bigint:true})).ino,source.ino);
  assert.ok(video.equals(await readFile(download)));
  app=await restart(app);
  await owner.reload();
  await checkUpgradeCaption(member,true);
  await button(monitor,"Versions").click();
  await versions.getByRole("radio",{name:/Protected from automatic cleanup.*720p/}).check();
  await versions.getByRole("checkbox",{name:/Switch to this version/}).check();
  await button(versions,"Switch version").click();
  await button(monitor,"Resume").waitFor({timeout:35000});
  await verifyOriginal(libraryFile);
  assert.equal(await readFile(taggedSidecar,"utf8"),originalCaption);
  assert.equal((await stat(backup,{bigint:true})).ino,final.ino);
  const jobs=await transfers();
  assert.equal(jobs.length,3);
  assert.ok(jobs.every(j=>j.status===6));
  for(const release of [movie,uhd,proper]){
    assert.equal(release.fetches,1);
    assert.ok(await readBack(release)>0);
  }
  console.log("PASS: adopted 720p, upgraded via 1080p to 2160p and a 20-point repack, rotated intermediate backups, rolled back after restart and kept all three torrents seeding");
}

async function checkMovieUpgrade(app,member){
  const approval=process.argv.includes("--movie-rule-upgrade");
  if(approval){
    await request(owner,member);
    await button(row(owner),"Approve").click();
    await waitForTorrent(fallback);
    await owner.goto("http://127.0.0.1:8080/#wanted");
    await owner.reload();
  }else{
    await owner.bringToFront();
    await owner.goto("http://127.0.0.1:8080/");
    await button(owner,"Details for Fixture Automatic Movie").first().click();
    await button(owner,"Monitor movie").click();
    const dialog=owner.getByRole("dialog");
    await dialog.getByLabel("Hardlink completed videos into the library").check();
    await dialog.getByLabel("Min MiB",{exact:true}).fill("1");
    await dialog.getByLabel(/Automatically upgrade/).check();
    if(autoExtension)await dialog.getByLabel("Allow verified upgrades to change the file extension").check();
    await choose(dialog.getByRole("combobox",{name:"Fallback",exact:true}),"720p");
    if(process.argv.includes("--policy")){
      await button(dialog,"Save profile").click();
      await dialog.getByLabel("Profile name").fill("Household HD");
      await button(dialog,"Save").click();
      await dialog.getByText(/Profile saved/).waitFor();
    }
    await button(dialog,"Start monitoring").click();
  }
  const monitor=owner.locator("article.monitor-row").filter({hasText:"Fixture Automatic Movie"});
  const name="Fixture Automatic Movie (2024) {tmdb-1003}";
  const dir="/data/media/movies/"+name;
  const active=dir+"/"+name+".webm";
  const baseline=dir+"/"+name+fallbackExt;
  const source=r=>downloadRoot+"/"+r.title+(r===fallback?fallbackExt:".webm");
  const linked=async(path,r)=>{
    const [a,b]=await Promise.all([path,source(r)].map(p=>stat(p,{bigint:true})));
    assert.equal(a.dev,b.dev);
    assert.equal(a.ino,b.ino);
    assert.ok(r.data.equals(await readFile(path)));
  };
  await waitForTorrent(fallback);
  peer=await seed(fallback);
  if(process.argv.includes("--policy"))app=await checkPolicyDuringTransfer(app);
  peer.finish();
  for(let i=0;i<170&&!await stat(baseline).catch(()=>null);i++)await sleep(500);
  await linked(baseline,fallback);
  peer.close();
  console.log("PASS: Deluge imported "+fallbackTitle+" by hardlink");
  if(approval){
    await member.reload();
    await row(member).getByText("Imported",{exact:true}).waitFor({timeout:45000});
    await owner.reload();
    await monitor.waitFor();
    if(sourceUpgrade)await monitor.getByText(/installed in group 3/).first().waitFor();
    console.log("PASS: approval fulfilled the movie request and handed the verified fallback to Wanted");
  }
  if(process.argv.includes("--restore-fallback")){
    await button(monitor,"Search now").waitFor({timeout:85000});
    app=await restart(app);
    await owner.reload();
    await button(monitor,"Search now").waitFor({timeout:45000});
    await unlink(active);
    await button(owner,"Check files").click();
    await button(monitor,"Restore file").click();
    await button(monitor,"Confirm restore").click();
    await button(monitor,"Search now").waitFor({timeout:85000});
    await linked(baseline,fallback);
    assert.equal(fallback.fetches,1);
    assert.equal((await transfers()).length,1);
    assert.ok(await readBack(fallback)>0);
    console.log("PASS: restored missing 720p fallback from the original seeding transfer after restart");
    listings.push(movie);
    await button(monitor,"Search now").click();
  }
  await waitForTorrent(movie,120);
  assert.equal(listings.length,2);
  if(!process.argv.includes("--restore-fallback"))console.log("PASS: the first feed poll triggered an upgrade without a manual search");
  await linked(baseline,fallback);
  peer=await seed(movie);
  peer.finish();
  await button(monitor,"Versions").waitFor({timeout:85000});
  peer.close();
  await linked(active,movie);
  if(autoExtension){
    await monitor.getByText("Automatic extension changes enabled").waitFor();
    await assert.rejects(stat(baseline),{code:"ENOENT"});
  }
  const backups=(await readdir(dir)).filter(n=>n.endsWith(".previous"));
  assert.equal(backups.length,1);
  const backup=dir+"/"+backups[0];
  await linked(backup,fallback);
  console.log("PASS: 1080p replaced the fallback without modifying either seeding file");
  await button(monitor,"Versions").click();
  const versions=owner.getByRole("dialog",{name:"Previous versions"});
  if(autoExtension){
    await versions.getByRole("radio",{name:"Backup retention"}).check();
    await choose(versions.getByRole("combobox",{name:"Previous versions to keep"}),"1");
    assert.ok(await button(versions,"Save retention").isDisabled());
    await versions.getByRole("checkbox",{name:/Allow permanent deletion/}).check();
    await button(versions,"Save retention").click();
    await versions.waitFor({state:"hidden"});
    await monitor.getByText("Backup limit 1").waitFor();
    await linked(backup,fallback);
    await button(monitor,"Versions").click();
    await versions.getByText("Keep 1 previous version").waitFor();
  }
  if(sourceUpgrade)await versions.getByText(/Current.*1080p .*group 2/).waitFor();
  await versions.getByRole("radio",{name:sourceUpgrade?/1080p .*group 3/:/720p/}).check();
  await versions.getByRole("checkbox",{name:/Switch to this version/}).check();
  await button(versions,"Switch version").click();
  await button(monitor,"Resume").waitFor({timeout:35000});
  await restart(app);
  await owner.reload();
  await button(monitor,"Resume").waitFor();
  await linked(baseline,fallback);
  await linked(backup,movie);
  if(sourceUpgrade)await monitor.getByText(/installed in group 3/).first().waitFor();
  if(autoExtension)await assert.rejects(stat(active),{code:"ENOENT"});
  const jobs=await transfers();
  assert.equal(jobs.length,2);
  for(const r of listings){
    assert.equal(r.fetches,1);
    assert.equal(jobs.find(j=>j.hashString===r.hash)?.status,6);
    assert.ok(await readBack(r)>0);
  }
  console.log("PASS: rollback survived restart and Deluge served verified pieces from both versions");
}

const autoSubtitles=process.argv.includes("--auto-subtitles")?await (await import("./auto-subtitles.mjs")).automaticSubtitles():null;
async function checkLargeMovieList(app,member){
  await owner.bringToFront();
  await owner.goto("http://127.0.0.1:8080/");
  await button(owner,"Import TMDB list").click();
  const list=owner.getByRole("dialog",{name:"Import TMDB list"});
  await list.getByLabel("TMDB list ID").fill("45");
  await button(list,"Preview").click();
  await button(list,"Set up movie monitoring").click();
  await button(list,"Show more titles (50 of 1998)").waitFor();
  await button(list,"Follow future movies").click();
  const review=owner.locator("dialog").filter({has:owner.locator(".movie-selection")});
  assert.ok(await review.getByLabel("Monitor future movies daily").isChecked());
  await review.getByLabel("Min MiB",{exact:true}).fill("1");
  await review.locator('input[name="copy"]').check();
  await button(review,"Start monitoring").click();
  const follow=owner.locator(".movie-following .follow-row").filter({hasText:"Movie nights"});
  const rows=owner.locator("article.monitor-row");
  await follow.waitFor();
  app=await restart(app);
  await owner.reload();
  await follow.waitFor();
  assert.equal(await rows.count(),0);
  assert.deepEqual(await transfers(),[]);
  await writeFile("/tmp/new-list-movie","fixture",{flag:"wx"});
  await button(follow,"Check now").click();
  await follow.getByText(/1 added/).waitFor({timeout:35000});
  await waitForTorrent(movie);
  peer=await seed(movie);
  peer.finish();
  await rows.filter({hasText:"Fixture Automatic Movie"}).getByText("Imported",{exact:true}).waitFor({timeout:85000});
  assert.equal(await rows.count(),1);
  const jobs=await transfers();
  assert.equal(jobs.length,1);
  assert.equal(jobs[0].hashString,movie.hash);
  assert.equal(jobs[0].status,6);
  checkRouting(jobs);
  const original=await stat(downloadRoot+"/"+title+".webm",{bigint:true});
  const imported=await stat(libraryFile,{bigint:true});
  assert.equal(original.ino,imported.ino);
  assert.equal(original.dev,imported.dev);
  assert.ok(video.equals(await readFile(libraryFile)));
  await restart(app);
  await owner.reload();
  await follow.waitFor();
  await button(follow,"Check now").click();
  await follow.getByText(/0 added/).waitFor({timeout:35000});
  assert.equal(await rows.count(),1);
  assert.equal((await transfers()).length,1);
  assert.equal(movie.fetches,1);
  console.log("PASS: only the new movie on page 100 entered Deluge, seeded and hardlinked once across restarts and repeat refresh");
  await member.bringToFront();
  await member.reload();
  await button(member,"Details for Fixture Second Movie").click();
  await button(member,"Fixture retrospective").click();
  const picker=member.getByRole("dialog",{name:"Fixture retrospective"});
  await picker.getByText(/1101 films.*0 selected/).waitFor();
  const films=picker.locator(".films");
  assert.equal(await films.locator(".film-option").count(),50);
  await films.evaluate(node=>{node.scrollTop=node.scrollHeight;});
  await films.getByText("Retrospective film 51",{exact:true}).waitFor();
  await picker.getByLabel("Filter collection titles").fill("Retrospective film 1101");
  await button(picker,"Select shown releases").click();
  await picker.getByLabel("Filter collection titles").clear();
  await button(picker,"Request 1 movie").waitFor();
  await button(picker,"Clear selection").click();
  await button(picker,"Select released").click();
  const response=member.waitForResponse(r=>r.url().endsWith("/requests/collections/78"));
  await button(picker,"Request 1101 movies").click();
  const saved=await response;
  assert.equal(saved.status(),200);
  const receipt=await saved.json();
  assert.equal(receipt.created.length,1101);
  assert.ok(receipt.created.every(r=>r.status==="pending"));
  assert.equal((await transfers()).length,1);
  console.log("PASS: a member scrolled, filtered and requested a 1101-film collection across three catalog batches");
}

let managerFixture;
async function test(){
  if(staging)managerFixture=await (await import("./stage-wanted.mjs")).managers(partial,!!thirdGap);
  run("node",["arr-fixture.mjs"],matchDates?{CASK_FIXTURE_EPISODE_IDS:"1",...(largePack?{CASK_FIXTURE_LONG_SEASON:"1"}:{})}:process.argv.includes("--large-list")?{CASK_FIXTURE_LARGE_LIST:"1"}:(libraryEpisode||watchBatch)?{CASK_FIXTURE_LIBRARY_BATCH:"1"}:lateBatch?{CASK_FIXTURE_ORDER:"irregular",CASK_FIXTURE_REORDER:"1",CASK_FIXTURE_LATE_BATCH:"1"}:multi?{CASK_FIXTURE_MULTI:"1"}:{});
  const daemon=await setupDaemon();
  if(existingDeluge){
    await mkdir(preMovieDir,{recursive:true});
    await mkdir(prePackDir+"/"+pack.title+(nestedSeason?"/Season 02":""),{recursive:true});
    if(existingParts){
      await mkdir(preMovieDir+"/"+movie.title,{recursive:true});
      for(const file of movieFiles)await writeFile(preMovieDir+"/"+movie.title+"/"+file.name,file.bytes,{flag:"wx"});
    }else await writeFile(preMovieDir+"/"+movie.title+".webm",originalVideo,{flag:"wx"});
    for(const ep of extraFiles)await writeFile(prePackDir+"/"+pack.title+"/"+ep.name,ep.bytes,{flag:"wx"});
    for(const [i,ep] of episodes.entries()){
      // Supply the boundary piece shared with the last selected video.
      const bytes=selective&&i===3?ep.bytes.subarray(0,65536):ep.bytes;
      await writeFile(prePackDir+"/"+pack.title+"/"+ep.name,bytes,{flag:"wx"});
    }
    await observe.addExisting(movie,mapping.remote+"/"+mapping.movies);
    if(!process.argv.includes("--watch-queue"))await observe.addExisting(pack,mapping.remote+"/"+mapping.tv,selective);
  }
  if(libraryRecovery){
    await mkdir(watchedDir,{recursive:true});
    if(looseRecovery)await writeFile(watchedDir+"/Neighbor (2023).webm",video,{flag:"wx"});
    await writeFile(watchedFile,video,{flag:"wx"});
    await writeFile(watchedSubtitle,originalCaption,{flag:"wx"});
  }else if(libraryEpisode){
    await mkdir(seasonDir,{recursive:true});
    const rest=Array.from({length:11},(_,i)=>seasonDir+"/"+showName+" - S02E"+String(i+4).padStart(2,"0")+".webm");
    for(const path of [taggedEpisode,siblingFile,...rest])await writeFile(path,await readFile("/tmp/fallback.webm"),{flag:"wx"});
  }
  if(libraryUpgrade&&!libraryRecovery){
    await mkdir(libraryDir,{recursive:true});
    await writeFile(taggedMovie,await readFile("/tmp/fallback.webm"),{flag:"wx"});
    await writeFile(taggedSidecar,originalCaption,{flag:"wx"});
  }
  let app=await startCask();
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  owner=await session(browser,true);
  traceAccess(owner);
  await configure(owner,client,mapping);
  if(process.argv.includes("--rss-history")){
    const search=async()=>{
      await owner.goto("http://127.0.0.1:8080/#activity");
      await owner.reload();
      await owner.getByRole("tab",{name:"Release search",exact:true}).click();
      await owner.getByPlaceholder("Search configured indexers").fill("Fixture");
      await button(owner,"Search releases").click();
      await owner.locator("tbody tr").filter({hasText:movie.title}).waitFor();
      await owner.locator("tbody tr").filter({hasText:pack.title}).waitFor();
    };
    await search();
    assert.equal(await owner.getByText(/RSS history\. Last seen/).count(),0);
    for(const listing of householdListings)listing.rolledOff=true;
    app=await restart(app);
    await search();
    assert.equal(await owner.getByText(/RSS history\. Last seen/).count(),2);
    assert.equal(movie.fetches+pack.fetches,0);
    await owner.goto("http://127.0.0.1:8080/#automation");
    await owner.reload();
    console.log("PASS: Cask found the movie and season in retained RSS history after restart with both entries off the live feed");
  }
  const member=await session(browser,false);
  traceAccess(member,"member");
  if(trackerGoals){
    await button(owner,"Activity").click();
    await button(owner,"Seeding goals").click();
    const editor=owner.getByRole("dialog",{name:"Deluge seeding goals"});
    await button(editor,"Add tracker").click();
    await editor.getByLabel("Tracker origin").fill("https://127.0.0.1:8443");
    await editor.getByLabel("Seed hours").fill("24");
    await editor.getByLabel("Share ratio").fill("0.001");
    const protect=editor.getByLabel(/Keep new matching private torrents/);
    assert.equal(await protect.isChecked(),false);
    await protect.check();
    const saved=owner.waitForResponse(r=>r.url().endsWith("/seeding-goals")&&r.request().method()==="PUT");
    await button(editor,"Save goals").click();
    const result=await saved;
    assert.equal(result.status(),200);
    for(const page of [owner,member]){
      const {token}=await (await page.request.get("http://127.0.0.1:8080/api/auth/token")).json();
      const headers={Authorization:"Bearer "+token,"If-Match":'"rev-0"'};
      if(page===member)assert.equal((await page.request.get(result.url(),{headers})).status(),403);
      assert.equal((await page.request.put(result.url(),{headers,data:{goals:[]}})).status(),page===member?403:412);
    }
    await owner.goto("http://127.0.0.1:8080/#automation");
    await owner.reload();
  }
  if(process.argv.includes("--large-list"))return checkLargeMovieList(app,member);
  if(staging)return (await import("./stage-wanted.mjs")).stageWanted({app,owner,member,fixture:managerFixture,chooseFile:chooseEpisode?chooseTorrentVideo:null,gap:partial?replacement:null,thirdGap,futureGap,movie,pack,transfers,waitForTorrent});
  if(process.argv.includes("--reporting"))return checkReporting(app,member);
  if(process.argv.includes("--request-import"))return checkRequestedDelugeImports(app,member);
  if(existingDeluge)return checkExistingDeluge(app,member);
  if(libraryRecovery)return checkLibraryRecovery(app);
  if(libraryEpisode)return checkLibraryEpisode(app,member);
  if(libraryUpgrade)return checkLibraryUpgrade(app,member);
  if(fallback)return checkMovieUpgrade(app,member);
  if(bad)return checkSkips(app,member);
  if(series)return checkPack(app,member,daemon);
  await request(owner,member);
  assert.equal(movie.fetches,0);
  assert.deepEqual(await transfers(),[]);
  await button(row(owner),"Approve").click();
  const job=await waitForTorrent(movie);
  if(proxy)app=await reviewTorrent(app,member);
  assert.equal(job.percentDone,0);
  const checkLabel=client==="deluge"&&!movie.magnet&&!privateMode&&!proxy;
  if(checkLabel)await observe.label(movie.hash);
  if(mapping)assert.equal(job.downloadDir.replace(/\/$/,""),"/data/torrents");
  const expectedFetches=deriveHash?3:movie.magnet?0:1;
  assert.equal(movie.fetches,expectedFetches);
  console.log("PASS: "+client+" accepted the verified movie torrent after approval");
  peer=await seed(movie);
  await row(owner).getByText(/Download progress .* (4[5-9]|50)%/).waitFor({timeout:85000});
  const name="Fixture Automatic Movie (2024) {tmdb-1003}";
  const target="/data/media/movies/"+name+"/"+name+".webm";
  await assert.rejects(stat(target),{code:"ENOENT"});
  app=await restart(app,row(owner),member);
  await owner.reload();
  await row(owner).getByText(/Download progress .* (4[5-9]|50)%/).waitFor({timeout:85000});
  console.log("PASS: Cask restarted with an incomplete movie and retained progress");
  if(movie.magnet){
    // BEP 9 can repeat the same metadata block request on reconnect.
    // Require the peer to supply it before restart and count payload bytes below.
    assert.ok(movie.metadataRequests>0);
    const before=await waitForTorrent(movie);
    assert.equal(before.addedDate,job.addedDate);
    assert.ok(before.percentDone>0&&before.percentDone<1);
    peer.close();
    await observe.restart();
    const after=await waitForTorrent(movie);
    assert.equal(after.addedDate,before.addedDate);
    assert.equal(after.leftUntilDone,before.leftUntilDone);
    assert.equal((await transfers()).length,1);
    peer=await seed(movie);
    console.log("PASS: Deluge restored the same partially downloaded magnet after a daemon restart");
  }
  peer.finish();
  if(lockedZIP){
    await row(owner).getByText(/Could not unlock or verify the archive/).waitFor({timeout:85000});
    await assert.rejects(stat(target),{code:"ENOENT"});
    await checkArchive(downloadRoot+"/"+title+".zip",movie);
    const folder="/config/discovery/archive-passwords";
    await mkdir(folder,{recursive:true,mode:0o700});
    await writeFile(folder+"/"+movie.hash,"fixture\n",{mode:0o600,flag:"wx"});
    await button(row(owner),"Retry import").click();
    await button(owner.getByRole("dialog",{name:"Import movie"}),"Queue import").click();
    console.log("PASS: missing ZIP password preserved the archive and allowed retry of the same Deluge transfer");
  }
  if(chooseVideo||movieSet)await chooseTorrentVideo(member,movie,row(owner));
  await member.bringToFront();
  await member.reload();
  await row(member).getByText("Imported",{exact:true}).waitFor({timeout:85000});
  const jobs=await transfers();
  assert.equal(jobs.length,1);
  const [done]=jobs;
  assert.equal(done.hashString,movie.hash);
  if(popularHD){
    assert.equal(popularHD.fetches,0);
    await row(member).getByText("4K (2160p)",{exact:true}).waitFor();
    console.log("PASS: household 4K denial, individual grant, approval, restart and 2160p delivery over preferred 1080p");
  }
  assert.equal(done.status,6);
  assert.equal(done.leftUntilDone,0);
  assert.equal(done.downloadedEver,movie.data.length);
  assert.equal(movie.bytesSent,movie.data.length);
  assert.equal(movie.fetches,expectedFetches);
  if(movie.magnet){
    assert.equal(done.addedDate,job.addedDate);
    console.log("PASS: Deluge obtained the magnet metadata from the local peer without fetching a torrent file");
  }
  checkRouting(jobs);
  const source=downloadRoot+"/"+(extras?title+"/":"")+title+(volumes?"/film.part01.rar":archive?".zip":".webm");
  if(extras){
    for(const file of movieFiles){
      assert.ok((await readFile(downloadRoot+"/"+title+"/"+file.name)).equals(file.bytes));
    }
    if(movieSet){
      const dir="/data/media/movies/"+name;
      if(convertDiscs){
        app=await checkConvertedDiscs(app,member,dir);
      }else{
        const parts=[1,2].map(n=>name+" - Disc "+n+" of 2.webm");
        assert.deepEqual((await readdir(dir)).sort(),parts);
        for(const [i,part] of parts.entries()){
          const original=await stat(downloadRoot+"/"+title+"/"+title+".CD"+(i+1)+".webm",{bigint:true});
          const installed=await stat(dir+"/"+part,{bigint:true});
          assert.ok(original.ino===installed.ino && original.dev===installed.dev);
        }
        app=await restart(app,row(owner),member);
        await repairMovieDiscs(app,member,row(owner));
      }
      await member.reload();
      await row(member).getByText("Imported",{exact:true}).waitFor();
      const {token}=await (await member.request.get("http://127.0.0.1:8080/api/auth/token")).json();
      const response=await member.request.get("http://127.0.0.1:8080/api/v1/playback/titles/movie-1003",{headers:{Authorization:"Bearer "+token}});
      assert.equal(response.status(),200);
      const {tracks}=await response.json();
      assert.deepEqual(tracks.map(x=>x.movie_part),[1,2]);
      assert.equal(tracks[0].next_part_id,tracks[1].id);
      console.log(convertDiscs?"PASS: converted and repaired an approved movie set in order while preserving Deluge seeding":"PASS: one approved set, ordered movie parts after restart, both hardlinked and the original torrent seeding");
      return;
    }
    assert.deepEqual(await readdir("/data/media/movies/"+name),[name+".webm"]);
    console.log("PASS: Deluge kept the sample and trailer while Cask imported only the feature");
  }
  const a=await stat(source,{bigint:true}),b=await stat(target,{bigint:true});
  assert.equal(a.ino===b.ino&&a.dev===b.dev,!archive);
  assert.ok(video.equals(await readFile(target)));
  if(checkLabel){
    await owner.bringToFront();
    await owner.reload();
    const folder="/data/media/movies/"+name;
    await rename(folder,"/data/saved-deluge-movie");
    await button(row(owner),"Check movie file").click();
    const review=owner.getByRole("dialog",{name:"Movie file check"});
    await button(review,"Recreate movie folder").click();
    await button(review,"Restore movie").waitFor();
    assert.deepEqual(await readdir(folder),[]);
    await button(review,"Restore movie").click();
    await review.waitFor({state:"hidden"});
    await member.bringToFront();
    await member.reload();
    await row(member).getByText("Imported",{exact:true}).waitFor({timeout:85000});
    const restored=await stat(target,{bigint:true});
    assert.equal(restored.ino===a.ino&&restored.dev===a.dev,!archive);
    if(archive){
      await checkArchive(source,movie);
      assert.ok(video.equals(await readFile(target)));
    }
    assert.deepEqual((await transfers()).map(j=>j.hashString),[movie.hash]);
    assert.equal(movie.fetches,expectedFetches);
    console.log("PASS: restored the movie from the same Deluge job after losing its title folder");
  }
  await playback(member);
  console.log("PASS: the member played and resumed the imported movie while "+client+" kept seeding");
  peer.close();
  const sent=await readBack(movie);
  let [seeding]=await transfers();
  for(let i=0;i<40&&seeding.uploadedEver<sent;i++){
    await sleep(250);
    [seeding]=await transfers();
  }
  // Transmission 3 includes the four 13-byte piece message headers in
  // uploadedEver. The peer verifies the payload separately, byte for byte.
  assert.ok(seeding.uploadedEver>=sent);
  assert.ok(seeding.uploadRatio>0);
  await owner.bringToFront();
  if(client==="transmission"){
    // Set labels only on this test's disposable daemon, outside Cask.
    const changed=await fetch("http://127.0.0.1:9091/transmission/rpc",{
      method:"POST",signal:AbortSignal.timeout(3000),
      headers:{"X-Transmission-Session-Id":sid,Authorization:"Basic "+Buffer.from("fixture:fixture").toString("base64")},
      body:JSON.stringify({method:"torrent-set",arguments:{ids:[movie.hash],labels:["archive","household"]}}),
    });
    assert.equal((await changed.json()).result,"success");
  }
  if(checkLabel)await observe.populate();
  await button(owner,"Activity").click();
  if(checkLabel){
    const pages=owner.getByRole("navigation",{name:"Transfer pages"});
    await pages.getByText("1 to 50 of 102 transfers").waitFor();
    await button(pages,"Next").click();
    await pages.getByText("51 to 100 of 102 transfers").waitFor();
    await button(pages,"Next").click();
    await pages.getByText("101 to 102 of 102 transfers").waitFor();
    await owner.getByText("Label household",{exact:true}).waitFor();
    assert.ok(await button(pages,"Next").isDisabled());
    await button(pages,"Previous").click();
    await pages.getByText("51 to 100 of 102 transfers").waitFor();
    await owner.getByLabel("Filter transfers").fill("household");
    await button(owner,"Filter").click();
    await pages.getByText("1 to 1 of 1 transfer",{exact:true}).waitFor();
    console.log("PASS: real Deluge activity reached the imported movie behind 101 other jobs");
  }
  if(protectSeeding||inheritRatio){
    const threshold=await observe.verifyRatioDefaults();
    assert.equal(seeding.stopAtRatio,!protectSeeding);
    assert.equal(seeding.removeAtRatio,!protectSeeding);
    if(protectSeeding){
      // The real peer received enough bytes to cross the daemon's removal threshold.
      assert.ok(seeding.uploadRatio>threshold);
      await sleep(6000);
      assert.equal((await transfers()).find(j=>j.hashString===movie.hash)?.status,6);
    }
    assert.ok(seeding.seedSeconds>0);
    await owner.getByText(/^Seeded [0-9]+h/).waitFor();
    await owner.getByText(protectSeeding?"No ratio stop":"Remove at ratio 10",{exact:true}).waitFor();
    console.log("PASS: Deluge confirmed the per-torrent ratio settings with daemon defaults intact");
  }
  await owner.getByText("Ratio "+seeding.uploadRatio.toFixed(2),{exact:true}).waitFor();
  if(client==="transmission"){
    await owner.getByLabel("Filter transfers").fill("household archive");
    await button(owner,"Filter").click();
    await owner.locator("table").getByText(/Label .*household/).waitFor();
    const history=owner.locator("details").filter({hasText:"Torrent history"});
    await history.locator("summary").click();
    await history.getByText(/Label .*archive/).first().waitFor();
    console.log("PASS: filtered Transmission labels in Activity and observed history");
  }
  await owner.getByText("Uploaded "+(seeding.uploadedEver/1000).toFixed(1)+" KB",{exact:true}).waitFor();
  await owner.getByText(/^Up .*\/s$/).waitFor();
  assert.ok(await owner.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  if(cross)await checkCrossSeed(app,member,source,a.ino);
  if(checkLabel){
    await owner.getByText("Label household",{exact:true}).waitFor();
    const transferID=await owner.getByText(/^ID [0-9a-f]{12}$/).innerText();
    const field=owner.getByLabel("Filter transfers");
    const apply=async query=>{
      await field.fill(query);
      await button(owner,"Filter").click();
    };
    await apply("unmatched");
    await owner.getByText("No matching transfers.").waitFor();
    await apply("HOUSEHOLD seeding "+transferID.slice(3));
    const history=owner.locator("details").filter({hasText:"Torrent history"});
    await history.locator("summary").click();
    await history.getByText(" / Share ratio "+seeding.uploadRatio.toFixed(2),{exact:true}).first().waitFor();
    await history.locator("summary").click();
    await owner.getByText(transferID,{exact:true}).waitFor();
    await owner.getByText("Label household",{exact:true}).waitFor();
    assert.ok(await owner.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
    assert.equal(await row(member).getByRole("link",{name:"View transfer"}).count(),0);
    await button(owner,"Requests").click();
    const link=row(owner).getByRole("link",{name:"View transfer"});
    assert.match(await link.getAttribute("href"),/^#activity\/[a-f0-9]{64}$/);
    await link.click();
    await owner.getByText(transferID,{exact:true}).waitFor();
    await owner.reload();
    await owner.getByText(transferID,{exact:true}).waitFor();
    await button(owner,"Clear").click();
    await owner.getByText("1 to 50 of 102 transfers").waitFor();
    if(inheritRatio){
      await button(owner,"Show ratio removals").click();
      await owner.getByText("1 to 50 of 102 transfers").waitFor();
      await owner.getByText("Remove at ratio 10",{exact:true}).first().waitFor();
    }
    console.log("PASS: Requests opened exactly the confirmed Deluge job across reload and Clear restored the queue");
    console.log("PASS: mobile Activity filtered a real Deluge label, seeding status and opaque transfer ID");
  }
  if(trackerGoals){
    const table=owner.locator("table");
    await table.getByText("Seeding goal pending",{exact:true}).waitFor();
    await button(owner,"Seeding goals").click();
    const editor=owner.getByRole("dialog",{name:"Deluge seeding goals"});
    const hours=editor.getByLabel("Seed hours");
    await hours.waitFor();
    assert.equal(await hours.inputValue(),"24");
    await hours.fill("0");
    await editor.getByLabel(/Keep new matching private torrents/).uncheck();
    await button(editor,"Save goals").click();
    await table.getByText("Seeding goal met",{exact:true}).waitFor();
    const field=owner.getByLabel("Filter transfers");
    await field.fill("goal:pending");
    await button(owner,"Filter").click();
    await owner.getByText("No matching transfers.").waitFor();
    const history=owner.locator("details").filter({hasText:"Torrent history"});
    await history.locator("summary").click();
    await history.getByText("Seeding goal pending",{exact:true}).first().waitFor();
    assert.equal((await transfers())[0].stopAtRatio,false);
    assert.ok(await owner.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
    console.log("PASS: tracker goal protected a new private torrent, survived restart, refreshed progress and retained history without changing the existing job");
  }
  console.log("PASS: "+client+" served a verified piece after import and mobile Activity showed its upload and share ratio");
}
try{
  await test();
  if(tracker)tracker.verify(trackerReleases);
  if(proxy)assert.equal(acceptedAdds,failedPack?2:1);
  interruption?.verify();
}catch(error){
  console.error("Recent access checks",accessTrace);
  const release=pack??movie;
  console.error("Fixture counts",release.fetches,release.bytesSent,await transfers().catch(()=>null));
  if(owner)console.error(await row(owner).locator(".fulfillment-state").allTextContents());
  if(owner&&pack)console.error(await owner.locator("article.monitor-row small").allTextContents());
  throw error;
}finally{
  peer?.close();
  managerFixture?.server.close();
  otherTracker?.close();
  tracker?.close();
  autoSubtitles?.close();
  server.close();
  alternate?.close();
  interruption?.close();
  if(proxy)proxy.close();
  irc?.close();
  shutdown();
  await browser?.close();
}

async function checkCrossSeed(app,member,source,inode){
  const base="http://127.0.0.1:8080";
  const endpoint=base+"/api/v1/acquisition/cross-seeds";
  const headers=async page=>({Authorization:"Bearer "+(await (await page.request.get(base+"/api/auth/token")).json()).token});
  assert.equal((await member.request.get(endpoint,{headers:await headers(member)})).status(),403);
  await button(owner,"Cross-seed").click();
  const dialog=owner.getByRole("dialog",{name:"Cross-seed with Deluge"});
  await choose(dialog.getByLabel("Private source"),{label:"Local indexer"});
  await button(dialog,"Find matches").click();
  await dialog.getByText(/different tracker. Check Deluge/).waitFor();
  await choose(dialog.getByLabel("Private source"),{label:"Second tracker"});
  const select=async query=>{
    await dialog.getByLabel("Release search").fill(query);
    await button(dialog,"Find matches").click();
    await button(dialog,"Verify and seed").waitFor();
    assert.ok(await dialog.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  };
  await select("Changed");
  await button(dialog,"Verify and seed").click();
  await dialog.getByText(/Piece verification failed/).waitFor();
  assert.deepEqual(await readdir("/data/seeds"),[]);
  assert.equal((await transfers()).length,1);
  await select("Second");
  await new Promise(resolve=>alternate.close(resolve));
  await button(dialog,"Verify and seed").click();
  await dialog.getByRole("alert").waitFor();
  assert.deepEqual(await readdir("/data/seeds"),[]);
  assert.equal((await transfers()).length,1);
  await once(alternate.listen(8122,listen),"listening");
  await select("Second");
  const sent=owner.waitForRequest(r=>r.url()===endpoint&&r.method()==="POST");
  await button(dialog,"Verify and seed").click();
  const data=(await sent).postDataJSON();
  const wire=JSON.stringify(data);
  assert.ok(!wire.includes(second.hash)&&!wire.includes("passkey")&&!wire.includes("fixture-key"));
  assert.equal((await member.request.post(endpoint,{headers:await headers(member),data})).status(),403);
  await dialog.getByText(/Verified all pieces/).waitFor();
  const dirs=await readdir("/data/seeds");
  assert.equal(dirs.length,1);
  const copy="/data/seeds/"+dirs[0]+"/"+crossName+"/"+title+".webm";
  assert.notEqual((await stat(copy,{bigint:true})).ino,inode);
  assert.ok((await readFile(copy)).equals(video));
  for(let i=0;i<60;i++){
    const rows=await transfers();
    if(rows.length===2&&rows.every(j=>j.status===6))break;
    await sleep(500);
  }
  assert.equal((await transfers()).filter(j=>j.status===6).length,2);
  assert.ok(await readBack(second)>0);
  otherTracker.verify([second]);
  await button(dialog,"Close editor").click();
  await restart(app);
  await owner.reload();
  // A cold gateway may still be loading signing keys when the page loads.
  // Wait for verified owner access before replaying the original submission.
  await button(owner,"Cross-seeding jobs").waitFor({timeout:30000});
  const retry=await owner.request.post(endpoint,{headers:await headers(owner),data});
  assert.equal(retry.status(),200);
  assert.equal((await retry.json()).id,dirs[0]);
  await button(owner,"Cross-seeding jobs").click();
  await owner.getByText(/Verified all pieces/).waitFor();
  const search=await owner.request.post(endpoint+"/search",{headers:await headers(owner),data:data.search});
  const results=await search.json();
  assert.equal(results.duplicates,1);
  assert.deepEqual(results.items,[]);
  assert.equal((await transfers()).length,2);
  assert.deepEqual(await readdir("/data/seeds"),dirs);
  assert.equal((await stat(source,{bigint:true})).ino,inode);
  assert.ok(await readBack(movie)>0);
  console.log("PASS: separate Deluge seeds served both swarms, rejected a corrupt copy and suppressed a duplicate across restart");
}
