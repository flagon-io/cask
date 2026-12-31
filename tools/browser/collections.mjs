import assert from "node:assert/strict";
import {createServer} from "node:http";
import {createHash} from "node:crypto";
import {execFileSync} from "node:child_process";
import {mkdir,readFile,rename,writeFile} from "node:fs/promises";
import {chromium} from "playwright";
import {choose} from "./select.mjs";
import {button,video,session,startCask,shutdown,run,restart} from "./transfer-setup.mjs";

const base="http://127.0.0.1:8080";
const root="/data/media/";
async function add(folder,file,data="fixture"){
  await mkdir(root+folder,{recursive:true});
  await writeFile(root+folder+"/"+file,data,{flag:"wx"});
}
let browser;
let uploads=0;
const deliveryName="Sunset {isbn-9780131103627}.pdf";
let deliveryDir="";
const info="d6:lengthi333e4:name"+deliveryName.length+":"+deliveryName+"12:piece lengthi16384e6:pieces20:01234567890123456789e";
const hash=createHash("sha1").update(info).digest("hex");
const sourceId="00000000-0000-7000-8000-000000000011";
const clientId="00000000-0000-7000-8000-000000000012";
const shelfFixture=createServer(async(req,res)=>{
  if(req.url.startsWith("/feed")){
    res.setHeader("Content-Type","application/xml");
    return res.end(`<rss><channel><item><title>Sunset Book PDF</title><size>333</size><enclosure url="/file"/><attr name="infohash" value="${hash}"/></item></channel></rss>`);
  }
  if(req.url==="/file")return res.end("d4:info"+info+"e");
  const chunks=[];
  for await(const chunk of req)chunks.push(chunk);
  const rpc=JSON.parse(Buffer.concat(chunks).toString());
  let result=true;
  if(rpc.method==="auth.login")res.setHeader("Set-Cookie","_session_id=test");
  if(rpc.method==="core.get_session_state")result=[];
  if(rpc.method==="core.get_config_values")result={move_completed:false};
  if(rpc.method==="core.get_torrent_status"){
    result={state:"Seeding",is_finished:true,progress:100,save_path:deliveryDir,
      files:[{path:deliveryName,index:0,size:333}],file_progress:[1],file_priorities:[1]};
  }
  if(rpc.method==="core.add_torrent_file"){
    deliveryDir=rpc.params[2].download_location;
    assert.match(deliveryDir,/^\/data\/torrents\/cask-collections\/[a-f0-9-]{36}$/);
    await mkdir(deliveryDir,{recursive:true});
    await writeFile(deliveryDir+"/"+deliveryName,Buffer.alloc(333,1),{flag:"wx"});
    assert.equal(rpc.params[0],hash+".torrent");
    uploads++;
    result=hash;
  }
  res.setHeader("Content-Type","application/json");
  res.end(JSON.stringify({result,id:rpc.id}));
});
try{
  await new Promise(resolve=>shelfFixture.listen(0,"127.0.0.1",resolve));
  const album="music/Artist/Sunrise {mbid-00000000-0000-4000-8000-000000000001} [tracks-2+2]";
  await mkdir(root+"movies",{recursive:true});
  await writeFile(root+"movies/Sunrise (2024) {tmdb-1200}.webm",video,{flag:"wx"});
  await add(album+"/CD 1","01.flac");
  await add(album+"/CD 1","02.flac");
  await add(album+"/CD 2","02.flac");
  await add("audiobooks/Author/Sunrise {isbn-9780306406157} [chapters-2]","01.m4b");
  await add("books/Author","Sunrise.fb2",'<FictionBook><description><title-info><author><first-name>River</first-name><last-name>Lane</last-name></author><book-title>Sunrise</book-title></title-info><publish-info><isbn>978-0-306-40615-7</isbn></publish-info></description><body/></FictionBook>');
  const comics="comics/Volume 2/Sunrise {comicvine-1200} [issues-4]";
  await add(comics,"Sunrise #1-3.cbz");
  await add(comics,"Sunrise #3.5.cbz");
  await add(comics,"Sunrise #4.pdf");
  const magazine="magazines/Orbit {issn-0317-8471}";
  await add(magazine,"Orbit #12.pdf");
  run("node",["arr-fixture.mjs"]);
  let app=await startCask(2);
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  const admin=await session(browser,true);
  const member=await session(browser,false);
  const {token}=await (await member.request.get(base+"/api/auth/token")).json();
  for(const kind of ["music","books","audiobooks","comics","magazines"]){
    for(const method of ["GET","POST"]){
      const res=await member.request.fetch(base+"/api/v1/catalog/collections?kind="+kind,{method,headers:{Authorization:"Bearer "+token}});
      assert.equal(res.status(),403);
    }
  }
  for(const kind of ["books","audiobooks","music","comics","magazines"]){
    const denied=await member.request.put(base+"/api/v1/catalog/collections/watches?kind="+kind,{
      headers:{Authorization:"Bearer "+token},data:{revision:0,watches:[]}
    });
    assert.equal(denied.status(),403);
  }
  await admin.bringToFront();
  await admin.setViewportSize({width:360,height:740});
  await button(admin,"Library").click();
  const shortcuts=admin.getByRole("group",{name:"Local collections"});
  await shortcuts.waitFor();
  assert.equal(await shortcuts.getByRole("button").count(),5);
  await button(shortcuts,"Music").click();
  const panel=admin.getByRole("dialog",{name:"Local collections"});
  const item=panel.getByRole("listitem");
  for(const [label,id,state] of [["Music","mbid:","Missing (1)"],["Books","isbn:9780306406157","Complete"],["Audiobooks","isbn:9780306406157","Missing (1)"],["Comics","comicvine:1200","Complete"]]){
    await button(panel,label).click();
    await button(panel,"Scan folder").click();
    await item.getByText("Sunrise",{exact:true}).waitFor();
    assert.equal(await item.count(),1);
    assert.ok((await item.innerText()).includes(id));
    if(label==="Books")assert.ok((await item.innerText()).includes("River Lane"));
    assert.ok((await item.innerText()).includes(state));
    assert.ok(await panel.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  }
  await button(panel,"Music").click();
  await item.getByText("2.1",{exact:true}).waitFor();
  await add(album+"/CD 2","01.flac");
  await button(panel,"Scan folder").click();
  await item.getByText("Complete",{exact:true}).waitFor();
  await panel.getByText("Scan history (2)").click();
  await button(panel,"Comics").click();
  await item.getByText("Reading order").click();
  assert.deepEqual(await item.locator("ol li").allTextContents(),["Sunrise #1-3.cbz","Sunrise #3.5.cbz","Sunrise #4.pdf"]);
  await panel.getByText("Series and volumes (0)").click();
  await panel.getByLabel("Series folder").fill("Volume 2");
  await panel.getByLabel("Specific volume").check();
  await panel.getByLabel("Volume title").fill("Sunrise");
  await panel.getByLabel("Comic Vine volume ID").fill("1200");
  await panel.getByLabel("Publication date").fill("2020-01-01");
  await button(panel,"Add watch").click();
  await panel.getByText("1 present / 0 missing / 0 to review").waitFor();
  await add(comics,"Sunrise #2.cbz");
  await button(panel,"Scan folder").click();
  await item.getByText("Check files",{exact:true}).waitFor();
  await panel.getByText("0 present / 0 missing / 1 to review").waitFor();
  await button(panel,"Audiobooks").click();
  await item.getByText("Missing (1)",{exact:true}).waitFor();
  await panel.getByText("Authors and audio editions (0)").click();
  await panel.getByLabel("Author folder").fill("Author");
  await panel.getByLabel("Specific edition").check();
  await panel.getByLabel("Book title").fill("Sunrise");
  await panel.getByLabel("ISBN").fill("9780306406157");
  await panel.getByLabel("Publication date").fill("2020-01-01");
  await button(panel,"Add watch").click();
  await panel.getByText("1 incomplete",{exact:true}).waitFor();
  await panel.getByText("Missing 2",{exact:true}).waitFor();
  await panel.getByText("Scan history (1)").waitFor();
  await button(panel,"Books").click();
  await panel.getByText("Authors and editions (0)").click();
  await panel.getByLabel("Author folder").fill("Author");
  await button(panel,"Add watch").click();
  await panel.getByText("1 present / 0 missing / 0 to review").waitFor();
  await panel.getByText("Find editions by author").click();
  const loadJSON=(label,value)=>panel.getByLabel(label).setInputFiles({name:"metadata.json",mimeType:"application/json",buffer:Buffer.from(JSON.stringify(value))});
  await loadJSON("OPDS catalog file",{publications:[
    {metadata:{title:"Invalid date",author:"Author",identifier:"urn:isbn:9780131103627",published:"2025-02-31"}},
    {metadata:{title:"Other",author:"Someone",identifier:"urn:isbn:9780140328721",published:"2025-01-01"}},
    {metadata:{title:"Published",author:[{name:"Author"}],identifier:"urn:isbn:9780140328721",published:"2025-02-01",language:"en"}},
  ]});
  await panel.getByText("1 new edition for followed authors").waitFor();
  await panel.getByText("Published",{exact:true}).waitFor();
  await button(panel,"Watch edition").click();
  const publication=panel.locator(".publication-row").filter({hasText:"Published"});
  await publication.getByText("0 present / 1 missing / 0 to review").waitFor();
  await loadJSON("OPDS catalog file",{publications:[
    {metadata:{title:"Published",author:"Author",identifier:"urn:isbn:9780131103627",published:"2025-03-01"}},
  ]});
  await panel.getByText("Another ISBN is watched for this title. Both editions will be kept.").waitFor();
  await button(publication,"Unfollow").click();
  await publication.waitFor({state:"detached"});
  await panel.getByLabel("Specific edition").check();
  await panel.getByLabel("Author folder").fill("Author");
  await panel.getByLabel("Book title").fill("Sunset");
  await panel.getByLabel("ISBN").fill("978-0-13-110362-7");
  await panel.getByLabel("Publication date").fill("2020-01-01");
  await button(panel,"Add watch").click();
  await panel.getByText("0 present / 1 missing / 0 to review").waitFor();
  const endpoint=base+"/api/v1/acquisition/collections/search";
  const origin="http://127.0.0.1:"+shelfFixture.address().port;
  const auth=(await (await admin.request.get(base+"/api/auth/token")).json()).token;
  for(const [id,kind,url] of [[sourceId,"torznab",origin+"/feed"],[clientId,"deluge",origin]]){
    const saved=await admin.request.put(base+"/api/v1/acquisition/connections/"+id,{
      headers:{Authorization:"Bearer "+auth,"If-None-Match":"*"},
      data:{name:"Fixture "+kind,url,kind,is_enabled:true,secret:"fixture",...(kind==="deluge"?{remote_download_root:"/data/torrents"}:{})}
    });
    assert.equal(saved.status(),200);
  }
  assert.equal((await member.request.post(endpoint,{headers:{Authorization:"Bearer "+token},
    data:{kind:"books",watch:1,revision:2,source_id:sourceId,client_id:clientId}})).status(),403);
  const missing=panel.locator(".publication-row").filter({hasText:"Sunset"});
  await missing.getByText("Find a release").click();
  await choose(missing.getByRole("combobox",{name:"Collection indexer"}),sourceId);
  await choose(missing.getByRole("combobox",{name:"Collection download client"}),clientId);
  await button(missing,"Search this indexer").click();
  await missing.getByText("Sunset Book PDF").waitFor();
  assert.equal(uploads,0);
  await button(missing,"Send to Deluge").click();
  await missing.getByText(/Submitted. Follow the transfer/).waitFor();
  assert.equal(uploads,1);
  await button(missing,"Check completed download").click();
  await button(missing,"Copy completed release").click();
  await missing.getByText(/Copied to the library/).waitFor();
  assert.deepEqual(await readFile(deliveryDir+"/"+deliveryName),Buffer.alloc(333,1));
  assert.deepEqual(await readFile(root+"books/Sunset {isbn-9780131103627}/"+deliveryName),Buffer.alloc(333,1));
  assert.equal(uploads,1);
  await button(panel,"Scan folder").click();
  await missing.getByText("1 present / 0 missing / 0 to review").waitFor();
  await panel.getByLabel("Author folder").fill("New release");
  await button(panel,"Add watch").click();
  await panel.getByText("Authors and editions (3)").waitFor();
  assert.ok(await panel.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  console.log("PASS: reviewed a missing ISBN, checked the verified torrent and sent it once with explicit approval");
  await button(panel,"Magazines").click();
  await panel.getByText("Issue schedules (0)").click();
  await panel.getByLabel("Magazine title").fill("Orbit");
  await panel.getByLabel("ISSN").fill("0317-8471");
  await panel.getByLabel("First issue date").fill("2020-01-31");
  await panel.getByLabel("First issue number").fill("12");
  await button(panel,"Add watch").click();
  await panel.getByText("Waiting for first scan").waitFor();
  await button(panel,"Scan folder").click();
  await item.getByText("Orbit #12").waitFor();
  await panel.getByText(/^Missing #13, #14/).waitFor();
  await button(panel,"Edit schedule").click();
  await panel.getByLabel("calendar",{exact:true}).check();
  await panel.getByLabel("Following issues (calendar only)").fill("15 2020-04-30, 18 2099-01-15");
  await button(panel,"Save schedule").click();
  await panel.getByText("Missing #15",{exact:true}).waitFor();
  await panel.getByText("Due 2099-01-15 (#18)").waitFor();
  assert.ok(await panel.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  await add(magazine,"Second #012.pdf");
  await button(panel,"Scan folder").click();
  await item.getByText("Check files").waitFor();
  assert.equal(await item.count(),1);
  await item.getByText(/2 files/).waitFor();
  assert.ok(await panel.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  await button(panel,"Unfollow").click();
  await panel.getByText("Issue schedules (0)").waitFor();
  // Use locally generated silence and a chapter index. No external recordings.
  const music=root+"music/Someone/Unknown";
  const audio=root+"audiobooks/Someone/Story";
  await mkdir(music,{recursive:true});
  await mkdir(audio,{recursive:true});
  const silence=(path,...args)=>execFileSync("ffmpeg",["-nostdin","-v","error","-f","lavfi","-i","anullsrc=r=16000:cl=mono:d=2",...args,path]);
  const group="00000000-0000-4000-8000-000000000029";
  const artist="00000000-0000-4000-8000-000000000030";
  const releaseId="00000000-0000-4000-8000-000000000033";
  const coArtist="00000000-0000-4000-8000-000000000032";
  const track=(n,ext)=>silence(music+"/untitled-"+n+"."+ext,"-metadata","album=Open Sky","-metadata","album_artist=North","-metadata","track="+n+"/3","-metadata","musicbrainz_albumid="+releaseId,"-metadata","musicbrainz_releasegroupid="+group,"-metadata","musicbrainz_albumartistid="+(n===2 ? artist+"; "+coArtist : coArtist+";"+artist));
  for(const n of [1,3])track(n,"flac");
  await writeFile("/tmp/times",";FFMETADATA1\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=0\nEND=1000\ntitle=The shore\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=1000\nEND=2000\ntitle=The pier\n");
  silence(audio+"/story.m4b","-i","/tmp/times","-map_chapters","1","-c:a","aac","-f","mp4");
  await button(panel,"Music").click();
  await button(panel,"Scan folder").click();
  const tagged=item.filter({hasText:"Open Sky"});
  await tagged.getByText("Missing (1)",{exact:true}).waitFor();
  await tagged.getByText("2",{exact:true}).waitFor();
  await panel.getByRole("searchbox").fill("North");
  await panel.getByText("1-1 of 1",{exact:true}).waitFor();
  assert.ok((await tagged.innerText()).includes("FLAC"));
  await panel.getByText("Artists and releases (0)").click();
  await panel.getByLabel("Artist or folder").fill("North");
  await panel.getByLabel("Specific album").check();
  await panel.getByLabel("Require lossless audio").check();
  await panel.getByLabel("Album title").fill("Open Sky");
  await panel.getByLabel("MusicBrainz UUID").fill(group);
  await panel.getByLabel(/Use a release group ID/).check();
  await panel.getByLabel("Release date").fill("2020-01-01");
  await button(panel,"Add watch").click();
  await panel.getByText("1 incomplete",{exact:true}).waitFor();
  await panel.getByText("Missing 2",{exact:true}).waitFor();
  track(2,"mp3");
  await button(panel,"Scan folder").click();
  await panel.getByText("1 awaiting lossless audio").waitFor();
  await rename(music+"/untitled-2.mp3","/data/original-track.mp3");
  track(2,"flac");
  await button(panel,"Scan folder").click();
  await panel.getByText("1 present / 0 missing / 0 to review").waitFor();
  assert.ok(await panel.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  await panel.getByLabel("Artist or folder").fill("Alias");
  await panel.getByLabel("MusicBrainz album artist UUID").fill(artist);
  await button(panel,"Add watch").click();
  const artistWatch=panel.locator(".publication-row").filter({hasText:"Alias"});
  await artistWatch.getByText("1 present / 0 missing / 0 to review").waitFor();
  await panel.getByRole("searchbox").fill(artist);
  await tagged.getByText("Album artist "+artist).waitFor();
  await panel.getByRole("searchbox").fill(coArtist);
  await tagged.getByText("Album artist "+coArtist).waitFor();
  await tagged.getByText("Check MusicBrainz tags").click();
  const release={id:releaseId,"artist-credit":[artist,coArtist].map(id=>({artist:{id}})),"release-group":{id:group},title:"Open Sky","track-count":3};
  await loadJSON("Release JSON file",{...release,title:"Mismatch"});
  await tagged.getByText("Check missing or conflicting album title.").waitFor();
  await loadJSON("Release JSON file",{releases:[release]});
  await tagged.getByText(/Release ID, group, album artists, title and track count match/).waitFor();
  assert.ok(await panel.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  console.log("PASS: per-shelf watches, comic volume, independent audiobook, missing track, lossy copy, lossless completion");
  await button(panel,"Audiobooks").click();
  await button(panel,"Scan folder").click();
  await panel.getByText("2 embedded chapters").click();
  await panel.getByText("The pier",{exact:true}).waitFor();
  assert.ok(await panel.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  await button(panel,"Books").click();
  for(let i=0;i<131;i++)await add("books/New","Edition "+i+".epub");
  await button(panel,"Scan folder").click();
  await button(panel,"Read remaining tags").click();
  await panel.getByText(/files left to inspect/).waitFor({state:"hidden"});
  await panel.getByText("1-50 of 133",{exact:true}).waitFor();
  const inboxUrl = base+"/api/v1/catalog/collections/inbox?kind=books";
  assert.equal((await member.request.post(inboxUrl,{headers:{Authorization:"Bearer "+token},data:{}})).status(),403);
  const bookName="Moon {isbn-9780140328721}.pdf";
  await add("books/.incoming/New release",bookName);
  await panel.getByText("Import watched releases").click();
  await button(panel,"Review inbox").click();
  await panel.getByText("1 ready to copy / 0 skipped").waitFor();
  assert.ok(await panel.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  await button(panel,"Copy release").click();
  await panel.getByText("Copied to books.",{exact:false}).waitFor();
  await panel.getByText("1-50 of 134",{exact:true}).waitFor();
  for(const folder of ["books/.incoming/New release","books/New release"]){
    assert.equal(await readFile(root+folder+"/"+bookName,"utf8"),"fixture");
  }
  await button(panel,"Review inbox").click();
  await panel.getByText("0 ready to copy / 1 skipped").waitFor();
  console.log("PASS: administrator reviewed and copied a watched ISBN once, preserving the source and denying member access");
  console.log("PASS: embedded music tags, track gap, creator search, timed audiobook chapters and continued metadata scans");
  await button(panel,"Close libraries").click();
  await button(shortcuts,"Audiobooks").click();
  await panel.getByText("2 embedded chapters").waitFor();
  await button(panel,"Close libraries").click();
  await admin.locator(".library-grid .library-tile").first().waitFor();
  assert.equal(await admin.locator(".library-grid .library-tile").count(),1);
  console.log("PASS: same-title libraries, provider namespaces, independent history and gaps, mobile layout and member denial");
  const indexURL=base+"/api/v1/catalog/video-index";
  for(const method of ["GET","POST","PUT"]){
    const res=await member.request.fetch(indexURL,{method,headers:{Authorization:"Bearer "+token},
      ...(method==="PUT"?{data:{interval:"hourly",revision:0}}:{})});
    assert.equal(res.status(),403);
  }
  const files=admin.getByRole("dialog",{name:"File history"});
  await button(admin,"File history").click();
  const scanFiles=async()=>{
    const [response]=await Promise.all([
      admin.waitForResponse(r=>r.url().startsWith(indexURL)&&r.request().method()==="POST"),
      button(files,"Scan files").click(),
    ]);
    assert.equal(response.status(),200);
    const report=await response.json();
    assert.ok(!JSON.stringify(report).includes(root));
    return report;
  };
  const baseline=await scanFiles();
  assert.equal(baseline.present,1);
  assert.equal(baseline.growth.bytes,video.length);
  assert.equal(baseline.growth.change_bytes,0);
  await files.getByText("Video storage trend").click();
  await files.getByText(/Scan over at least seven days/).waitFor();
  assert.equal(baseline.unchecked,1);
  assert.equal((await member.request.post(indexURL+"/streams",{headers:{Authorization:"Bearer "+token}})).status(),403);
  await button(files,"Unchecked").click();
  await files.getByText("1 results",{exact:true}).waitFor();
  await button(files,"Inspect streams").click();
  await files.getByText("0 unchecked / 1 present",{exact:true}).waitFor();
  await button(files,"All files").click();
  await files.getByText("Video and audio recognized",{exact:true}).waitFor();
  await files.getByText(/VP9.*OPUS/).waitFor();
  assert.ok(await files.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  await button(files,"Changes").click();
  const schedule=files.getByRole("combobox",{name:"Scan schedule"});
  await choose(schedule,"daily");
  await schedule.getByText("Daily").waitFor();
  const original=root+"movies/Sunrise (2024) {tmdb-1200}.webm";
  await rename(original,"/data/away.webm");
  const longName="episode-"+"x".repeat(160)+".mkv";
  await add("TV/Series",longName);
  const report=await scanFiles();
  assert.equal(report.missing,1);
  assert.equal(report.issues,1);
  await button(files,"Missing").click();
  await files.getByText("movies/Sunrise (2024) {tmdb-1200}.webm",{exact:true}).waitFor();
  await button(files,"Needs review").click();
  await files.getByText("Missing show title or episode number",{exact:true}).waitFor();
  assert.ok(await files.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  await button(files,"Close file history").click();
  app=await restart(app,null,null,2);
  await admin.reload();
  await button(shortcuts,"Music").waitFor();
  await button(admin,"File history").click();
  await schedule.getByText("Daily").waitFor();
  await files.getByText("1 present / 1 missing").waitFor();
  await rename("/data/away.webm",original);
  const restored=await scanFiles();
  assert.equal(restored.missing,0);
  await files.getByText("Returned",{exact:true}).waitFor();
  assert.equal(restored.entries.length,3);
  assert.ok(await files.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  const background=files.getByLabel("Inspect indexed video and audio streams in the background");
  assert.equal(await background.isChecked(),false);
  await background.click();
  await files.getByText("1 stream warning",{exact:true}).waitFor({timeout:25000});
  assert.equal(await background.isChecked(),true);
  await button(files,"Stream warnings").click();
  await files.getByText("Could not verify video format",{exact:true}).waitFor();
  assert.equal(await files.getByText("Video and audio recognized",{exact:true}).count(),0);
  await button(files,"Changes").click();
  console.log("PASS: admin-only library stream checks, pending and warning filters, background inspection and mobile layout");
  await button(files,"Close file history").click();
  await restart(app,null,null,2);
  await admin.reload();
  await button(shortcuts,"Music").waitFor();
  await button(admin,"File history").click();
  await files.getByText("1 stream warning",{exact:true}).waitFor();
  assert.equal(await background.isChecked(),true);
  await choose(schedule,"watch");
  await files.getByText(/Watching movie and TV folders/).waitFor();
  await add("TV/Live/Season 01","Live.S01E01.webm");
  await add("TV","Loose (2025) - S01E01.webm");
  await files.getByText("TV/Live/Season 01/Live.S01E01.webm",{exact:true}).waitFor({timeout:30000});
  await files.getByText("TV/Loose (2025) - S01E01.webm",{exact:true}).waitFor({timeout:30000});
  await files.getByText("4 present / 0 missing").waitFor();
  await files.getByText("1 need review",{exact:true}).waitFor();
  await button(files,"Needs review").click();
  await files.getByText("TV/Series/"+longName,{exact:true}).waitFor();
  await files.getByText("TV/Loose (2025) - S01E01.webm",{exact:true}).waitFor({state:"detached"});
  await files.getByText("Missing show title or episode number",{exact:true}).waitFor();
  assert.ok(await files.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  await choose(schedule,"manual");
  await schedule.getByText("Manual").waitFor();
  console.log("PASS: watched new TV folders and refreshed file history without a manual scan, then disabled notifications");
  console.log("PASS: admin-only file history captured additions, missing and returned videos after restart, including unlabelled TV files at 360px");
} finally {
  shelfFixture.close();
  shutdown();
  await browser?.close();
}
