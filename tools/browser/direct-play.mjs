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
  await button("Watch in Cask").click();
  await running(0);
  assert.ok(playback.includes(206));
  assert.equal(await film.locator("track").count(), 1);
  await film.evaluate((v) => { v.textTracks[0].mode = "showing"; });
  await page.waitForFunction(() => {
    const track = document.querySelector("video")?.textTracks[0];
    return track?.language === "en" && track.kind === "captions" &&
      track.activeCues?.[0]?.text === "[Music playing]";
  }, null, { timeout: 8000 });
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
  await page.setViewportSize({ width: 844, height: 390 });
  await running(5.8);
  await button("Next S01E02").click();
  await player.getByText("S01E02", { exact: true }).waitFor();
  await running(0);
  assert.equal(await film.evaluate((v) => v.textTracks.length), 0);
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
