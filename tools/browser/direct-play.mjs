import { choose } from "./select.mjs";
import assert from "node:assert/strict";

export async function testDirectPlay(page) {
  const button = (name) => page.getByRole("button", { name, exact: true });
  const player = page.getByRole("dialog", { name: "Playing Playback Test" });
  const film = player.locator("video");
  const playback = [];
  page.on("response", (r) => {
    if (new URL(r.url()).pathname.endsWith("/stream"))
      playback.push(r.status());
  });
  async function running(after) {
    await film.waitFor();
    await page.waitForFunction(
      (start) => {
        const v = document.querySelector("video");
        return !!v?.videoWidth && !v.paused && v.currentTime > start;
      },
      after,
      { timeout: 12000 },
    );
    assert.ok(await film.evaluate((v) => v.playsInline));
    assert.ok(
      await player.evaluate(
        (el) =>
          el.scrollWidth <= el.clientWidth + 1 &&
          el.scrollHeight <= el.clientHeight + 1,
      ),
    );
  }
  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  await button("Library").click();
  await page.setViewportSize({width:320,height:660});
  await button("Subtitle queue").click();
  const queue = page.getByRole("dialog",{name:"Subtitle queue"});
  await button("Scan library").click();
  await button("Rescan").waitFor();
  await queue.getByText(/Playback Test · 2025 · S02E01/).first().waitFor();
  await button("Add requirement").click();
  await choose(queue.getByLabel("Language 2"),"fr");
  await queue.locator("summary").filter({hasText:"Save profile"}).click();
  await queue.getByLabel("Profile name",{exact:true}).fill("Family");
  await button("Save").click();
  await button("Close subtitle queue").click();
  await button("Subtitle queue").click();
  await choose(queue.getByLabel("Language profile"),"Family");
  assert.equal(await queue.getByLabel("Language 2").getAttribute("data-value"),"fr");
  await button("Scan library").click();
  await button("Rescan").waitFor();
  await queue.getByLabel("Filter subtitle queue").fill("Playback Test");
  assert.ok(await queue.evaluate(el=>el.scrollWidth<=el.clientWidth));
  const target = queue.getByRole("listitem").filter({hasText:"S02E01"}).first();
  await target.getByText("Find subtitles").click();
  await target.getByText(/CASK_OPENSUBTITLES_API_KEY/).waitFor();
  await target.getByRole("button",{name:"Manage"}).click();
  await page.getByRole("dialog",{name:"Subtitles",exact:true}).waitFor();
  await button("Done").click();
  await queue.locator("summary").filter({hasText:"Delete profile"}).click();
  await button("Delete Family").click();
  await queue.locator("summary").filter({hasText:"Shared profiles"}).click();
  await queue.getByLabel("Shared profile name").fill("Shared family");
  await button("Share current requirements").click();
  await button("Apply Shared family").waitFor();
  await button("Close subtitle queue").click();
  await button("Subtitle queue").click();
  await queue.locator("summary").filter({hasText:"Shared profiles"}).click();
  await button("Apply Shared family").click();
  assert.equal(await queue.getByLabel("Language 2").getAttribute("data-value"),"fr");
  assert.ok(await queue.evaluate(el=>el.scrollWidth<=el.clientWidth));
  await button("Remove Shared family").click();
  await button("Confirm removal").click();
  await queue.getByLabel("Shared profile name").waitFor();
  await button("Close subtitle queue").click();
  await testExactBatch(page);
  await button("Playback Test").click();
  assert.equal(await page.getByRole("dialog").getByRole("link", { name: /Watch on/ }).count(), 0);
  await page.setViewportSize({width:320,height:660});
  await button("Check subtitles").click();
  const coverage = page.getByRole("dialog", {name:"Subtitle coverage"});
  await coverage.getByText("2 missing · 1 covered").waitFor();
  const batch = coverage.getByLabel("Choose episode subtitles");
  const caption = name=>({name,mimeType:"text/plain",buffer:Buffer.from("1\n00:00:01,000 --> 00:00:09,000\nHello")});
  const reviewBatch = page.getByRole("dialog",{name:"Review episode subtitles"});
  await batch.setInputFiles(["S01E02.en.srt","Copy.1x02.en.srt","S01E01.en.srt","S02E01.fr.srt","S02E01.en.forced.srt"].map(caption));
  await reviewBatch.getByText("0 imported · 5 skipped").waitFor();
  assert.ok(await button("Import selected (0)").isDisabled());
  await button("Done").click();
  await batch.setInputFiles(["1x02.en.srt","S02E01.en.srt","S05E01.en.srt"].map(caption));
  assert.ok(await reviewBatch.evaluate(el=>el.scrollWidth<=el.clientWidth));
  const include = reviewBatch.getByLabel("Import S02E01.en.srt");
  await include.uncheck();
  await button("Import selected (1)").click();
  await reviewBatch.getByText("1 imported · 1 skipped").waitFor();
  await include.check();
  await button("Import selected (1)").click();
  await reviewBatch.getByText("2 imported · 1 skipped").waitFor();
  await button("Done").click();
  await coverage.getByText("0 missing · 3 covered").waitFor();
  await choose(coverage.getByLabel("Required track type"), "forced");
  for(const code of ["S01E02","S02E01"]){
    await coverage.getByRole("button",{name:new RegExp("Manage "+code)}).click();
    await button("Remove English · Cask").click();
    await button("Remove subtitle").click();
    await page.getByText("Subtitle removed.").waitFor();
    await button("Done").click();
  }
  await choose(coverage.getByLabel("Required track type"), "full");
  await coverage.getByText("2 missing · 1 covered").waitFor();
  const required = coverage.getByLabel("Required language");
  await choose(required, "fr");
  await coverage.getByText("1 missing · 2 covered").waitFor();
  assert.ok(await coverage.evaluate(el=>el.scrollWidth<=el.clientWidth));
  await coverage.getByRole("button",{name:/Manage S02E01/}).click();
  await page.getByLabel("Choose a subtitle file").setInputFiles({
    name:"Episode.fr.srt", mimeType:"text/plain",
    buffer:Buffer.from("1\n00:00:01,000 --> 00:00:09,000\nBonjour")
  });
  await button("Import subtitle").click();
  await page.getByText("Subtitle added.").waitFor();
  await button("Done").click();
  await coverage.getByText("0 missing · 3 covered").waitFor();
  await choose(coverage.getByLabel("Required track type"), "forced");
  await coverage.getByText("3 missing · 0 covered").waitFor();
  await coverage.getByRole("button",{name:/Manage S02E01/}).click();
  await page.getByLabel("Choose a subtitle file").setInputFiles({
    name:"Revised.fr.srt",mimeType:"text/plain",
    buffer:Buffer.from("1\n00:00:01,000 --> 00:00:09,000\nBonjour encore")
  });
  const replace = button("Replace subtitle");
  assert.ok(await replace.isDisabled());
  await page.getByText("Preview new file").click();
  await page.locator("pre").filter({hasText:"Bonjour encore"}).waitFor();
  const consent=page.getByLabel("Replace this shared track");
  await consent.check();
  await choose(page.getByLabel("Subtitle type"),"forced");
  await choose(page.getByLabel("Subtitle type"),"");
  assert.ok(await replace.isDisabled());
  await consent.check();
  await replace.click();
  await page.getByText("Subtitle replaced.").waitFor();
  await button("Remove French · Cask").click();
  await button("Remove subtitle").click();
  await page.getByText("Subtitle removed.").waitFor();
  await button("Done").click();
  await button("Close coverage").click();
  await button("Manage subtitles").click();
  const manager=page.getByRole("dialog",{name:"Subtitles",exact:true});
  await manager.getByText("English · SDH · SRT").waitFor();
  assert.equal(await manager.getByRole("button",{name:/^Remove /}).count(),0);
  const upload=page.getByLabel("Choose a subtitle file");
  await upload.setInputFiles({name:"Film.es.srt",mimeType:"text/plain",buffer:Buffer.from([0xff])});
  await page.getByText(/Save this subtitle as UTF-8/).waitFor();
  await upload.setInputFiles({name:"Test.es.forced.srt",mimeType:"text/plain",buffer:Buffer.from("1\n00:00:01,000 --> 00:00:09,000\nHola")});
  const review=page.getByRole("dialog",{name:"Import subtitle"});
  await review.waitFor();
  assert.equal(await review.getByLabel("Subtitle language").getAttribute("data-value"),"es");
  assert.equal(await review.getByLabel("Subtitle type").getAttribute("data-value"),"forced");
  assert.ok(await review.evaluate(el=>el.scrollWidth<=el.clientWidth));
  if(process.env.CASK_BROWSER_SCREENSHOT)await page.screenshot({path:process.env.CASK_BROWSER_SCREENSHOT+"-import.png"});
  await button("Import subtitle").click();
  await manager.getByText("Subtitle added.").waitFor();
  await button("Done").click();
  await button("Manage subtitles").click();
  await button("Remove Spanish · Forced · Cask").click();
  await button("Cancel").click();
  await button("Remove Spanish · Forced · Cask").click();
  await button("Remove subtitle").click();
  await manager.getByText("Subtitle removed.").waitFor();
  await button("Done").click();
  await page.setViewportSize({width:390,height:844});
  console.log("PASS: mobile subtitle validation, tag inference, import, cancellation and confirmation");
  await button("Watch in Cask").click();
  await running(0);
  assert.ok(playback.includes(206));
  assert.equal(await film.locator("track").count(), 2);
  await film.evaluate((v) => { v.textTracks[0].mode = "showing"; });
  await page.waitForFunction(() => {
    const track = document.querySelector("video")?.textTracks[0];
    return track?.language === "en" && track.kind === "captions" &&
      track.activeCues?.[0]?.text === "[Music playing]";
  }, null, { timeout: 8000 });
  // Before a Cask preference exists, native controls can enable another track.
  await film.evaluate(v=>{v.textTracks[1].mode="showing";});
  await page.waitForFunction(()=>document.querySelector("video")?.textTracks[1]?.activeCues?.[0]?.text==="Bonjour");
  await film.evaluate(v=>{v.textTracks[1].mode="disabled";});
  await button("Captions").click();
  const picker=player.getByRole("combobox",{name:"Subtitle track"});
  await choose(picker, {label:"French · VTT"});
  await page.waitForFunction(()=>document.querySelector("video")?.textTracks[1]?.activeCues?.[0]?.text==="Bonjour");
  await button("Show subtitles 0.25 seconds later").click();
  const start=()=>film.evaluate(v=>v.textTracks[1].cues[0].startTime);
  assert.equal(await start(),0.25);
  await button("Reset subtitle timing").click();
  assert.equal(await start(),0);
  await button("Show subtitles 0.25 seconds later").click();
  if(process.env.CASK_BROWSER_SCREENSHOT)await page.screenshot({path:process.env.CASK_BROWSER_SCREENSHOT+"-cc.png"});
  await film.evaluate((v) => {
    v.currentTime = 6;
  });
  await running(6);
  await button("Close player").click();
  await player.waitFor({ state: "detached" });
  await button("Close details").click();
  const resume = page.getByRole("button", { name: /Resume Playback Test S01E01 at 0:0[6-9]/ });
  await resume.waitFor();
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await resume.scrollIntoViewIfNeeded();
  await page.reload();
  await resume.click();
  await running(5.8);
  await page.waitForFunction(()=>{
    const shown=Array.from(document.querySelector("video")?.textTracks??[]).filter(t=>t.mode==="showing");
    const cue=shown[0]?.activeCues?.[0];
    return shown.length===1 && shown[0].language==="fr" && cue?.text==="Bonjour" && cue.startTime===0.25;
  });
  await page.setViewportSize({ width: 844, height: 390 });
  await running(5.8);
  await button("Next S01E02").click();
  await player.getByText("S01E02", { exact: true }).waitFor();
  await running(0);
  await page.waitForFunction(()=>Array.from(document.querySelector("video")?.textTracks??[]).some(t=>t.language==="fra"&&t.activeCues?.[0]?.text==="Bonjour"&&t.activeCues[0].startTime<0.1));
  await button("Captions").click();
  await choose(picker,{label:"Off"});
  await button("Captions").click();
  console.log("PASS: per-file subtitle sync, language recall across episodes and embedded WebVTT");

  await film.evaluate((v) => {
    v.currentTime = v.duration - 0.4;
  });
  await button("Cancel").click();
  await player.getByText("S01E02", { exact: true }).waitFor();
  await button("Close player").click();
  await player.waitFor({ state: "detached" });
  await button("Close details").click();
  await button("Play next episode of Playback Test S02E01").click();
  await player.getByText("S02E01", { exact: true }).waitFor();
  await running(0);
  await button("Close player").click();
  await player.waitFor({ state: "detached" });
  await button("Close details").click();
  console.log(
    "PASS: mobile inline video, byte ranges, one-tap resume across reload, landscape, next episode, cancellation and up next",
  );
}

