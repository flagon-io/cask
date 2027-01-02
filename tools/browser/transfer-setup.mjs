const readOnlyImports = process.argv.includes("--request-import") || process.argv.includes("--direct-import");
// Only run inside the browser test image with external networking disabled.
import assert from "node:assert/strict";
import {spawn} from "node:child_process";
import {randomUUID} from "node:crypto";
import {once} from "node:events";
import {mkdir,readFile} from "node:fs/promises";
import {networkInterfaces} from "node:os";
import {createInterface} from "node:readline";
import {createServer,request as forward} from "node:http";
import {setTimeout as sleep} from "node:timers/promises";
import {choose} from "./select.mjs";

assert.equal(process.cwd(),"/test");
const split=process.argv.includes("--split");
if(split)assert.equal(process.env.CASK_TEST_NETWORK,"internal-bridge");
else assert.ok(Object.values(networkInterfaces()).flat().every(a=>a.internal));
const base=split?"http://api:8080":"http://127.0.0.1:8080";
const source=split?"http://fixture":"http://127.0.0.1";
const qualityRequest=process.argv.includes("--household-quality");
const video=await readFile(qualityRequest?"/tmp/uhd.webm":"/tmp/movie.webm");
assert.ok(video.length>1024*1024);
for(const dir of ["/data/media","/data/torrents","/data/usenet/complete"])await mkdir(dir,{recursive:true});

const children=new Set();
function run(command,args,env={}){
  const child=spawn(command,args,{stdio:"ignore",env:{...process.env,...env}});
  children.add(child);
  child.once("exit",()=>children.delete(child));
  return child;
}
async function startCask(expectedChildren=process.argv.includes("--deluge")?4:3){
  if(split)return null;
  const app=run("/opt/cask/entrypoint.sh",[],{
    ...(process.argv.includes("--reporting")?{CASK_DISCORD_FIXTURE_URL:"http://127.0.0.1:8186"}:{}),
    ...(process.argv.includes("--cross-seed")?{CASK_CROSS_SEED_DIR:"/data/seeds",CASK_CROSS_SEED_ROOT:"/data/seeds"}:{}),
    ...(process.argv.includes("--engine")?{CASK_DOWNLOAD_ROOT:"/downloads",CASK_LIBRARY_DIR:"/data/media",CASK_DOWNLOAD_DIR:"/downloads"}:{CASK_SHARED_DATA_DIR:"/data"}),CASK_TMDB_READ_TOKEN:"fixture-tmdb-token",
    ...(process.argv.includes("--subtitles")||process.argv.includes("--auto-subtitles")?{
      CASK_DISCORD_FIXTURE_URL:"http://127.0.0.1:8186",
      HTTPS_PROXY:"http://127.0.0.1:8184",SSL_CERT_FILE:"/tmp/provider.crt",
      CASK_OPENSUBTITLES_API_KEY:"fixture-key",CASK_OPENSUBTITLES_TOKEN:"fixture-token",
      CASK_OPENSUBTITLES_DOWNLOADS:"true",
    }:{}),
    CASK_TVMAZE_URL:"http://127.0.0.1:7878/maze",CASK_TMDB_URL:"http://127.0.0.1:7878/tmdb",CASK_BASE_URL:base,
    CASK_MANAGERS_READ_ONLY:"true",CASK_ALLOW_SIGNUP:"true",CASK_PLAYBACK_VIEWERS:"*",CASK_CATALOG_VIEWERS:"*",
  });
  for(let i=0;i<80;i++){
    assert.equal(children.size,expectedChildren,"fixture exited during startup");
    const response=await fetch(base+"/api/auth/cask/setup",{signal:AbortSignal.timeout(1500)}).catch(()=>null);
    if(response?.ok)return app;
    await sleep(250);
  }
  throw new Error("Cask did not become ready");
}
const button=(page,name)=>page.getByRole("button",{name,exact:true});

const row=page=>page.locator("article",{has:page.getByRole("heading",{name:"Fixture Automatic Movie",exact:true})});

