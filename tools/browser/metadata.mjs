import assert from "node:assert/strict";
import { once } from "node:events";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { dirname } from "node:path";
import { chromium } from "playwright";
import { button, run, session, shutdown, startCask, video } from "./transfer-setup.mjs";

let browser;
try {
  const paths = [
    "/data/media/movies/Old Film (2001) {tmdb-1000}/movie.webm",
    "/data/media/tv/Old Show (2001) {tmdb-2000}/Season 01/Episode.S01E01.webm",
  ];
  for (const path of paths) {
    await mkdir(dirname(path), {recursive:true});
    await writeFile(path,video,{flag:"wx"});
  }
  run("node",["arr-fixture.mjs"]);
  const app=await startCask(2);
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  const owner=await session(browser,true);
  const member=await session(browser,false);
  const base=new URL(owner.url()).origin;
  const endpoint=base+"/api/v1/catalog/matches";
  const panel=owner.locator(".match-panel");
  const action=name=>button(panel,name);
  const save=async()=>{
    const response=owner.waitForResponse(r=>r.url()===endpoint && r.request().method()==="PUT");
    await action("Save changes").click();
    const r=await response;
    assert.equal(r.status(),200);
    return r.request().postDataJSON();
  };
  const replay=async(page,data)=>{
    const {token}=await (await page.request.get(base+"/api/auth/token")).json();
    return (await page.request.put(endpoint,{headers:{Authorization:"Bearer "+token},data})).status();
  };
  await owner.setViewportSize({width:360,height:740});
  await button(owner,"Library").click();
  await button(owner,"Match local titles").click();
  await action("Metadata").click();
  await action("Select page").click();
  assert.ok(await panel.evaluate(el=>el.scrollWidth<=el.clientWidth));
  await action("Review (2)").click();
  await panel.getByText("Refresh from TMDB 1000").waitFor();
  await panel.getByText("Refresh from TMDB 2000").waitFor();
  const data=await save();
  assert.ok(data.changes.every(e=>e.refresh));
  await panel.getByText("2 titles updated.").waitFor();
  await action("Done").click();
  assert.equal(await replay(member,data),403);
  assert.equal(await replay(owner,data),412);
  console.log("PASS: mobile movie and series refresh, access control and stale batch rejection");

  const stopped=once(app,"exit",{signal:AbortSignal.timeout(15000)});
  app.kill("SIGTERM");
  assert.deepEqual(await stopped,[0,null]);
  await startCask(2);
  await owner.route("**/api/v1/discovery/media/**",r=>r.fulfill({status:503,json:{}}));
  await owner.reload();
  await button(owner,"List view").click();
  await button(owner,"Fixture Discovery Series").waitFor();
  await button(owner,"Fixture Discovery Movie").click();
  await owner.getByText("A fictional movie for automated testing.").waitFor();
  await owner.getByText(/103 min.*8\.2\/10/).waitFor();
  await button(owner,"Refresh metadata").click();
  await action("Restore filename title").click();
  const restored=await save();
  assert.equal(restored.changes[0].tmdb_id,0);
  await button(owner,"Old Film").click();
  await button(owner,"Refresh metadata").click();
  await save();
  await button(owner,"Fixture Discovery Movie").waitFor();
  for(const path of paths)assert.deepEqual(await readFile(path),video);
  console.log("PASS: saved details after restart without live detail access, restore and single refresh with unchanged files");
} finally {
  shutdown();
  await browser?.close();
}
