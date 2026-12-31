import assert from "node:assert/strict";
import {execFileSync} from "node:child_process";
import {mkdir,rename,writeFile} from "node:fs/promises";
import {chromium} from "playwright";
import {choose} from "./select.mjs";
import {button,session,startCask,shutdown,run,restart} from "./transfer-setup.mjs";

const base="http://127.0.0.1:8080";
const root="/data/media/";
async function add(folder,file){
  await mkdir(root+folder,{recursive:true});
  await writeFile(root+folder+"/"+file,"fixture",{flag:"wx"});
}
let browser;
try{
  const album="music/Artist/Sunrise {mbid-00000000-0000-4000-8000-000000000001} [tracks-2+2]";
  await add("movies","Sunrise (2024) {tmdb-1200}.webm");
  await add(album+"/CD 1","01.flac");
  await add(album+"/CD 1","02.flac");
  await add(album+"/CD 2","02.flac");
  await add("audiobooks/Author/Sunrise {isbn-9780306406157} [chapters-2]","01.m4b");
  await add("books/Author","Sunrise {isbn-9780306406157}.epub");
  await add("comics/Volume 2/Sunrise {comicvine-1200} [issues-1]","Sunrise #1.cbz");
  const magazine="magazines/Orbit {issn-0317-8471}";
  await add(magazine,"Orbit #12.pdf");
  run("node",["arr-fixture.mjs"]);
  const app=await startCask(2);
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
  await panel.getByText("Series and volumes (0)").click();
  await panel.getByLabel("Series folder").fill("Volume 2");
  await panel.getByLabel("Specific volume").check();
  await panel.getByLabel("Volume title").fill("Sunrise");
  await panel.getByLabel("Comic Vine volume ID").fill("1200");
  await panel.getByLabel("Publication date").fill("2020-01-01");
  await button(panel,"Add watch").click();
  await panel.getByText("1 present / 0 missing / 0 to review").waitFor();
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
  await panel.getByLabel("Specific edition").check();
  await panel.getByLabel("Author folder").fill("Author");
  await panel.getByLabel("Book title").fill("Sunset");
  await panel.getByLabel("ISBN").fill("978-0-13-110362-7");
  await panel.getByLabel("Publication date").fill("2020-01-01");
  await button(panel,"Add watch").click();
  await panel.getByText("0 present / 1 missing / 0 to review").waitFor();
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
  const track=(n,ext)=>silence(music+"/untitled-"+n+"."+ext,"-metadata","album=Open Sky","-metadata","album_artist=North","-metadata","track="+n+"/3","-metadata","musicbrainz_releasegroupid="+group);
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
  await panel.getByText("1-50 of 132",{exact:true}).waitFor();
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
  assert.equal((await scanFiles()).present,1);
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
  await restart(app,null,null,2);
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
  shutdown();
  await browser?.close();
}
