import assert from "node:assert/strict";
import {once} from "node:events";
import {checkHealth} from "./health.mjs";
import {testRequestPlaybackScope} from "./request-playback.mjs";
import {chromium} from "playwright";
import {button,run,session,shutdown,startCask} from "./transfer-setup.mjs";

let browser;
try {
  run("node",["arr-fixture.mjs"]);
  process.env.CASK_CLIENTS_READ_ONLY="true";
  const app=await startCask(2);
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  const owner=await session(browser,true);
  const member=await session(browser,false);
  const heading=(page,name)=>page.getByRole("heading",{name,exact:true,level:1});
  const me="**/api/v1/me";
  const sessionURL="**/api/auth/get-session**";
  const outage=route=>route.fulfill({status:503,json:{message:"Service unavailable"}});
  const wanted=heading(owner,"Wanted");
  const discover=heading(member,"Discover");
  await Promise.all([heading(owner,"Discover").waitFor(),discover.waitFor()]);
  for (const page of [owner,member]) {
    await page.evaluate(()=>history.replaceState(null,"","#wanted"));
  }
  // A returning session can see the server HTML before React reads #wanted.
  const initial=await owner.request.get(owner.url());
  assert.ok(initial.ok());
  assert.doesNotMatch(await initial.text(),/<h1[^>]*>Discover<\/h1>/);
  const stopped=once(app,"exit",{signal:AbortSignal.timeout(15000)});
  app.kill("SIGTERM");
  assert.deepEqual(await stopped,[0,null]);
  await startCask(2);

  let reads=0,memberReads=0;
  owner.on("request",r=>{if(new URL(r.url()).pathname==="/api/v1/monitors")reads++});
  member.on("request",r=>{if(new URL(r.url()).pathname==="/api/v1/monitors")memberReads++});
  await owner.route(me,outage,{times:1});
  await member.route(sessionURL,outage,{times:1});
  // The owner can need both identity retries and a fresh token after a
  // restart. Keep the response observer joined to the navigation so closing
  // Chromium on a failed assertion cannot mask the original failure.
  const recovery={timeout:30000};
  const monitorRead=()=>owner.waitForResponse(r=>new URL(r.url()).pathname==="/api/v1/monitors" && r.ok(),recovery);
  await Promise.all([
    monitorRead(),
    owner.reload(recovery).then(async()=>{
      const first=await Promise.race([
        wanted.waitFor(recovery).then(()=>"Wanted"),
        heading(owner,"Discover").waitFor(recovery).then(()=>"Discover"),
      ]);
      assert.equal(first,"Wanted","Temporary identity failure redirected the owner to Discover");
    }),
    member.reload(recovery).then(()=>discover.waitFor(recovery)),
  ]);
  assert.equal(memberReads,0);
  assert.equal(new URL(owner.url()).hash,"#wanted");
  console.log("PASS: concurrent owner and member sessions recovered after restart and retained the correct access");

  const before=reads;
  let attempts=0;
  await owner.route(me,route=>{
    attempts++;
    return outage(route);
  });
  await owner.reload();
  const retry=button(owner,"Retry access check");
  await retry.waitFor({timeout:20000});
  assert.equal(attempts,4);
  assert.equal(reads,before);
  assert.equal(await wanted.count(),0);
  assert.equal(await heading(owner,"Discover").count(),0);
  await owner.unroute(me);
  await Promise.all([monitorRead(), retry.click()]);
  await wanted.waitFor();
  assert.ok(reads>before);
  console.log("PASS: bounded retries surfaced a recoverable outage without assuming member permissions");

  let failedSessionReads=0;
  await member.route(sessionURL,route=>{
    failedSessionReads++;
    return outage(route);
  });
  await member.reload();
  const retrySession=button(member,"Retry access check");
  await retrySession.waitFor({timeout:20000});
  assert.equal(failedSessionReads,4);
  assert.equal(await member.getByLabel("Password",{exact:true}).count(),0);
  await member.unroute(sessionURL);
  await retrySession.click();
  await discover.waitFor();
  assert.equal(memberReads,0);
  console.log("PASS: session outage kept sign-in hidden and manual retry restored the member session");

  // Keep the identity inconsistent for the whole navigation, even if the
  // session client revalidates while the page is mounting.
  // Chromium can discard a response body when the previous document unloads.
  // Identify this exact fixture by its response header across the reload.
  const mismatch=route=>route.fulfill({headers:{"x-fixture":"mismatched-identity"},json:{
    subject:"different-account",admin:true,catalogAccess:true,playback_access:true
  }});
  await member.route(me,mismatch);
  await member.evaluate(()=>history.replaceState(null,"","#wanted"));
  await Promise.all([
    member.waitForResponse(r=>new URL(r.url()).pathname==="/api/v1/me" && r.ok() &&
      r.headers()["x-fixture"]==="mismatched-identity"),
    member.reload(),
  ]);
  await retrySession.waitFor();
  await member.unroute(me,mismatch);
  assert.equal(memberReads,0);
  assert.equal(await heading(member,"Wanted").count(),0);
  console.log("PASS: mismatched identity did not open the admin route or read monitors");

  let rejected=0,issued=0;
  owner.on("response",r=>{if(new URL(r.url()).pathname==="/api/auth/token" && r.ok())issued++});
  await owner.route(me,route=>{
    rejected++;
    return route.fulfill({status:401,json:{detail:"Temporary verifier outage"}});
  },{times:1});
  await owner.reload();
  await wanted.waitFor();
  assert.equal(rejected,1);
  assert.equal(issued,2);
  console.log("PASS: fresh identity verification restored Wanted after a temporary 401");

  const base=new URL(owner.url()).origin;
  await checkHealth(owner,base);
  await owner.goto(base+"/#setup");
  await owner.getByText(/Manager writes and new downloads are blocked/).waitFor();
  await owner.getByRole("button",{name:/5.*Review/}).click();
  await owner.getByText("Writes blocked",{exact:true}).waitFor();
  await owner.getByText("Submissions blocked",{exact:true}).waitFor();
  await owner.getByRole("button",{name:/2.*Downloads/}).click();
  await owner.getByText(/Download clients are read-only/).waitFor();
  await button(owner,"Add download client").click();
  assert.equal(await owner.getByLabel("Allow new downloads").count(),0);
  assert.ok(await owner.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  console.log("PASS: startup guards appear in mobile setup and client editors cannot grant submissions");
  await testRequestPlaybackScope(member.context(),base);
} finally {
  shutdown();
  await browser?.close();
}