async function session(browser,owner){
  const context=await browser.newContext({viewport:{width:390,height:800}});
  const page=await context.newPage();
  page.setDefaultTimeout(12000);
  const headers={Origin:base};
  if(owner)headers["x-cask-setup-token"]=(await readFile("/config/setup-token","utf8")).trim();
  const data={email:randomUUID()+"@example.test",name:owner?"Fixture owner":"Fixture member",password:randomUUID()};
  const began=performance.now();
  const result=await page.request.post(base+"/api/auth/sign-up/email",{headers,data});
  if(!result.ok()){
    // Never replay an ambiguous account creation or log the body or credentials.
    const elapsed=Math.round(performance.now()-began);
    const setup=await page.request.get(base+"/api/auth/cask/setup",{timeout:3000,maxRedirects:0}).catch(()=>null);
    assert.fail("sign up failed "+result.status()+" after "+elapsed+" ms, setup probe "+(setup?.status()??"unreachable"));
  }
  await page.goto(base);
  return page;
}
export async function mixedSources(panel){
  const primary=panel.getByRole("combobox",{name:/Search source/});
  if(!(await primary.innerText()).includes("Local Torznab")){
    await choose(primary,{label:"Local Torznab"});
  }
  const destination=panel.getByRole("combobox",{name:/^Download client/});
  if(!(await destination.innerText()).includes("Local Transmission")){
    await choose(destination,{label:"Local Transmission"});
  }
  await choose(panel.getByRole("combobox",{name:"Add another indexer"}),{label:"Local indexer"});
  const alternate=panel.getByRole("combobox",{name:"Usenet download client"});
  assert.ok((await alternate.innerText()).includes("Choose a client"));
  await choose(alternate,{label:"Local NZBGet"});
}

export async function chooseUpgradeOrder(panel,installed){
  if(!installed&&!process.argv.includes("--source-upgrade")){
    await choose(panel.getByRole("combobox",{name:"Fallback",exact:true}),"720p");
    return;
  }
  const order=panel.locator(".source-order");
  await order.locator("summary").click();
  const add=order.getByRole("combobox",{name:"Add release quality"});
  for(const format of ["Remux-1080p","WEBDL-1080p","WEBRip-1080p",installed??"HDTV-1080p"])await choose(add,format);
  await button(order,"Tie with group 2").click();
  await choose(order.getByRole("combobox",{name:"Upgrade cutoff"}),"WEBDL-1080p,WEBRip-1080p");
  await order.locator("summary").click();
}