// Simulate provider results without a credential, quota charge or library write.
async function testExactBatch(page) {
  const downloads = [];
  const videos = ["unique", "tie", "weak", "covered"].map(id => ({
    title:"Batch " + id, searchable:true, year:"2025",
    track:{id, container:"mkv", bytes:1048576, season:1, episode:1},
  }));
  const inventory = "**/api/v1/playback/subtitle-inventory*";
  const files = "**/api/v1/playback/files/**";
  const hits = new Set();
  await page.route(inventory, route => route.fulfill({ json:{configured:true, total:videos.length, videos} }));
  await page.route(files, route => {
    const request = route.request();
    const [id, operation] = new URL(request.url()).pathname.split("/").slice(-2);
    const track = {id:"fixture", language:"en", format:"vtt", imported:true};
    if (operation === "format") {
      const covered = id === "covered" && hits.has(id);
      hits.add(id);
      return route.fulfill({json:{subtitles:covered ? [track] : []}});
    }
    if (operation === "subtitle-search") {
      const candidate = {selection:"a".repeat(64), release:id, match_score:id === "weak" ? 20 : 100};
      return route.fulfill({json:{downloads_enabled:true,results:id === "tie" ? [candidate,candidate] : [candidate]}});
    }
    if (operation === "subtitle-download") {
      const {language}=request.postDataJSON();
      downloads.push([id,language]);
      return route.fulfill({json:{...track,language}});
    }
    return route.abort();
  });
  try {
    const click = name => page.getByRole("button",{name,exact:true}).click();
    await click("Subtitle queue");
    await click("Add requirement");
    await choose(page.getByLabel("Language 2"),"fr");
    await click("Scan library");
    await click("Find exact matches (4)");
    await click("Only French · Full dialogue");
    await click("Clear selection");
    assert.ok(await page.getByRole("button",{name:"Search (0)",exact:true}).isDisabled());
    await click("Only English · Full dialogue");
    await page.getByRole("checkbox",{name:/Batch unique.*French/}).check();
    await click("Search (5)");
    const modal = page.getByRole("dialog",{name:"Batch subtitle search"});
    await modal.getByText(/Needs individual review/).waitFor();
    await modal.getByText(/No exact match/).waitFor();
    await modal.getByRole("button",{name:"Import (3)"}).waitFor();
    assert.deepEqual(downloads,[]);
    await modal.getByRole("checkbox").first().uncheck();
    await modal.getByRole("button",{name:"Import (2)"}).waitFor();
    await modal.getByRole("checkbox").first().check();
    await click("Import (3)");
    await modal.getByText(/Already covered/).waitFor();
    assert.deepEqual(downloads,[["unique","en"],["unique","fr"]]);
    assert.ok(await modal.evaluate(el=>el.scrollWidth<=el.clientWidth));
    await click("Close batch");
    await click("Close subtitle queue");
  } finally {
    await page.unroute(inventory);
    await page.unroute(files);
  }
}
