import {seedMatches,matchTitles} from "./library-matches.mjs";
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
  async function checkImport(source,relative){
    const target=process.env.CASK_LIBRARY_DIR+relative;
    assert.equal(await readFile(target,"utf8"),"fixture");
    assert.equal(await readFile(source,"utf8"),"fixture");
    const [a,b]=await Promise.all([stat(source),stat(target)]);
    assert.equal(a.dev===b.dev&&a.ino===b.ino,shared,"expected configured import method");
  }
  const mapped=useQbit&&process.env.CASK_SMOKE_IMPORT==="true";
  const downloads=mapped?process.env.CASK_DOWNLOAD_DIR+"/clients/qbit":process.env.CASK_DOWNLOAD_DIR;
  if(shared)await seedMatches();
  const movieDir=downloads+"/movies";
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
  await page.getByLabel("Name",{exact:true}).fill("Movie source");
  await page.getByLabel("Endpoint URL").fill((process.env.CASK_FIXTURE_BASE??"http://arr-fixture:7878")+"/torznab/api");
  await page.getByLabel("API key",{exact:true}).fill("fixture-indexer-key");
  const proxied=!!process.env.CASK_TMDB_READ_TOKEN;
  assert.equal(await page.getByLabel("Connection method").getAttribute("data-value"),"direct");
  if(proxied){
    await choose(page.getByLabel("Connection method"),"proxy");
    await page.getByLabel("FlareSolverr URL",{exact:true}).fill((process.env.CASK_FIXTURE_BASE??"http://arr-fixture:7878")+"/browser");
    await page.getByText("Movie and TV categories",{exact:true}).click();
    await page.getByLabel("Movie category").fill("2000");
    await page.getByLabel("TV category").fill("5000");
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),"source options fit mobile");
    if(process.env.CASK_BROWSER_SCREENSHOT)await page.screenshot({path:process.env.CASK_BROWSER_SCREENSHOT+"-source.png",fullPage:true});
  }
  await page.getByRole("button",{name:"Save connection",exact:true}).click();
  await page.getByRole("heading",{name:"Movie source",exact:true}).waitFor();
  if(proxied){
    const card=page.locator("article",{has:page.getByRole("heading",{name:"Movie source",exact:true})});
    await card.getByRole("button",{name:"Test connection",exact:true}).click();
    await card.getByText(/Capabilities reached through FlareSolverr/).waitFor();
    await card.getByRole("button",{name:"Edit",exact:true}).click();
    assert.equal(await page.getByLabel("API key",{exact:true}).inputValue(),"");
    assert.equal(await page.getByLabel("TV category").inputValue(),"5000");
    assert.ok(await page.locator("datalist option").count()>0);
    await choose(page.getByLabel("Connection method"),"direct");
    assert.ok(await page.getByLabel("API key",{exact:true}).evaluate(input=>input.required));
    await page.getByRole("button",{name:"Cancel",exact:true}).click();
    console.log("PASS: FlareSolverr setup, feed probe, category persistence and credential boundaries");
  }
  await page.getByRole("button",{name:"Finish later",exact:true}).click();
  await page.getByRole("heading",{name:"Discover",exact:true}).waitFor();
  assert.ok(await page.getByRole("button",{name:"Activity",exact:true}).isVisible());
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
  await page.getByLabel("Find movies and series").fill("Film");
  assert.ok(await fits(),"The clear-search action fits a narrow screen");
  await page.getByRole("button",{name:"Clear search",exact:true}).click();
  await page.setViewportSize({width:390,height:844});
  const movie=page.locator("article",{has:page.getByRole("heading",{name:"Fixture Second Movie",exact:true})});
  await movie.getByRole("button",{name:"Request",exact:true}).click();
  await page.getByRole("dialog").getByRole("button",{name:"Request movie",exact:true}).click();
  await page.getByRole("dialog").waitFor({state:"detached"});
  await page.getByRole("button",{name:"View requests",exact:true}).click();
  const request=page.locator("article",{has:page.getByRole("heading",{name:"Fixture Second Movie",exact:true})});
  await request.getByText("Requested by you",{exact:true}).waitFor();
  await page.getByText("1 request",{exact:true}).waitFor();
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
    await page.getByRole("dialog").getByRole("button",{name:"Queue import"}).click();
    await request.getByText("Imported",{exact:true}).waitFor();
    const relative=(shared?"/movies/":"/Movies/")+"Fixture Second Movie (2026) {tmdb-1001}/Fixture Second Movie (2026) {tmdb-1001}.mkv";
    await checkImport(movieDir+"/fixture.mkv",relative);
  }else assert.equal(await request.getByRole("button",{name:"Import movie"}).count(),0);
  await page.getByRole("button",{name:"Settings",exact:true}).click();
  await page.getByRole("button",{name:/^Automation Fulfillment/}).click();
  await page.getByRole("button",{name:"Check storage",exact:true}).click();
  if(shared){
    const reserve=page.getByLabel("Free space reserve (GiB)");
    await reserve.fill("12");
    await page.getByRole("button",{name:"Save reserve"}).click();
    await page.getByText("Reserve saved",{exact:true}).waitFor();
    await reserve.fill("0");
    await page.getByRole("button",{name:"Save reserve"}).click();
    await page.getByText("Reserve disabled",{exact:true}).waitFor();
    console.log("PASS: administrator enables and clears the storage reserve");
    for(const name of ["Downloads","Library","Hardlinks","Atomic swaps","Cleanup"])
      await page.locator(".storage-result").filter({hasText:name+" · Passed"}).waitFor();
  }else{
    await page.getByText(/Set the completed download path or use/).waitFor();
  }
  const profile=page.getByRole("combobox",{name:"Quality profile",exact:true});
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
  await page.getByLabel("Points",{exact:true}).fill("15");
  await page.getByRole("button",{name:"Save profile",exact:true}).click();
  await page.getByLabel("Profile name").fill("Living room");
  await page.getByRole("button",{name:"Save",exact:true}).click();
  await page.getByText(/Profile saved/).waitFor();
  assert.equal(await profile.getAttribute("data-value"),"Living room");
  await page.getByLabel("Test movie title").fill("Fixture Automatic");
  await page.getByRole("button",{name:/Fixture Automatic Movie 2024/}).click();
  await page.getByText("Top match",{exact:true}).waitFor();
  await page.getByText("1080p fallback",{exact:true}).waitFor();
  await page.getByText("WEB +35",{exact:true}).waitFor();
  await page.locator("summary").filter({hasText:"Release labels"}).click();
  await page.getByLabel("Language",{exact:true}).fill("French, FRA");
  await page.getByText("Required language label missing",{exact:true}).waitFor();
  await page.getByLabel("Language",{exact:true}).fill("");
  await page.locator("summary").filter({hasText:"Release labels"}).click();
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
  await page.getByLabel("Min seeders").fill("99");
  await page.getByText(/No matching release/).waitFor();
  await page.getByText("Too few or unknown seeders",{exact:true}).waitFor();
  await page.getByLabel("Min seeders").fill("8");
  await page.getByText("Top match",{exact:true}).waitFor();
  await page.getByRole("button",{name:"Update",exact:true}).click();
  await page.getByRole("button",{name:"Confirm update",exact:true}).click();
  await page.getByText(/Profile saved/).waitFor();
  if(process.env.CASK_SMOKE_IMPORT==="true")await page.getByLabel(operation+" completed movies to the library").check();
  await page.getByRole("button",{name:"Enable automatic downloads"}).click();
  await page.getByRole("button",{name:"Confirm",exact:true}).click();
  await page.getByText("Automatic downloads enabled for new movie approvals.",{exact:true}).waitFor();
  await page.getByRole("button",{name:"Discover",exact:true}).click();
  const automatic=page.locator("article",{has:page.getByRole("heading",{name:"Fixture Automatic Movie",exact:true})});
  await automatic.getByRole("button",{name:"Request",exact:true}).click();
  await page.getByRole("dialog").getByRole("button",{name:"Request movie",exact:true}).click();
  await page.getByRole("dialog").waitFor({state:"detached"});
  await page.getByRole("button",{name:"View requests",exact:true}).click();
  await automatic.getByRole("button",{name:"Approve",exact:true}).click();
  await automatic.getByText(process.env.CASK_SMOKE_IMPORT==="true"?"Imported":"Submitted",{exact:true}).waitFor();
  await page.getByRole("button",{name:"Discover",exact:true}).click();
  const waiting=page.locator("article",{has:page.getByRole("heading",{name:"Fixture Discovery Movie",exact:true})});
  await waiting.getByRole("button",{name:"Request",exact:true}).click();
  await page.getByRole("dialog").getByRole("button",{name:"Request movie",exact:true}).click();
  await page.getByRole("dialog").waitFor({state:"detached"});
  await page.getByRole("button",{name:"View requests",exact:true}).click();
  await waiting.getByRole("button",{name:"Approve",exact:true}).click();
  await waiting.getByText(/^Next check/).waitFor();
  await waiting.getByRole("button",{name:"Stop search"}).click();
  await waiting.getByRole("button",{name:"Apply movie rule"}).click();
  await waiting.getByRole("button",{name:"Stop search"}).waitFor();
  await page.getByRole("button",{name:"Discover",exact:true}).click();
  await page.getByRole("button",{name:"Series",exact:true}).click();
  await page.getByRole("button",{name:"Details for Fixture Discovery Series",exact:true}).click();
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
  assert.equal(await monitors.getByLabel("Minimum upgrade gain").inputValue(),"10");
  assert.equal(await page.getByLabel("Min seeders").inputValue(),"8");
  assert.equal(await page.getByRole("combobox",{name:"Fallback",exact:true}).getAttribute("data-value"),"1080p");
  if(process.env.CASK_SMOKE_IMPORT==="true") assert.equal(await monitors.getByLabel(operation+" completed videos into the library").isChecked(),false);
  if(process.env.CASK_BROWSER_SCREENSHOT)await page.screenshot({animations:"disabled",path:process.env.CASK_BROWSER_SCREENSHOT+"-profile.png"});
  await page.getByRole("button",{name:"Delete profile"}).click();
  await page.getByRole("button",{name:"Confirm deletion"}).click();
  await page.getByText(/Profile deleted/).waitFor();
  assert.equal(await page.getByRole("combobox",{name:"Fallback",exact:true}).getAttribute("data-value"),"1080p");
  console.log("PASS: profile creation, fallback preview, update, episode reuse, copy isolation and deletion");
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
  if(process.env.CASK_SMOKE_IMPORT==="true"){
    await copyFile(movieDir+"/fixture.mkv",seriesDir+"/fixture.S01E01.mkv",constants.COPYFILE_EXCL);
    await monitors.getByLabel(operation+" completed videos into the library").check();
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
  await monitors.getByRole("button",{name:"Start monitoring"}).click();
  await page.getByRole("heading",{name:"Wanted",exact:true}).waitFor();
  await page.getByText("Following 1 season",{exact:true}).click();
  const applyHD=async()=>{
    const modal=page.getByRole("dialog");
    await choose(modal.getByLabel("Saved quality profile"),"HD episodes");
    await modal.getByRole("button",{name:"Apply profile",exact:true}).click();
    await modal.waitFor({state:"detached"});
  };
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
  await edit.getByRole("button",{name:"Save monitor"}).click();
  await edit.waitFor({state:"detached"});
  await future.getByText("Settings saved. Monitoring is paused.").waitFor();
  await future.getByRole("button",{name:"Edit",exact:true}).click();
  await edit.getByLabel("Video codec").waitFor();
  assert.equal(await edit.getByLabel("Video codec").getAttribute("data-value"),"h265");
  await edit.getByRole("button",{name:"Close monitor"}).click();
  console.log("PASS: editing one future episode retains paused state, connections and codec");
  await page.getByRole("button",{name:"Bulk actions",exact:true}).click();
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
    const relative=(shared?"/tv/":"/TV/")+"Fixture Discovery Series (2024) {tmdb-2000}/Season 01/Fixture Discovery Series (2024) {tmdb-2000} - S01E01.mkv";
    await checkImport(seriesDir+"/fixture.S01E01.mkv",relative);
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
  await feeds.locator("summary").click({timeout:45000});
  await feeds.getByText("Movie source · Movies",{exact:true}).waitFor();
  await feeds.getByText("1 new · 1 search triggered",{exact:true}).waitFor();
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
  await choose(scheduleDialog.getByLabel("Day",{exact:true}),"2");
  await choose(scheduleDialog.getByLabel("Hour (UTC)"),"7");
  await scheduleDialog.getByRole("button",{name:"Save schedule"}).click();
  await page.getByText(/Next file check/).waitFor();
  await scheduleButton.click();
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
  console.log("PASS: weekly checks persisted, manual mode restored, bulk actions skipped ineligible episodes");
  console.log("PASS: episode code, combined media and status filters, reset and counts");
  console.log("PASS: standalone episode selection, pause/resume, scheduled future episode and aired episode transfer");
  console.log("PASS: automatic approval workflow, ranking preview and mobile movie settings");
  console.log("PASS: Torznab and "+clientKind+" submission, new owner, metadata provisioning, mobile, skip and resume, standalone request approval");
  if(shared){
    for(const n of [1,2,3])await copyFile(movieDir+"/fixture.mkv",seriesDir+"/fixture.S02E0"+n+".mkv",constants.COPYFILE_EXCL);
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
    for(const n of [1,2]){
      await page.locator("article.monitor-row").filter({hasText:"S02E0"+n}).getByText("Imported",{exact:true}).waitFor({timeout:45000});
      await checkImport(seriesDir+"/fixture.S02E0"+n+".mkv","/tv/Fixture Discovery Series (2024) {tmdb-2000}/Season 02/Fixture Discovery Series (2024) {tmdb-2000} - S02E0"+n+".mkv");
    }
    assert.equal(await page.locator("article.monitor-row").filter({hasText:"S02E03"}).count(),0);
    await assert.rejects(stat(process.env.CASK_LIBRARY_DIR+"/tv/Fixture Discovery Series (2024) {tmdb-2000}/Season 02/Fixture Discovery Series (2024) {tmdb-2000} - S02E03.mkv"),{code:"ENOENT"});
    assert.equal(await readFile(seriesDir+"/fixture.S02E03.mkv","utf8"),"fixture");
    console.log("PASS: imported two selected episodes from one pack and preserved the third");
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
    console.log("PASS: missing combined import restored from the same transfer and reverified");
    const complete=process.env.CASK_DOWNLOAD_DIR+"/../usenet/complete/job";
    await mkdir(complete,{recursive:true});
    await copyFile(movieDir+"/fixture.mkv",complete+"/fixture.mkv",constants.COPYFILE_EXCL);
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
    await choose(nzb.getByLabel("Search source"),{label:"NZB source"});
    await choose(nzb.getByLabel("Download client"),{label:"SAB client"});
    assert.equal(await nzb.getByLabel("Min seeders").count(),0);
    await nzb.getByLabel("Hardlink completed videos into the library").check();
    await nzb.getByLabel(/Automatically upgrade/).check();
    assert.ok(await nzb.getByRole("button",{name:"Start monitoring"}).isDisabled());
    await choose(nzb.getByRole("combobox",{name:"Fallback",exact:true}),"720p");
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),"upgrade controls fit mobile");
    await nzb.getByRole("button",{name:"Preview releases"}).click();
    await nzb.getByText("Top match",{exact:true}).waitFor();
    await nzb.getByRole("button",{name:"Start monitoring"}).click();
    await page.locator("article.monitor-row").filter({hasText:"Fixture Already Available"}).getByText("Imported",{exact:true}).waitFor({timeout:45000});
    await page.getByText(/Imported 1080p .*Target reached/).waitFor();
    await checkImport(complete+"/fixture.mkv","/movies/Fixture Already Available (2024) {tmdb-1002}/Fixture Already Available (2024) {tmdb-1002}.mkv");
    console.log("PASS: Newznab and opt-in SABnzbd through completion and shared import");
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
  assert.ok(await collection.evaluate(el=>el.scrollWidth<=el.clientWidth));
  const created=page.waitForResponse(r=>r.url().endsWith("/requests/collections/77")&&r.request().method()==="POST");
  await collection.getByRole("button",{name:"Request 2 movies"}).click();
  assert.equal((await (await created).json()).created.length,2);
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
  if(shared){
    await entire.getByLabel("Hardlink completed videos into the library").check();
    await entire.getByLabel("Automatically upgrade each episode’s imports").check();
    await entire.getByLabel(/Try up to two other releases/).check();
    await choose(entire.getByRole("combobox",{name:"Fallback",exact:true}),"720p");
  }
  assert.ok(await entire.evaluate(el=>el.scrollWidth<=el.clientWidth));
  await entire.getByRole("button",{name:"Start monitoring"}).click();
  await page.getByText(/2 episodes identified/).waitFor({timeout:30000});
  if(shared){
    await page.getByText(/Auto-upgrade to .*Retry failed downloads/).waitFor();
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),"subscription settings fit on mobile");
  }
  await page.getByRole("button",{name:"Stop following"}).click();
  await page.getByText(/2 episodes identified/).waitFor({state:"detached"});
  assert.equal(limited,0,"interactive use should not hit the token rate limit");
  assert.ok(issued-beforeSearch<6,"requests in one short interaction should share an access token");
  console.log("PASS: mobile collection selection and monitoring a whole series");
  if(shared)await matchTitles(page);
}finally{await browser.close();}
