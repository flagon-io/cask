import assert from "node:assert/strict";
import {mkdir,writeFile} from "node:fs/promises";
import {chromium} from "playwright";
import {button,session,startCask,shutdown,run} from "./transfer-setup.mjs";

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
  run("node",["arr-fixture.mjs"]);
  await startCask(2);
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  const admin=await session(browser,true);
  const member=await session(browser,false);
  const {token}=await (await member.request.get(base+"/api/auth/token")).json();
  for(const kind of ["music","books","audiobooks","comics"]){
    for(const method of ["GET","POST"]){
      const res=await member.request.fetch(base+"/api/v1/catalog/collections?kind="+kind,{method,headers:{Authorization:"Bearer "+token}});
      assert.equal(res.status(),403);
    }
  }
  await admin.bringToFront();
  await admin.setViewportSize({width:360,height:740});
  await button(admin,"Library").click();
  await button(admin,"Other libraries").click();
  const panel=admin.getByRole("dialog",{name:"Other libraries"});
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
  await button(panel,"Audiobooks").click();
  await item.getByText("Missing (1)",{exact:true}).waitFor();
  await panel.getByText("Scan history (1)").waitFor();
  await button(panel,"Close libraries").click();
  await admin.locator(".library-grid .library-tile").first().waitFor();
  assert.equal(await admin.locator(".library-grid .library-tile").count(),1);
  console.log("PASS: same-title libraries, provider namespaces, independent history and gaps, mobile layout and member denial");
} finally {
  shutdown();
  await browser?.close();
}
