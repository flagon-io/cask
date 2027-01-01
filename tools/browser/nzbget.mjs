import assert from "node:assert/strict";
import {mkdir,writeFile,readFile,readdir,stat,unlink,rmdir,rename} from "node:fs/promises";
import {writeFileSync} from "node:fs";
import {chromium} from "playwright";
import {mixedSources,video,run,startCask,button,row,session,configure,request,restart,playback,shutdown} from "./transfer-setup.mjs";
import {release,mappedTitle,dailyTitle,doubleTitle,seasonTitle,firstTitle,episodeName,serveNews} from "./nntp.mjs";
import {choose} from "./select.mjs";
import {setTimeout as sleep} from "node:timers/promises";
import {createServer} from "node:http";
import {once} from "node:events";

const subtitles=process.argv.includes("--subtitles")?
  await (await import("./subtitle-provider.mjs")).subtitleProvider():null;
const household=subtitles?await (await import("./household.mjs")).household(video):null;
const regional=process.argv.includes("--regional");
const continuing=process.argv.includes("--continue-series");
const linkedDir="/data/media/tv/Fixture Discovery Series (2024)/Season 02";
const linkedFile=linkedDir+"/Fixture Discovery Series - S02E01.webm";
const linked=process.argv.includes("--linked-series");
const linkedCuts=process.argv.includes("--linked-cuts");
const looseMovie=process.argv.includes("--loose-movie");
const changeExtension=process.argv.includes("--change-extension");
const baseline=changeExtension?"/tmp/fallback.mkv":"/tmp/fallback.webm";
const neighbor="Fixture Automatic Sequel (2024).webm";
const series=process.argv.includes("--series");
const partial=process.argv.includes("--partial");
const reordered=process.argv.includes("--reordered");
const listed=process.argv.includes("--listed");
const multi=listed||process.argv.includes("--multi");
const gaps=process.argv.includes("--gaps");
const absolute=process.argv.includes("--absolute");
const automatic=process.argv.includes("--automatic");
let postpone=false;
const fixture=await serveNews(video,series,automatic,()=>{
  if(postpone){
    // Change the provider listing after the date check, before the
    // automatic preview returns for the movie or season pack.
    writeFileSync("/tmp/postponed","fixture");
    postpone=false;
  }
});
// Hold NZBGet's second successful append response across SIGTERM. The
// operator can still inspect the real queue directly on the private port.
const daily=process.argv.includes("--daily");
const named=process.argv.includes("--named");
const numbered=process.argv.includes("--numbered-day");
const manual=process.argv.includes("--manual-parts");
const irregular=process.argv.includes("--irregular");
const interrupt=series&&!linked&&!automatic&&!daily&&!irregular;
const rpcPort=interrupt?6790:6789;
const rpcURL="http://127.0.0.1:"+rpcPort+"/jsonrpc";
const accepted=Promise.withResolvers();
const resume=Promise.withResolvers();
let submissions=0;
const relay=createServer(async(req,res)=>{
  try{
    assert.equal(req.url,"/jsonrpc");
    const chunks=[];
    for await(const chunk of req)chunks.push(chunk);
    const body=Buffer.concat(chunks);
    // NZBGet can request all articles before its append response reaches
    // this relay. Count submissions when forwarded, including duplicates.
    const submission=JSON.parse(body).method==="append" ? ++submissions : 0;
    const upstream=await fetch(rpcURL,{method:"POST",body,signal:AbortSignal.timeout(5000),
      headers:{Authorization:req.headers.authorization,"Content-Type":"application/json"}});
    const data=await upstream.text();
    if(submission===2){
      accepted.resolve(JSON.parse(data).result);
      await resume.promise;
    }
    res.writeHead(upstream.status,{"Content-Type":"application/json"}).end(data);
  }catch{res.destroy();}
});
// Only this isolated operator fixture controls the client. Cask gets no
// pause/resume action and must keep following the original job.
async function clientRPC(method,params=[]){
  const res=await fetch(rpcURL,{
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
  if(interrupt)await once(relay.listen(6789,"127.0.0.1"),"listening");
  run("node",["arr-fixture.mjs"],{
    ...(reordered?{CASK_FIXTURE_REORDER:"1"}:{}),
    ...(multi?{CASK_FIXTURE_MULTI:listed?"list":"1"}:{}),
    ...(irregular||gaps?{CASK_FIXTURE_ORDER:"irregular"}:absolute&&!partial?{CASK_FIXTURE_ORDER:"1"}:{}),
    ...(daily?{CASK_FIXTURE_DAILY:manual||numbered?"manual":named?"named":"1"}:{}),
    ...(continuing?{CASK_FIXTURE_CONTINUING:"1"}:{}),
    ...(regional?{CASK_FIXTURE_REGIONAL:"1"}:{}),
    ...(interrupt?{CASK_FIXTURE_POSTPONE:"1"}:{}),
  });
  run("nzbget",["-n","-s",...[
    "MainDir=/tmp/nzbget","DestDir=/data/usenet/complete","InterDir=/tmp/inter",
    "TempDir=/tmp/tmp","QueueDir=/tmp/queue","NzbDir=/tmp/nzb",
    "ControlIP=127.0.0.1","ControlPort="+rpcPort,"ControlUsername=fixture","ControlPassword=fixture",
    "Server1.Host=127.0.0.1","Server1.Port=8119","Server1.Connections=1",
    "Server1.JoinGroup=no","Server1.Encryption=no","ArticleTimeout=150",
    "ConfigTemplate=/etc/nzbget.conf",
    "Unpack=no","ParCheck=manual","DiskSpace=0","OutputMode=log",
    ...(automatic?["HealthCheck=none","ArticleRetries=1"]:[]),
  ].flatMap(opt=>["-o",opt])]);
  if(linked){
    await mkdir(linkedDir,{recursive:true});
    await writeFile(linkedFile,await readFile("/tmp/fallback.webm"),{flag:"wx"});
  }
  if(process.argv.includes("--linked-movie")){
    const movie="Fixture Automatic Movie (2024)";
    const dir=looseMovie?"/data/media/movies":"/data/media/movies/"+movie;
    await mkdir(dir,{recursive:true});
    if(looseMovie)await writeFile(dir+"/"+neighbor,await readFile("/tmp/fallback.webm"),{flag:"wx"});
    for(const suffix of linkedCuts?[" {edition-Extended}"," {edition-Theatrical}"]:[""]){
      await writeFile(dir+"/"+movie+suffix+(changeExtension?".mkv":".webm"),await readFile(baseline),{flag:"wx"});
    }
  }
  const app=await startCask();
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  owner=await session(browser,true);
  await configure(owner,"nzbget");
  console.log("Configured local Newznab, opt-in NZBGet and automatic movie imports");
  const member=await session(browser,false);
  if(linked)await checkLinkedUpgrade(app);
  else if(process.argv.includes("--upgrade"))await checkUpgrade(app);
  else if(process.argv.includes("--movie-follow"))await checkMovieFollow(app,member);
  else if(process.argv.includes("--collections"))await checkCollections(app,member);
  else if(continuing)await checkContinuing(app);
  else if(series)await checkSeason(app,member);
  else await checkMovie(app,member);
}catch(error){
  console.error("Fixture counts",fixture.stats);
  if(series||process.argv.includes("--upgrade")){
    console.error("History statuses",(await clientRPC("history",[false])).map(j=>j.Status));
    if(owner)console.error(await owner.locator("article.monitor-row").allTextContents());
  }
  if(owner)console.error(await row(owner).locator(".fulfillment-state").allTextContents());
  throw error;
}finally{
  resume.resolve();
  if(interrupt){relay.close();relay.closeAllConnections();}
  household?.close();
  subtitles?.close();
  shutdown();
  fixture.close();
  await browser?.close();
}

async function checkLinkedUpgrade(app){
  await owner.bringToFront();
  await owner.goto("http://127.0.0.1:8080/");
  await button(owner,"Library").click();
  await button(owner,"Match local titles").click();
  const panel=owner.locator(".match-panel");
  await panel.getByRole("button",{name:/Fixture Discovery Series/}).click();
  await panel.getByLabel("Search TMDB by title or #ID").fill("#2000");
  await panel.getByText("TMDB 2000",{exact:true}).click();
  await button(panel,"Review (1)").click();
  await button(panel,"Save changes").click();
  await panel.getByText("1 title updated.").waitFor();
  await button(panel,"Done").click();
  console.log("PASS: linked an untagged series without granting replacement rights");
  await button(owner,"Discover").click();
  await button(owner,"Series").click();
  await button(owner,"Details for Fixture Discovery Series").click();
  await button(owner,"Monitor series").click();
  const dialog=owner.getByRole("dialog");
  await button(dialog,"Select episodes").click();
  await choose(dialog.getByLabel("Season",{exact:true}),"2");
  await dialog.getByRole("checkbox",{name:/Return/}).check();
  await dialog.getByLabel("Hardlink completed videos into the library").check();
  await dialog.getByLabel("Min MiB",{exact:true}).fill("1");
  await button(dialog,"Start monitoring").click();
  const episode=owner.locator("article.monitor-row").filter({hasText:"S02E01"});
  await button(episode,"Upgrade file").click({timeout:75000});
  await dialog.getByText(/stay linked in Library/).waitFor();
  await choose(dialog.getByRole("combobox",{name:"Upgrade to"}),"1080p");
  assert.equal(fixture.stats.fetches,0);
  const original=await stat(linkedFile,{bigint:true});
  await dialog.getByLabel(/Let Cask manage and replace/).check();
  fixture.release();
  await button(dialog,"Start upgrades").click();
  await button(episode,"Versions").waitFor({timeout:75000});
  assert.ok(video.equals(await readFile(linkedFile)));
  assert.equal(fixture.stats.fetches,1);
  app=await restart(app);
  await owner.reload();
  await button(episode,"Versions").click();
  await dialog.getByRole("radio",{name:/720p/}).check();
  await dialog.getByLabel(/Switch to this version/).check();
  await button(dialog,"Switch version").click();
  await button(episode,"Resume").waitFor({timeout:35000});
  assert.equal((await stat(linkedFile,{bigint:true})).ino,original.ino);
  assert.deepEqual(await readdir("/data/media/tv"),["Fixture Discovery Series (2024)"]);
  console.log("PASS: linked episode upgraded in place and restored the original after restart");

  await button(owner,"Discover").click();
  await button(owner,"Series").click();
  await button(owner,"Details for Fixture Discovery Series").click();
  await button(owner,"Monitor series").click();
  await button(dialog,"Select episodes").click();
  await choose(dialog.getByLabel("Season",{exact:true}),"2");
  await dialog.getByRole("checkbox",{name:/Departure/}).check();
  await dialog.getByLabel("Hardlink completed videos into the library").check();
  await dialog.getByLabel("Min MiB",{exact:true}).fill("1");
  const useLinked=dialog.getByLabel("Import into the linked series folder");
  assert.equal(await useLinked.isChecked(),false);
  await useLinked.check();
  await button(dialog,"Preview library names").click();
  await dialog.getByText("tv/Fixture Discovery Series (2024)/Season 02/",{exact:true}).waitFor();
  await dialog.getByText("Fixture Discovery Series - S02E02.mkv",{exact:true}).waitFor();
  await button(dialog,"Start monitoring").click();
  const added=owner.locator("article.monitor-row").filter({hasText:"S02E02"});
  await added.getByText("Imported",{exact:true}).waitFor({timeout:75000});
  const second=linkedDir+"/Fixture Discovery Series - S02E02.webm";
  assert.ok(video.equals(await readFile(second)));
  assert.ok((await stat(second)).nlink>=2);
  assert.equal((await stat(linkedFile,{bigint:true})).ino,original.ino);
  assert.deepEqual(await readdir("/data/media/tv"),["Fixture Discovery Series (2024)"]);
  await restart(app);
  await owner.reload();
  await added.getByText(/Linked folder/).waitFor();
  assert.equal(fixture.stats.fetches,2);
  console.log("PASS: opt-in episode import kept both episodes in the linked folder through restart");
  await button(owner,"Library").click();
  await button(owner,"Match local titles").click();
  await button(panel,"Linked").click();
  await panel.getByRole("button",{name:/Fixture Discovery Series/}).click();
  await button(panel,"Remove match").click();
  await button(panel,"Review (1)").click();
  await button(panel,"Save changes").click();
  await panel.getByText("1 title updated.").waitFor();
  await button(panel,"Done").click();
  await owner.evaluate(()=>history.replaceState(null,"","#wanted"));
  await owner.reload();
  await button(episode,"Versions").click();
  await dialog.getByText(/Cannot verify the linked series folder/).waitFor();
  assert.equal((await stat(linkedFile,{bigint:true})).ino,original.ino);
  assert.equal(fixture.stats.fetches,2);
  console.log("PASS: unlinking the series blocked further switches and retained the original episode");
}

async function checkUpgrade(app){
  const linkedMovie=process.argv.includes("--linked-movie");
  const title=linkedMovie?"Fixture Automatic Movie (2024)":"Fixture Automatic Movie (2024) {tmdb-1003}";
  const dir=looseMovie?"/data/media/movies":"/data/media/movies/"+title;
  const original=await readFile(baseline);
  const sibling=looseMovie?neighbor:title+" {edition-Theatrical}.webm";
  const untouched=linkedCuts||looseMovie?await stat(dir+"/"+sibling,{bigint:true}):null;
  if(linkedMovie){
    await owner.bringToFront();
    await owner.goto("http://127.0.0.1:8080/");
    await button(owner,"Library").click();
    await button(owner,"Match local titles").click();
    const panel=owner.locator(".match-panel");
    await panel.getByRole("button",{name:/Fixture Automatic Movie/}).click();
    await panel.getByLabel("Search TMDB by title or #ID").fill("#1003");
    await panel.getByText("TMDB 1003",{exact:true}).click();
    await button(panel,"Review (1)").click();
    if(linkedCuts)await panel.getByText(/Extended, Theatrical|Theatrical, Extended/).waitFor();
    await button(panel,"Save changes").click();
    await panel.getByText("1 title updated.").waitFor();
    await button(panel,"Done").click();
    await button(owner,"Discover").click();
  }
  await owner.bringToFront();
  await owner.goto("http://127.0.0.1:8080/");
  await button(owner,"Details for Fixture Automatic Movie").first().click();
  await button(owner,"Monitor movie").click();
  const dialog=owner.getByRole("dialog");
  await dialog.getByLabel("Hardlink completed videos into the library").check();
  await dialog.getByLabel("Min MiB",{exact:true}).fill("1");
  const adopt=process.argv.includes("--adopt");
  if(linkedCuts)await choose(dialog.getByLabel("Movie edition",{exact:true}),"extended");
  const filename=(adopt?"Fixture Automatic Movie (2024)":title)+(linkedCuts?" {edition-Extended}":"")+(changeExtension?".mkv":".webm");
  let active=dir+"/"+filename;
  const backups=async()=> (await readdir(dir)).filter(n=>n.endsWith(".previous"));
  if(adopt&&!linkedMovie){
    await mkdir(dir,{recursive:true});
    await writeFile(active,original,{flag:"wx"});
  }else if(!adopt){
    await dialog.getByLabel(/Automatically upgrade/).check();
    await choose(dialog.getByRole("combobox",{name:"Fallback",exact:true}),"720p");
  }
  fixture.release();
  await button(dialog,"Start monitoring").click();
  const movie=owner.locator("article.monitor-row").filter({hasText:"Fixture Automatic Movie"});
  let initial;
  if(adopt){
    initial=await stat(active,{bigint:true});
    await button(movie,"Upgrade file").click({timeout:75000});
    const review=owner.getByRole("dialog",{name:"Upgrade local file"});
    await review.getByText(filename,{exact:true}).waitFor();
    if(linkedMovie)await review.getByText(/stay linked in Library/).waitFor();
    if(looseMovie)await review.getByText(/directly in the movies root/).waitFor();
    await review.getByText("{title} ({year})",{exact:true}).waitFor();
    await choose(review.getByRole("combobox",{name:"Upgrade to"}),"1080p");
    assert.ok(await button(review,"Start upgrades").isDisabled());
    assert.equal(fixture.stats.fetches,0);
    await review.getByLabel(/Let Cask manage and replace/).check();
    await button(review,"Start upgrades").click();
  }else{
    await button(movie,"Search now").waitFor({timeout:75000});
    assert.ok(original.equals(await readFile(active)));
    initial=await stat(active,{bigint:true});
    assert.ok(initial.nlink>=2n);
    await button(movie,"Search now").click();
    const rejected=movie.getByText(/no recognized non-commentary audio track/);
    await rejected.waitFor({timeout:75000});
    assert.deepEqual(await backups(),[]);
    assert.equal((await stat(active,{bigint:true})).ino,initial.ino);
    app=await restart(app);
    await owner.reload();
    await rejected.waitFor();
    assert.equal(fixture.stats.fetches,2);
    console.log("PASS: a silent 1080p upgrade left the 720p hardlink intact through restart");
    await button(movie,"Skip release").click();
    await button(movie,"Search for another").click();
  }
  if(changeExtension){
    await button(movie,"Review extension change").waitFor({timeout:75000});
    assert.deepEqual(await backups(),[]);
    assert.ok(original.equals(await readFile(active)));
    app=await restart(app);
    await owner.reload();
    await button(movie,"Review extension change").click();
    await button(movie,"Confirm extension change").click();
    active=active.replace(/\.mkv$/,".webm");
  }
  await button(movie,"Versions").waitFor({timeout:75000});
  if(changeExtension)assert.ok(!(await readdir(dir)).includes(filename));
  assert.ok(video.equals(await readFile(active)));
  const previous=await backups();
  assert.equal(previous.length,1);
  assert.equal((await stat(dir+"/"+previous[0],{bigint:true})).ino,initial.ino);
  if(linkedMovie){
    const upgraded=await stat(active,{bigint:true});
    assert.ok(upgraded.nlink>=2n);
    await unlink(active);
    await button(owner,"Check files").click();
    await movie.getByText("File missing",{exact:true}).waitFor();
    app=await restart(app);
    await owner.reload();
    if(process.argv.includes("--recover-backup")){
      await button(movie,"Versions").click();
      const review=owner.getByRole("dialog",{name:"Previous versions"});
      await review.getByRole("radio",{name:/720p/}).check();
      await review.getByRole("checkbox",{name:/Move this backup/}).check();
      await button(review,"Recover video").click();
      await movie.getByText(/Recovered 720p from a backup/).waitFor({timeout:35000});
      app=await restart(app);
      await owner.reload();
      await button(movie,"Resume").waitFor();
      assert.equal((await stat(dir+"/"+filename,{bigint:true})).ino,initial.ino);
      assert.ok(original.equals(await readFile(dir+"/"+filename)));
      assert.ok(!(await readdir(dir)).includes(filename.replace(/\.mkv$/,".webm")));
      assert.deepEqual(await backups(),[]);
      assert.equal(fixture.stats.fetches,1);
      await button(movie,"Versions").click();
      await review.getByText(/Current.*720p/).waitFor();
      await owner.reload();
      await button(owner,"Check files").click();
      await movie.getByText(/File identity verified at last check/).waitFor();
      const streams=owner.waitForResponse(r=>r.url().includes("/monitors/") && r.url().endsWith("/streams"));
      await button(movie,"Inspect streams").click();
      assert.equal((await (await streams).json()).file.quality,"720p");
      await unlink(dir+"/"+filename);
      await button(owner,"Check files").click();
      await movie.getByText("File missing",{exact:true}).waitFor();
      for(const status of ["missing","paused","attention"]){
        await choose(owner.getByRole("combobox",{name:"Monitor status"}),status);
        await button(movie,"Resume").waitFor();
        await movie.getByText("File missing",{exact:true}).waitFor();
      }
      assert.equal(fixture.stats.fetches,1);
      console.log("PASS: checked a recovered paused movie, detected subsequent loss and kept it paused without fetching again");
      console.log("PASS: recovered the original linked MKV from a backup after losing the WebM and retained the match through restart");
      await choose(owner.getByRole("combobox",{name:"Monitor status"}),{label:"All statuses"});
      await button(movie,"Find replacement").click();
      assert.equal(fixture.stats.fetches,1);
      await button(movie,"Confirm new search").click();
      await button(movie,"Review extension change").waitFor({timeout:75000});
      assert.equal(fixture.stats.fetches,2);
      app=await restart(app);
      await owner.reload();
      await button(movie,"Review extension change").click();
      await button(movie,"Confirm extension change").click();
      await movie.getByText("Imported",{exact:true}).waitFor({timeout:45000});
      assert.ok(video.equals(await readFile(active)));
      assert.equal((await stat(dir+"/"+sibling,{bigint:true})).ino,untouched.ino);
      assert.deepEqual(await backups(),[]);
      assert.equal(fixture.stats.fetches,2);
      console.log("PASS: explicitly reacquired the missing movie, approved the new extension after restart and preserved the neighboring movie");
      return;
    }
    await button(movie,"Restore file").click();
    await button(movie,"Confirm restore").click();
    await movie.getByText("Imported",{exact:true}).waitFor({timeout:45000});
    assert.equal((await stat(active,{bigint:true})).ino,upgraded.ino);
    assert.ok(video.equals(await readFile(active)));
    assert.equal((await stat(dir+"/"+previous[0],{bigint:true})).ino,initial.ino);
    assert.equal(fixture.stats.fetches,1);
    console.log("PASS: restored the missing linked movie from its verified download after restart without a second transfer");
  }
  await button(movie,"Versions").click();
  const versions=owner.getByRole("dialog",{name:"Previous versions"});
  if(changeExtension){
    await versions.getByRole("radio",{name:/720p/}).check();
    for(const [action, consent, submit, label] of [
      ["pin", /Protect this backup/, "Pin backup", /Pinned.*720p/],
      ["unpin", /Remove this pin/, "Unpin backup", /720p/],
    ]){
      await choose(versions.getByRole("combobox",{name:"Backup action"}),action);
      await versions.getByRole("checkbox",{name:consent}).check();
      await button(versions,submit).click();
      await versions.waitFor({state:"hidden"});
      await button(movie,"Versions").click();
      await versions.getByRole("radio",{name:label}).check();
    }
    await choose(versions.getByRole("combobox",{name:"Backup action"}),"trash");
    await versions.getByRole("checkbox",{name:/Set aside/}).check();
    await button(versions,"Move to Trash").click();
    await versions.waitFor({state:"hidden"});
    await button(movie,"Versions").click();
    await versions.getByRole("radio",{name:/Trash.*720p/}).check();
    await versions.getByText(/Deletion requires/).waitFor();
    await versions.getByRole("checkbox",{name:/Return this backup/}).check();
    await button(versions,"Restore backup").click();
    await versions.waitFor({state:"hidden"});
    await button(movie,"Versions").click();
    console.log("PASS: set aside and restored the only backup without permitting permanent removal");
  }
  await versions.getByRole("radio",{name:/720p/}).check();
  await versions.getByRole("checkbox",{name:/Switch to this version/}).check();
  await button(versions,"Switch version").click();
  await button(movie,"Resume").waitFor({timeout:35000});
  await restart(app);
  await owner.reload();
  await button(movie,"Resume").waitFor();
  if(changeExtension){
    assert.ok(!(await readdir(dir)).includes(filename.replace(/\.mkv$/,".webm")));
    active=dir+"/"+filename;
    console.log("PASS: one approved MKV to WebM change survived restore and rolled back to the original MKV after restart");
  }
  assert.equal((await stat(active,{bigint:true})).ino,initial.ino);
  assert.ok(original.equals(await readFile(active)));
  assert.ok(video.equals(await readFile(dir+"/"+previous[0])));
  assert.equal(fixture.stats.fetches,adopt?1:3);
  assert.equal((await clientRPC("history",[false])).length,adopt?1:3);
  if(linkedMovie){
    await button(movie,"Versions").click();
    await versions.getByRole("radio",{name:/1080p/}).waitFor();
    console.log("PASS: untagged movie retained its reviewed link through upgrade, rollback and restart");
    await owner.reload();
    await button(owner,"Library").click();
    await button(owner,"Match local titles").click();
    const panel=owner.locator(".match-panel");
    await button(panel,"Linked").click();
    await panel.getByRole("button",{name:/Fixture Automatic Movie/}).click();
    await button(panel,"Remove match").click();
    await button(panel,"Review (1)").click();
    await button(panel,"Save changes").click();
    await panel.getByText("1 title updated.").waitFor();
    await button(panel,"Done").click();
    await owner.evaluate(()=>history.replaceState(null,"","#wanted"));
    await owner.reload();
    await button(movie,"Versions").click();
    await dialog.getByText(/Cannot verify the linked movie/).waitFor();
    assert.equal((await stat(active,{bigint:true})).ino,initial.ino);
    assert.equal(fixture.stats.fetches,1);
    console.log("PASS: unlinking blocked movie version changes and kept the restored original");
  }
  if(adopt){
    assert.deepEqual((await readdir(dir)).filter(n=>/\.(webm|mkv)$/.test(n)).sort(),untouched?[filename,sibling].sort():[filename]);
    if(untouched){
      assert.equal((await stat(dir+"/"+sibling,{bigint:true})).ino,untouched.ino);
      assert.ok((await readFile("/tmp/fallback.webm")).equals(await readFile(dir+"/"+sibling)));
      if(looseMovie){
        assert.ok(!(await readdir(dir)).some(n=>n.startsWith(title)&&n!==filename));
        console.log("PASS: loose movie stayed in the movies root and the neighboring film kept its original contents and inode");
      }else console.log("PASS: upgrading and restoring Extended preserved the Theatrical file and its original inode");
    }
    console.log("PASS: reviewed the existing filename before adoption and preserved it through upgrade, rollback and restart");
  }
  console.log("PASS: one valid upgrade was archived after rollback and the restored movie stayed paused");
}

async function checkMovieFollow(app,member){
  const base="http://127.0.0.1:8080";
  await owner.bringToFront();
  await owner.goto(base+"/");
  await button(owner,"Import TMDB list").click();
  const list=owner.getByRole("dialog",{name:"Import TMDB list"});
  await list.getByLabel("TMDB list ID").fill("45");
  await button(list,"Preview").click();
  await button(list,"Set up movie monitoring").click();
  await button(list,"Show more titles (50 of 1998)").waitFor();
  await button(list,"Follow future movies").click();
  const review=owner.locator("dialog").filter({has:owner.locator(".movie-selection")});
  assert.ok(await review.getByLabel("Monitor future movies daily").isChecked());
  const minimum=review.getByLabel("Min MiB",{exact:true});
  await minimum.fill("1");
  const mismatch=process.argv.includes("--wrong-audio");
  await review.locator("summary").filter({hasText:"Audio verification"}).click();
  const languages=review.getByLabel("Required audio languages");
  await languages.fill("und");
  await review.getByText(/Use language codes such as/).waitFor();
  await languages.fill(process.argv.includes("--commentary")?"en, original":mismatch?"en, ja":"en");
  assert.ok(await button(review,"Start monitoring").isDisabled());
  await review.locator('input[name="copy"]').check();
  await button(review,"Save profile").click();
  await review.getByLabel("Profile name").fill("Weekly releases");
  await button(review,"Save").click();
  await review.locator("summary").filter({hasText:"Wanted tag routes"}).click();
  await review.getByLabel("Wanted tag",{exact:true}).fill("weekly");
  await choose(review.getByLabel("Route to profile",{exact:true}),"Weekly releases");
  await button(review,"Save tag route").click();
  await review.getByText(/Tag routes saved/).waitFor();
  // The fixed profile cannot accept this small fixture. Only the route can.
  await minimum.fill("100");
  await languages.clear();
  await choose(review.getByLabel("Automatic tag route"),"weekly");
  await review.locator('input[name="copy"]').check();
  await button(review,"Start monitoring").click();
  const follow=owner.locator(".movie-following .follow-row").filter({hasText:"Movie nights"});
  const rows=owner.locator("article.monitor-row");
  await follow.waitFor();
  assert.equal(await rows.count(),0);
  app=await restart(app);
  await owner.reload();
  await follow.waitFor();
  assert.ok(await follow.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  const active=follow.getByText(/Automatic · weekly → Weekly releases/);
  await active.waitFor();
  await button(follow,"Change route").click();
  const editor=owner.getByRole("dialog",{name:"Subscription routing"});
  await choose(editor.getByLabel("Automatic tag route"),"");
  await button(editor,"Use fixed settings").click();
  await button(follow,"Route by tag").click();
  await choose(editor.getByLabel("Automatic tag route"),"weekly");
  const savedRoute=owner.waitForRequest(r=>r.url().includes("/api/v1/monitors/")&&r.method()==="PUT");
  await button(editor,"Save route").click();
  await active.waitFor();
  const route=await savedRoute;
  const session=await (await owner.request.get(base+"/api/auth/token")).json();
  assert.equal((await owner.request.put(route.url(),{data:route.postDataJSON(),
    headers:{Authorization:"Bearer "+session.token,"If-Match":route.headers()["if-match"]}})).status(),412);
  writeFileSync("/tmp/new-list-movie","fixture");
  fixture.release();
  const capture=owner.waitForRequest(r=>r.url().includes("/api/v1/monitors/")&&r.method()==="PUT");
  await button(follow,"Check now").click();
  const refresh=await capture;
  const {token}=await (await member.request.get(base+"/api/auth/token")).json();
  assert.equal((await member.request.put(refresh.url(),{data:refresh.postDataJSON(),
    headers:{Authorization:"Bearer "+token,"If-Match":refresh.headers()["if-match"]}})).status(),403);
  await follow.getByText(/1 added/).waitFor({timeout:35000});
  if(mismatch){
    const failed=rows.filter({hasText:"Fixture Automatic Movie"}).getByText(/Could not verify every required audio language \(en, ?ja\)/);
    await failed.waitFor({timeout:95000});
    await restart(app);
    await owner.reload();
    await failed.waitFor();
    assert.equal(fixture.stats.fetches,1);
    const name="Fixture Automatic Movie (2024) {tmdb-1003}";
    await assert.rejects(stat("/data/media/movies/"+name+"/"+name+".webm"),{code:"ENOENT"});
    const history=await clientRPC("history",[false]);
    assert.equal(history.length,1);
    const dir=history[0].FinalDir||history[0].DestDir;
    assert.ok(dir.startsWith("/data/usenet/complete/")&&!dir.includes(".."));
    assert.ok(video.equals(await readFile(dir+"/"+release+".webm")));
    if(process.argv.includes("--commentary")){
      await rows.getByText(/Commentary does not count/).waitFor();
      console.log("PASS: a Japanese commentary track did not satisfy the TMDB original audio requirement");
    }
    console.log("PASS: routed profile required both languages, retained the download and kept the failed import visible through restart");
    return;
  }
  await rows.filter({hasText:"Fixture Automatic Movie"}).getByText("Imported",{exact:true}).waitFor({timeout:95000});
  assert.equal(await rows.count(),1);
  assert.equal(fixture.stats.fetches,1);
  const title="Fixture Automatic Movie (2024) {tmdb-1003}";
  assert.ok(video.equals(await readFile("/data/media/movies/"+title+"/"+title+".webm")));
  await button(rows,"Filter by tag weekly").waitFor();
  await button(follow,"Stop following").click();
  await follow.waitFor({state:"detached"});
  assert.equal(await rows.count(),1);
  console.log("PASS: the routed 1 MiB minimum replaced the fixed 100 MiB limit for the new tagged movie after restart and route edits");
  console.log("PASS: future-only list survived restart, skipped the original and the TV entry, imported a new movie once and retained it after unfollow");
}

async function checkCollections(app,member){
  const base="http://127.0.0.1:8080";
  await owner.bringToFront();
  await owner.goto(base+"/");
  await button(owner,"Details for Fixture Discovery Movie").click();
  await button(owner,"Fixture Collection").click();
  const picker=owner.getByRole("dialog",{name:"Fixture Collection"});
  await button(picker,"Clear selection").click();
  await picker.getByLabel("Fixture Future").check();
  assert.ok(await picker.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  await button(picker,"Monitor selected").click();
  const review=owner.locator("dialog").filter({has:owner.locator(".movie-selection")});
  await review.getByText("Fixture Future (2099)").waitFor();
  const minimum=review.getByLabel("Min MiB",{exact:true});
  await minimum.fill("12");
  await button(review,"Save profile").click();
  await review.getByLabel("Profile name").fill("Cinema");
  await button(review,"Save").click();
  await review.locator("summary").filter({hasText:"Wanted tag routes"}).click();
  await review.getByLabel("Wanted tag",{exact:true}).fill("cinema");
  await choose(review.getByLabel("Route to profile",{exact:true}),"Cinema");
  await button(review,"Save tag route").click();
  await review.getByText(/Tag routes saved/).waitFor();
  await minimum.fill("1");
  assert.equal(await review.getByLabel("Monitor future movies daily").isChecked(),false);
  await review.getByLabel("Monitor future movies daily").check();
  const capture=owner.waitForRequest(r=>r.url().endsWith("/monitors/movie-selection")&&r.method()==="POST");
  await button(review,"Start monitoring").click();
  const data=(await capture).postDataJSON();
  const {token}=await (await member.request.get(base+"/api/auth/token")).json();
  assert.equal((await member.request.post(base+"/api/v1/monitors/movie-selection",{
    data,headers:{Authorization:"Bearer "+token}
  })).status(),403);
  const rows=owner.locator("article.monitor-row");
  const future=rows.filter({hasText:"Fixture Future"});
  await future.waitFor();
  await owner.locator(".movie-following").getByText(/Fixture Collection/).waitFor();
  assert.equal(await rows.count(),1);
  await button(owner,"Bulk actions").click();
  await choose(owner.getByLabel("Bulk action",{exact:true}),"route_tags");
  await button(owner,"Select page").click();
  await button(owner,"Review (1)").click();
  const route=owner.getByRole("dialog",{name:"Apply profiles by tag"});
  await route.getByText("No matching tag").waitFor();
  assert.ok(await button(route,"Apply tag routes").isDisabled());
  await choose(route.getByLabel("Tag to add to every selection"),"cinema");
  await route.getByText(/Min size · 1 MiB → 12 MiB/).waitFor();
  assert.ok(await route.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  const applied=owner.waitForResponse(r=>r.url().endsWith("/monitors/batch")&&r.request().method()==="POST");
  await button(route,"Apply tag routes").click();
  const resultRoute=await applied;
  assert.equal(resultRoute.status(),200);
  assert.equal((await resultRoute.json()).count,1);
  const reviewed=resultRoute.request().postDataJSON();
  assert.equal((await member.request.post(resultRoute.url(),{
    data:reviewed,headers:{Authorization:"Bearer "+token}
  })).status(),403);
  const tagged=button(future,"Filter by tag cinema");
  await tagged.waitFor();
  assert.equal(fixture.stats.fetches,0);
  await button(owner,"Discover").click();
  await button(owner,"Import TMDB list").click();
  const list=owner.getByRole("dialog",{name:"Import TMDB list"});
  await list.getByLabel("TMDB list ID").fill("44");
  await button(list,"Preview").click();
  await button(list,"Set up movie monitoring").click();
  assert.equal(await list.getByRole("checkbox").count(),2);
  await button(list,"Monitor selected").click();
  await review.getByText("2 movies selected").waitFor();
  await choose(review.getByLabel("Movie edition",{exact:true}),"extended");
  await review.getByLabel("Min MiB",{exact:true}).fill("1");
  await review.locator('input[name="copy"]').check();
  assert.ok(await review.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  await review.getByLabel("Monitor future movies daily").check();
  const title="Fixture Automatic Movie (2024) {tmdb-1003}";
  const folder="/data/media/movies/"+title;
  const original=folder+"/"+title+" - Theatrical [1080p].webm";
  await mkdir(folder,{recursive:true});
  await writeFile(original,video,{flag:"wx"});
  const before=await stat(original,{bigint:true});
  const selection=owner.waitForResponse(r=>r.url().endsWith("/monitors/movie-selection")&&r.request().method()==="POST");
  fixture.release();
  await button(review,"Start monitoring").click();
  const selected=await selection;
  assert.equal(selected.status(),200);
  await rows.filter({hasText:"Archive Feature"}).waitFor();
  const movie=rows.filter({hasText:"Fixture Automatic Movie"});
  await movie.getByText("Imported",{exact:true}).waitFor({timeout:95000});
  const editionPath="/data/media/movies/"+title+"/"+title+" {edition-Extended}.webm";
  const actual=await stat(editionPath,{bigint:true});
  const dir="/data/usenet/complete/"+release+"/";
  const extended=await stat(dir+release+".webm",{bigint:true});
  const theatrical=await stat(dir+release.replace("Extended","Theatrical")+".webm",{bigint:true});
  assert.equal(actual.ino,extended.ino);
  assert.notEqual(actual.ino,theatrical.ino);
  assert.ok(video.equals(await readFile(editionPath)));
  assert.ok(video.equals(await readFile(dir+release.replace("Extended","Theatrical")+".webm")));
  const body=selected.request().postDataJSON();
  const auth=(await (await owner.request.get(base+"/api/auth/token")).json()).token;
  const monitorCut=movie_edition=>owner.request.post(selected.url(),{
    headers:{Authorization:"Bearer "+auth},
    data:{...body,movie_ids:body.movie_ids.filter(id=>id!==1003),movie_edition}
  });
  const second=await monitorCut("theatrical");
  assert.equal(second.status(),200);
  assert.equal((await second.json()).count,1);
  assert.equal((await (await monitorCut("theatrical")).json()).count,0);
  assert.equal((await monitorCut(undefined)).status(),409);
  const afterImport=await restart(app);
  await owner.reload();
  await future.waitFor();
  await movie.getByText("Imported",{exact:true}).waitFor();
  await tagged.waitFor();
  const ownerToken=(await (await owner.request.get(base+"/api/auth/token")).json()).token;
  const routed=await owner.request.get(base+"/api/v1/monitors?tag=cinema",{
    headers:{Authorization:"Bearer "+ownerToken}
  });
  assert.equal(routed.status(),200);
  const matches=await routed.json();
  assert.equal(matches.total,1);
  assert.equal(matches.items[0].id,reviewed.targets[0].id);
  assert.equal(matches.items[0].rule.min_mib,12);
  const playbackList=await owner.request.get(base+"/api/v1/playback/titles/movie-1003",{
    headers:{Authorization:"Bearer "+ownerToken}
  });
  assert.equal(playbackList.status(),200);
  assert.deepEqual((await playbackList.json()).tracks.map(t=>t.edition).sort(),["Extended","Theatrical"]);
  assert.equal((await stat(original,{bigint:true})).ino,before.ino);
  assert.ok(video.equals(await readFile(original)));
  for(const cut of ["Extended","Theatrical"]){
    await rows.filter({hasText:"Archive Feature"}).filter({hasText:cut}).waitFor();
    await owner.locator(".movie-following .follow-row").filter({hasText:"list #44"}).filter({hasText:cut}).waitFor();
  }
  console.log("PASS: separate monitors and subscriptions survived restart, the extended file was hardlinked and playback listed both cuts without replacing the theatrical file");
  assert.equal((await owner.request.post(resultRoute.url(),{
    data:reviewed,headers:{Authorization:"Bearer "+ownerToken}
  })).status(),412);
  console.log("PASS: reviewed tag routing changed a future movie's quality settings with no download, denied a member and retained the tag across restart");
  assert.equal(await rows.count(),4);
  assert.equal(fixture.stats.fetches,1);
  console.log("PASS: collection and mixed list created independent movie monitors, imported one via NZBGet and survived restart");

  await button(owner,"Discover").click();
  await button(owner,"Import TMDB list").click();
  await owner.setViewportSize({width:320,height:680});
  await list.getByLabel("TMDB list ID").fill("43");
  await button(list,"Preview").click();
  await list.getByText("100 selected · 100 spaces",{exact:true}).waitFor();
  assert.ok(await list.evaluate(el=>el.scrollHeight<=el.clientHeight+1 && el.scrollWidth<=el.clientWidth),"small phone list layout");
  await list.getByLabel("TMDB list ID").fill("46");
  await button(list,"Preview").click();
  await list.getByText(/0 selected · 100 spaces/).waitFor();
  assert.ok(await button(list,"Select all").isDisabled());
  await button(list,"Set up movie monitoring").click();
  const filter=list.getByLabel("Filter list titles");
  const choices=list.locator(".list-choices");
  assert.equal(await choices.getByRole("checkbox").count(),50);
  await choices.evaluate(el=>{el.scrollTop=el.scrollHeight;});
  await choices.getByRole("checkbox",{name:/Festival film 51 /}).waitFor();
  await filter.fill("Festival film 2500");
  await button(list,"Select shown").click();
  await filter.fill("Festival film 999");
  await button(list,"Select shown").click();
  await list.getByText("2 selected · 1 shown").waitFor();
  await filter.clear();
  await button(list,"Clear all").click();
  await button(list,"Select all").click();
  await list.getByText("2500 selected",{exact:true}).waitFor();
  assert.ok(await list.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  await button(list,"Monitor selected").click();
  await review.getByText("2500 movies selected").waitFor();
  const result=owner.waitForResponse(r=>r.url().endsWith("/monitors/movie-selection")&&r.request().method()==="POST");
  await button(review,"Start monitoring").click();
  const saved=await result;
  assert.equal(saved.status(),200);
  assert.equal((await saved.json()).count,2500);
  await rows.filter({hasText:"Festival film 1"}).first().waitFor();
  assert.equal(fixture.stats.fetches,1);
  await restart(afterImport);
  await owner.reload();
  await rows.filter({hasText:"Festival film 1"}).first().waitFor();
  const session=await (await owner.request.get(base+"/api/auth/token")).json();
  const replay=await owner.request.post(saved.url(),{
    headers:{Authorization:"Bearer "+session.token},data:saved.request().postDataJSON(),
  });
  assert.equal(replay.status(),200);
  assert.equal((await replay.json()).count,0);
  assert.equal(fixture.stats.fetches,1);
  console.log("PASS: filtered selections across 125 TMDB pages, 2500 future monitors, restart and replay without premature downloads");
}

async function checkContinuing(app){
  await owner.bringToFront();
  await owner.goto("http://127.0.0.1:8080/");
  await button(owner,"Series").click();
  await button(owner,"Details for Fixture Delegated Series").click();
  await button(owner,"Monitor series").click();
  const dialog=owner.getByRole("dialog");
  await button(dialog,"Start from").click();
  const save=button(dialog,"Start monitoring");
  await dialog.getByRole("radio",{name:/Season opener/}).check();
  await choose(dialog.getByLabel("Season",{exact:true}),2);
  const start=dialog.getByRole("radio",{name:/Return home/});
  await start.waitFor();
  assert.equal(await save.isEnabled(),false,"season change must clear starting episode");
  await start.check();
  await dialog.getByText(/From S02E02/).first().waitFor();
  assert.ok(await dialog.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  await save.click();
  const follow=owner.locator(".follow-row").filter({hasText:"From S02E02"});
  await follow.getByText(/1 episode identified/).waitFor({timeout:35000});
  await restart(app);
  await owner.reload();
  await follow.getByText(/1 episode identified/).waitFor();
  const monitors=owner.locator("article.monitor-row");
  await monitors.filter({hasText:"S02E02"}).first().waitFor();
  assert.equal(await monitors.count(),1);
  assert.equal((await clientRPC("listgroups")).length,0);
  await button(follow,"Stop following").click();
  await follow.waitFor({state:"detached"});
  assert.equal(await monitors.count(),1);
  console.log("PASS: mobile subscription from S02E02 retained its starting point through restart and skipped the back catalog");
}

async function checkMovie(app,member){
  await household?.prepare(owner,member);
  if(household){
    const [created]=await Promise.all([
      member.waitForResponse(r=>new URL(r.url()).pathname==="/api/v1/requests" && r.request().method()==="POST" && r.ok()),
      request(owner,member),
    ]);
    await household.replay(member,created);
  }else await request(owner,member);
  assert.equal(fixture.stats.fetches,0);
  assert.equal(await clientRPC("pausedownload"),true);
  postpone=regional;
  const approvalStarted=Date.now();
  await button(row(owner),"Approve").click();
  if(regional){
    const recheck=button(row(owner),"Check release date");
    await row(owner).getByText(/Waiting for the US digital release on 2099-04-20/).waitFor({timeout:45000});
    assert.equal(fixture.stats.fetches,0);
    assert.equal((await clientRPC("listgroups")).length,0);
    app=await restart(app);
    await member.reload();
    await row(member).getByText("Awaiting release",{exact:true}).waitFor();
    assert.equal(await button(row(member),"Check release date").count(),0);
    await owner.reload();
    await recheck.waitFor();
    await unlink("/tmp/postponed");
    await recheck.click();
    console.log("PASS: regional postponement after preview survived restart and only the administrator could request another check");
  }
  const waitingForSource=process.argv.includes("--two-sources");
  if(waitingForSource){
    const waiting=row(owner).getByText(/Waiting for preferred indexers until/);
    await waiting.waitFor({timeout:45000});
    const message=await waiting.innerText();
    assert.equal(fixture.stats.fetches,0);
    app=await restart(app);
    await owner.reload();
    await waiting.waitFor();
    assert.equal(await waiting.innerText(),message);
    assert.equal((await clientRPC("listgroups")).length,0);
  }
  if(household){
    await row(owner).getByText(/Waiting for the release delay/).waitFor({timeout:45000});
    assert.equal(fixture.stats.fetches,0);
    assert.equal((await clientRPC("listgroups")).length,0);
    console.log("PASS: approved household request held before the Usenet minimum age");
  }
  if(household||waitingForSource){
    // Release eligibility and the first transfer poll run on separate clocks.
    // Start the UI deadline only after the indexer has served the NZB.
    const deadline=Date.now()+180000;
    while(!fixture.fetchedAt && Date.now()<deadline)await sleep(250);
    assert.ok(fixture.fetchedAt,"delayed NZB was never fetched");
    if(waitingForSource){
      assert.ok(fixture.fetchedAt>=Math.floor(approvalStarted/1000)*1000+60000);
      console.log('PASS: preferred source deadline persisted across restart and held the fallback for one minute');
    }
    if(household)assert.ok(fixture.fetchedAt>=Math.floor(fixture.publishedAt/1000)*1000+60000);
  }
  await row(owner).getByText(/Paused in the download client/).waitFor({timeout:household||waitingForSource?85000:45000});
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
  const converted=process.argv.includes("--restore-conversion");
  const target="/data/media/movies/"+title+"/"+title+(converted?".mkv":".webm");
  for(const path of [source,target])await assert.rejects(stat(path),{code:"ENOENT"});
  console.log("PASS: member request and owner approval reached NZBGet and held an incomplete movie outside the library");
  app=await restart(app);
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
  const extension=process.argv.includes("--request-extension");
  if(converted||extension){
    assert.equal(a.ino===b.ino,extension);
    assert.equal(await button(row(member),"Check movie file").count(),0);
    await owner.bringToFront();
    await owner.reload();
    const checked=owner.waitForResponse(r=>r.url().endsWith("/file")&&r.url().includes("/requests/"));
    await button(row(owner),"Check movie file").click();
    const review=owner.getByRole("dialog",{name:"Movie file check"});
    await review.getByText("Library video · verified").waitFor();
    if(converted)await review.getByText(/Selective MKV.*Keep embedded subtitles.*1 GiB maximum/).waitFor();
    const file=await checked;
    const {token}=await (await member.request.get("http://127.0.0.1:8080/api/auth/token")).json();
    const headers={Authorization:"Bearer "+token};
    assert.equal((await member.request.get(file.url(),{headers})).status(),403);
    assert.equal((await member.request.put(file.url().replace(/\/file$/,"/restore-file"),{headers})).status(),403);
    await unlink(target);
    const titleFolder="/data/media/movies/"+title;
    await rmdir(titleFolder);
    await button(review,"Check again").click();
    const repair=owner.waitForResponse(r=>r.url().endsWith("/repair-folder"));
    await button(review,"Recreate movie folder").click();
    const repaired=await repair;
    assert.equal(repaired.status(),200);
    const repairRequest=repaired.request();
    assert.equal((await member.request.put(repaired.url(),{headers:{...headers,"If-Match":await repairRequest.headerValue("if-match")},data:repairRequest.postDataJSON()})).status(),403);
    await review.getByText("Library video · missing").waitFor();
    assert.deepEqual(await readdir(titleFolder),[]);
    assert.deepEqual(fixture.stats,{fetches:1,articles:[1,1]});
    console.log("PASS: administrator recreated the missing title folder without importing or downloading and member replay was denied");
    const restored=owner.waitForResponse(r=>r.url().endsWith("/restore-file"));
    await button(review,"Restore movie").click();
    assert.equal((await restored).status(),200);
    await review.waitFor({state:"hidden"});
    // The prior imported row can still be visible while Requests refreshes.
    // Read a fresh status and verify the output before restarting Cask.
    await owner.reload();
    await row(owner).getByText("Imported",{exact:true}).waitFor({timeout:90000});
    assert.ok((await stat(target)).size>0);
    app=await restart(app);
    await owner.reload();
    await button(row(owner),"Check movie file").click();
    await review.getByText("Library video · verified").waitFor();
    assert.ok((await stat(target)).size>0);
    assert.ok(video.equals(await readFile(source)));
    assert.deepEqual(fixture.stats,{fetches:1,articles:[1,1]});
    assert.deepEqual((await clientRPC("history",[false])).map(job=>job.NZBID),[id]);
    console.log("PASS: administrator rebuilt a missing movie with the reviewed options, preserved the NZBGet source and denied member access");
    await unlink(target);
    await unlink(source);
    await rmdir(titleFolder);
    fixture.offerMovie(extension?await readFile("/tmp/replacement.mkv"):undefined);
    await button(review,"Check again").click();
    await button(review,"Recreate movie folder").click();
    await button(review,"Find replacement").click();
    const picker=owner.getByRole("dialog").filter({hasText:"Select a release"});
    await picker.getByRole("radio",{name:/REPACK/}).check();
    const queued=owner.waitForResponse(r=>r.url().endsWith("/replacement"));
    await button(picker,"Download replacement").click();
    const replacement=await queued;
    assert.equal(replacement.status(),202);
    const selected=replacement.request();
    const replay={headers:{...headers,"If-Match":await selected.headerValue("if-match")},data:selected.postDataJSON()};
    assert.equal((await member.request.put(replacement.url(),replay)).status(),403);
    await picker.waitFor({state:"hidden"});
    await owner.reload();
    const finalTarget=extension?target.replace(/\.webm$/,".mkv"):target;
    if(extension){
      await row(owner).getByText(/Replacement uses a different extension/).waitFor({timeout:90000});
      await assert.rejects(stat(finalTarget),{code:"ENOENT"});
      app=await restart(app);
      await owner.reload();
      await button(row(owner),"Check movie file").click();
      await review.getByText(/uses .mkv instead of .webm/).waitFor();
      const approved=owner.waitForResponse(r=>r.url().endsWith("/approve-extension"));
      await button(review,"Approve .mkv import").click();
      const response=await approved;
      assert.equal(response.status(),200);
      assert.equal((await member.request.put(response.url(),{headers:{...headers,"If-Match":await response.request().headerValue("if-match")}})).status(),403);
      await review.waitFor({state:"hidden"});
      await owner.reload();
    }
    await row(owner).getByText("Imported",{exact:true}).waitFor({timeout:90000});
    app=await restart(app);
    await owner.reload();
    await button(row(owner),"Check movie file").click();
    await review.getByText("Library video · verified").waitFor();
    await review.getByText("Original download · verified").waitFor();
    if(converted)await review.getByText(/Selective MKV.*Keep embedded subtitles.*1 GiB maximum/).waitFor();
    assert.ok((await stat(finalTarget)).size>0);
    assert.deepEqual(fixture.stats,{fetches:2,articles:[1,1,1,1]});
    if(extension){
      await review.getByText("Recorded format · .mkv").waitFor();
      await assert.rejects(stat(target),{code:"ENOENT"});
      const transfer="/data/usenet/complete/"+release+".REPACK/"+release+".REPACK.mkv";
      assert.equal((await stat(transfer,{bigint:true})).ino,(await stat(finalTarget,{bigint:true})).ino);
      console.log("PASS: WebM replacement waited across restart for administrator approval of a single MKV hardlink");
      return;
    }
    console.log("PASS: explicitly selected a new NZB and rebuilt a missing selective MKV after loss of both files");
    return;
  }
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
  if(subtitles){
    const jobs=base+"/api/v1/playback/subtitle-jobs";
    assert.equal((await member.request.get(jobs,{headers:{Authorization:"Bearer "+token}})).status(),403);
    await owner.reload();
    await button(row(owner),"Playback").click();
    await button(owner,"Search OpenSubtitles").click();
    await owner.getByText("No matching releases found.").waitFor();
    await button(owner,"Schedule exact match").click();
    const dialog=owner.getByRole("dialog",{name:"Schedule subtitle"});
    await button(dialog,"Allow one download").click();
    await owner.getByText(/See Scheduled checks/).waitFor();
    app=await restart(app);
    await owner.reload();
    await button(owner,"Library").click();
    await button(owner,"Subtitle queue").click();
    const queue=owner.getByRole("dialog",{name:"Subtitle queue"});
    await queue.getByText("Scheduled checks",{exact:true}).click();
    await queue.getByText("Imported an exact release match.").waitFor();
    await restart(app);
    await member.reload();
    await button(row(member),"Playback").click();
    await member.getByRole("region",{name:"Requested subtitles"}).getByText(/Available .*French .*Full dialogue/).waitFor();
    assert.deepEqual(subtitles.stats,{searches:2,downloads:1,files:1});
    await member.reload();
    console.log("PASS: owner scheduled missing French dialogue, one quota request survived restart and the member received the track");
  }
  await playback(member);
  if(household){
    await household.verify(owner);
    assert.deepEqual((await clientRPC("history",[false])).map(job=>job.NZBID),[id]);
    assert.equal((await clientRPC("listgroups")).length,0);
    assert.equal(fixture.stats.fetches,1);
    console.log("PASS: replay and notification outage preserved one request, one transfer, one catalog file and one delivered message per event");
  }
  console.log("PASS: NZBGet completed the original job, Cask hardlinked the matching WebM and the member played and resumed it in 1080p");
}

async function checkSeason(app,member){
  const requestRow=p=>p.locator(".request-row").filter({hasText:/Fixture Discovery Series .* Season 2/});
  const monitor=n=>owner.locator("article.monitor-row").filter({hasText:"S02E0"+n});
  const dest=n=>"/data/media/tv/Fixture Discovery Series (2024) {tmdb-2000}/Season 02/Fixture Discovery Series (2024) {tmdb-2000} - S02E0"+n+".webm";
  const jobDir=async id=>{
    const job=(await clientRPC("history",[false])).find(j=>j.NZBID===id);
    const dir=job.FinalDir || job.DestDir;
    assert.ok(dir.startsWith("/data/usenet/complete/")&&!dir.includes(".."));
    return dir;
  };
  await button(member,"Series").click();
  await button(member,"Details for Fixture Discovery Series").click();
  await choose(member.getByLabel("Request scope"),"2");
  await button(member,"Request season 2").click();
  await button(member,"View requests").click();
  await requestRow(member).getByText("pending",{exact:true}).waitFor();
  await owner.bringToFront();
  await button(owner,"View requests").click();
  await button(requestRow(owner),"Approve").click();
  if(partial)writeFileSync("/tmp/postponed","fixture");
  await button(requestRow(owner),"Monitor season 2").click();
  const dialog=owner.getByRole("dialog");
  await dialog.getByText(manual||numbered?"Daily Report":named?"Evening Report":daily?"Return Part 2":"Departure",{exact:true}).first().waitFor();
  await button(dialog,"Select all").click();
  await dialog.getByRole("checkbox",{name:/Unselected/}).uncheck();
  if(process.argv.includes("--double")){
    await dialog.getByLabel("Match daily shows by air date").check();
    await dialog.getByLabel("Search for one combined file").check();
    await dialog.getByLabel("Hardlink completed videos into the library").check();
    await dialog.getByLabel("Min MiB",{exact:true}).fill("1");
    await button(dialog,"Preview 2025-01-01").click();
    await dialog.getByText(doubleTitle,{exact:true}).waitFor();
    assert.equal(await dialog.getByText(dailyTitle(1),{exact:true}).count(),0);
    fixture.release();
    await button(dialog,"Start monitoring").click();
    const combined=owner.locator("article.monitor-row").filter({hasText:"S02E01–E02"});
    await combined.getByText("Imported",{exact:true}).waitFor({timeout:85000});
    const jobs=await clientRPC("history",[false]);
    assert.equal(jobs.length,1);
    const original=await stat(await jobDir(jobs[0].NZBID)+"/"+doubleTitle+".webm",{bigint:true});
    const imported=await stat(dest(1).replace(".webm","-E02.webm"),{bigint:true});
    assert.equal(original.dev,imported.dev);
    assert.equal(original.ino,imported.ino);
    for(const n of [1,2])await assert.rejects(stat(dest(n)),{code:"ENOENT"});
    await restart(app);
    await owner.reload();
    await combined.getByText("Imported",{exact:true}).waitFor();
    await member.bringToFront();
    await member.reload();
    await requestRow(member).getByText("2 of 2 tracked episodes available").waitFor();
    await button(requestRow(member),"Playback").click();
    await button(member,"Watch in Cask").click();
    await member.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
    assert.deepEqual(fixture.stats,{fetches:1,articles:[0,0,1,1]});
    console.log("PASS: two daily episodes shared one combined hardlink, survived restart and played without downloading the single part");
    return;
  }
  if(daily||irregular){
    const title=irregular?mappedTitle:manual?n=>dailyTitle(3-n):dailyTitle;
    if(named){
      await dialog.getByLabel("Use TVmaze broadcast times").check();
      const fallback=dialog.getByLabel("Search after the air date if the time is missing");
      assert.equal(await fallback.isChecked(),false);
      await fallback.check();
    }
    if(irregular){
      await dialog.getByLabel("Match absolute episode numbers").check();
      await dialog.getByRole("combobox",{name:"TMDB absolute order"}).click();
      await dialog.getByRole("option",{name:/Broadcast sequence/}).click();
      await button(dialog,"Use TMDB order").waitFor();
      await dialog.getByRole("combobox",{name:"TMDB absolute order"}).click();
      await dialog.getByRole("option",{name:/Include specials/}).click();
      await dialog.getByText(/E01 → 13, E02 → 15, E03 → 16/).waitFor();
      await button(dialog,"Use TMDB episode numbers").click();
      await dialog.getByText("Departure · Release 15",{exact:true}).waitFor();
      assert.equal(await dialog.getByLabel("Search for a season pack").isChecked(),false);
      assert.ok(await dialog.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
    }else await dialog.getByLabel("Match daily shows by air date").check();
    await dialog.getByLabel("Hardlink completed videos into the library").check();
    await dialog.getByLabel("Min MiB",{exact:true}).fill("1");
    if(manual){
      const first=dialog.getByLabel("Release part for episode 1",{exact:true});
      const second=dialog.getByLabel("Release part for episode 2",{exact:true});
      await first.fill("2");
      await second.fill("2");
      assert.ok(await button(dialog,"Start monitoring").isDisabled());
      await second.fill("1");
      await dialog.getByText(/Part 1 → E02, Part 2 → E01/).waitFor();
      assert.ok(await dialog.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
    }
    await button(dialog,irregular?"Preview absolute 13":numbered?"Preview S02E01":"Preview 2025-01-01").click();
    await dialog.getByText(title(1),{exact:true}).waitFor();
    if(named)await dialog.getByText("Checked 12 indexer pages",{exact:true}).waitFor();
    assert.equal(await dialog.getByText(title(2),{exact:true}).count(),0);
    fixture.release();
    await button(dialog,"Start monitoring").click();
    for(const n of [1,2]){
      await monitor(n).getByText("Imported",{exact:true}).waitFor({timeout:90000});
      const sources=[];
      for(const job of await clientRPC("history",[false])){
        const dir=await jobDir(job.NZBID);
        if((await readdir(dir)).includes(title(n)+".webm"))sources.push(dir+"/"+title(n)+".webm");
      }
      assert.equal(sources.length,1,"one completed source for "+title(n));
      const source=await stat(sources[0],{bigint:true});
      const copy=await stat(dest(n),{bigint:true});
      assert.equal(source.ino,copy.ino);
      assert.equal(source.dev,copy.dev);
      assert.ok(video.equals(await readFile(dest(n))));
    }
    assert.deepEqual(fixture.stats,{fetches:2,articles:[1,1,1,1]});
    await restart(app);
    await owner.reload();
    if(named){
      for(const n of [1,2])await monitor(n).getByRole("link",{name:"TVmaze"}).waitFor();
      await monitor(1).getByText(/Date only. Search after/).waitFor();
    }
    for(const n of [1,2])await monitor(n).getByText(new RegExp(irregular?"Absolute "+(n===1?13:15)+" · TMDB order":numbered?"Daily · Match by episode number":named?"Daily · Match by title":"Daily · Part "+(manual?(3-n)+" · Manually assigned":n))).waitFor();
    await member.bringToFront();
    await member.reload();
    await requestRow(member).getByText("2 of 2 tracked episodes available").waitFor();
    await button(requestRow(member),"Playback").click();
    await button(member,"Watch in Cask").click();
    const player=member.getByRole("dialog",{name:/Playing Fixture Discovery Series/});
    for(const n of [1,2]){
      await player.getByText("S02E0"+n,{exact:true}).waitFor();
      await member.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
      if(n===1)await button(player,"Next S02E02").click();
    }
    assert.equal(fixture.stats.fetches,2);
    if(irregular)console.log("PASS: absolute releases 13 and 15 skipped special 14, imported as S02E01 and S02E02 and played in order after restart");
    else if(numbered)console.log("PASS: identical broadcasts matched numbered releases in reverse order, imported and played in episode order after restart");
    else if(manual)console.log("PASS: identical broadcasts used reviewed parts 2 and 1, survived restart and played in episode order");
    else if(named)console.log("PASS: same-day broadcasts matched exact titles in reverse listings and played in episode order after restart");
    else console.log("PASS: reversed daily parts imported into distinct numbered episodes and played in order after restart");
    return;
  }
  if(partial)await dialog.getByLabel("Match absolute episode numbers").check();
  await dialog.getByLabel("Search for a season pack").check();
  await dialog.getByLabel("Hardlink completed videos into the library").check();
  const retry=dialog.getByLabel(/Try up to two other packs/);
  assert.equal(await retry.isChecked(),false);
  if(automatic)await retry.check();
  if(process.argv.includes("--mixed-sources"))await mixedSources(dialog);
  await dialog.getByLabel("Min MiB",{exact:true}).fill("1");
  if(multi){
    if(listed){
      await dialog.getByLabel("Match an exact season list").check();
      await dialog.getByLabel("Season to add").fill("2");
      assert.ok(await button(dialog,"Add listed season").isDisabled());
      await dialog.getByLabel("Season to add").fill("4");
      await button(dialog,"Add listed season").click();
      assert.equal(await dialog.getByRole("checkbox",{name:/S03E/}).count(),0);
    }else{
      await button(dialog,"Include season 3").click();
      await button(dialog,"Include season 4").click();
    }
    await dialog.getByRole("checkbox",{name:/S04E01/}).check();
    if(listed){
      await dialog.getByLabel("Season to add").fill("5");
      await button(dialog,"Add listed season").click();
      await dialog.getByRole("checkbox",{name:/S05E01/}).check();
    }
    await button(dialog,listed?"Preview S02+S04+S05":"Preview S02-S04").click();
  }else if(absolute){
    await dialog.getByLabel("Match absolute episode numbers").check();
    const first=dialog.getByLabel("Release number for episode 1");
    if(gaps){
      await dialog.getByRole("combobox",{name:"TMDB absolute order"}).click();
      await dialog.getByRole("option",{name:/Include specials/}).click();
      await button(dialog,"Use TMDB episode numbers").click();
      if(reordered){
        assert.equal(await first.inputValue(),"15");
        await dialog.getByText("Departure · Release 13",{exact:true}).waitFor();
        const part=dialog.getByLabel("Use part of this season");
        await part.check();
        assert.equal(await dialog.getByLabel("First release in batch").inputValue(),"13");
        const last=dialog.getByLabel("Last release in batch");
        assert.equal(await last.inputValue(),"15");
        await button(dialog,"Preview batch 13–15").waitFor();
        await last.fill("14");
        assert.ok(await button(dialog,"Start monitoring").isDisabled());
        await part.uncheck();
      }
      await dialog.getByText(/Full batch.*13-16/).waitFor();
      await button(dialog,"Preview batch 13–16").click();
    }else if(partial){
      await first.fill("13");
      const end=dialog.getByLabel("Last episode in batch");
      await end.fill("3");
      assert.ok(await button(dialog,"Start monitoring").isDisabled(),"cannot include a future episode");
      await end.fill("2");
      await dialog.getByText(/Partial batch.*13-14/).waitFor();
      await button(dialog,"Preview batch 13–14").click();
    }else{
    await first.fill("9998");
    assert.ok(await button(dialog,"Start monitoring").isDisabled(),"the unselected end of the batch must fit");
    await dialog.getByText(/Counting regular seasons alone gives 3/).waitFor();
    await button(dialog,"Use TMDB order").click();
    assert.equal(await first.inputValue(),"13");
    assert.equal(await first.isEditable(),false);
    await dialog.getByText(/Full batch.*13-15/).waitFor();
    await button(dialog,"Preview batch 13–15").click();
    }
  }else await button(dialog,"Preview season pack").click();
  await dialog.getByText(firstTitle,{exact:true}).waitFor();
  postpone=interrupt&&!partial;
  await button(dialog,"Start monitoring").click();
  if(interrupt&&!partial){
    const held=owner.locator("article.monitor-row").filter({hasText:multi?/Waiting for every included season to air/:/Waiting for a complete, fully aired season/});
    await held.first().waitFor({timeout:40000});
    assert.equal(fixture.stats.fetches,0);
    assert.equal((await clientRPC("listgroups")).length,0);
    app=await restart(app);
    await owner.reload();
    await held.first().waitFor();
    assert.equal(submissions,0);
    await unlink("/tmp/postponed");
    await button(held.first(),"Search now").click();
    console.log("PASS: a postponed unselected episode stopped the pack before submission and the hold survived restart");
  }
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
    if(multi)await owner.locator("article.monitor-row").filter({hasText:"S04E01"}).getByText("Import failed",{exact:true}).waitFor({timeout:85000});
    if(listed)await owner.locator("article.monitor-row").filter({hasText:"S05E01"}).getByText("Import failed",{exact:true}).waitFor({timeout:85000});
    await button(monitor(1),"Replace pack").click();
    const review=owner.getByRole("dialog",{name:"Replace season pack"});
    await review.getByText(multi?"Search together for S02E01, S02E02, S04E01"+(listed?", S05E01":""):"Search together for E01, E02").waitFor();
    await button(review,"Search for another pack").click();
    await review.waitFor({state:"detached"});
  }
  for(let i=0;i<480&&fixture.stats.articles.at(-1)===0;i++)await sleep(250);
  const expectedFetches=multi&&!listed?3:2;
  assert.deepEqual(fixture.stats,{fetches:expectedFetches,articles:Array(multi?14:gaps?10:absolute&&!partial?8:6).fill(1)});
  if(multi&&!listed){
    assert.equal(submissions,2);
    console.log("PASS: skipped a renamed NZB before submission and selected a pack with different articles");
  }
  const queued=await clientRPC("listgroups");
  assert.equal(queued.length,1);
  const id=queued[0].NZBID;
  assert.notEqual(id,old[0].NZBID);
  console.log("PASS: unusable NZB remained in history and failed episodes shared one replacement job");
  if(interrupt){
    assert.equal(await Promise.race([accepted.promise,sleep(2000).then(()=>null)]),id);
    const restarted=restart(app);
    await sleep(250);
    resume.resolve();
    app=await restarted;
  }else app=await restart(app);
  await owner.reload();
  assert.deepEqual((await clientRPC("listgroups")).map(j=>j.NZBID),[id]);
  for(const n of [1,2])await assert.rejects(stat(dest(n)),{code:"ENOENT"});
  if(multi&&!listed){
    await button(monitor(1),"Set pack stall recovery").click({timeout:85000});
    const review=owner.getByRole("dialog",{name:"Set pack stall recovery"});
    await review.getByText(/S02E01, S02E02, S04E01/).waitFor();
    await button(review,"Allow one pack replacement").click();
    await review.waitFor({state:"detached"});
    await button(monitor(1),"Cancel pack recovery").waitFor();
    await button(monitor(2),"Cancel pack recovery").click();
    await button(monitor(1),"Cancel pack recovery").waitFor({state:"detached"});
    assert.deepEqual((await clientRPC("listgroups")).map(j=>j.NZBID),[id]);
    assert.equal(submissions,2);
    console.log("PASS: approved shared NZBGet stall recovery and cancelled it from a sibling episode without replacing the active job");
  }
  fixture.release();
  for(const n of [1,2]){
    await monitor(n).getByText("Imported",{exact:true}).waitFor({timeout:85000});
    const source=await stat(await jobDir(id)+"/"+episodeName(n),{bigint:true});
    const copy=await stat(dest(n),{bigint:true});
    assert.ok(source.ino===copy.ino&&source.dev===copy.dev);
    assert.ok(video.equals(await readFile(dest(n))));
  }
  if(multi){
    const third=n=>dest(n).replace("Season 02","Season 03").replace("S02E","S03E");
    await owner.locator("article.monitor-row").filter({hasText:"S04E01"}).getByText("Imported",{exact:true}).waitFor({timeout:85000});
    const source=await stat(await jobDir(id)+"/Fixture.Discovery.Series.S04E01.webm",{bigint:true});
    const linked=await stat(dest(1).replace("Season 02","Season 04").replace("S02E","S04E"),{bigint:true});
    assert.ok(source.ino===linked.ino&&source.dev===linked.dev);
    await assert.rejects(stat(third(1)),{code:"ENOENT"});
    await assert.rejects(stat(third(2)),{code:"ENOENT"});
    await assert.rejects(stat(dest(3)),{code:"ENOENT"});
    if(listed){
      await owner.locator("article.monitor-row").filter({hasText:"S05E01"}).getByText("Imported",{exact:true}).waitFor({timeout:85000});
      const fifth=await stat(await jobDir(id)+"/Fixture.Discovery.Series.S05E01.webm",{bigint:true});
      const target=await stat(dest(1).replace("Season 02","Season 05").replace("S02E","S05E"),{bigint:true});
      assert.ok(fifth.ino===target.ino&&fifth.dev===target.dev);
      console.log("PASS: Seasons 4-5 and 2 replaced S02+S04+S05 without adding season three");
    }else console.log("PASS: one replacement imported only the three selected episodes across two seasons");
  }
  if(absolute){
    if(!partial){
      for(const n of [1,2])await monitor(n).getByText(/TMDB order/).waitFor();
      if(gaps){
        if(reordered)await monitor(2).getByText(/Batch 13–16 · Absolute 13/).waitFor();
        const special=await stat(await jobDir(id)+"/"+episodeName(0));
        assert.equal(special.nlink,1);
      }
      assert.ok(video.equals(await readFile(await jobDir(id)+"/"+episodeName(3))));
    }
    await assert.rejects(stat(dest(3)),{code:"ENOENT"});
  }
  if(!automatic)assert.ok(video.equals(await readFile(await jobDir(old[0].NZBID)+"/"+firstTitle+".bin")));
  if(interrupt){
    assert.equal(submissions,2);
    console.log("PASS: NZBGet acknowledged the replacement during shutdown and Cask recovered without replaying the add");
  }
  assert.deepEqual((await clientRPC("history",[false])).map(j=>j.NZBID),[id,old[0].NZBID]);
  assert.deepEqual(fixture.stats,{fetches:expectedFetches,articles:Array(multi?14:gaps?10:absolute&&!partial?8:6).fill(1)});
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
  if(multi){
    const fourth=owner.locator("article.monitor-row").filter({hasText:"S04E01"});
    await button(fourth,"Add from pack").click();
    const add=owner.getByRole("dialog",{name:"Add from season pack"});
    await button(add,"Season 2").click();
    await add.getByRole("checkbox").check();
    if(listed)assert.equal(await button(add,"Season 3").count(),0);
    await button(add,listed?"Season 4":"Season 3").click();
    await add.getByText("Season 2 / E03",{exact:true}).waitFor();
    await button(add,"Clear all seasons").click();
    await add.getByRole("checkbox",{name:/Finale/}).waitFor();
    assert.equal(await add.getByRole("checkbox").count(),listed?1:2);
    assert.equal(await add.getByRole("checkbox",{checked:true}).count(),0);
    await add.getByRole("checkbox",{name:/Finale/}).check();
    await button(add,"Add 1 episode").click();
    await add.waitFor({state:"detached"});
    const code=listed?"04":"03";
    await owner.locator("article.monitor-row").filter({hasText:"S"+code+"E02"}).getByText("Imported",{exact:true}).waitFor({timeout:85000});
    const source=await stat(await jobDir(id)+"/Fixture.Discovery.Series.S"+code+"E02.webm",{bigint:true});
    const copy=await stat(dest(2).replace("Season 02","Season "+code).replace("S02E","S"+code+"E"),{bigint:true});
    assert.ok(source.ino===copy.ino&&source.dev===copy.dev);
    await assert.rejects(stat(dest(3)),{code:"ENOENT"});
    assert.equal(fixture.stats.fetches,expectedFetches);
    assert.equal(submissions,2);
    console.log("PASS: added the season "+code+" finale from the existing transfer without downloading again");
  }
  await member.bringToFront();
  await member.reload();
  await requestRow(member).getByText("2 of 2 tracked episodes available").waitFor();
  const response=member.waitForResponse(r=>r.url().includes("/episodes?")&&r.url().includes("/api/v1/requests/"));
  await button(requestRow(member),"Episode history").click();
  const timeline=member.getByRole("dialog",{name:"Episode history"});
  const result=await response;
  assert.equal(result.status(),200);
  const episodes=(await result.json()).items;
  assert.deepEqual(episodes.map(e=>[e.season,e.episode,e.status]),[[2,1,"available"],[2,2,"available"]]);
  for(const ep of episodes){
    assert.equal(ep.history.at(-1).status,"imported");
    for(const change of ep.history)assert.deepEqual(Object.keys(change).sort(),["at","id","status"]);
  }
  assert.ok(!JSON.stringify(episodes).includes(seasonTitle));
  const first=timeline.locator("summary").filter({hasText:"S02E01"});
  await first.waitFor();
  await timeline.getByLabel("Filter episodes").fill("S02E02");
  await first.waitFor({state:"detached"});
  await timeline.locator("summary").filter({hasText:"S02E02"}).click();
  const log=timeline.getByRole("list",{name:"S02E02 history"});
  assert.match(await log.innerText(),automatic?/Download failed/:/Import failed/);
  assert.match(await log.innerText(),/Imported/);
  assert.ok(await timeline.evaluate(el=>el.scrollWidth<=el.clientWidth));
  await button(timeline,"Done").click();
  if(automatic){
    const other=await session(browser,false);
    const {token}=await (await other.request.get("http://127.0.0.1:8080/api/auth/token")).json();
    const denied=await other.request.get(result.url(),{headers:{Authorization:"Bearer "+token}});
    assert.equal(denied.status(),404);
    await other.close();
    await member.bringToFront();
    console.log("PASS: a second signed-in household member could not read the requester's episode history");
  }
  console.log("PASS: member reviewed the recovered episode on mobile without seeing release or client details");
  await button(requestRow(member),"Playback").click();
  await button(member,"Watch in Cask").click();
  for(const n of [1,2]){
    const player=member.getByRole("dialog",{name:/Playing Fixture Discovery Series/});
    await player.getByText("S02E0"+n,{exact:true}).waitFor();
    await member.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
    if(n===1)await button(player,"Next S02E02").click();
  }
  await button(member,"Close player").click();
  if(partial)console.log("PASS: batch 13-14 recovered while episode 3 was unaired");
  else if(reordered)console.log("PASS: batch 13-16 mapped release 15 to episode one and 13 to episode two while preserving special 14");
  else if(gaps)console.log("PASS: batch 13-16 imported only 13 and 15 and preserved special 14");
  else if(absolute)console.log("PASS: absolute batch 13-15 imported only 13 and 14 as S02E01 and S02E02");
  console.log("PASS: one multi-file NZB survived restart, both hardlinks matched and the member played both episodes");
  await button(member,"Close playback options").click();
  await button(requestRow(member),"Episode history").click();
  await timeline.locator("summary").filter({hasText:"S02E01"}).click();
  await button(timeline,"Playback for S02E01").click();
  const options=member.getByRole("dialog",{name:"Request playback"});
  await options.getByRole("button",{name:/^(Watch in Cask|Watch again|Resume at )/}).click();
  const replay=member.getByRole("dialog",{name:/Playing Fixture Discovery Series/});
  await replay.getByText("S02E01",{exact:true}).waitFor();
  await member.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
  await button(member,"Close player").click();
  console.log("PASS: starting playback from episode history selected episode one after watching episode two");
  if(process.argv.length===3&&series){
    await owner.bringToFront();
    const inode=async path=>(await stat(path,{bigint:true})).ino;
    const originals=await Promise.all([1,2].map(n=>inode(dest(n))));
    const title=dest(1).split("/Season 02/")[0];
    await rename(title,"/data/removed-fixture-series");
    await button(owner,"Check files").click();
    await button(monitor(1),"Review folder").click();
    const review=owner.getByRole("dialog",{name:"Repair library folder"});
    await review.getByText(/series and season folders/).waitFor();
    await review.getByText(/updates 2 monitors/).waitFor();
    const repaired=owner.waitForResponse(r=>r.url().endsWith("/folder")&&r.request().method()==="PUT");
    await button(review,"Recreate folder").click();
    const result=await repaired;
    assert.equal(result.status(),200);
    assert.equal((await result.json()).count,2);
    assert.deepEqual(await readdir(title+"/Season 02"),[]);
    await monitor(2).getByText("File missing",{exact:true}).waitFor();
    app=await restart(app);
    await owner.reload();
    for(const n of [1,2]){
      await button(monitor(n),"Restore file").click();
      await button(monitor(n),"Confirm restore").click();
      await monitor(n).getByText("Imported",{exact:true}).waitFor({timeout:35000});
      assert.equal(await inode(dest(n)),originals[n-1]);
    }
    assert.equal(submissions,2);
    assert.equal(fixture.stats.fetches,2);
    console.log("PASS: recreated the missing series and season folders, then restored both pack hardlinks after restart without another transfer");
  }
  if(listed||reordered){
    await owner.bringToFront();
    const inode=async path=>(await stat(path,{bigint:true})).ino;
    const firstInode=await inode(dest(1)),secondInode=await inode(dest(2));
    await unlink(dest(2));
    await button(owner,"Check files").click();
    await monitor(2).getByText("File missing",{exact:true}).waitFor();
    await button(monitor(2),"Replace episode separately").click();
    await button(monitor(2),"Cancel").click();
    assert.equal(submissions,2);
    fixture.offerEpisode();
    await button(monitor(2),"Replace episode separately").click();
    await button(monitor(2),"Confirm episode replacement").click();
    await monitor(2).getByText("Imported",{exact:true}).waitFor({timeout:85000});
    await restart(app);
    await owner.reload();
    await button(monitor(1),"Add from pack").waitFor();
    await monitor(2).getByText("Imported",{exact:true}).waitFor();
    assert.equal(await button(monitor(2),"Add from pack").count(),0);
    assert.equal(await inode(dest(1)),firstInode);
    assert.equal(await inode(await jobDir(id)+"/"+episodeName(2)),secondInode);
    assert.notEqual(await inode(dest(2)),secondInode);
    assert.ok(video.equals(await readFile(dest(2))));
    assert.equal(submissions,3);
    assert.equal(fixture.stats.fetches,3);
    assert.ok(fixture.stats.articles.every(n=>n===1));
    console.log("PASS: replaced only missing S02E02 after leaving the pack, preserving the first episode and original transfer across restart");
  }
}