async function configure(page,client,mapping){
  await button(page,"Settings").click();
  await page.getByRole("button",{name:/^Sources & clients External/}).click();
  const engine=client==="cask_torrent";
  if(engine && process.env.CASK_INITIAL_APPROVAL==="approval_required"){
    // This scenario deliberately requires approval for downloads only.
    const {token}=await (await page.request.get(base+"/api/auth/token")).json();
    const headers={Authorization:"Bearer "+token};
    const res=await page.request.put(base+"/api/v1/requests/policy",{headers,data:{
      memberDefault:"approval_required",adminAutoApprove:false,grants:[],stream_policy:"auto_approve"
    }});
    assert.equal(res.status(),200);
  }
  const torrent=engine||client==="transmission"||client==="deluge";
  const cookie=process.argv.includes("--rss-cookie");
  for(const [kind,name,url] of [
    ...(process.argv.includes("--mixed-sources")?[
      ["torznab","Local Torznab",source+":8120/torznab"],
      ["transmission","Local Transmission",source+":8120/transmission/rpc"]
    ]:[]),
    process.argv.includes("--rss") ? ["torrent_rss","Local indexer",(cookie?source.replace("http:","https:"):source)+":8120/releases.rss"] : [torrent?"torznab":"newznab","Local indexer",source+":8120/api"],
    ...(process.argv.includes("--cross-seed")?[["torznab","Second tracker",source+":8122/api"]]:[]),
    ...(process.argv.includes("--two-sources")?[["newznab","Second indexer",source+":8120/second/api"]]:[]),
    [client,engine?"Local engine":client==="deluge"?"Local Deluge":torrent?"Local Transmission":"Local NZBGet",source+(engine?":8091":client==="deluge"?(process.argv.includes("--lose-client-reply")?":9093":":8112"):torrent?":9091/transmission/rpc":":6789")],
  ]){
    const indexer=kind==="torznab"||kind==="newznab"||kind==="torrent_rss";
    if(indexer&&readOnlyImports)continue;
    await button(page,indexer?"Add search source":"Add download client").click();
    await choose(page.getByLabel("Type",{exact:true}),kind);
    await page.getByLabel("Name",{exact:true}).fill(name);
    await page.getByLabel("Endpoint URL").fill(url);
    if(indexer){
      if(process.argv.includes("--private-tracker"))await page.getByLabel(/Private tracker origin/).fill(name==="Second tracker"?"https://127.0.0.1:8444":"https://127.0.0.1:8443");
      if(cookie){
        await choose(page.getByLabel("Authentication"),"cookie");
        const endpoint=page.getByLabel("Endpoint URL");
        await endpoint.fill(url.replace("https:","http:"));
        assert.ok(await button(page,"Save connection").isDisabled());
        await endpoint.fill(url);
        await page.getByLabel("Cookie value",{exact:true}).fill("uid=27; session=fixture-session");
      }else await page.getByLabel("API key",{exact:true}).fill("fixture-key");
      if(process.argv.includes("--private-tracker")&&kind==="torrent_rss"&&process.argv.includes("--derive-hash")){
        const optIn=page.getByLabel("Inspect private torrents without a listed hash");
        assert.equal(await optIn.isChecked(),false);
        await optIn.check();
      }
      if(process.argv.includes("--rss-history")){
        const days=page.getByLabel("Search history (days)",{exact:true});
        assert.equal(await days.inputValue(),"");
        await days.fill("7");
      }
      if(process.argv.includes("--named")||process.argv.includes("--listed")){
        const depth=page.getByLabel("Search page limit");
        assert.equal(await depth.inputValue(),"");
        await depth.fill("12");
        await page.getByText(/Rank up to 600 listings/).waitFor();
      }
    }else if(kind==="cask_torrent"){
      await page.getByLabel("API key",{exact:true}).fill(await readFile("/state/token","utf8"));
      const grant=page.getByLabel("Allow new downloads");
      assert.equal(await grant.isChecked(),false);
      await grant.check();
    }else if(kind==="deluge"){
      await page.getByLabel("Password",{exact:true}).fill("deluge");
      if(readOnlyImports)await page.getByLabel("Read-only Deluge queue").check();
      const protect=page.getByLabel("Keep new torrents seeding past the ratio limit");
      assert.equal(await protect.isChecked(),false);
      if(process.argv.includes("--protect-seeding"))await protect.check();
      if(process.argv.includes("--archive")){
        const limit=page.getByLabel("Maximum unpacked video size (GiB)");
        assert.equal(await limit.inputValue(),"0");
        await limit.fill("1");
      }
    }else{
      if(kind==="transmission")await choose(page.getByLabel("Authentication"),"username_password");
      await page.getByLabel("Username",{exact:true}).fill("fixture");
      await page.getByLabel("Password",{exact:true}).fill("fixture");
      const grant=page.getByLabel("Allow new downloads");
      assert.equal(await grant.isChecked(),false);
      await grant.check();
    }
    if(mapping&&kind===client){
      await page.getByText("Download folders",{exact:true}).click();
      const preview=page.locator(".mapping-example");
      const save=button(page,"Save connection");
      for(const [label,invalid,value] of [
        ["Client folder","relative",mapping.remote],
        ["Cask subfolder","../outside",mapping.local],
        ["Movie subfolder","/absolute",mapping.movies],
        ["TV subfolder","é".repeat(257),mapping.tv],
      ]){
        const field=page.getByLabel(label,{exact:true});
        await field.fill(invalid);
        await preview.locator(".error").waitFor();
        assert.equal(await preview.locator("code").count(),0);
        assert.ok(await save.isDisabled());
        await field.fill(value);
        await preview.locator(".error").waitFor({state:"detached"});
        assert.ok(await save.isEnabled());
      }
      for(const path of [mapping.movies+"/Film.mkv",mapping.tv+"/Show.S01E01.mkv"]){
        await preview.getByText(mapping.remote+"/"+path,{exact:true}).waitFor();
        await preview.getByText(mapping.local+"/"+path,{exact:true}).waitFor();
      }
      assert.ok(await preview.evaluate(node=>node.scrollWidth<=node.clientWidth));
    }
    // A failed list refresh must not hide the connection the server just saved.
    const failRefresh=readOnlyImports&&process.argv.includes("--existing-parts")&&process.argv.includes("--direct-import");
    if(failRefresh)await page.route("**/api/v1/acquisition/connections",route=>route.abort(),{times:1});
    const [saved]=await Promise.all([
      page.waitForResponse(r=>r.request().method()==="PUT"&&new URL(r.url()).pathname.startsWith("/api/v1/acquisition/connections/")),
      button(page,"Save connection").click(),
    ]);
    assert.ok(saved.ok(),"Connection save returned "+saved.status());
    if(failRefresh)await page.getByRole("alert").filter({hasText:"Could not reach acquisition"}).waitFor();
    await page.getByRole("heading",{name,exact:true}).waitFor();
    if(failRefresh)console.log("PASS: saved Deluge connection visible despite failed list refresh");
    if(indexer&&cookie){
      const card=page.locator(".acquisition-card").filter({hasText:name});
      await card.getByText(/Session cookie stored/).waitFor();
      await button(card,"Edit").click();
      assert.equal(await page.getByLabel("Cookie value",{exact:true}).inputValue(),"");
      await button(page,"Save connection").click();
      await page.getByRole("dialog",{name:"Edit connection"}).waitFor({state:"hidden"});
    }
  }
  if(readOnlyImports){
    await page.getByText("Read-only queue and reviewed imports",{exact:true}).waitFor();
    await page.goto(base+"/");
    await page.reload();
    return;
  }
  await page.goto(base+"/#automation");
  await page.reload();
  const rule=page.locator(".movie-rule");
  await rule.getByLabel("Min MiB",{exact:true}).fill("1");
  if(process.argv.includes("--rss"))await rule.getByLabel("Require an exact TMDB ID").uncheck();
  if(process.argv.includes("--subtitles")){
    await rule.locator("summary").filter({hasText:"Runtime and delays"}).click();
    await rule.getByLabel("Usenet delay (min)",{exact:true}).fill("1");
  }
  if(process.argv.includes("--two-sources")){
    const primary=rule.getByRole("combobox",{name:/Search source/});
    if(!(await primary.innerText()).includes("Local indexer")){
      await choose(primary,{label:"Local indexer"});
      await choose(rule.getByRole("combobox",{name:/Download client/}),{label:"Local NZBGet"});
    }
    await choose(rule.getByRole("combobox",{name:"Add another indexer"}),{label:"Second indexer"});
    await rule.getByLabel(/Second indexer.*Minimum age/).fill("30");
    await rule.getByLabel(/Second indexer wait from first match/).fill("1");
  }
  if(process.argv.includes("--mixed-sources"))await mixedSources(rule);
  if(process.argv.includes("--regional"))await choose(rule.getByLabel("First search",{exact:true}),"digital");
  await rule.getByLabel("Import completed movies to the library").check();
  if(qualityRequest)await choose(rule.getByRole("combobox",{name:"Fallback",exact:true}),"2160p");
  if(process.argv.includes("--movie-rule-upgrade")){
    await chooseUpgradeOrder(rule);
    await rule.getByLabel("Automatically upgrade approved downloads").check();
  }
  if(process.argv.includes("--restore-conversion")){
    await choose(rule.getByLabel("Automatic import format",{exact:true}),"selective");
    await rule.getByLabel("Keep embedded subtitles").check();
    await rule.getByLabel("Maximum output size (GiB)").fill("1");
  }
  await button(rule,"Enable automatic downloads").click();
  await button(rule,"Confirm").click();
  await rule.getByText("Automatic downloads enabled for new movie approvals.",{exact:true}).waitFor();
  if(process.argv.includes("--mixed-sources")){
    await page.reload();
    await rule.getByRole("combobox",{name:"Usenet download client"}).getByText("Local NZBGet").waitFor();
  }
  if(process.argv.includes("--two-sources")){
    await page.reload();
    assert.equal(await rule.getByLabel(/Second indexer.*Minimum age/).inputValue(),"30");
    assert.equal(await rule.getByLabel(/Second indexer wait from first match/).inputValue(),"1");
  }
}

