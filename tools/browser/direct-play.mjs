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
  await button("Playback Test").click();
  assert.equal(await page.getByRole("dialog").getByRole("link", { name: /Watch on/ }).count(), 0);
  await page.setViewportSize({width:320,height:660});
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
  await button("Captions").click();
  const picker=player.getByRole("combobox",{name:"Subtitle track"});
  await choose(picker, {label:"French · VTT"});
  await page.waitForFunction(()=>document.querySelector("video")?.textTracks[1].activeCues?.[0]?.text==="Bonjour");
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
  await page.waitForFunction(()=>document.querySelector("video")?.textTracks[1].activeCues?.[0]?.startTime===0.25);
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
