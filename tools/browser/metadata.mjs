import assert from "node:assert/strict";
import { once } from "node:events";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { dirname } from "node:path";
import { chromium } from "playwright";
import {
  button,
  run,
  session,
  shutdown,
  startCask,
  video,
} from "./transfer-setup.mjs";

let browser;
try {
  const paths = [
    "/data/media/movies/Old Film (2001) {tmdb-1000}/movie.webm",
    "/data/media/tv/Old Show (2001) {tmdb-2000}/Season 01/Episode.S01E01.webm",
  ];
  for (const path of paths) {
    await mkdir(dirname(path), { recursive: true });
    await writeFile(path, video, { flag: "wx" });
  }
  run("node", ["arr-fixture.mjs"]);
  const app = await startCask(2);
  browser = await chromium.launch({ executablePath: "/usr/bin/chromium" });
  const owner = await session(browser, true);
  const member = await session(browser, false);
  const base = new URL(owner.url()).origin;
  const endpoint = base + "/api/v1/catalog/matches";
  const panel = owner.locator(".match-panel");
  const action = (name) => button(panel, name);
  const save = async () => {
    const response = owner.waitForResponse(
      (r) => r.url() === endpoint && r.request().method() === "PUT",
    );
    await action("Save changes").click();
    const r = await response;
    assert.equal(r.status(), 200);
    return r.request().postDataJSON();
  };
  const auth = async (page) => {
    const { token } = await (
      await page.request.get(base + "/api/auth/token")
    ).json();
    return { Authorization: "Bearer " + token };
  };
  const track = async (page, key) => {
    const r = await page.request.get(base + "/api/v1/playback/titles/" + key, {
      headers: await auth(page),
    });
    assert.equal(r.status(), 200);
    return (await r.json()).tracks[0];
  };
  const saved = new Map();
  for (const key of ["movie-1000", "series-2000"]) {
    const { id } = await track(member, key);
    const r = await member.request.put(
      base + "/api/v1/playback/files/" + id + "/progress",
      {
        headers: await auth(member),
        data: { revision: 0, seconds: 5, duration: 12, completed: false },
      },
    );
    assert.equal(r.status(), 200);
    saved.set(key, await track(member, key));
  }
  const replay = async (page, data) => {
    return (
      await page.request.put(endpoint, {
        headers: await auth(page),
        data,
      })
    ).status();
  };
  await owner.setViewportSize({ width: 360, height: 740 });
  await button(owner, "Library").click();
  await button(owner, "Match local titles").click();
  await action("Metadata").click();
  await action("Select page").click();
  assert.ok(await panel.evaluate((el) => el.scrollWidth <= el.clientWidth));
  await action("Review (2)").click();
  await panel.getByText("Refresh from TMDB 1000").waitFor();
  await panel.getByText("Refresh from TMDB 2000").waitFor();
  const schedule = panel.getByLabel("Metadata schedule");
  await schedule.selectOption("weekly");
  assert.ok(await panel.evaluate((el) => el.scrollWidth <= el.clientWidth));
  const data = await save();
  assert.ok(data.changes.every((e) => e.frequency === "weekly"));
  assert.ok(data.changes.every((e) => e.refresh));
  await panel.getByText("2 titles updated.").waitFor();
  await action("Done").click();
  assert.equal(await replay(member, data), 403);
  assert.equal(await replay(owner, data), 412);
  console.log(
    "PASS: mobile movie and series refresh, access control and stale batch rejection",
  );

  const stopped = once(app, "exit", { signal: AbortSignal.timeout(15000) });
  app.kill("SIGTERM");
  assert.deepEqual(await stopped, [0, null]);
  // Advance one deadline while this isolated fixture is stopped.
  const path = "/config/integrations/library-matches.json";
  const state = async () => JSON.parse(await readFile(path, "utf8"));
  const matches = await state();
  const movie = data.changes.find((e) => e.tmdb_id === 1000).item_id;
  const series = data.changes.find((e) => e.tmdb_id === 2000).item_id;
  matches[movie].refresh_plan.next = "2025-01-01T00:00:00Z";
  matches[movie].metadata.overview = "Outdated movie synopsis";
  await writeFile(path, JSON.stringify(matches));
  await startCask(2);
  for (let i = 0; i < 100 && (await state())[movie].revision === matches[movie].revision; i++) {
    await new Promise((resolve) => setTimeout(resolve, 500));
  }
  const refreshed = await state();
  assert.notEqual(refreshed[movie].revision, matches[movie].revision);
  assert.deepEqual(refreshed[series], matches[series]);
  assert.equal(refreshed[movie].refresh_plan.frequency, "weekly");
  assert.equal(refreshed[movie].refresh_plan.retrying, false);
  console.log("PASS: scheduled refresh after restart updated only the due title");
  await owner.route("**/api/v1/discovery/media/**", (r) =>
    r.fulfill({ status: 503, json: {} }),
  );
  await owner.reload();
  await button(owner, "List view").click();
  await button(owner, "Fixture Discovery Series").waitFor();
  await button(owner, "Fixture Discovery Movie").click();
  await owner.getByText("A fictional movie for automated testing.").waitFor();
  await owner.getByText(/103 min.*8\.2\/10/).waitFor();
  await button(owner, "Refresh metadata").click();
  await panel.getByText(/Currently weekly/).waitFor();
  await schedule.selectOption("manual");
  await save();
  assert.equal((await state())[movie].refresh_plan, undefined);
  await button(owner, "Fixture Discovery Movie").click();
  await button(owner, "Refresh metadata").click();
  await action("Restore filename title").click();
  const restored = await save();
  assert.equal(restored.changes[0].tmdb_id, 0);
  await button(owner, "Old Film").click();
  await button(owner, "Refresh metadata").click();
  await save();
  await button(owner, "Fixture Discovery Movie").waitFor();
  for (const [key, original] of saved) {
    assert.equal(original.progress.seconds, 5);
    assert.deepEqual(await track(member, key), original);
    assert.equal((await track(owner, key)).progress, undefined);
  }
  console.log("PASS: member playback positions survived refresh, restore and restart and stayed private");
  for (const path of paths) assert.deepEqual(await readFile(path), video);
  console.log(
    "PASS: saved details after restart without live detail access, restore and single refresh with unchanged files",
  );
} finally {
  shutdown();
  await browser?.close();
}
