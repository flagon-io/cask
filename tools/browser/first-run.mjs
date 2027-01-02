import {seedMatches,matchTitles} from "./library-matches.mjs";
import {testRequestPlaybackScope} from "./request-playback.mjs";
import {packRestart} from "./pack-restart.mjs";
import {approvedNZB} from "./approved-nzb.mjs";
import {checkPinnedActions} from "./panels.mjs";
import {choose} from "./select.mjs";
import assert from "node:assert/strict";
import {rename,readFile,copyFile,constants,mkdir,stat} from "node:fs/promises";
import {randomUUID} from "node:crypto";
import {chromium} from "playwright";

// Run only against a fresh disposable installation and a TMDB fixture.
const base=process.env.CASK_SMOKE_URL??"http://127.0.0.1:8080";
const tokenFile=process.env.CASK_SMOKE_SETUP_TOKEN_FILE??"./config/setup-token";
const browser=await chromium.launch({headless:true,executablePath:process.env.CASK_BROWSER_EXECUTABLE||undefined});
try{
  const page=await browser.newPage({viewport:{width:1280,height:900}});
  let issued=0,limited=0;
  page.on("response",response=>{
    if(new URL(response.url()).pathname==="/api/auth/token"){
      issued++;
      if(response.status()===429)limited++;
    }
  });
  await page.goto(base);
  await page.getByRole("heading",{name:"Set up Cask",exact:true}).waitFor();
  const form=page.locator(".login-panel");
  const bounds=await form.boundingBox();
  assert.ok(bounds && bounds.width<=448 && Math.abs(bounds.x+bounds.width/2-640)<2,"setup form is centered");
  await page.getByText("Where do I find my setup code?",{exact:true}).click();
  await page.getByText('docker exec cask sh -c "cat /config/setup-token"',{exact:true}).waitFor();
  await page.getByText("Where do I find my setup code?",{exact:true}).click();
  await page.setViewportSize({width:390,height:844});
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),"setup fits mobile viewport");
  await page.setViewportSize({width:1280,height:900});
  assert.equal(await page.getByLabel("Password",{exact:true}).count(),0);
  await page.getByRole("button",{name:"Use email and password"}).click();
  const code=(await readFile(tokenFile,"utf8")).trim();
  await page.getByLabel("Name",{exact:true}).fill("Fixture owner");
  await page.getByLabel("Email",{exact:true}).fill(`setup-${randomUUID()}@example.test`);
  const password=page.locator('input[name="password"]');
  await password.fill("short");
  assert.equal(await password.evaluate(input=>input.validity.tooShort),true);
  await password.fill("cask42");
  assert.equal(await password.evaluate(input=>input.validity.valid),true);
  await page.getByLabel("Setup code",{exact:true}).fill(code);
  await page.getByRole("button",{name:"Create owner account"}).click();
  await page.getByRole("heading",{name:"Configure Cask",exact:true}).waitFor();
  if(process.env.CASK_TMDB_READ_TOKEN){
    await page.getByText("Your TMDB credential was supplied by your deployment.",{exact:true}).waitFor();
    assert.equal(await page.getByLabel("TMDB read access token").count(),0);
  }else{
    await page.getByLabel("TMDB read access token",{exact:true}).fill("fixture-tmdb-token");
    await page.getByRole("button",{name:"Verify and save token",exact:true}).click();
    await page.getByText("Your TMDB credential is saved.",{exact:true}).waitFor();
  }
  await page.setViewportSize({width:390,height:844});
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth));
  await page.getByRole("button",{name:"Continue",exact:true}).click();
  await page.getByRole("heading",{name:"Acquisition",exact:true}).waitFor();
  assert.equal(await page.getByRole("navigation",{name:"Main navigation"}).count(),0,"setup is a standalone flow");
  await page.getByRole("button",{name:"Add download client",exact:true}).click();
  const panel=page.getByRole("dialog");
  await panel.getByRole("button",{name:"Close editor"}).waitFor();
  await page.keyboard.press("Escape");
  await panel.waitFor({state:"detached"});
  const opener=page.getByRole("button",{name:"Add download client",exact:true});
  await page.waitForFunction(()=>document.activeElement?.innerText==="Add download client");
  await opener.click();
  await panel.getByRole("button",{name:"Close editor"}).waitFor();
  if(process.env.CASK_BROWSER_SCREENSHOT)await page.screenshot({path:process.env.CASK_BROWSER_SCREENSHOT+"-client.png"});
  // Exercise both transfer adapters across the two clean-install CI runs.
  const useQbit=!!process.env.CASK_TMDB_READ_TOKEN;
  const shared=process.env.CASK_SMOKE_SHARED==="true";
  const operation=shared?"Hardlink":"Copy";
  async function checkImport(source,relative,expected=Buffer.from("fixture")){
    const target=process.env.CASK_LIBRARY_DIR+relative;
    assert.ok(expected.equals(await readFile(target)),"published bytes must match the fixture");
    assert.ok(expected.equals(await readFile(source)),"the seeding source must remain unchanged");
    const [a,b]=await Promise.all([stat(source,{bigint:true}),stat(target,{bigint:true})]);
    assert.equal(a.dev===b.dev&&a.ino===b.ino,shared,"expected configured import method");
  }
  const mapped=useQbit&&process.env.CASK_SMOKE_IMPORT==="true";
  const downloads=mapped?process.env.CASK_DOWNLOAD_DIR+"/clients/qbit":process.env.CASK_DOWNLOAD_DIR;
  if(shared)await seedMatches();
  const movieDir=downloads+"/movies";
  const clip=Number(process.env.CASK_FIXTURE_AUTO_BYTES)>0?await readFile(movieDir+"/automatic.webm"):null;
  const nzbClip=shared&&process.env.CASK_SMOKE_NZB_CLIP;
  const packClip=shared&&process.env.CASK_SMOKE_PACK_CLIP;
  const seriesDir=downloads+"/tv";
  if(process.env.CASK_SMOKE_IMPORT==="true"){
    await mkdir(movieDir,{recursive:true});
    await mkdir(seriesDir,{recursive:true});
    await copyFile(process.env.CASK_DOWNLOAD_DIR+"/fixture.mkv",movieDir+"/fixture.mkv",constants.COPYFILE_EXCL);
  }
  const clientKind=useQbit?"qbittorrent":"deluge";
  const clientName=useQbit?"My qBittorrent":"My Deluge";
  await choose(page.getByLabel("Type",{exact:true}),clientKind);
  await page.getByLabel("Name",{exact:true}).fill(clientName);
  await page.getByLabel("Endpoint URL").fill((process.env.CASK_FIXTURE_BASE??"http://arr-fixture:7878")+"/"+clientKind);
  if(useQbit){
    await page.getByLabel("API key",{exact:true}).fill("qbt_1234567890123456789012345678");
    assert.equal(await page.getByLabel("Allow new downloads").isChecked(),false);
  }else{
    await page.getByLabel("Password",{exact:true}).fill("deluge");
    await page.getByText("Download folders",{exact:true}).click();
    await page.getByRole("button",{name:"Use Unraid folders"}).click();
    assert.equal(await page.getByLabel("Client folder",{exact:true}).inputValue(),"/data/torrents");
    assert.equal(await page.getByLabel("Movie subfolder",{exact:true}).inputValue(),"movies");
    assert.equal(await page.getByLabel("TV subfolder",{exact:true}).inputValue(),"tv");
    await checkPinnedActions(panel);
    if(process.env.CASK_BROWSER_SCREENSHOT)await page.screenshot({path:process.env.CASK_BROWSER_SCREENSHOT+"-client.png",fullPage:true});
  }
  assert.equal(await page.getByLabel("Username",{exact:true}).count(),0);
  await page.getByRole("button",{name:"Save connection",exact:true}).click();
  const clientCard=page.locator("article",{has:page.getByRole("heading",{name:clientName,exact:true})});
  await clientCard.getByRole("button",{name:"Test connection",exact:true}).click();
  await clientCard.getByText("Transfer queue reachable",{exact:true}).waitFor();
  if(useQbit){
    await clientCard.getByText("Read-only queue",{exact:true}).waitFor();
    await clientCard.getByRole("button",{name:"Edit",exact:true}).click();
    assert.equal(await page.getByLabel("API key",{exact:true}).inputValue(),"");
    await page.getByLabel("Allow new downloads").check();
    if(mapped){
      await page.getByText("Download folders",{exact:true}).click();
      await page.getByLabel("Client folder",{exact:true}).fill("/torrents/complete");
      await page.getByLabel("Cask subfolder",{exact:true}).fill("clients/qbit");
      await page.getByText("clients/qbit/Film.mkv",{exact:true}).waitFor();
      await page.getByRole("button",{name:"Use movies and tv subfolders"}).click();
      await page.getByText("clients/qbit/movies/Film.mkv",{exact:true}).waitFor();
      assert.equal(await page.getByLabel("Client folder",{exact:true}).inputValue(),"/torrents/complete");
      assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),"mapping fits mobile");
    }
    if(process.env.CASK_BROWSER_SCREENSHOT)await page.screenshot({path:process.env.CASK_BROWSER_SCREENSHOT+"-client.png",fullPage:true});
    await page.getByRole("button",{name:"Save connection",exact:true}).click();
    await clientCard.getByText("New downloads allowed",{exact:true}).waitFor();
    if(mapped)await clientCard.getByText("Custom import paths").waitFor();
    console.log("PASS: qBittorrent starts read-only and requires an explicit grant");
  }
  if(!useQbit||mapped){
    await clientCard.getByText("Movies → movies · TV → tv").waitFor();
    await clientCard.getByRole("button",{name:"Edit",exact:true}).click();
    await page.getByText(/Download folders · Custom/).click();
    assert.equal(await page.getByLabel("TV subfolder",{exact:true}).inputValue(),"tv");
    await checkPinnedActions(panel);
    await page.getByRole("button",{name:"Cancel",exact:true}).click();
    console.log("PASS: movie and TV folders persisted for "+clientKind);
  }
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),"download client form fits mobile viewport");
  await page.getByRole("button",{name:"Add search source",exact:true}).click();
  await choose(page.getByLabel("Type",{exact:true}),"torznab");
  assert.equal(await page.getByLabel("Hourly query limit").inputValue(),"60");
  assert.equal(await page.getByLabel("Reserve for manual searches").inputValue(),"10");
  const inspectTorznab=page.getByLabel("Inspect Torznab torrents without a listed hash");
  assert.equal(await inspectTorznab.isChecked(),false);
  await inspectTorznab.check();
  await page.getByLabel("Hourly query limit").fill("25");
  const definition={version:1,kind:"torznab",name:"Movie source",url:"https://provider.example/api",tags:["cinema"]};
  await page.getByLabel("API key",{exact:true}).fill("discarded-draft-key");
  await page.getByText("Use a provider definition",{exact:true}).click();
  const input=page.getByLabel("Provider JSON");
  const applyDefinition=page.getByRole("button",{name:"Apply to draft"});
  for(const invalid of [{version:2},{secret:"reject"},{url:"https://provider.example/api?token=reject"},{kind:"deluge"},{movies:[2000,2000]},{kind:"torrent_rss",series:[5000]}]){
    await input.fill(JSON.stringify({...definition,...invalid}));
    await applyDefinition.click();
    await page.getByText(/Check the definition version/).waitFor();
    assert.equal(await page.getByLabel("Endpoint URL").inputValue(),"");
  }
  await input.fill(JSON.stringify(definition));
  await applyDefinition.click();
  assert.equal(await page.getByLabel("Endpoint URL").inputValue(),definition.url);
  assert.equal(await inspectTorznab.isChecked(),false);
  assert.equal(await page.getByLabel("Hourly query limit").inputValue(),"25");
  assert.equal(await page.getByLabel("Reserve for manual searches").inputValue(),"10");
  await page.getByLabel("Hourly query limit").fill("0");
  assert.equal(await page.getByLabel("Reserve for manual searches").count(),0);
  assert.equal(await page.getByLabel("Name",{exact:true}).inputValue(),definition.name);
  assert.equal(await page.getByLabel("API key",{exact:true}).inputValue(),"");
  assert.equal(await page.getByLabel("Indexer tags",{exact:true}).inputValue(),"cinema");
  await page.getByLabel("Indexer tags",{exact:true}).fill("");
  console.log("PASS: local provider definition populated a reviewable source without carrying over credentials");
  await page.getByLabel("Endpoint URL").fill((process.env.CASK_FIXTURE_BASE??"http://arr-fixture:7878")+"/torznab/api");
  await page.getByLabel("API key",{exact:true}).fill("fixture-indexer-key");
  const proxied=!!process.env.CASK_TMDB_READ_TOKEN;
  assert.equal(await page.getByLabel("Connection method").getAttribute("data-value"),"direct");
  if(proxied){
    await choose(page.getByLabel("Connection method"),"proxy");
    await page.getByLabel("FlareSolverr URL",{exact:true}).fill((process.env.CASK_FIXTURE_BASE??"http://arr-fixture:7878")+"/browser");
    await page.getByText("Movie and TV categories",{exact:true}).click();
    await choose(page.getByLabel("Episode query format"),"tvsearch");
    await page.getByText(/Sends the title, season and episode separately/).waitFor();
    await choose(page.getByLabel("Episode query format"),"1x02");
    const tags=page.getByLabel("Indexer tags",{exact:true});
    await tags.fill("Cinema, cinema");
    assert.ok(await page.getByRole("button",{name:"Save connection",exact:true}).isDisabled());
    await tags.fill("UHD, cinema");
    await page.getByLabel("Indexer priority").fill("7");
    await page.getByLabel("Feed page limit").fill("12");
    assert.equal(await page.getByLabel(/Resume missed feed pages/).isChecked(),false);
    await page.getByLabel(/Resume missed feed pages/).check();
    await page.getByText(/Check up to 600 recent releases/).waitFor();
    await page.getByLabel("Hourly query limit").fill("500");
    await page.getByLabel("Reserve for manual searches").fill("20");
    await page.getByLabel("Hourly feed limit").fill("60");
    await page.getByText(/automatic searches can use up to 480/).waitFor();
    await page.getByLabel("TV category").fill("5000");
    await page.getByRole("button",{name:"Detect categories",exact:true}).click();
    await page.getByText("Review the category IDs before saving.",{exact:true}).waitFor();
    assert.equal(await page.getByLabel("Movie category").inputValue(),"2000");
    assert.equal(await page.getByLabel("TV category").inputValue(),"5000");
    const endpoint=page.getByLabel("Endpoint URL");
    const original=await endpoint.inputValue();
    await endpoint.fill(original+"/other");
    assert.equal(await page.getByLabel("Movie category").inputValue(),"");
    assert.equal(await page.getByLabel("TV category").inputValue(),"5000");
    await endpoint.fill(original);
    await page.getByRole("button",{name:"Detect categories",exact:true}).click();
    await page.getByText("Review the category IDs before saving.",{exact:true}).waitFor();
    assert.equal(await page.getByLabel("Movie category").inputValue(),"2000");
    console.log("PASS: changing a draft endpoint clears detected categories and keeps manual selections");
    await page.getByRole("button",{name:"Add TV ID",exact:true}).click();
    await page.getByLabel("TV ID 2",{exact:true}).fill("5000");
    await page.getByText("Choose each ID only once.",{exact:true}).waitFor();
    assert.ok(await page.getByRole("button",{name:"Save connection",exact:true}).isDisabled());
    await page.getByLabel("TV ID 2",{exact:true}).fill("5070");
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),"source options fit mobile");
    if(process.env.CASK_BROWSER_SCREENSHOT)await page.screenshot({path:process.env.CASK_BROWSER_SCREENSHOT+"-source.png",fullPage:true});
  }
  await page.getByRole("button",{name:"Save connection",exact:true}).click();
  await page.getByRole("heading",{name:"Movie source",exact:true}).waitFor();
  if(proxied){
    const card=page.locator("article",{has:page.getByRole("heading",{name:"Movie source",exact:true})});
    await card.getByRole("button",{name:"Test connection",exact:true}).click();
    await card.getByText(/Capabilities reached through FlareSolverr/).waitFor();
    await card.getByText("Source health",{exact:true}).click();
    await card.getByText("Connection test",{exact:true}).waitFor();
    await card.getByText(/Last success/).waitFor();
    await card.getByRole("button",{name:"Edit",exact:true}).click();
    assert.equal(await page.getByLabel("API key",{exact:true}).inputValue(),"");
    assert.equal(await page.getByLabel("Indexer tags",{exact:true}).inputValue(),"cinema, uhd");
    assert.equal(await page.getByLabel("Feed page limit").inputValue(),"12");
    assert.equal(await page.getByLabel(/Resume missed feed pages/).isChecked(),true);
    console.log("PASS: optional feed backfill persists across source edits");
    assert.equal(await page.getByLabel("Hourly query limit").inputValue(),"500");
    assert.equal(await page.getByLabel("Reserve for manual searches").inputValue(),"20");
    assert.equal(await page.getByLabel("Hourly feed limit").inputValue(),"60");
    assert.equal(await page.getByLabel("TV category").inputValue(),"5000");
    assert.equal(await page.getByLabel("TV ID 2",{exact:true}).inputValue(),"5070");
    await page.getByRole("button",{name:"Remove TV ID 2",exact:true}).click();
    assert.equal(await page.getByLabel("TV ID 2",{exact:true}).count(),0);
    console.log("PASS: multiple TV categories reject duplicates, persist and can be removed");
    assert.ok(await page.locator("datalist option").count()>0);
    assert.equal(await page.getByLabel("Indexer priority").inputValue(),"7");
    assert.equal(await page.getByLabel("Episode query format").getAttribute("data-value"),"1x02");
    await page.getByLabel("Movie category").fill("");
    await page.getByRole("button",{name:"Fill advertised categories"}).click();
    assert.equal(await page.getByLabel("Movie category").inputValue(),"2000");
    assert.equal(await page.getByLabel("TV category").inputValue(),"5000");
    await choose(page.getByLabel("Connection method"),"direct");
    assert.ok(await page.getByLabel("API key",{exact:true}).evaluate(input=>input.required));
    await page.getByRole("button",{name:"Cancel",exact:true}).click();
    console.log("PASS: FlareSolverr setup, feed probe, category persistence and credential boundaries");
  }
  await page.getByRole("button",{name:"Finish later",exact:true}).click();
  await page.getByRole("heading",{name:"Discover",exact:true}).waitFor();
  assert.ok(await page.getByRole("button",{name:"Activity",exact:true}).isVisible());
  if(proxied){
    await page.getByRole("button",{name:"Activity",exact:true}).click();
    await page.getByRole("tab",{name:"Release search",exact:true}).click();
    await choose(page.getByRole("combobox",{name:"Indexer",exact:true}),"tag:cinema");
    await page.getByLabel("Search releases",{exact:true}).fill("Paged Linux");
    await page.getByLabel("Category ID (optional)").fill("2000");
    const taggedSearch=()=>page.waitForResponse(r=>new URL(r.url()).pathname==="/api/v1/acquisition/releases");
    for(const [label,offset] of [["Search releases",0],["Next",25],["Previous",0]]){
      const response=taggedSearch();
      const root=offset===0&&label!=="Previous"?page:page.getByRole("navigation",{name:"Release pages"});
      await root.getByRole("button",{name:label,exact:true}).click();
      const result=await response;
      assert.equal(new URL(result.url()).searchParams.get("source_id"),"tag:cinema");
      assert.equal(result.status(),200);
      await page.getByRole("cell",{name:"Paged Linux "+(offset+1),exact:true}).waitFor();
    }
    console.log("PASS: tagged indexer search retains its scope across release pages");
  }
  await page.getByRole("button",{name:"Settings",exact:true}).click();
  await page.getByRole("button",{name:/^Guided setup/}).click();
  await page.getByRole("heading",{name:"Acquisition",exact:true}).waitFor();
  assert.equal(await page.getByRole("navigation",{name:"Main navigation"}).count(),0);
  await page.getByRole("button",{name:"Back",exact:true}).click();
  await page.getByText(process.env.CASK_TMDB_READ_TOKEN?"Your TMDB credential was supplied by your deployment.":"Your TMDB credential is saved.",{exact:true}).waitFor();
  await page.getByRole("button",{name:"Finish later",exact:true}).click();
  await page.getByRole("button",{name:"Discover",exact:true}).click();
  await page.setViewportSize({width:320,height:680});
  await page.getByRole("button",{name:"Details for Fixture Second Movie",exact:true}).waitFor();
  const fits=()=>page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth);
  assert.ok(await fits(),"Discover fits a 320px viewport");
  const trending=page.getByRole("region",{name:"Trending",exact:true});
  await trending.getByRole("button",{name:"Week",exact:true}).click();
  await trending.getByText("Weekly Feature",{exact:true}).waitFor();
  await trending.getByRole("button",{name:"Today",exact:true}).click();
  await trending.getByRole("button",{name:"Details for Archive Feature"}).click();
  const saveTitle=page.getByRole("button",{name:"Add to watchlist",exact:true});
  const removeTitle=page.getByRole("button",{name:"Remove from watchlist",exact:true});
  await page.getByText("Release dates · US",{exact:false}).first().click();
  await page.getByText("Digital",{exact:true}).waitFor();
  await page.getByRole("button",{name:"Block requests",exact:true}).click();
  await page.getByLabel("Admin note",{exact:true}).fill("Household restriction");
  await page.getByRole("button",{name:"Confirm block",exact:true}).click();
  await page.getByText("Requests are blocked for this title.",{exact:true}).waitFor();
  await page.keyboard.press("Escape");
  await page.getByRole("button",{name:"Blocklist",exact:true}).click();
  await page.getByText("Household restriction",{exact:true}).waitFor();
  await page.reload();
  await page.getByText("Household restriction",{exact:true}).waitFor();
  assert.ok(await fits(),"Blocklist fits a narrow phone");
  await page.getByRole("button",{name:"Unblock",exact:true}).click();
  await page.getByRole("button",{name:"Confirm unblock",exact:true}).click();
  await page.getByText("No titles blocked",{exact:true}).waitFor();
  await page.getByRole("button",{name:"Discover",exact:true}).click();
  await trending.getByRole("button",{name:"Details for Archive Feature"}).click();
  await saveTitle.click();
  await removeTitle.waitFor();
  await page.keyboard.press("Escape");
  await page.reload();
  const personal=page.getByRole("region",{name:"Your Watchlist",exact:true});
  await personal.getByRole("button",{name:"View all",exact:true}).click();
  await choose(page.getByLabel("Filter watchlist"),"series");
  await page.getByText("0 of 1 saved",{exact:true}).waitFor();
  await choose(page.getByLabel("Filter watchlist"),"movie");
  assert.ok(await fits(),"watchlist fits a narrow phone");
  await personal.getByRole("button",{name:"Details for Archive Feature"}).click();
  await removeTitle.click();
  await saveTitle.waitFor();
  await page.keyboard.press("Escape");
  await personal.waitFor({state:"detached"});
  const importList=page.getByRole("button",{name:"Import TMDB list",exact:true});
  const previewList=page.getByRole("dialog",{name:"Import TMDB list"});
  await importList.click();
  await previewList.getByLabel("TMDB list ID").fill("43");
  await previewList.getByRole("button",{name:"Preview",exact:true}).click();
  await previewList.getByText("100 selected · 100 spaces",{exact:true}).waitFor();
  assert.ok(await previewList.evaluate(el=>el.scrollHeight<=el.clientHeight+1 && el.scrollWidth<=el.clientWidth),
    "only the list should need scrolling at 320px");
  await previewList.getByRole("button",{name:"Clear all",exact:true}).click();
  assert.ok(await previewList.getByRole("button",{name:"Add to watchlist"}).isDisabled());
  await previewList.getByRole("button",{name:"Select all",exact:true}).click();
  const choices=previewList.getByRole("checkbox");
  assert.equal(await choices.count(),50);
  await previewList.getByRole("button",{name:"Show more titles (50 of 100)"}).scrollIntoViewIfNeeded();
  const lastChoice=previewList.getByRole("checkbox",{name:/Film number 100/});
  await lastChoice.waitFor({state:"attached"});
  assert.equal(await choices.count(),100);
  assert.ok(await lastChoice.isChecked());
  await lastChoice.uncheck();
  await previewList.getByText("99 selected · 100 spaces",{exact:true}).waitFor();
  assert.ok(await previewList.evaluate(el=>el.scrollTop===0),"last selection keeps the actions visible");
  await page.keyboard.press("Escape");
  await previewList.waitFor({state:"detached"});
  console.log("PASS: 100-title preview keeps actions visible and supports bulk selection at 320px");
  await importList.click();
  await previewList.getByLabel("TMDB list ID").fill("42");
  await previewList.getByRole("button",{name:"Preview",exact:true}).click();
  await previewList.getByRole("button",{name:"Details for Archive Feature"}).click();
  await previewList.waitFor({state:"detached"});
  await page.getByRole("dialog").getByRole("heading",{name:"Archive Feature",exact:true}).waitFor();
  await page.getByRole("dialog").getByRole("button",{name:"Request movie",exact:true}).waitFor();
  await page.keyboard.press("Escape");
  await page.getByRole("dialog").waitFor({state:"detached"});
  console.log("PASS: public list preview opens movie requests without importing a bookmark");
  for(const alreadySaved of [false,true]){
    await importList.click();
    await previewList.getByLabel("TMDB list ID").fill("42");
    await previewList.getByRole("button",{name:"Preview",exact:true}).click();
    const film=previewList.getByRole("checkbox",{name:/Archive Feature/});
    await film.waitFor();
    assert.equal(await previewList.getByRole("checkbox").count(),2);
    assert.equal(await film.isDisabled(),alreadySaved);
    assert.ok(await previewList.evaluate(el=>el.scrollWidth<=el.clientWidth),"TMDB list fits a phone");
    if(alreadySaved){
      await previewList.getByRole("button",{name:"Follow new titles"}).click();
      await previewList.getByText("Following Favorites (#42)",{exact:true}).waitFor();
      await page.keyboard.press("Escape");
      await previewList.waitFor({state:"detached"});
      await importList.click();
      await previewList.getByRole("button",{name:"Stop following"}).click();
      await previewList.getByText("Following Favorites (#42)",{exact:true}).waitFor({state:"detached"});
      await page.keyboard.press("Escape");
      console.log("PASS: opt in and stop daily TMDB additions while retaining existing bookmarks");
    }else{
      await previewList.getByRole("checkbox",{name:/Weekly Feature/}).uncheck();
      await previewList.getByRole("button",{name:"Add to watchlist"}).click();
      await personal.getByRole("button",{name:"Details for Archive Feature"}).waitFor();
      assert.equal(await personal.getByRole("button",{name:"Details for Weekly Feature"}).count(),0);
    }
    await previewList.waitFor({state:"detached"});
  }
  await personal.getByRole("button",{name:"Details for Archive Feature"}).click();
  await removeTitle.click();
  await saveTitle.waitFor();
  await page.keyboard.press("Escape");
  await personal.waitFor({state:"detached"});
  console.log("PASS: private TMDB list selection, repeat preview and removal on mobile");
  const searchField=page.getByLabel("Find movies and series");
  await searchField.fill("Second");
  await page.getByRole("heading",{name:/Results for .*Second/}).waitFor();
  const savedButton=page.getByRole("button",{name:"Saved searches",exact:true});
  await savedButton.click();
  const savedDialog=page.getByRole("dialog",{name:"Saved searches"});
  await savedDialog.getByLabel("Search name").fill("Friday picks");
  await savedDialog.getByRole("button",{name:"Save search",exact:true}).click();
  await savedDialog.getByRole("button",{name:"Pin Friday picks",exact:true}).click();
  await savedDialog.getByRole("button",{name:"Unpin Friday picks",exact:true}).waitFor();
  assert.ok(await savedDialog.evaluate(el=>el.scrollWidth<=el.clientWidth));
  await page.keyboard.press("Escape");
  await page.getByRole("button",{name:"Clear search",exact:true}).click();
  const picks=page.getByRole("region",{name:"Friday picks"});
  await picks.getByRole("button",{name:"Details for Fixture Second Movie"}).waitFor();
  await picks.getByRole("button",{name:"View all",exact:true}).click();
  assert.equal(await searchField.inputValue(),"Second");
  await savedButton.click();
  await savedDialog.getByRole("button",{name:"Remove Friday picks"}).click();
  await savedDialog.getByRole("button",{name:"Remove",exact:true}).click();
  await savedDialog.getByText(/0 of 20 saved/).waitFor();
  await page.keyboard.press("Escape");
  await page.getByLabel("Find movies and series").fill("Film");
  assert.ok(await fits(),"The clear-search action fits a narrow screen");
  await page.getByRole("button",{name:"Clear search",exact:true}).click();
  await page.setViewportSize({width:390,height:844});
  const movie=page.locator("article",{has:page.getByRole("heading",{name:"Fixture Second Movie",exact:true})});
  await movie.getByRole("button",{name:"Request",exact:true}).click();
  const detailsDialog=page.getByRole("dialog");
  await detailsDialog.getByRole("button",{name:"Trailers",exact:true}).click();
  const trailer=detailsDialog.getByRole("link",{name:/Fixture trailer/});
  assert.equal(await trailer.getAttribute("href"),"https://www.youtube.com/watch?v=fixture_123");
  assert.equal(await trailer.getAttribute("target"),"_blank");
  await detailsDialog.getByRole("button",{name:"Cast & crew",exact:true}).click();
  await detailsDialog.getByText("Director",{exact:true}).waitFor();
  await detailsDialog.getByRole("button",{name:/Taylor Fixture/}).click();
  await detailsDialog.getByRole("button",{name:"Biography",exact:true}).click();
  await detailsDialog.getByText("A fictional performer.",{exact:true}).waitFor();
  assert.ok(await detailsDialog.evaluate(el=>el.scrollWidth<=el.clientWidth));
  await detailsDialog.getByRole("button",{name:"Details for Fixture Discovery Series"}).click();
  await detailsDialog.getByRole("button",{name:"Request series",exact:true}).waitFor();
  await choose(detailsDialog.getByLabel("Request scope"),"0");
  await detailsDialog.getByRole("button",{name:"Request specials",exact:true}).waitFor();
  await choose(detailsDialog.getByLabel("Request scope"),"2");
  await detailsDialog.getByRole("button",{name:"Request season 2",exact:true}).waitFor();
  await detailsDialog.getByRole("button",{name:"Seasons",exact:true}).click();
  const coveragePanel=detailsDialog.getByRole("region",{name:"Season details"});
  await coveragePanel.getByText("1. Pilot",{exact:true}).waitFor();
  await coveragePanel.getByText(/Upcoming · 2099-05-02/).waitFor();
  await choose(coveragePanel.getByLabel("Browse season"),"2");
  await coveragePanel.getByText("1. Return",{exact:true}).waitFor();
  assert.ok(await detailsDialog.evaluate(el=>el.scrollWidth<=el.clientWidth));
  await detailsDialog.getByRole("button",{name:"Back",exact:true}).click();
  await detailsDialog.getByRole("button",{name:"Details for Fixture Discovery Series"}).waitFor();
  await detailsDialog.getByRole("button",{name:"All credits",exact:true}).click();
  await detailsDialog.getByText("Pilot",{exact:true}).waitFor();
  await detailsDialog.getByRole("button",{name:"Similar titles",exact:true}).click();
  await detailsDialog.getByRole("button",{name:"Details for Fixture Automatic Movie"}).waitFor();
  await detailsDialog.getByRole("button",{name:"Recommendations",exact:true}).click();
  await detailsDialog.getByRole("button",{name:"Details for Fixture Discovery Movie"}).waitFor();
  assert.equal(await detailsDialog.locator("article").count(),1);
  await detailsDialog.getByRole("button",{name:"Next",exact:true}).click();
  await detailsDialog.getByRole("button",{name:"Details for Archive Feature"}).click();
  await detailsDialog.getByRole("heading",{name:"Archive Feature",exact:true}).waitFor();
  await detailsDialog.getByRole("button",{name:"Back",exact:true}).click();
  await detailsDialog.getByText("Page 2",{exact:true}).waitFor();
  assert.ok(await detailsDialog.evaluate(el=>el.scrollWidth<=el.clientWidth));
  await detailsDialog.getByRole("button",{name:"Recommendations",exact:true}).click();
  await page.getByRole("dialog").getByRole("button",{name:"Request movie",exact:true}).click();
  await page.getByRole("dialog").waitFor({state:"detached"});
  await page.getByRole("button",{name:"View requests",exact:true}).click();
  const request=page.locator("article",{has:page.getByRole("heading",{name:"Fixture Second Movie",exact:true})});
  await request.getByText("Requested by you",{exact:true}).waitFor();
  await page.getByText("1 request",{exact:true}).waitFor();
  const threadDialog=page.getByRole("dialog",{name:"Request discussion"});
  await request.getByRole("button",{name:"Discussion",exact:true}).click();
  await threadDialog.getByText("Request history",{exact:true}).click();
  await threadDialog.getByText("Submitted · Requester").waitFor();
  await choose(threadDialog.getByLabel("Discussion action"),"audio");
  await threadDialog.getByLabel("Message",{exact:true}).fill("Audio drops out at 01:30.");
  await threadDialog.getByRole("button",{name:"Report issue",exact:true}).click();
  await threadDialog.getByText("Open issue · Audio",{exact:true}).waitFor();
  await threadDialog.getByRole("button",{name:"Done"}).click();
  await request.getByRole("button",{name:"Open issue (1)",exact:true}).click();
  await threadDialog.getByText("Audio drops out at 01:30.").waitFor();
  await threadDialog.getByLabel("Message",{exact:true}).fill("Fixed the audio track.");
  await threadDialog.getByRole("button",{name:"Add comment"}).click();
  await threadDialog.getByText("Fixed the audio track.",{exact:true}).waitFor();
  await choose(threadDialog.getByLabel("Discussion action"),"resolve");
  await threadDialog.getByRole("button",{name:"Resolve issue",exact:true}).click();
  await threadDialog.getByText("Issue resolved",{exact:true}).waitFor();
  assert.ok(await threadDialog.evaluate(el=>el.scrollWidth<=el.clientWidth));
  await threadDialog.getByRole("button",{name:"Done"}).click();
  await request.getByRole("button",{name:"Discussion (3)",exact:true}).waitFor();
  const requestStatus=page.locator(".status-filter").getByRole("combobox");
  await choose(requestStatus,"replies");
  await page.getByText("No replies pending",{exact:true}).waitFor();
  await choose(requestStatus,"");
  await request.getByRole("button",{name:"Discussion (3)",exact:true}).waitFor();
  const conversions=page.getByRole("dialog",{name:"Conversions",exact:true});
  const showConversions=page.getByRole("button",{name:"Conversions",exact:true});
  await showConversions.click();
  await conversions.getByRole("button",{name:"Test encoder",exact:true}).click();
  await conversions.getByText("Sample encode passed.",{exact:true}).waitFor();
  await conversions.getByRole("button",{name:"Pause queue"}).click();
  await conversions.getByText("Queue paused",{exact:true}).waitFor();
  await conversions.getByRole("button",{name:"Done"}).click();
  await showConversions.click();
  await conversions.getByRole("button",{name:"Resume queue"}).click();
  await conversions.getByText("Queue enabled",{exact:true}).waitFor();
  assert.ok(await conversions.evaluate(el=>el.scrollWidth<=el.clientWidth));
  await conversions.getByRole("button",{name:"Done"}).click();
  await page.route("**/api/v1/conversions",route=>route.fulfill({json:{
    encoder:"cpu",paused:false,revision:2,active:1,waiting:0,failed:0,completed:0,serialized:false,
    items:[{request_id:"a".repeat(32),revision:7,can_stop:true,title:"Encoding fixture",year:"2026",mode:"selective",status:"importing",message:"Encoding",updated_at:new Date().toISOString(),progress:{seconds:1800,duration:7200,speed:2}}]
  }}),{times:1});
  await showConversions.click();
  const meter=conversions.getByRole("progressbar",{name:"Conversion progress for Encoding fixture"});
  assert.equal(await meter.getAttribute("aria-valuenow"),"25");
  await conversions.getByText(/0:30:00 of 2:00:00/).waitFor();
  await page.route("**/api/v1/conversions/*/stop",route=>{
    assert.equal(route.request().headers()["if-match"],'"rev-7"');
    return route.fulfill({json:{encoder:"cpu",paused:false,revision:2,active:0,waiting:0,failed:0,completed:0,serialized:false,items:[]}});
  },{times:1});
  await conversions.getByRole("button",{name:"Stop conversion"}).click();
  await conversions.getByRole("button",{name:"Keep job"}).click();
  await conversions.getByRole("button",{name:"Stop conversion"}).click();
  await conversions.getByRole("button",{name:"Confirm stop"}).click();
  await conversions.getByText(/Stopped Encoding fixture/).waitFor();
  await conversions.getByRole("button",{name:"Done"}).click();
  const monitorID="0193782c-7300-7000-8900-123456789abc";
  const libraryQueue={encoder:"cpu",paused:false,revision:2,active:1,waiting:0,failed:0,completed:0,serialized:false,items:[],
    library_total:1,library:[{monitor_id:monitorID,revision:12,title:"Fixture · S02E03–E04",status:"importing",message:"Original still active.",can_stop:true,updated_at:new Date().toISOString(),progress:{seconds:90,duration:180}}]};
  await page.route("**/api/v1/conversions",route=>route.fulfill({json:libraryQueue}),{times:1});
  await page.route("**/api/v1/conversions/library/"+monitorID+"/stop",route=>{
    assert.equal(route.request().headers()["if-match"],'"rev-12"');
    return route.fulfill({json:{...libraryQueue,active:0,library_total:0,library:[]}});
  },{times:1});
  await showConversions.click();
  assert.equal(await conversions.getByRole("progressbar",{name:/Fixture · S02E03/}).getAttribute("aria-valuenow"),"50");
  await conversions.getByRole("button",{name:"Stop conversion"}).click();
  await conversions.getByText(/Discard the unfinished copy/).waitFor();
  assert.ok(await conversions.evaluate(el=>el.scrollWidth<=el.clientWidth));
  await conversions.getByRole("button",{name:"Confirm stop"}).click();
  await conversions.getByText(/Stopped Fixture .*Monitoring remains paused/).waitFor();
  await conversions.getByRole("button",{name:"Done"}).click();
  await request.getByRole("button",{name:"Approve",exact:true}).click();
  await request.getByText("Awaiting fulfillment",{exact:true}).waitFor();
  assert.equal(await request.getByRole("button",{name:"Queue delegation",exact:true}).count(),0);
  await request.getByRole("button",{name:"Find releases"}).click();
  const picker=page.getByRole("dialog");
  await picker.getByText("1 release skipped across all sources",{exact:true}).click();
  await picker.getByText("Missing, conflicting or excluded resolution",{exact:true}).waitFor();
  await picker.getByRole("radio",{name:/Fixture.Second.Movie/}).check();
  assert.ok(await picker.evaluate(el=>el.scrollWidth<=el.clientWidth),"release picker fits mobile viewport");
  await picker.getByRole("button",{name:"Queue download"}).click();
  await request.getByText("Submitted",{exact:true}).waitFor();
  assert.equal(await request.getByRole("button",{name:"Find releases"}).count(),0);
  if(process.env.CASK_SMOKE_IMPORT==="true"){
    await request.getByRole("button",{name:"Import movie"}).click();
    const importer=page.getByRole("dialog");
    await importer.getByText("Filename template",{exact:true}).click();
    await importer.getByLabel("Filename without extension").fill("{title} - {episode}");
    assert.ok(await importer.getByRole("button",{name:"Queue import"}).isDisabled());
    await importer.getByRole("button",{name:"Use short name"}).click();
    await importer.getByRole("button",{name:"Preview library names"}).click();
    await importer.getByText("Fixture Second Movie (2026).mkv",{exact:true}).waitFor();
    assert.ok(await importer.evaluate(el=>el.scrollWidth<=el.clientWidth),"movie import preview fits mobile");
    const format=importer.getByLabel("Video format");
    assert.equal(await format.getAttribute("data-value"),"copy");
    await choose(format,"selective");
    await page.getByText(/Copies H.264 video and each AAC track/).waitFor();
    const sizeLimit=page.getByRole("dialog").getByLabel("Maximum output size (GiB)");
    const keep=page.getByRole("dialog").getByLabel("Keep embedded subtitles");
    assert.equal(await keep.isChecked(),false);
    await keep.check();
    await sizeLimit.fill("0");
    assert.ok(await page.getByRole("button",{name:"Queue import"}).isDisabled());
    await sizeLimit.fill("4");
    assert.ok(await page.getByRole("button",{name:"Queue import"}).isEnabled());
    await choose(format,"copy");
    await page.getByRole("dialog").getByRole("button",{name:"Queue import"}).click();
    await request.getByText("Imported",{exact:true}).waitFor();
    const relative=(shared?"/movies/":"/Movies/")+"Fixture Second Movie (2026) {tmdb-1001}/Fixture Second Movie (2026).mkv";
    await checkImport(movieDir+"/fixture.mkv",relative);
    console.log("PASS: manual movie import matches the reviewed short filename");
  }else assert.equal(await request.getByRole("button",{name:"Import movie"}).count(),0);
  await page.getByRole("button",{name:"Settings",exact:true}).click();
  await page.getByRole("button",{name:/^Automation Fulfillment/}).click();
  await page.getByRole("button",{name:"Check storage",exact:true}).click();
  if(shared){
    const reserve=page.getByLabel("Free space reserve (GiB)");
    const ceiling=page.getByLabel("Maximum drive usage (%)");
    await page.getByRole("button",{name:"50%",exact:true}).click();
    assert.equal(await ceiling.inputValue(),"50");
    await page.getByRole("region",{name:"Shared drive storage budget"}).waitFor();
    await reserve.fill("12");
    await page.getByRole("button",{name:"Save reserve"}).click();
    await page.getByText("Reserve saved",{exact:true}).waitFor();
    await ceiling.fill("0");
    await reserve.fill("0");
    await page.getByRole("button",{name:"Save reserve"}).click();
    await page.getByText("Reserve disabled",{exact:true}).waitFor();
    const cleanup=page.locator("details").filter({has:page.locator("summary",{hasText:"Library cleanup"})}).last();
    await cleanup.locator("summary").last().click();
    await cleanup.getByLabel("Member name",{exact:true}).fill("Fixture owner");
    await cleanup.getByRole("button",{name:"Find member"}).click();
    await cleanup.getByRole("button",{name:"Protect Fixture owner"}).click();
    assert.ok(await cleanup.getByLabel("Always keep",{exact:true}).isChecked());
    await cleanup.getByLabel("Account ID",{exact:true}).fill("fixture-account");
    await cleanup.getByRole("button",{name:"Protect requester"}).click();
    await cleanup.getByRole("button",{name:"Preview cleanup"}).click();
    await cleanup.getByText("Preview only. No files changed.").waitFor();
    await cleanup.getByRole("button",{name:"Save cleanup rules"}).click();
    await cleanup.getByText("Cleanup settings saved.").waitFor();
    await cleanup.getByRole("button",{name:"Reload saved rules"}).click();
    await cleanup.getByText("fixture-account",{exact:true}).first().waitFor();
    await cleanup.locator("summary").last().click();
    console.log("PASS: administrator previews requester protection and sets and clears the drive budget");
    for(const name of ["Downloads","Library","Hardlinks","Cleanup"])
      await page.locator(".storage-result").filter({hasText:name+" · Passed"}).waitFor();
    const exchange=page.locator(".storage-result").filter({hasText:"Atomic swaps"});
    if(process.env.CASK_SMOKE_EXPECT_NO_EXCHANGE==="true"){
      await exchange.getByText(/Keep automatic upgrades off/).waitFor();
      assert.match(await exchange.innerText(),/Atomic swaps · Check needed/);
      console.log("PASS: shared mount reports unavailable atomic swaps and warns against upgrades");
    }else await exchange.filter({hasText:"Atomic swaps · Passed"}).waitFor();
  }else if(process.env.CASK_SMOKE_IMPORT==="true"){
    for(const name of ["Downloads","Library","Cleanup"])
      await page.locator(".storage-result").filter({hasText:name+" · Passed"}).waitFor();
    assert.equal(await page.locator(".storage-result").filter({hasText:"Hardlinks"}).count(),0);
    console.log("PASS: separate mounts check downloads, writable library and cleanup without requiring hardlinks");
  }else{
    await page.getByText(/Set the completed download path or use/).waitFor();
  }
  const profile=page.getByRole("combobox",{name:"Quality profile",exact:true});
  const sd=page.getByRole("radio",{name:"576p",exact:true});
  await page.locator("label").filter({has:sd}).click();
  assert.equal(await sd.isChecked(),true);
  await choose(page.getByRole("combobox",{name:"Fallback",exact:true}),"480p");
  assert.equal(await page.getByRole("combobox",{name:"Fallback",exact:true}).getAttribute("data-value"),"480p");
  await page.locator("label").filter({has:page.getByRole("radio",{name:"2160p"})}).click();
  await choose(page.getByRole("combobox",{name:"Fallback",exact:true}),"1080p");
  await choose(page.getByRole("combobox",{name:"Last choice",exact:true}),"720p");
  await page.locator("summary").filter({hasText:"Release scoring"}).click();
  await page.getByLabel("WEB",{exact:true}).fill("35");
  await page.getByLabel("Minimum upgrade gain").fill("10");
  await page.locator("summary").filter({hasText:"Custom formats"}).click();
  await page.getByRole("button",{name:"Add format",exact:true}).click();
  await page.getByLabel("Format name",{exact:true}).fill("Home WEB");
  await page.getByLabel("Release phrases",{exact:true}).fill("WEB, 1080p");
  await choose(page.getByRole("combobox",{name:"Match",exact:true}),"all");
  const addCondition = page.getByRole("button",{name:"Add condition",exact:true});
  await addCondition.click();
  await page.getByLabel("Also require any of",{exact:true}).fill("WEB, BluRay");
  await addCondition.click();
  await page.getByRole("button",{name:"Remove condition 2 from format 1"}).click();
  await page.getByRole("button",{name:"Add alternative",exact:true}).click();
  await page.getByLabel("Alternative 1 condition 1").fill("BluRay, Remux");
  await page.getByRole("button",{name:"Add condition to alternative 1"}).click();
  await page.getByLabel("Alternative 1 condition 2").fill("Atmos, TrueHD");
  await page.getByLabel("Points",{exact:true}).fill("15");
  await choose(page.getByRole("combobox",{name:"Match",exact:true}),"regex");
  await page.getByLabel("Release pattern",{exact:true}).fill("web (dl|rip)");
  await page.locator("summary").filter({hasText:"Test release labels"}).click();
  await page.getByLabel("Sample release labels",{exact:true}).fill("1080p.WEB-DL");
  await page.getByRole("button",{name:"Test labels",exact:true}).click();
  await page.getByText("Label checks passed · 50 points",{exact:true}).waitFor();
  await page.getByText("Home WEB · Primary conditions",{exact:true}).waitFor();
  await page.getByLabel("Sample release labels",{exact:true}).fill("1080p.BluRay.Atmos");
  await page.getByRole("button",{name:"Test labels",exact:true}).click();
  await page.getByText("Home WEB · Alternative 1",{exact:true}).waitFor();
  await page.getByText("Label checks passed · 15 points",{exact:true}).waitFor();
  await page.getByLabel("Alternative 1 exceptions").fill("Extended, Dubbed");
  await page.getByLabel("Alternative 1 condition 2").fill("Atmos, TrueHD, DTS");
  assert.equal(await page.getByLabel("Alternative 1 exceptions").inputValue(),"Extended, Dubbed");
  await page.getByLabel("Skip primary conditions if present").fill("Dubbed");
  await page.getByLabel("Sample release labels",{exact:true}).fill("1080p.BluRay.Atmos.Dubbed");
  await page.getByRole("button",{name:"Test labels",exact:true}).click();
  await page.getByText("Label checks passed · 0 points",{exact:true}).waitFor();
  await page.getByLabel("Sample release labels",{exact:true}).fill("1080p.WEB-DL.BluRay.Atmos.Extended");
  await page.getByRole("button",{name:"Test labels",exact:true}).click();
  await page.getByText("Home WEB · Primary conditions",{exact:true}).waitFor();
  console.log("PASS: alternative exceptions survive edits and allow the primary conditions to score");
  await page.locator("summary").filter({hasText:"Test release labels"}).click();
  await choose(page.getByRole("combobox",{name:"Match",exact:true}),"all");
  await page.getByLabel("Release phrases",{exact:true}).fill("WEB, 1080p");
  await page.getByRole("button",{name:"Save profile",exact:true}).click();
  await page.getByLabel("Profile name").fill("Living room");
  await page.getByRole("button",{name:"Save",exact:true}).click();
  await page.getByText(/Profile saved/).waitFor();
  assert.equal(await profile.getAttribute("data-value"),"Living room");
  await page.getByLabel("Test movie title").fill("Fixture Automatic");
  await page.getByRole("button",{name:/Fixture Automatic Movie 2024/}).click();
  await page.getByText("Top match",{exact:true}).waitFor();
  await choose(page.getByRole("combobox",{name:"First search",exact:true}),"physical");
  await page.getByText(/No confirmed regional release date/).waitFor();
  await choose(page.getByRole("combobox",{name:"Release region",exact:true}),"CA");
  await page.getByText(/No confirmed regional release date/).waitFor();
  await choose(page.getByRole("combobox",{name:"First search",exact:true}),"");
  await page.getByText("1080p fallback",{exact:true}).waitFor();
  await page.getByText("WEB +35",{exact:true}).waitFor();
  await page.locator("summary").filter({hasText:/^Release labels/}).click();
  await page.getByLabel("Language",{exact:true}).fill("French, FRA");
  await page.getByText("Required language label missing",{exact:true}).waitFor();
  await page.getByLabel("Language",{exact:true}).fill("");
  await page.locator("summary").filter({hasText:/^Release labels/}).click();
  await page.getByText("Home WEB +15",{exact:true}).waitFor();
  await page.getByLabel("Minimum score").fill("51");
  await page.getByText("Below minimum score",{exact:true}).waitFor();
  await page.getByLabel("Minimum score").fill("0");
  await page.getByText("2 of 3 skipped",{exact:true}).waitFor();
  await page.getByText("TMDB ID conflicts with the title",{exact:true}).waitFor();
  await page.getByText("Unknown size or outside limits",{exact:true}).waitFor();
  await page.getByText("Fixture.Automatic.Movie.2024.1080p.WEB",{exact:true}).waitFor();
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),"automation fits mobile");
  if(process.env.CASK_BROWSER_SCREENSHOT){
    await page.screenshot({path:process.env.CASK_BROWSER_SCREENSHOT+"-mobile.png",fullPage:true});
    await page.setViewportSize({width:1350,height:850});
    await page.screenshot({path:process.env.CASK_BROWSER_SCREENSHOT+"-desktop.png",fullPage:true});
    await page.setViewportSize({width:390,height:844});
  }
  await page.locator("summary").filter({hasText:"Runtime and delays"}).click();
  await page.getByLabel("Max MiB/min",{exact:true}).fill("1");
  await page.getByText("Outside size per minute limits",{exact:true}).waitFor();
  await page.getByLabel("Usenet delay (min)",{exact:true}).fill("20");
  await page.getByLabel("Also require any of",{exact:true}).fill("HDR, HDR10");
  await page.getByRole("button",{name:"Update",exact:true}).click();
  const diff = page.locator(".profile-diff");
  await diff.getByText("Max MiB/min",{exact:true}).waitFor();
  await diff.getByText("Usenet delay (min)",{exact:true}).waitFor();
  await diff.getByText(/And any of WEB, BluRay/).waitFor();
  await diff.getByText(/And any of HDR, HDR10/).waitFor();
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),"profile changes fit mobile");
  await page.getByRole("button",{name:"Discard edits",exact:true}).click();
  assert.equal(await page.getByLabel("Also require any of",{exact:true}).inputValue(),"WEB, BluRay");
  assert.equal(await page.getByRole("button",{name:"Update",exact:true}).count(),0);
  await page.getByLabel("Min seeders").fill("99");
  await page.getByText(/No matching release/).waitFor();
  await page.getByText("Too few or unknown seeders",{exact:true}).waitFor();
  await page.getByLabel("Min seeders").fill("8");
  await page.getByText("Top match",{exact:true}).waitFor();
  await page.getByRole("button",{name:"Update",exact:true}).click();
  assert.deepEqual(await diff.locator("dt").allTextContents(),["Min seeders"]);
  await page.getByRole("button",{name:"Confirm update",exact:true}).click();
  await page.getByText(/Profile saved/).waitFor();
  const household=process.env.CASK_SMOKE_HOUSEHOLD==="true";
  if(household){
    const delay=page.getByLabel("Torrent delay (min)",{exact:true});
    if(!await delay.isVisible())await page.locator("summary").filter({hasText:"Runtime and delays"}).click();
    await delay.fill("1");
  }
  if(process.env.CASK_SMOKE_IMPORT==="true"){
    await page.getByLabel("Import completed movies to the library").check();
    await page.getByText("Filename template",{exact:true}).click();
    await page.getByLabel("Filename without extension").fill("{title} [{year}]");
    await page.getByRole("button",{name:"Preview library names"}).click();
    await page.getByText("Fixture Automatic Movie [2024].mkv",{exact:true}).waitFor();
    console.log("PASS: automatic movie naming preview uses the test title");
    const format=page.getByLabel("Automatic import format");
    assert.equal(await format.getAttribute("data-value"),"copy");
    await choose(format,"selective");
    await page.getByLabel("Keep embedded subtitles").check();
    await page.getByLabel("Maximum output size (GiB)").fill("6");
    await page.getByRole("button",{name:"Enable automatic downloads"}).click();
    await page.getByText(/Queue selective conversion to MKV up to 6 GiB.*Keep embedded subtitles/).waitFor();
    await choose(format,"copy");
  }
  await page.getByRole("button",{name:"Enable automatic downloads"}).click();
  await page.getByRole("button",{name:"Confirm",exact:true}).click();
  await page.getByText("Automatic downloads enabled for new movie approvals.",{exact:true}).waitFor();
  await page.getByRole("button",{name:"Discover",exact:true}).click();
  const recentRequests=page.getByRole("region",{name:"Recent Requests",exact:true});
  const recentMovie=recentRequests.getByRole("button",{name:/Fixture Second Movie/});
  await recentMovie.getByText("Fixture owner",{exact:true}).waitFor();
  await recentMovie.click();
  await threadDialog.getByText("Issue resolved",{exact:true}).waitFor();
  await threadDialog.getByRole("button",{name:"Done"}).click();
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),"home shelves fit mobile");
  const memberContext=household?await browser.newContext({viewport:{width:360,height:740}}):null;
  const viewer=memberContext?await memberContext.newPage():page;
  if(household){
    assert.ok(clip,"household scenario requires the playable movie fixture");
    // This disposable setup redirects Discord transport to arr-fixture.
    const {token}=await (await page.request.get(base+"/api/auth/token")).json();
    const destination=await page.request.put(base+"/api/v1/notification-destinations/01987101-c081-7613-98ca-db7eae59c9aa",{
      headers:{Authorization:"Bearer "+token,"If-None-Match":"*"},
      data:{name:"Household fixture",is_enabled:true,media_kind:"movie",
        webhook_url:"https://discord.com/api/webhooks/123456789012345678/fixture-secret-not-a-real-token",
        events:["request.submitted","request.approved","request.declined","request.cancelled","request.imported"]},
    });
    assert.equal(destination.status(),200);
    await viewer.goto(base);
    await viewer.getByRole("button",{name:"Create account",exact:true}).click();
    await viewer.getByLabel("Name",{exact:true}).fill("Fixture member");
    await viewer.getByLabel("Email",{exact:true}).fill("member-"+randomUUID()+"@example.test");
    await viewer.locator('input[name="password"]').fill(randomUUID());
    await viewer.getByRole("button",{name:"Create account",exact:true}).click();
    await viewer.getByRole("heading",{name:"Discover",exact:true}).waitFor();
  }
  const movieRow=p=>p.locator("article",{has:p.getByRole("heading",{name:"Fixture Automatic Movie",exact:true})});
  const automatic=movieRow(page);
  await movieRow(viewer).getByRole("button",{name:"Request",exact:true}).click();
  if(household){
    const dialog=viewer.getByRole("dialog");
    await dialog.getByText("Request subtitles (optional)").click();
    const add=dialog.getByRole("button",{name:"Add requirement"});
    await add.click();
    await choose(dialog.getByLabel("Language 1"),"fr");
    await add.click();
    await choose(dialog.getByLabel("Track type 2"),"accessible");
    assert.ok(await dialog.evaluate(d=>d.scrollWidth<=d.clientWidth+1));
  }
  await viewer.getByRole("dialog").getByRole("button",{name:"Request movie",exact:true}).click();
  await viewer.getByRole("dialog").waitFor({state:"detached"});
  await viewer.getByRole("button",{name:"View requests",exact:true}).click();
  if(household){
    await movieRow(viewer).getByText("pending",{exact:true}).waitFor();
    await movieRow(viewer).getByText(/Requested subtitles .*French .*Full dialogue, English .*SDH or CC/).waitFor();
    assert.equal(await viewer.locator(".request-row").count(),1);
    assert.equal(await viewer.getByRole("button",{name:/^(Approve|Playback|Set permission)$/}).count(),0);
    const {token}=await (await page.request.get(base+"/api/auth/token")).json();
    for(let n=0;n<40;n++){
      const response=await page.request.get(base+"/api/v1/notifications",{headers:{Authorization:"Bearer "+token}});
      assert.equal(response.status(),200);
      if((await response.json()).deliveries.some(d=>d.event_type==="request.submitted"&&d.title==="Fixture Automatic Movie"&&d.status==="delivered"))break;
      assert.ok(n<39,"expected the pending request to reach the fixture");
      await page.waitForTimeout(500);
    }
    // Requests polls only in the visible tab. Return to the owner after
    // submitting from the second browser context.
    await page.bringToFront();
    await recentRequests.getByRole("button",{name:"View all Recent Requests"}).click();
    await automatic.getByText(/Requested subtitles .*French .*Full dialogue, English .*SDH or CC/).waitFor();
  }
  await automatic.getByRole("button",{name:"Approve",exact:true}).click();
  if(household){
    // Keep the intermediate hold assertion even on a loaded runner. The
    // fixture also rejects any submission before the release is old enough.
    try {
      await automatic.getByText(/Waiting for the release delay/).waitFor({timeout:75000});
      await automatic.getByText(/^Next check/).waitFor();
    } catch(error) {
      console.error("Household approval status",await automatic.locator(".fulfillment-state").allInnerTexts(),await page.evaluate(()=>document.visibilityState));
      throw error;
    }
    console.log("PASS: new release held after approval until the configured minimum age");
  }
  // The fast approval watch lasts 30s. Allow a subsequent 60s refresh and
  // worker jitter, plus the intentional hold in the household scenario.
  await automatic.getByText(process.env.CASK_SMOKE_IMPORT==="true"?"Imported":"Submitted",{exact:true}).waitFor({timeout:household?240000:105000});
  if(household){
    await viewer.bringToFront();
    await movieRow(viewer).getByText("Imported",{exact:true}).waitFor({timeout:70000});
    assert.equal(await viewer.getByRole("button",{name:/^(Set permission|Import movie|Stop search)$/}).count(),0);
    await page.bringToFront();
    console.log("PASS: member request, isolated queue, owner approval and automatic status refresh");
  }
  await page.getByRole("button",{name:"Discover",exact:true}).click();
  const waiting=page.locator("article",{has:page.getByRole("heading",{name:"Fixture Discovery Movie",exact:true})});
  await waiting.getByRole("button",{name:"Request",exact:true}).click();
  await page.getByRole("dialog").getByRole("button",{name:"Request movie",exact:true}).click();
  await page.getByRole("dialog").waitFor({state:"detached"});
  // A failed route lookup must be recoverable without a full page reload.
  await page.route("**/api/v1/fulfillment-routes",route=>route.fulfill({status:503,json:{detail:"Unavailable"}}),{times:1});
  await page.getByRole("button",{name:"View requests",exact:true}).click();
  const retryActions=page.getByRole("button",{name:"Retry actions",exact:true});
  await retryActions.click();
  await retryActions.waitFor({state:"detached"});
  await waiting.getByRole("button",{name:"Approve",exact:true}).click();
  await waiting.getByText(/^Next check/).waitFor();
  // A search worker may advance the revision between list and click.
  // Force that conflict once, require fresh reads and an explicit second click.
  async function searchAction(action,label) {
    const button=waiting.getByRole("button",{name:label,exact:true});
    const response=()=>page.waitForResponse(r=>r.url().endsWith("/"+action)&&r.request().method()==="PUT");
    await page.route("**/api/v1/requests/*/"+action,route=>route.fulfill({status:412,json:{detail:"Revision changed"}}),{times:1});
    const requests=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/v1/requests"&&r.request().method()==="GET"&&r.ok());
    const rules=page.waitForResponse(r=>r.url().endsWith("/fulfillment-routes")&&r.ok());
    const rejected=response();
    await button.click();
    assert.equal((await rejected).status(),412);
    await Promise.all([requests,rules]);
    const notice=waiting.getByText(/Review the current request and movie rule/);
    await notice.waitFor();
    for(let attempt=0;attempt<2;attempt++) {
      const confirmed=response();
      await button.click();
      const code=(await confirmed).status();
      if(code===412 && attempt===0) {
        await notice.waitFor();
        continue;
      }
      assert.equal(code,200,label);
      await notice.waitFor({state:"detached"});
      break;
    }
  }
  await searchAction("stop-search","Stop search");
  await searchAction("start-search","Apply movie rule");
  await waiting.getByRole("button",{name:"Stop search"}).waitFor();
  await page.getByRole("button",{name:"Discover",exact:true}).click();
  await page.getByRole("button",{name:"Series",exact:true}).click();
  await page.getByRole("button",{name:"Details for Fixture Discovery Series",exact:true}).click();
  await choose(page.getByLabel("Request scope"),"batch");
  const seasonOptions=page.locator(".batch-seasons");
  await seasonOptions.getByLabel("Season 1",{exact:true}).check();
  await seasonOptions.getByLabel("Specials",{exact:true}).check();
  if(household){
    const dialog=page.getByRole("dialog");
    await dialog.getByText("Request subtitles (optional)").click();
    await dialog.getByRole("button",{name:"Add requirement"}).click();
    await choose(dialog.getByLabel("Language 1"),"pt-br");
    await choose(dialog.getByLabel("Track type 1"),"forced");
    await dialog.getByText("Save profile",{exact:true}).click();
    await dialog.getByLabel("Profile name",{exact:true}).fill("Foreign dialogue");
    await dialog.getByRole("button",{name:"Save",exact:true}).click();
    await dialog.getByText("Delete profile",{exact:true}).waitFor();
  }
  await page.getByRole("button",{name:"Request 2 seasons",exact:true}).click();
  await page.getByRole("button",{name:"View requests",exact:true}).click();
  const seasonRequest=page.locator("article",{has:page.getByRole("heading",{name:"Fixture Discovery Series · Season 1",exact:true})});
  const specialRequest=page.locator("article",{has:page.getByRole("heading",{name:"Fixture Discovery Series · Specials",exact:true})});
  if(household)for(const row of [seasonRequest,specialRequest])
    await row.getByText(/Requested subtitles .*Forced only/).waitFor();
  await specialRequest.getByRole("button",{name:"Approve",exact:true}).click();
  await specialRequest.getByRole("button",{name:"Monitor specials",exact:true}).waitFor();
  await seasonRequest.getByRole("button",{name:"Approve",exact:true}).click();
  await seasonRequest.getByRole("button",{name:"Monitor season 1",exact:true}).click();
  await page.getByRole("dialog").getByText("Tomorrow",{exact:true}).waitFor();
  assert.equal(await page.getByRole("button",{name:"Entire series",exact:true}).count(),0);
  await page.getByRole("button",{name:"Close monitor"}).click();
  await page.getByRole("button",{name:"Discover",exact:true}).click();
  await page.getByRole("button",{name:"Series",exact:true}).click();
  await page.getByRole("button",{name:"Details for Fixture Discovery Series",exact:true}).click();
  await page.getByText(/An active request overlaps/).waitFor();
  await page.getByRole("button",{name:"Monitor series"}).click();
  await page.getByRole("button",{name:"Select episodes",exact:true}).click();
  const monitors=page.getByRole("dialog");
  await monitors.getByText("Tomorrow",{exact:true}).waitFor();
  await monitors.getByRole("button",{name:"Save profile",exact:true}).click();
  await monitors.getByLabel("Profile name").fill("HD episodes");
  await monitors.getByRole("button",{name:"Save",exact:true}).click();
  await monitors.getByText(/Profile saved/).waitFor();
  await choose(profile,{label:"Living room"});
  await checkPinnedActions(monitors);
  assert.equal(await monitors.getByLabel("Format name",{exact:true}).inputValue(),"Home WEB");
  assert.equal(await monitors.getByLabel("Alternative 1 condition 2").inputValue(),"Atmos, TrueHD, DTS");
  assert.equal(await monitors.getByLabel("Alternative 1 exceptions").inputValue(),"Extended, Dubbed");
  assert.equal(await monitors.getByLabel("Skip primary conditions if present").inputValue(),"Dubbed");
  assert.ok(await monitors.evaluate(el=>el.scrollWidth <= el.clientWidth),"format alternatives fit the dialog");
  assert.equal(await monitors.getByLabel("Also require any of",{exact:true}).inputValue(),"WEB, BluRay");
  assert.equal(await monitors.getByLabel("Minimum upgrade gain").inputValue(),"10");
  assert.equal(await page.getByLabel("Min seeders").inputValue(),"8");
  assert.equal(await page.getByRole("combobox",{name:"Fallback",exact:true}).getAttribute("data-value"),"1080p");
  if(process.env.CASK_SMOKE_IMPORT==="true") assert.equal(await monitors.getByLabel(operation+" completed videos into the library").isChecked(),false);
  if(process.env.CASK_BROWSER_SCREENSHOT)await page.screenshot({animations:"disabled",path:process.env.CASK_BROWSER_SCREENSHOT+"-profile.png"});
  await page.getByRole("button",{name:"Delete profile"}).click();
  await page.getByRole("button",{name:"Confirm deletion"}).click();
  await page.getByText(/Profile deleted/).waitFor();
  assert.equal(await page.getByRole("combobox",{name:"Fallback",exact:true}).getAttribute("data-value"),"1080p");
  await monitors.locator("summary").filter({hasText:"Profile history"}).click();
  await monitors.getByRole("button",{name:/Review Living room version/}).first().click();
  await monitors.getByRole("button",{name:"Confirm restore"}).click();
  await monitors.getByText(/Profile restored/).waitFor();
  await choose(profile,{label:"Living room"});
  assert.equal(await monitors.getByLabel("Min seeders").inputValue(),"8");
  await monitors.locator("summary").filter({hasText:"Profile history"}).click();
  await monitors.getByRole("button",{name:/Review Living room version/}).last().click();
  await monitors.getByRole("button",{name:"Confirm restore"}).click();
  await monitors.getByText(/Profile restored/).waitFor();
  assert.equal(await monitors.getByLabel("Min seeders").inputValue(),"8");
  await monitors.getByRole("button",{name:"Delete profile"}).click();
  await monitors.getByRole("button",{name:"Confirm deletion"}).click();
  await monitors.getByText(/Profile deleted/).waitFor();
  console.log("PASS: profile creation, fallback preview, update, episode reuse, deletion, recovery and rollback isolation");
  const seasonPicker=monitors.getByRole("combobox",{name:"Season",exact:true});
  await seasonPicker.press("Enter");
  await page.getByRole("listbox").waitFor();
  if(process.env.CASK_BROWSER_SCREENSHOT)await page.screenshot({animations:"disabled",path:process.env.CASK_BROWSER_SCREENSHOT+"-select.png"});
  await page.keyboard.press("Escape");
  await page.getByRole("listbox").waitFor({state:"detached"});
  // Radix returns focus in a separate task after the listbox unmounts.
  // Require the original trigger inside the still-open dialog to regain focus.
  await seasonPicker.and(page.locator(":focus")).waitFor({timeout:2500});
  await choose(seasonPicker,{label:"Specials"});
  await monitors.getByText("Behind the scenes",{exact:true}).waitFor();
  await monitors.getByRole("button",{name:"Select all"}).click();
  assert.equal(await monitors.getByLabel(/Follow new episodes/).count(),0);
  await monitors.getByRole("button",{name:"Preview S00E01"}).click();
  await monitors.getByText("Fixture.Discovery.Series.S00E01.1080p.WEB",{exact:true}).waitFor();
  await choose(seasonPicker,"1");
  await monitors.getByText("Tomorrow",{exact:true}).waitFor();
  console.log("PASS: explicit specials selection and S00E01 release preview");
  await monitors.getByRole("button",{name:"Select all"}).click();
  await monitors.getByLabel("Follow new episodes announced for season 1").check();
  await monitors.getByRole("button",{name:"Preview S01E01"}).click();
  await monitors.getByText("WEB +35",{exact:true}).waitFor();
  await monitors.getByText("1080p fallback",{exact:true}).waitFor();
  await monitors.getByText("Fixture.Discovery.Series.S01E01.1080p.WEB",{exact:true}).waitFor();
  await choose(monitors.getByLabel("Video codec"),"av1");
  assert.equal(await monitors.getByText("Top match",{exact:true}).count(),0);
  await monitors.getByRole("button",{name:"Preview S01E01"}).click();
  await monitors.getByText("Missing or incompatible codec label",{exact:true}).waitFor();
  await choose(monitors.getByLabel("Video codec"),"");
  console.log("PASS: movie and TV preview decisions, rejection reasons and stale-result clearing");
  const absolute=monitors.getByLabel("Match absolute episode numbers");
  await absolute.check();
  const firstNumber=monitors.getByLabel("Release number for episode 1");
  await monitors.getByRole("button",{name:"Use 1",exact:true}).click();
  assert.equal(await firstNumber.inputValue(),"1");
  const titleChoices=monitors.getByRole("combobox",{name:"Suggested indexer titles"});
  await choose(titleChoices,"Alternate Series");
  assert.equal(await monitors.getByLabel("Indexer title",{exact:true}).inputValue(),"Alternate Series");
  await choose(titleChoices,"");
  assert.equal(await monitors.getByLabel("Indexer title",{exact:true}).inputValue(),"");
  await firstNumber.fill("9999");
  assert.ok(await monitors.getByRole("button",{name:"Start monitoring"}).isDisabled());
  await firstNumber.fill("13");
  await monitors.getByRole("button",{name:"Preview absolute 13"}).click();
  await monitors.getByText("[Fans] Fixture Discovery Series - 013v2 [1080p WEB]",{exact:true}).waitFor();
  await absolute.uncheck();
  console.log("PASS: absolute episode preview and season overflow protection");
  const useDaily=shared && useQbit;
  const videoName=useDaily?"Fixture.Discovery.Series.2024-01-01.mkv":"fixture.S01E01.mkv";
  await monitors.getByLabel("Match daily shows by air date").check();
  await monitors.getByRole("button",{name:"Preview 2024-01-01"}).click();
  await monitors.getByText("Fixture.Discovery.Series.2024.01.01.1080p.WEB",{exact:true}).waitFor();
  if(!useDaily)await monitors.getByLabel("Match daily shows by air date").uncheck();
  console.log("PASS: daily show preview uses the listed date and preserves episode identity");
  if(process.env.CASK_SMOKE_IMPORT==="true"){
    await copyFile(movieDir+"/fixture.mkv",seriesDir+"/"+videoName,constants.COPYFILE_EXCL);
    await monitors.getByLabel(operation+" completed videos into the library").check();
    await monitors.getByRole("button",{name:"Preview library names"}).click();
    const names=monitors.getByRole("region",{name:"Library names"});
    await names.getByText((shared?"tv/":"TV/")+"Fixture Discovery Series (2024) {tmdb-2000}/Season 01/",{exact:true}).waitFor();
    await names.getByText("Fixture Discovery Series (2024) {tmdb-2000} - S01E01.mkv",{exact:true}).waitFor();
    await names.getByText("Fixture Discovery Series (2024) {tmdb-2000} - S01E02.mkv",{exact:true}).waitFor();
    assert.ok(await names.evaluate(el=>el.scrollWidth<=el.clientWidth),"filenames wrap on mobile");
    await monitors.getByRole("button",{name:"Hide library names"}).click();
    console.log("PASS: selected episode paths preview in the configured library layout");
    await monitors.getByText("Filename template",{exact:true}).click();
    const template=monitors.getByLabel("Filename without extension");
    await template.fill("{title}/../{episode}");
    assert.ok(await monitors.getByRole("button",{name:"Start monitoring"}).isDisabled());
    await monitors.getByRole("button",{name:"Use short name"}).click();
    await monitors.getByRole("button",{name:"Preview library names"}).click();
    await names.getByText("Fixture Discovery Series - S01E01.mkv",{exact:true}).waitFor();
    await template.fill("{title} [{year}] - {episode}");
    assert.equal(await names.count(),0);
    await monitors.getByRole("button",{name:"Preview library names"}).click();
    await names.getByText("Fixture Discovery Series [2024] - S01E01.mkv",{exact:true}).waitFor();
    assert.ok(await monitors.evaluate(el=>el.scrollWidth<=el.clientWidth),"template fits on mobile");
    console.log("PASS: invalid template blocked, stale names cleared and custom preview shown");
  }
  assert.ok(await monitors.evaluate(el=>el.scrollWidth<=el.clientWidth),"episode form fits mobile");
  // Simulate an administrator changing the policy while the monitor is open.
  const setReserve=async(gib)=>{
    const {token}=await (await page.request.get(base+"/api/auth/token")).json();
    const url=base+"/api/v1/storage/reserve";
    const headers={Authorization:"Bearer "+token};
    const {revision}=await (await page.request.get(url,{headers})).json();
    const saved=await page.request.put(url,{headers:{...headers,"If-Match":'"rev-'+revision+'"'},data:{gib}});
    assert.equal(saved.status(),200);
  };
  if(shared) await setReserve(1048576);
  const originalSource = await monitors.locator('input[name="source"]').inputValue();
  const originalClient = await monitors.locator('input[name="client"]').inputValue();
  await monitors.getByRole("button",{name:"Start monitoring"}).click();
  await page.getByRole("heading",{name:"Wanted",exact:true}).waitFor();
  await page.getByText("Following 1 season",{exact:true}).click();
  const applyHD=async()=>{
    const modal=page.getByRole("dialog");
    await choose(modal.getByLabel("Saved quality profile"),"HD episodes");
    await modal.getByRole("button",{name:"Apply profile",exact:true}).click();
    await modal.waitFor({state:"detached"});
  };
  const checkConnectionsReview = async () => {
    const dialog = page.getByRole("dialog");
    await choose(dialog.getByLabel("New indexer"), originalSource);
    await choose(dialog.getByLabel("New download client"), originalClient);
    await dialog.getByText("Already using these connections.").waitFor();
    assert.ok(await dialog.getByRole("button",{name:"Apply changes (0)"}).isDisabled());
    assert.ok(await dialog.evaluate(el=>el.scrollWidth<=el.clientWidth),"connection review fits mobile");
    await dialog.getByRole("button",{name:"Cancel"}).click();
    await dialog.waitFor({state:"detached"});
  };
  await page.locator(".follow-row").getByRole("button",{name:"Connections",exact:true}).click();
  await checkConnectionsReview();
  await page.getByRole("button",{name:"Future episodes",exact:true}).click();
  await applyHD();
  await page.locator(".follow-row strong").filter({hasText:"1080p"}).waitFor();
  await page.getByRole("button",{name:"Stop following"}).click();
  await page.getByText("Following 1 season",{exact:true}).waitFor({state:"detached"});
  const future=page.locator("article").filter({hasText:"Tomorrow"});
  await future.getByText("Scheduled",{exact:true}).waitFor();
  // Keep the old list visible after the write. Edit must not open with its stale revision.
  const refreshURL=/\/api\/v1\/monitors(?:\?|$)/;
  const releaseRefresh=Promise.withResolvers();
  const continued=Promise.withResolvers();
  await page.route(refreshURL,async route=>{
    await releaseRefresh.promise;
    await route.continue();
    continued.resolve();
  },{times:1});
  const refreshing=page.waitForRequest(refreshURL);
  await future.getByRole("button",{name:"Pause"}).click();
  await refreshing;
  const blockedWhileRefreshing=await future.getByRole("button",{name:"Edit",exact:true}).isDisabled();
  releaseRefresh.resolve();
  await continued.promise;
  assert.ok(blockedWhileRefreshing,"cannot edit until the new revision arrives");
  await future.getByRole("button",{name:"Edit",exact:true}).click();
  const edit=page.getByRole("dialog");
  await edit.getByText("Preview available after the air date.").waitFor();
  assert.equal(await edit.getByRole("combobox",{name:"Fallback"}).getAttribute("data-value"),"1080p");
  await choose(edit.getByRole("combobox",{name:"Fallback"}),"");
  await choose(edit.getByLabel("Video codec"),"h265");
  await edit.getByLabel("Indexer title",{exact:true}).fill("Serie regional");
  await edit.getByText(/Only releases with the same TMDB ID/).waitFor();
  await edit.getByRole("button",{name:"Save monitor"}).click();
  await edit.waitFor({state:"detached"});
  await future.getByText("Settings saved. Monitoring is paused.").waitFor();
  await future.getByRole("button",{name:"Edit",exact:true}).click();
  await edit.getByLabel("Video codec").waitFor();
  assert.equal(await edit.getByLabel("Indexer title",{exact:true}).inputValue(),"Serie regional");
  assert.equal(await edit.getByLabel("Video codec").getAttribute("data-value"),"h265");
  await edit.getByRole("button",{name:"Close monitor"}).click();
  console.log("PASS: editing one future episode retains paused state, connections and codec");
  for(const action of ["add_tag","remove_tag"]){
    await page.getByRole("button",{name:"Bulk actions",exact:true}).click();
    await choose(page.getByRole("combobox",{name:"Bulk action"}),action);
    await future.getByRole("checkbox").check();
    await page.getByRole("button",{name:"Review (1)",exact:true}).click();
    const adding=action==="add_tag";
    if(adding){
      await page.getByLabel("Tag name",{exact:true}).fill("Family-night");
    }else{
      await choose(page.getByRole("combobox",{name:"Tag to remove"}),"family-night");
    }
    await page.getByRole("button",{name:(adding?"Add":"Remove")+" tag (1)",exact:true}).click();
    const chip=future.getByRole("button",{name:"Filter by tag family-night"});
    if(adding){
      await chip.click();
      await page.getByText("1 of 2 monitors",{exact:true}).waitFor();
      await future.getByText("Paused",{exact:true}).waitFor();
      assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),"tag filter fits phone");
      await page.getByRole("button",{name:"Clear filters"}).click();
    }else{
      await chip.waitFor({state:"detached"});
    }
    await future.getByText("Paused",{exact:true}).waitFor();
  }
  console.log("PASS: add, filter and remove a Wanted tag while paused");
  await page.getByRole("button",{name:"Bulk actions",exact:true}).click();
  await choose(page.getByRole("combobox",{name:"Bulk action"}),"connections");
  await future.getByRole("checkbox").check();
  await page.getByRole("button",{name:"Review (1)",exact:true}).click();
  await checkConnectionsReview();
  await page.getByRole("button",{name:"Clear selection",exact:true}).click();
  await choose(page.getByRole("combobox",{name:"Bulk action"}),"profile");
  await future.getByRole("checkbox").check();
  await page.getByRole("button",{name:"Review (1)",exact:true}).click();
  await applyHD();
  await future.getByText("Paused",{exact:true}).waitFor();
  await future.getByText(/Tomorrow · 1080p/).waitFor();
  console.log("PASS: subscription profile applies to future episodes only, bulk profile preserves paused state");
  await future.getByRole("button",{name:"Resume"}).click();
  await future.getByText("Scheduled",{exact:true}).waitFor();
  if(shared){
    const held=page.locator("article.monitor-row").filter({hasText:"Pilot"});
    await held.getByText("Low space",{exact:true}).waitFor({timeout:45000});
    await setReserve(0);
    await held.getByRole("button",{name:"Check space",exact:true}).click();
    await held.getByText("Imported",{exact:true}).waitFor({timeout:45000});
    console.log("PASS: low space holds the episode until an administrator clears the reserve and rechecks");
  }
  await page.locator("article").filter({hasText:"Pilot"}).getByText(process.env.CASK_SMOKE_IMPORT==="true"?"Imported":"Submitted",{exact:true}).waitFor({timeout:45000});
  if(process.env.CASK_SMOKE_IMPORT==="true"){
    const relative=(shared?"/tv/":"/TV/")+"Fixture Discovery Series (2024) {tmdb-2000}/Season 01/Fixture Discovery Series [2024] - S01E01.mkv";
    await checkImport(seriesDir+"/"+videoName,relative);
    console.log("PASS: imported episode matches the custom preview");
    if(useDaily)console.log("PASS: imported a date-labelled download as the correct numbered episode");
    // This fixture is seven bytes. File naming alone cannot grant replacement.
    await page.locator("article.monitor-row").filter({hasText:"Pilot"}).getByRole("button",{name:"Upgrade file"}).click();
    const inspection=page.getByRole("dialog",{name:"Upgrade local file"});
    await inspection.getByText(/Cannot verify a single/).waitFor();
    assert.ok(await inspection.getByRole("button",{name:"Start upgrades"}).isDisabled());
    await inspection.getByRole("button",{name:"Close",exact:true}).click();
    await page.getByRole("button",{name:"Bulk actions",exact:true}).click();
    await choose(page.getByRole("combobox",{name:"Bulk action"}),"adopt");
    await page.getByRole("button",{name:"Select page",exact:true}).click();
    await page.getByRole("button",{name:"Review (1)",exact:true}).click();
    const review=page.getByRole("dialog",{name:"Review local upgrades"});
    await review.getByText(/Skipped · Cannot verify a single/).waitFor();
    assert.ok(await review.getByRole("button",{name:"Start upgrades (0)"}).isDisabled());
    await review.getByRole("button",{name:"Cancel"}).click();
    await page.getByRole("button",{name:"Exit bulk actions"}).click();
    console.log("PASS: invalid video cannot be adopted individually or in a batch");
  }
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),"wanted fits mobile");
  const feeds=page.locator("details.release-feeds");
  // The series feed may appear and disappear before the movie poll.
  // Expand the panel only after the expected row is mounted.
  const movieFeed=feeds.locator(".follow-row").filter({has:page.getByText("Movie source · Movies",{exact:true})});
  await movieFeed.waitFor({state:"attached",timeout:45000});
  await feeds.locator("summary").click();
  await movieFeed.waitFor();
  // The row contains the last completed poll. Surface its actual counts on failure.
  assert.equal(await movieFeed.locator(":scope > small").innerText(),"1 new · 1 search triggered");
  assert.equal(await future.getByRole("button",{name:"Search now"}).count(),0);
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),"release feed fits phone");
  console.log("PASS: new RSS release wakes the approved movie search and leaves future episodes scheduled");
  const filter=page.getByRole("searchbox",{name:"Filter monitored titles"});
  await filter.fill("S01E02");
  await page.getByText("1 of 2 monitors",{exact:true}).waitFor();
  await future.waitFor();
  await choose(page.getByRole("combobox",{name:"Media type"}),"movie");
  await page.getByText("No matching monitors").waitFor();
  await choose(page.getByRole("combobox",{name:"Media type"}),"series");
  await choose(page.getByRole("combobox",{name:"Monitor status"}),"upcoming");
  await filter.fill("1x02 tomorrow");
  await future.waitFor();
  await page.getByText("1 of 2 monitors",{exact:true}).waitFor();
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),"Wanted filters fit mobile");
  if(process.env.CASK_BROWSER_SCREENSHOT) await page.screenshot({path:process.env.CASK_BROWSER_SCREENSHOT+"-wanted.png",fullPage:true});
  await page.getByRole("button",{name:"Clear filters"}).click();
  await page.getByText("2 monitors",{exact:true}).waitFor();
  await page.locator("article.monitor-row").filter({hasText:"Pilot"}).waitFor();
  assert.equal(await page.locator("article.monitor-row").count(),2);
  const scheduleButton=page.getByRole("button",{name:"File check schedule",exact:true});
  const scheduleDialog=page.getByRole("dialog",{name:"File check schedule"});
  await scheduleButton.click();
  await choose(scheduleDialog.getByLabel("Frequency"),"weekly");
  const streamOption=scheduleDialog.getByLabel("Inspect video and audio streams");
  assert.equal(await streamOption.isChecked(),false);
  await streamOption.check();
  await choose(scheduleDialog.getByLabel("Day",{exact:true}),"2");
  await choose(scheduleDialog.getByLabel("Hour (UTC)"),"7");
  await scheduleDialog.getByRole("button",{name:"Save schedule"}).click();
  await page.getByText(/Next file check/).waitFor();
  await scheduleButton.click();
  assert.equal(await streamOption.isChecked(),true);
  assert.equal(await scheduleDialog.getByLabel("Day",{exact:true}).getAttribute("data-value"),"2");
  assert.equal(await scheduleDialog.getByLabel("Hour (UTC)").getAttribute("data-value"),"7");
  await choose(scheduleDialog.getByLabel("Frequency"),"manual");
  await scheduleDialog.getByRole("button",{name:"Save schedule"}).click();
  await page.getByText(/Next file check/).waitFor({state:"detached"});
  const bulkButton=page.getByRole("button",{name:"Bulk actions",exact:true});
  for(const action of ["pause","resume"]){
    await bulkButton.click();
    if(action==="resume")await choose(page.getByRole("combobox",{name:"Bulk action"}),"resume");
    await page.getByRole("button",{name:"Select page",exact:true}).click();
    assert.equal(await future.getByRole("checkbox").isChecked(),true);
    assert.equal(await page.locator(".monitor-pick input:checked").count(),1);
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),"bulk actions fit phone");
    await page.getByRole("button",{name:"Review (1)",exact:true}).click();
    const confirmation=page.getByRole("dialog",{name:/monitoring \(1\)/});
    await confirmation.getByText(/S01E02/).waitFor();
    await confirmation.getByRole("button",{name:action==="pause"?"Pause monitoring":"Resume monitoring"}).click();
    await future.getByText(action==="pause"?"Paused":"Scheduled",{exact:true}).waitFor();
  }
  await page.getByRole("button",{name:"Discover",exact:true}).click();
  await recentRequests.getByText(/of 2 tracked episodes/).first().waitFor();
  await recentRequests.getByRole("button",{name:"View all Recent Requests"}).click();
  await seasonRequest.getByText(/of 2 tracked episodes available/).waitFor();
  await seasonRequest.getByText(/1 upcoming/).waitFor();
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),"episode progress fits mobile");
  console.log("PASS: weekly checks persisted, manual mode restored, bulk actions skipped ineligible episodes");
  console.log("PASS: episode code, combined media and status filters, reset and counts");
  console.log("PASS: standalone episode selection, pause/resume, scheduled future episode and aired episode transfer");
  console.log("PASS: automatic approval workflow, ranking preview and mobile movie settings");
  console.log("PASS: Torznab and "+clientKind+" submission, new owner, metadata provisioning, mobile, skip and resume, standalone request approval");
  if(shared){
    const recovery=packRestart(page,base);
    const packSources=packClip?[packClip,nzbClip]:[];
    const packExt=packClip?".webm":".mkv";
    for(const n of [1,2,3]){
      const source=packSources[n-1];
      await copyFile(source||movieDir+"/fixture.mkv",seriesDir+"/fixture.S02E0"+n+(source?packExt:".mkv"),constants.COPYFILE_EXCL);
    }
    await page.getByRole("button",{name:"Discover",exact:true}).click();
    await page.getByRole("button",{name:"Series",exact:true}).click();
    await page.getByRole("button",{name:"Details for Fixture Discovery Series",exact:true}).click();
    await page.getByRole("button",{name:"Monitor series"}).click();
  await page.getByRole("button",{name:"Select episodes",exact:true}).click();
    const pack=page.getByRole("dialog");
    await choose(pack.getByLabel("Season",{exact:true}),"2");
    await pack.getByText("Departure",{exact:true}).waitFor();
    await pack.getByRole("button",{name:"Select all"}).click();
    await pack.getByRole("checkbox",{name:/Unselected/}).uncheck();
    await pack.getByLabel("Search for a season pack").check();
    assert.ok(await pack.getByRole("button",{name:"Start monitoring"}).isDisabled());
    await pack.getByLabel("Hardlink completed videos into the library").check();
    await pack.getByRole("button",{name:"Preview season pack"}).click();
    await pack.getByText("Fixture.Discovery.Series.S02.COMPLETE.1080p.WEB",{exact:true}).waitFor();
    await pack.getByRole("button",{name:"Start monitoring"}).click();
    await recovery?.duringDownload();
    for(const n of [1,2]){
      await page.locator("article.monitor-row").filter({hasText:"S02E0"+n}).getByText("Imported",{exact:true}).waitFor({timeout:75000});
      await checkImport(seriesDir+"/fixture.S02E0"+n+packExt,"/tv/Fixture Discovery Series (2024) {tmdb-2000}/Season 02/Fixture Discovery Series (2024) {tmdb-2000} - S02E0"+n+packExt,packClip?await readFile(packSources[n-1]):undefined);
    }
    assert.equal(await page.locator("article.monitor-row").filter({hasText:"S02E03"}).count(),0);
    await assert.rejects(stat(process.env.CASK_LIBRARY_DIR+"/tv/Fixture Discovery Series (2024) {tmdb-2000}/Season 02/Fixture Discovery Series (2024) {tmdb-2000} - S02E03.mkv"),{code:"ENOENT"});
    assert.equal(await readFile(seriesDir+"/fixture.S02E03.mkv","utf8"),"fixture");
    console.log("PASS: imported two selected episodes from one pack and preserved the third");
    const firstPackRow=page.locator("article.monitor-row").filter({hasText:"S02E01"});
    await firstPackRow.getByRole("button",{name:"Add from pack",exact:true}).click();
    const extra=page.getByRole("dialog",{name:"Add from season pack"});
    await extra.getByRole("checkbox",{name:/Unselected/}).check();
    assert.equal(await extra.getByRole("checkbox").count(),1);
    const thirdFile=seriesDir+"/fixture.S02E03.mkv";
    await rename(thirdFile,thirdFile+".offline");
    await extra.getByRole("button",{name:"Add 1 episode"}).click();
    const thirdRow=page.locator("article.monitor-row").filter({hasText:"S02E03"});
    await thirdRow.getByText("Import failed",{exact:true}).waitFor({timeout:45000});
    await recovery?.afterFailure(thirdRow);
    await rename(thirdFile+".offline",thirdFile);
    await choose(page.getByRole("combobox",{name:"Monitor status"}),"import_failed");
    await thirdRow.getByText("Import failed",{exact:true}).waitFor();
    await bulkButton.click();
    await choose(page.getByRole("combobox",{name:"Bulk action"}),"retry_imports");
    await page.getByRole("button",{name:"Select page",exact:true}).click();
    await page.getByRole("button",{name:"Review (1)",exact:true}).click();
    const retry=page.getByRole("dialog",{name:"Retry imports (1)"});
    await retry.getByText(/S02E03/).waitFor();
    await retry.getByRole("button",{name:"Retry imports",exact:true}).click();
    await retry.waitFor({state:"detached"});
    await page.getByRole("button",{name:"Clear filters"}).click();
    await page.locator("article.monitor-row").filter({hasText:"S02E03"}).getByText("Imported",{exact:true}).waitFor({timeout:45000});
    await checkImport(seriesDir+"/fixture.S02E03.mkv","/tv/Fixture Discovery Series (2024) {tmdb-2000}/Season 02/Fixture Discovery Series (2024) {tmdb-2000} - S02E03.mkv");
    recovery?.verify();
    console.log("PASS: added an episode later using the original season transfer");
    const doubleFile=seriesDir+"/fixture.S03E01-E02.mkv";
    await copyFile(movieDir+"/fixture.mkv",doubleFile,constants.COPYFILE_EXCL);
    await page.getByRole("button",{name:"Discover",exact:true}).click();
    await page.getByRole("button",{name:"Series",exact:true}).click();
    await page.getByRole("button",{name:"Details for Fixture Discovery Series",exact:true}).click();
    await page.getByRole("button",{name:"Monitor series"}).click();
    await page.getByRole("button",{name:"Select episodes",exact:true}).click();
    await choose(pack.getByLabel("Season",{exact:true}),"3");
    await pack.getByText("Double feature",{exact:true}).waitFor();
    await pack.getByRole("button",{name:"Select all"}).click();
    await pack.getByLabel("Search for one combined file").check();
    await pack.getByLabel("Hardlink completed videos into the library").check();
    await pack.getByRole("button",{name:"Preview combined file"}).click();
    await pack.getByText("Fixture.Discovery.Series.S03E01E02.1080p.WEB",{exact:true}).waitFor();
    await pack.getByRole("button",{name:"Start monitoring"}).click();
    const combinedRow=page.locator("article.monitor-row").filter({hasText:"S03E01–E02"});
    await combinedRow.getByText("Imported",{exact:true}).waitFor({timeout:45000});
    await combinedRow.getByRole("button",{name:"Inspect streams"}).click();
    await combinedRow.getByText(/Could not identify a single/).waitFor();
    await combinedRow.getByRole("button",{name:"Hide streams"}).click();
    await checkImport(doubleFile,"/tv/Fixture Discovery Series (2024) {tmdb-2000}/Season 03/Fixture Discovery Series (2024) {tmdb-2000} - S03E01-E02.mkv");
    console.log("PASS: one combined episode monitor imported one verified hardlink for both episodes");
    const imported="/tv/Fixture Discovery Series (2024) {tmdb-2000}/Season 03/Fixture Discovery Series (2024) {tmdb-2000} - S03E01-E02.mkv";
    const original=process.env.CASK_LIBRARY_DIR+imported;
    await rename(original,original+".test-backup");
    await page.getByRole("button",{name:"Check files",exact:true}).click();
    await combinedRow.getByText("File missing",{exact:true}).waitFor();
    await choose(page.getByRole("combobox",{name:"Monitor status"}),"missing");
    await combinedRow.waitFor();
    assert.equal(await page.locator("article.monitor-row").count(),1);
    await page.getByRole("button",{name:"Clear filters"}).click();
    await combinedRow.waitFor();
    await combinedRow.getByRole("button",{name:"Restore file"}).click();
    await combinedRow.getByRole("button",{name:"Confirm restore"}).click();
    await combinedRow.getByText("Imported",{exact:true}).waitFor({timeout:45000});
    await checkImport(doubleFile,imported);
    assert.equal(await readFile(original+".test-backup","utf8"),"fixture");
    await page.getByRole("button",{name:"Check files",exact:true}).click();
    await combinedRow.getByText("File identity verified at last check.").waitFor();
    await scheduleButton.click();
    await scheduleDialog.locator("summary").filter({hasText:"Check history"}).click();
    const runs=scheduleDialog.locator(".check-history li");
    await runs.first().getByText(/0 missing/).waitFor();
    await runs.nth(1).getByText(/1 missing/).waitFor();
    await scheduleDialog.press("Escape");
    await scheduleDialog.waitFor({state:"detached"});
    console.log("PASS: missing combined import restored from the same transfer and reverified");
    const complete=process.env.CASK_DOWNLOAD_DIR+"/../usenet/complete/job";
    await mkdir(complete+"/unpacked",{recursive:true});
    const ext=nzbClip?".webm":".mkv";
    const source=complete+"/unpacked/Fixture.Already.Available.2024.1080p.WEB"+ext;
    await copyFile(nzbClip||movieDir+"/fixture.mkv",source,constants.COPYFILE_EXCL);
    await copyFile(movieDir+"/fixture.mkv",complete+"/sample.mkv",constants.COPYFILE_EXCL);
    await page.getByRole("button",{name:"Settings",exact:true}).click();
    await page.getByRole("button",{name:/^Sources & clients External/}).click();
    for(const [kind,action,label,endpoint,key] of [
      ["newznab","Add search source","NZB source","/newznab/api","fixture-indexer-key"],
      ["sabnzbd","Add download client","SAB client","/sabnzbd","fixture-sab-key"],
    ]){
      await page.getByRole("button",{name:action,exact:true}).click();
      await choose(page.getByLabel("Type",{exact:true}),kind);
      await page.getByLabel("Name",{exact:true}).fill(label);
      await page.getByLabel("Endpoint URL").fill((process.env.CASK_FIXTURE_BASE??"http://arr-fixture:7878")+endpoint);
      await page.getByLabel("API key",{exact:true}).fill(key);
      if(kind==="sabnzbd"){
        const grant=page.getByLabel("Allow new downloads");
        assert.equal(await grant.isChecked(),false);
        await grant.check();
      }
      await page.getByRole("button",{name:"Save connection",exact:true}).click();
      await page.getByRole("heading",{name:label,exact:true}).waitFor();
    }
    await page.getByRole("button",{name:"Discover",exact:true}).click();
    await page.getByRole("button",{name:"Details for Fixture Already Available"}).click();
    await page.getByRole("button",{name:"Monitor movie"}).click();
    const nzb=page.getByRole("dialog");
    await choose(nzb.getByLabel("Start searching",{exact:true}),"digital");
    await nzb.getByText(/No date announced/).waitFor();
    await choose(nzb.getByLabel("Start searching",{exact:true}),"");
    await choose(nzb.getByLabel("Search source"),{label:"NZB source"});
    await choose(nzb.getByLabel("Download client"),{label:"SAB client"});
    assert.equal(await nzb.getByLabel("Min seeders").count(),0);
    await nzb.getByLabel("Hardlink completed videos into the library").check();
    await nzb.getByRole("button",{name:"Preview library names"}).click();
    await nzb.getByText("Fixture Already Available (2024) {tmdb-1002}.mkv",{exact:true}).waitFor();
    await nzb.getByRole("button",{name:"Hide library names"}).click();
    await nzb.getByLabel(/Automatically upgrade/).check();
    assert.ok(await nzb.getByRole("button",{name:"Start monitoring"}).isDisabled());
    await choose(nzb.getByRole("combobox",{name:"Fallback",exact:true}),"720p");
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),"upgrade controls fit mobile");
    await nzb.getByRole("button",{name:"Preview releases"}).click();
    await nzb.getByText("Top match",{exact:true}).waitFor();
    await nzb.getByRole("button",{name:"Start monitoring"}).click();
    const nzbRow=page.locator("article.monitor-row").filter({hasText:"Fixture Already Available"});
    try {
      await nzbRow.getByText(nzbClip?"Imported":"Import failed",{exact:true}).waitFor({timeout:45000});
    } catch(error) {
      console.error("NZB fixture monitor",await nzbRow.allInnerTexts());
      throw error;
    }
    const target="/movies/Fixture Already Available (2024) {tmdb-1002}/Fixture Already Available (2024) {tmdb-1002}"+ext;
    if(nzbClip){
      await page.getByText(/Imported 1080p .*Target reached/).waitFor();
      await checkImport(source,target,await readFile(nzbClip));
      console.log("PASS: Newznab and opt-in SABnzbd through completion and verified shared import");
    }else{
      await nzbRow.getByText(/Could not verify the downloaded video/).waitFor();
      await assert.rejects(stat(process.env.CASK_LIBRARY_DIR+target),{code:"ENOENT"});
      assert.equal(await readFile(source,"utf8"),"fixture");
      console.log("PASS: rejected the non-video SABnzbd fixture as an upgrade baseline");
    }
    assert.equal(await readFile(complete+"/sample.mkv","utf8"),"fixture");
  } else {
    await page.setViewportSize({width:360,height:740});
    await page.getByRole("button",{name:"Discover",exact:true}).click();
    await page.getByRole("button",{name:"Details for Fixture Already Available"}).click();
    await page.getByRole("button",{name:"Monitor movie"}).click();
    const movie=page.getByRole("dialog");
    await choose(movie.getByLabel("Start searching",{exact:true}),"digital");
    await movie.getByText(/No date announced/).waitFor();
    await movie.getByRole("button",{name:"Start monitoring"}).click();
    const row=page.locator("article.monitor-row").filter({hasText:"Fixture Already Available"});
    await row.getByRole("button",{name:"Pause",exact:true}).click();
    await row.getByRole("button",{name:"Resume",exact:true}).waitFor();
    await bulkButton.click();
    await choose(page.getByRole("combobox",{name:"Bulk action"}),"refresh_movies");
    await row.getByRole("checkbox").check();
    await page.getByRole("button",{name:"Review (1)",exact:true}).click();
    const review=page.getByRole("dialog",{name:"Refresh movie metadata (1)"});
    await review.getByText(/Digital.*Paused/).waitFor();
    assert.ok(await review.evaluate(el=>el.scrollWidth<=el.clientWidth),"movie review fits mobile");
    await review.getByRole("button",{name:"Refresh movie metadata",exact:true}).click();
    await page.getByText("0 updated · 1 unchanged",{exact:true}).waitFor();
    await row.getByRole("button",{name:"Resume",exact:true}).waitFor();
    console.log("PASS: regional movie metadata refresh preserves a paused monitor on mobile");
    for(const frequency of ["weekly","manual"]){
      await bulkButton.click();
      await choose(page.getByRole("combobox",{name:"Bulk action"}),"schedule_metadata");
      await row.getByRole("checkbox").check();
      await page.getByRole("button",{name:"Review (1)",exact:true}).click();
      const schedule=page.getByRole("dialog",{name:"Schedule metadata refresh (1)"});
      await choose(schedule.getByLabel("Metadata refresh",{exact:true}),frequency);
      assert.ok(await schedule.evaluate(el=>el.scrollWidth<=el.clientWidth),"metadata schedule fits on mobile");
      await schedule.getByRole("button",{name:"Save schedule (1)",exact:true}).click();
      await schedule.waitFor({state:"detached"});
      await row.getByText(/Metadata · weekly/).waitFor({state:frequency==="weekly"?"visible":"hidden"});
      await row.getByRole("button",{name:"Resume",exact:true}).waitFor();
    }
    console.log("PASS: enable and remove scheduled movie refreshes without resuming on mobile");
  }
  await page.setViewportSize({width:360,height:740});
  await page.getByRole("button",{name:"Discover",exact:true}).click();
  await page.getByRole("button",{name:"Details for Fixture Discovery Movie",exact:true}).click();
  await page.getByRole("button",{name:"Fixture Collection"}).click();
  const collection=page.getByRole("dialog",{name:"Fixture Collection"});
  await collection.getByText("Requested",{exact:true}).or(collection.getByText("Approved",{exact:true})).waitFor();
  assert.ok(await collection.getByLabel("Fixture Prequel").isChecked());
  assert.ok(!(await collection.getByLabel("Fixture Future").isChecked()));
  await collection.getByRole("button",{name:"Clear selection"}).click();
  await collection.getByRole("button",{name:"Select released"}).click();
  if(household){
    await collection.getByText("Request subtitles (optional)").click();
    await choose(collection.getByLabel("Language profile"),"Foreign dialogue");
  }
  assert.ok(await collection.evaluate(el=>el.scrollWidth<=el.clientWidth));
  const created=page.waitForResponse(r=>r.url().endsWith("/requests/collections/77")&&r.request().method()==="POST");
  await collection.getByRole("button",{name:"Request 2 movies"}).click();
  const films=(await (await created).json()).created;
  assert.equal(films.length,2);
  if(household)for(const film of films)
    assert.deepEqual(film.subtitle_requirements,[{language:"pt-br",kind:"forced"}]);
  await collection.waitFor({state:"detached"});
  await page.getByText("2 movies requested.",{exact:false}).waitFor();
  const beforeSearch=issued;
  const seriesTitle="Fixture Delegated Series";
  const searchResponse=page.waitForResponse(r=>{
    const u=new URL(r.url());
    return u.pathname==="/api/v1/discovery/search"&&u.searchParams.get("query")===seriesTitle;
  });
  await page.getByLabel("Find movies and series").fill(seriesTitle);
  const result=await searchResponse;
  assert.equal(result.status(),200,"series lookup after collection request");
  assert.ok((await result.json()).items.some(v=>v.tmdbId===2002&&v.kind==="series"));
  await page.getByRole("button",{name:"Details for "+seriesTitle,exact:true}).click();
  await page.getByRole("button",{name:"Monitor series",exact:true}).click();
  const entire=page.getByRole("dialog");
  await entire.getByRole("button",{name:"Entire series",pressed:true}).waitFor();
  if(shared) await choose(entire.getByRole("combobox",{name:"Start at season"}),"2");
  const identified=shared?/1 episodes? identified/:/2 episodes identified/;
  if(shared){
    await entire.getByLabel("Hardlink completed videos into the library").check();
    const preferPacks=entire.getByLabel("Prefer season packs",{exact:true});
    assert.equal(await preferPacks.isChecked(),false);
    await preferPacks.check();
    const episodeUpgrades=entire.getByLabel("Automatically upgrade each episode’s imports");
    assert.equal(await episodeUpgrades.isChecked(),false);
    await episodeUpgrades.check();
    assert.ok(await preferPacks.isChecked());
    assert.equal(await entire.getByLabel(/Try up to two other releases/).count(),0);
    await preferPacks.uncheck();
    assert.ok(await episodeUpgrades.isChecked());
    await entire.getByLabel(/Try up to two other releases/).check();
    await choose(entire.getByRole("combobox",{name:"Fallback",exact:true}),"720p");
  }
  await entire.getByLabel("Indexer title",{exact:true}).fill("Regional series");
  await entire.getByLabel("Set broadcast time").check();
  await entire.getByLabel("Air time",{exact:true}).fill("20:30");
  await choose(entire.getByRole("combobox",{name:"Broadcast time zone"}),"America/Denver");
  assert.equal(await entire.getByLabel("Prefer season packs").count(),0);
  assert.ok(await entire.evaluate(el=>el.scrollWidth<=el.clientWidth));
  await entire.getByRole("button",{name:"Start monitoring"}).click();
  await page.getByText(identified).waitFor({timeout:30000});
  if(shared){
    await page.locator(".follow-row").getByText(/Season 2 onward/).waitFor();
    console.log("PASS: series subscription starts at the selected regular season");
  }
  await page.getByText("Broadcast time · 20:30 America/Denver",{exact:true}).waitFor();
  await page.locator(".follow-row").getByText("Indexer title · Regional series",{exact:true}).waitFor();
  await page.locator("article.monitor-row").getByText("Indexer title · Regional series",{exact:true}).first().waitFor();
  await page.locator("article.monitor-row").filter({hasText:"20:30 America/Denver"}).first().waitFor();
  if(shared){
    await page.getByText(/Auto-upgrade to .*Retry failed downloads/).waitFor();
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),"subscription settings fit on mobile");
  }
  const followRow=page.locator(".follow-row").filter({hasText:"Regional series"});
  await followRow.getByRole("button",{name:"Pause discovery"}).click();
  await followRow.getByText(/Discovery paused/).waitFor();
  assert.equal(await followRow.getByRole("button",{name:"Check now"}).count(),0);
  assert.ok(await followRow.evaluate(el=>el.scrollWidth<=el.clientWidth));
  await followRow.getByRole("button",{name:"Resume discovery"}).click();
  await followRow.getByRole("button",{name:"Check now"}).click({timeout:30000});
  await followRow.getByRole("button",{name:"Pause discovery"}).waitFor();
  await page.locator("article.monitor-row").getByText("Indexer title · Regional series",{exact:true}).first().waitFor();
  console.log("PASS: pause, resume and queue subscription checks without losing episode monitors");
  await page.getByRole("button",{name:"Stop following"}).click();
  await page.getByText(identified).waitFor({state:"detached"});
  assert.equal(limited,0,"interactive use should not hit the token rate limit");
  assert.ok(issued-beforeSearch<6,"requests in one short interaction should share an access token");
  console.log("PASS: mobile collection selection and monitoring a whole series");
  if(shared)await matchTitles(page);
  if(nzbClip)await approvedNZB(page,base,nzbClip,checkImport);
  if(clip){
    assert.equal(clip.length,Number(process.env.CASK_FIXTURE_AUTO_BYTES));
    await checkImport(movieDir+"/automatic.webm","/Movies/Fixture Automatic Movie (2024) {tmdb-1003}/Fixture Automatic Movie [2024].webm",clip);
  }
  if(clip||nzbClip){
    const title=nzbClip?"Fixture Already Available":"Fixture Automatic Movie";
    const button=name=>viewer.getByRole("button",{name,exact:true});
    if(household){
      const tracks=p=>p.getByRole("region",{name:"Requested subtitles"});
      await page.getByRole("button",{name:"Requests",exact:true}).click();
      await automatic.getByRole("button",{name:"Playback",exact:true}).click();
      await tracks(page).getByText(/Available .*French .*Full dialogue/).waitFor();
      await tracks(page).getByText(/Missing .*English .*SDH or CC/).waitFor();
      await page.getByRole("button",{name:"Manage subtitles"}).click();
      await page.getByLabel("Choose a subtitle file").setInputFiles({
        name:"Movie.en.sdh.srt",mimeType:"text/plain",
        buffer:Buffer.from("1\n00:00:00,000 --> 00:00:12,000\n[Door opens]"),
      });
      await page.getByRole("button",{name:"Import subtitle",exact:true}).click();
      await page.getByText("Subtitle added.").waitFor();
      await page.getByRole("button",{name:"Done",exact:true}).click();
      await tracks(page).getByText(/Available .*English .*SDH or CC/).waitFor();
      await page.getByRole("button",{name:"Close playback options"}).click();
      await viewer.bringToFront();
      await movieRow(viewer).getByRole("button",{name:"Playback",exact:true}).click();
      await viewer.getByRole("dialog",{name:"Request playback"}).waitFor();
      await tracks(viewer).getByText(/Available .*English .*SDH or CC/).waitFor();
      await tracks(viewer).getByText(/Available .*French .*Full dialogue/).waitFor();
      assert.equal(await button("Manage subtitles").count(),0);
    }else{
      await viewer.reload();
      await button("Library").click();
      await button(title).click();
    }
    await Promise.all([
      viewer.waitForResponse(r=>new URL(r.url()).pathname.endsWith("/stream")&&r.status()===206),
      button("Watch in Cask").click(),
    ]);
    const film=viewer.getByRole("dialog",{name:"Playing "+title}).locator("video");
    await film.waitFor();
    await viewer.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
    await film.locator("track").first().waitFor({state:"attached"});
    await film.evaluate(v=>{
      const french=Array.from(v.textTracks).find(t=>t.language==="fra");
      if(!french)throw new Error("Missing embedded French captions");
      french.mode="showing";
    });
    await viewer.waitForFunction(()=>Array.from(document.querySelector("video")?.textTracks??[])
      .some(t=>t.language==="fra"&&t.activeCues?.[0]?.text==="Bonjour"));
    if(household){
      await film.evaluate(v=>{Array.from(v.textTracks).find(t=>t.language==="en").mode="showing";});
      await viewer.waitForFunction(()=>Array.from(document.querySelector("video")?.textTracks??[])
        .some(t=>t.language==="en"&&t.activeCues?.[0]?.text==="[Door opens]"));
      console.log("PASS: requested tracks checked, missing SDH imported by owner and played by member");
    }
    await film.evaluate(v=>{v.currentTime=6;});
    await viewer.waitForFunction(()=>document.querySelector("video")?.currentTime>6);
    await button("Close player").click();
    await button(household?"Close playback options":"Close details").click();
    if(household)await button("Library").click();
    const resume=viewer.getByRole("button",{name:new RegExp("Resume "+title+" Movie at 0:0[6-9]")});
    await resume.waitFor();
    await viewer.reload();
    await resume.click();
    await film.waitFor();
    await viewer.waitForFunction(()=>{
      const v=document.querySelector("video");
      return v?.videoWidth>0&&!v.paused&&v.currentTime>5.8;
    },null,{timeout:4000});
    await button("Close player").click();
    if(household){
      await page.getByRole("button",{name:"Library",exact:true}).click();
      await page.getByRole("button",{name:title,exact:true}).click();
      await page.getByRole("button",{name:"Watch in Cask",exact:true}).waitFor();
      assert.equal(await page.getByRole("button",{name:/^Resume/}).count(),0);
      console.log("PASS: member watch progress does not appear for the owner");
      const {token}=await (await page.request.get(base+"/api/auth/token")).json();
      const response=await page.request.get(base+"/api/v1/notifications",{headers:{Authorization:"Bearer "+token}});
      assert.equal(response.status(),200);
      const deliveries=(await response.json()).deliveries.filter(d=>d.title===title);
      assert.deepEqual(deliveries.map(d=>d.event_type).sort(),["request.approved","request.imported","request.submitted"]);
      assert.equal(new Set(deliveries.map(d=>d.event_id)).size,3);
      assert.ok(deliveries.every(d=>d.status==="delivered"&&d.attempts===1));
      console.log("PASS: one fixture delivery each for submission, approval and completed movie import");
      await testRequestPlaybackScope(viewer.context(),base);
    }
    console.log("PASS: "+(nzbClip?"monitored NZB hardlink":"approved torrent copy")+", local playback, embedded captions and resume after reload");
  }
  if(packClip){
    await page.goto(base+"/#library");
    await page.reload();
    const button=name=>page.getByRole("button",{name,exact:true});
    const title="Fixture Discovery Series";
    const player=page.getByRole("dialog",{name:"Playing "+title});
    async function finishFirstEpisode(action){
      await button(title).click();
      await choose(page.getByLabel("Episode to play"),{label:/S02E01 .*WEBM/});
      await button(action).click();
      await player.getByText("S02E01",{exact:true}).waitFor();
      await page.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
      await player.locator("video").evaluate(v=>{v.currentTime=v.duration-0.5;});
      await button("Cancel").click();
      await button("Close player").click();
      await button("Close details").click();
    }
    await finishFirstEpisode("Watch in Cask");
    const next=button("Play next episode of "+title+" S02E02");
    await next.waitFor();
    await page.reload();
    await next.click();
    await player.getByText("S02E02",{exact:true}).waitFor();
    await page.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
    await player.locator("track").first().waitFor({state:"attached"});
    await player.locator("video").evaluate(v=>{Array.from(v.textTracks).find(t=>t.language==="fra").mode="showing";});
    await page.waitForFunction(()=>Array.from(document.querySelector("video")?.textTracks??[])
      .some(t=>t.language==="fra"&&t.activeCues?.[0]?.text==="Bonjour"));
    console.log("PASS: imported season pack plays in order across reload with second-episode captions");
    await player.locator("video").evaluate(v=>{v.currentTime=6;});
    await page.waitForFunction(()=>document.querySelector("video")?.currentTime>6);
    await button("Close player").click();
    await button("Close details").click();
    const resume=page.getByRole("button",{name:/Resume Fixture Discovery Series S02E02 at 0:0[6-9]/});
    await resume.waitFor();
    await finishFirstEpisode("Watch again");
    await page.reload();
    await resume.click();
    await player.getByText("S02E02",{exact:true}).waitFor();
    await page.waitForFunction(()=>document.querySelector("video")?.currentTime>5.8,null,{timeout:4000});
    await button("Close player").click();
    await button("Close details").click();
    console.log("PASS: rewatching episode one preserves episode two's resume position");
    await button("Subtitle queue").click();
    const queue=page.getByRole("dialog",{name:"Subtitle queue"});
    await choose(queue.getByLabel("Language 1"),"fr");
    await button("Scan library").click();
    await button("Rescan").waitFor();
    await queue.getByLabel("Filter subtitle queue").fill(title);
    await queue.getByRole("listitem").filter({hasText:"S02E01"}).first().waitFor();
    assert.equal(await queue.getByText(/S02E02/).count(),0);
    await queue.getByRole("button",{name:/Unavailable \(/}).click();
    assert.equal(await queue.getByText(/S02E0[12]/).count(),0);
    console.log("PASS: French subtitle requirement identifies only the missing track in the playable pair");
  }
}finally{await browser.close();}