async function request(owner,member){
  if(qualityRequest){
    await owner.goto(base+"/#permissions");
    await owner.reload();
    await owner.getByLabel("Separate standard and 4K requests").check();
    await choose(owner.getByRole("combobox",{name:"Default 4K permissions"}),"disabled");
    await button(owner,"Save permissions").click();
    await owner.getByText("Request permissions saved.").waitFor();
    const {token}=await (await member.request.get(base+"/api/auth/token")).json();
    const denied=await member.request.post(base+"/api/v1/requests",{headers:{Authorization:"Bearer "+token},data:{kind:"movie",tmdbId:1003,request_quality:"4k"}});
    assert.equal(denied.status(),403);
    await owner.goto(base+"/#members");
    await owner.reload();
    await button(owner,"Manage Fixture member").click();
    await choose(owner.getByRole("combobox",{name:"4K request approval"}),"approval_required");
    await button(owner,"Save changes").click();
    await owner.getByText("Request settings saved for Fixture member.").waitFor();
    await member.reload();
  }
  await button(row(member),"Request").click();
  if(qualityRequest)await choose(member.getByRole("dialog").getByRole("combobox",{name:"Request quality"}),"4k");
  if(process.argv.includes("--subtitles")){
    const dialog=member.getByRole("dialog");
    await dialog.getByText("Request subtitles (optional)").click();
    await button(dialog,"Add requirement").click();
    await choose(dialog.getByLabel("Language 1"),"fr");
  }
  await button(member.getByRole("dialog"),"Request movie").click();
  await button(member,"View requests").click();
  await row(member).getByText("pending",{exact:true}).waitFor();
  if(qualityRequest)await row(member).getByText("4K (2160p)",{exact:true}).waitFor();
  assert.equal(await button(row(member),"Approve").count(),0);

  await owner.bringToFront();
  if(qualityRequest){
    await owner.goto(base+"/#requests");
    await owner.reload();
  }else await button(owner,"View requests").click();
}
// The host orchestrates only its disposable project, with no Docker socket
// inside the browser container.
async function checkpoint(action){
  const input=createInterface({input:process.stdin});
  try{
    const reply=once(input,"line",{signal:AbortSignal.timeout(90000)});
    console.log("SPLIT "+action);
    assert.deepEqual(await reply,["OK "+action]);
  }finally{
    input.close();
  }
}
// Serve only the isolated test services. Discard the successful response
// after the receipt is on disk, before Discovery sees any response bytes.
export async function interruptSubmission(){
  if(!process.argv.includes("--lose-reply"))return;
  assert.ok(split);
  let submissions=0, recovered=false;
  const relay=createServer((req,res)=>{
    const upstream=forward({
      host:"acquisition",port:8084,path:req.url,method:req.method,
      headers:{...req.headers,host:"acquisition:8084"},signal:AbortSignal.timeout(45000),
    },async reply=>{
      const submit=req.url==="/v1/movie/submit";
      if(!submit&&req.url!=="/v1/movie/receipt"){
        res.writeHead(reply.statusCode,reply.headers);
        reply.pipe(res);
        return;
      }
      const chunks=[];
      for await(const chunk of reply)chunks.push(chunk);
      const body=Buffer.concat(chunks);
      assert.equal(reply.statusCode,200);
      const result=JSON.parse(body);
      assert.equal(result.status,"submitted");
      assert.ok(result.dispatch_id);
      if(submit){
        assert.equal(++submissions,1);
        await checkpoint("receipt-saved");
        res.destroy();
        return;
      }
      recovered=true;
      res.writeHead(200,reply.headers).end(body);
    });
    upstream.on("error",()=>res.destroy());
    req.pipe(upstream);
  });
  await once(relay.listen(8121,"0.0.0.0"),"listening");
  return {
    verify(){
      assert.equal(submissions,1);
      assert.ok(recovered);
      console.log("PASS: Discovery recovered the lost response from disk with one submission");
    },
    close(){relay.close();relay.closeAllConnections();},
  };
}
async function checkPermissions(member){
  await member.reload();
  await row(member).getByText(/Acquisition service unavailable/).waitFor();
  assert.equal(await button(row(member),"Check transfer").count(),0);
  const {token}=await (await member.request.get(base+"/api/auth/token")).json();
  const headers={Authorization:"Bearer "+token};
  const {items}=await (await member.request.get(base+"/api/v1/requests",{headers})).json();
  assert.equal(items.length,1);
  const [{id,fulfillment}]=items;
  assert.ok(fulfillment.transfer_checks_failed>0);
  const denied=await member.request.put(base+"/api/v1/requests/"+id+"/check-transfer",{
    headers:{...headers,"If-Match":'"rev-'+fulfillment.revision+'"'},
  });
  assert.equal(denied.status(),403);
  console.log("PASS: the member could see the failed check but could not force a retry");
}
async function restart(app,transfer,member,expectedChildren){
  if(split){
    await checkpoint("stop-acquisition");
    const outage=transfer.getByText(/Acquisition service unavailable/);
    await outage.waitFor({timeout:80000});
    if(member)await checkPermissions(member);
    await checkpoint("restart-domains");
    await transfer.page().reload();
    await outage.waitFor();
    console.log("PASS: the failed check remained visible across an independent Discovery restart");
    await checkpoint("restore-acquisition");
    const endpoint=member?/\/requests\/[^/]+\/check-transfer$/:/\/monitors\/[^/]+$/;
    const [result]=await Promise.all([
      transfer.page().waitForResponse(r=>endpoint.test(r.url())&&r.request().method()==="PUT"),
      button(transfer,"Check transfer").click(),
    ]);
    assert.equal(result.status(),200);
    console.log("PASS: the administrator requested a fresh check of the original transfer");
    return;
  }
  const stopped=once(app,"exit",{signal:AbortSignal.timeout(15000)});
  app.kill("SIGTERM");
  assert.deepEqual(await stopped,[0,null]);
  return startCask(expectedChildren);
}
async function reopen(member){
  if(split)await checkpoint("restart-gateway");
  await member.reload();
}
async function playback(member){
  await button(row(member),"Playback").click();
  await button(member,"Watch in Cask").click();
  await member.waitForFunction(height=>{
    const v=document.querySelector("video");
    return v?.videoHeight===height&&v.currentTime>0;
  },qualityRequest?2160:1080);
  await member.locator("video").evaluate(v=>{v.currentTime=5;});
  await member.waitForFunction(()=>document.querySelector("video")?.currentTime>5);
  await button(member,"Close player").click();
  await member.getByRole("button",{name:/Resume at 0:0[5-9]/}).waitFor();
  await reopen(member);
  await button(row(member),"Playback").click();
  await member.getByRole("button",{name:/Resume at 0:0[5-9]/}).click();
  await member.waitForFunction(()=>document.querySelector("video")?.currentTime>=5,null,{timeout:4000});
  await button(member,"Close player").click();
}
function shutdown(){
  for(const child of children)child.kill();
}

export {split,video,run,startCask,button,row,session,configure,request,restart,reopen,playback,shutdown};
