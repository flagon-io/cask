// Synthetic filenames in a disposable network-isolated library.
import assert from "node:assert/strict";
import {mkdir,writeFile} from "node:fs/promises";
import {chromium} from "playwright";
import {button,session,startCask,restart,shutdown,run} from "./transfer-setup.mjs";

const base="http://127.0.0.1:8080";
const api=base+"/api/v1/";
const id="01912345-0000-7000-8000-000000000001";
const root="/data/private/ExampleStudio";
const title="IsolatedFixture";
async function auth(page){
  const response=await page.request.get(base+"/api/auth/token");
  assert.equal(response.status(),200,"session must issue a token");
  const {token}=await response.json();
  assert.ok(typeof token==="string"&&token.length>0,"missing access token");
  return {Authorization:"Bearer "+token};
}
let browser;
try {
  await mkdir(root,{recursive:true});
  await mkdir("/data/media/movies",{recursive:true});
  await writeFile("/data/media/movies/Shared (2024) {tmdb-1001}.webm","shared");
  await writeFile(root+"/"+title+" {stashdb-"+id+"}.webm","fixture");
  run("node",["arr-fixture.mjs"]);
  let app=await startCask(2);
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  const admin=await session(browser,true);
  const member=await session(browser,false);
  const before=await auth(admin);
  const {subject}=await (await admin.request.get(api+"me",{headers:before})).json();
  assert.ok(subject);
  const search=api+"catalog/restricted/search";
  assert.equal((await admin.request.post(search,{headers:before,data:{}})).status(),403);
  process.env.CASK_RESTRICTED_DIR="/data/private";
  process.env.CASK_RESTRICTED_ADMIN=subject;
  app=await restart(app,null,null,2);
  await admin.bringToFront();
  await admin.goto(base+"/#library");
  await admin.reload();
  const open=button(admin,"Restricted library");
  await open.click();
  const panel=admin.getByRole("dialog",{name:"Restricted library"});
  const entries=panel.getByRole("listitem");
  await entries.getByText(title,{exact:true}).waitFor();
  await button(entries,"Follow").click();
  await button(entries,"Unfollow").waitFor();
  await panel.getByText("Track a private title").click();
  await panel.getByLabel("TPDB").check();
  await panel.getByLabel("Private title",{exact:true}).fill("PendingFixture");
  await panel.getByLabel("Provider UUID").fill(id);
  const request=admin.waitForRequest(r=>r.url().endsWith("/restricted/watches")&&r.method()==="PUT");
  await button(panel,"Add private watch").click();
  const watch=(await request).postDataJSON();
  await entries.getByText("Missing",{exact:true}).waitFor();
  assert.equal(await entries.count(),2);
  await panel.getByLabel("Search private titles").fill(title);
  await button(panel,"Scan and search").click();
  await entries.getByText("Missing",{exact:true}).waitFor({state:"detached"});
  assert.equal(await entries.count(),1);
  assert.ok(!admin.url().includes(title));
  const overflow=await panel.evaluate(el=>Array.from(el.querySelectorAll("*")).filter(e=>e.getBoundingClientRect().right>el.getBoundingClientRect().right+1).map(e=>e.tagName+"."+e.className));
  assert.ok(await panel.evaluate(el=>el.scrollWidth<=el.clientWidth+1),JSON.stringify(overflow));
  await button(panel,"Close restricted library").click();
  await panel.waitFor({state:"detached"});
  assert.ok(!(await admin.locator("body").innerText()).includes(title));
  const memberHeaders={...await auth(member),"X-Cask-Admin":"true","X-Cask-Viewer":subject};
  assert.equal((await member.request.post(search,{headers:memberHeaders,data:{}})).status(),403);
  assert.equal((await member.request.put(api+"catalog/restricted/watches",{headers:memberHeaders,data:watch})).status(),403);
  await writeFile(root+"/ArrivedFixture {tpdb-"+id+"}.mkv","fixture");
  app=await restart(app,null,null,2);
  await admin.reload();
  await open.click();
  await entries.getByText("ArrivedFixture",{exact:true}).waitFor();
  assert.equal(await button(entries,"Unfollow").count(),2);
  await panel.getByLabel(/Missing watches \(0\)/).waitFor();
  await button(panel,"Close restricted library").click();
  for(const page of [admin,member]){
    const headers=await auth(page);
    for(const path of ["catalog/inventory","discovery/search?query=Fixture","discovery/media/movie/1001/related","requests",...(page===admin?["notifications"]:[])]){
      const res=await page.request.get(api+path,{headers});
      assert.equal(res.status(),200,path);
      const text=await res.text();
      for(const secret of [title,id,"ExampleStudio","PendingFixture","ArrivedFixture"]){
        assert.ok(!text.includes(secret),"private data in "+path);
      }
    }
  }
  delete process.env.CASK_RESTRICTED_ADMIN;
  delete process.env.CASK_RESTRICTED_DIR;
  await restart(app,null,null,2);
  const after=await auth(admin);
  const me=await admin.request.get(api+"me",{headers:after});
  assert.equal(me.status(),200,"admin must still be signed in after restart");
  assert.ok((await me.json()).subject===subject,"admin identity changed after restart");
  assert.equal((await admin.request.post(search,{headers:after,data:{}})).status(),403);
  console.log("PASS: private provider namespaces, denial before opt-in and after revocation, member denial, arrival after restart and no shared search, recommendation, request or notification data");
}finally{
  shutdown();
  await browser?.close();
}
