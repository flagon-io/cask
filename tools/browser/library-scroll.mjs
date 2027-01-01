import assert from "node:assert/strict";
import { mkdir, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import { once } from "node:events";
import { chromium } from "playwright";
import {
  button,
  run,
  session,
  shutdown,
  startCask,
} from "./transfer-setup.mjs";

let browser, plex;
try {
  const root = "/data/media";
  await mkdir(root + "/movies", { recursive: true });
  for (let i = 1; i <= 80; i++)
    await writeFile(
      root + "/movies/Archive " + String(i).padStart(2, "0") + ".webm",
      "fixture",
    );
  await mkdir(root + "/tv/Pilot", { recursive: true });
  await writeFile(root + "/tv/Pilot/Pilot.S01E01.webm", "fixture");
  run("node", ["arr-fixture.mjs"]);
  await startCask(2);
  browser = await chromium.launch({ executablePath: "/usr/bin/chromium" });
  const page = await session(browser, true);
  await page.setViewportSize({ width: 360, height: 740 });
  let cursors = 0;
  let expired = false;
  let release;
  const gate = new Promise((resolve) => (release = resolve));
  let waiting;
  const intercepted = new Promise((resolve) => (waiting = resolve));
  await page.route("**/api/v1/catalog/inventory?*", async (route) => {
    if (new URL(route.request().url()).searchParams.has("cursor")) {
      cursors++;
      if (expired) return route.fulfill({ status: 422, json: {} });
      if (cursors === 1) return route.fulfill({ status: 503, json: {} });
      if (cursors === 4) {
        waiting();
        await gate;
      }
    }
    await route.continue();
  });
  await button(page, "Library").click();
  const results = page.getByRole("navigation", { name: "Library results" });
  const tiles = page.locator(".library-grid .library-tile");
  const bottom = () =>
    page.evaluate(() =>
      window.scrollTo(0, document.documentElement.scrollHeight),
    );
  await results.getByText("36 of 81 titles").waitFor();
  await bottom();
  await button(results, "Retry").waitFor();
  assert.equal(await tiles.count(), 36);
  assert.equal(cursors, 1);
  await button(results, "Retry").press("Enter");
  await results.getByText("72 of 81 titles").waitFor();
  await page.waitForFunction(
    () => document.activeElement?.getAttribute("aria-label") === "Archive 37",
  );
  await button(page, "Archive 53").click();
  await page.locator(".library-detail").waitFor();
  const y = await page.evaluate(() => window.scrollY);
  await page.goBack();
  await page.locator(".library-detail").waitFor({ state: "detached" });
  await results.getByText("72 of 81 titles").waitFor();
  assert.ok(
    y > 0 && Math.abs(y - (await page.evaluate(() => window.scrollY))) < 5,
  );
  await bottom();
  await results.getByText("81 of 81 titles").waitFor();
  assert.equal(
    new Set(
      await tiles.evaluateAll((nodes) =>
        nodes.map((n) => n.getAttribute("aria-label")),
      ),
    ).size,
    81,
  );
  assert.equal(cursors, 3);
  assert.ok(
    await page.evaluate(
      () =>
        document.documentElement.scrollWidth <= innerWidth &&
        !JSON.stringify(history.state).includes("cursor"),
    ),
  );
  console.log(
    "PASS: continuous mobile posters, retry focus, title history, unique results and last page",
  );

  await button(page, "Back to top").click();
  assert.equal(await page.evaluate(() => window.scrollY), 0);
  assert.equal(await tiles.count(), 81);
  await button(page, "List view").click();
  await button(page, "Movies").click();
  await results.getByText("36 of 80 titles").waitFor();
  await bottom();
  await Promise.race([
    intercepted,
    new Promise((_, reject) =>
      setTimeout(() => reject(Error("No list cursor")), 6000).unref(),
    ),
  ]);
  await button(page, "Series").click();
  await button(page, "Pilot").waitFor();
  release();
  assert.equal(await page.locator(".title-link").count(), 1);
  await button(page, "Movies").click();
  await results.getByText("36 of 80 titles").waitFor();
  await bottom();
  await results.getByText("72 of 80 titles").waitFor();
  await button(results, "Use pages").click();
  const pages = page.getByRole("navigation", { name: "Library pages" });
  await pages.getByText("1–36 of 80").waitFor();
  await page.reload();
  await pages.getByText("1–36 of 81").waitFor();
  await button(page, "Movies").click();
  await pages.getByText("1–36 of 80").waitFor();
  await button(pages, "Next").click();
  await pages.getByText("37–72 of 80").waitFor();
  await button(pages, "Continuous scroll").click();
  await results.getByText("36 of 80 titles").waitFor();
  assert.equal(await page.locator(".title-link").count(), 36);
  expired = true;
  await bottom();
  await button(results, "Refresh results").waitFor();
  assert.equal(await page.locator(".title-link").count(), 36);
  expired = false;
  await button(results, "Refresh results").click();
  await results.getByText("36 of 80 titles").waitFor();
  await bottom();
  await results.getByText("72 of 80 titles").waitFor();
  console.log(
    "PASS: expired cursor recovery and remembered paging preference",
  );
  console.log(
    "PASS: continuous list, cancelled in-flight filter change and manual paging round trip",
  );
  const savedRules = page.locator(".library-rules").filter({hasText:"My collections"});
  await savedRules.locator("summary").click();
  await savedRules.getByLabel("Collection name").fill("Movie night");
  await button(savedRules,"Save collection").click();
  await button(savedRules,"Movie night").waitFor();
  // Two Plex records with the same TMDB ID must open distinct player destinations.
  plex = createServer((req, res) => {
    assert.equal(req.method, "GET");
    assert.equal(req.headers["x-plex-token"], "fixture-secret");
    const path = new URL(req.url, "http://fixture").pathname;
    const records = ["Extended Edition", "Director's Cut"].map((editionTitle, i) => ({
      ratingKey: String(91 + i), type: "movie", title: "A Cut Above",
      editionTitle, Guid: [{ id: "tmdb://428" }],
    }));
    const data = {
      "/identity": { machineIdentifier: "fixture" },
      "/library/sections": { size: 1, Directory: [{ key: "1", type: "movie" }] },
      "/library/sections/1/all": { size: 2, Metadata: records },
    }[path];
    if (path === "/photo/:/transcode") return res.writeHead(404).end();
    assert.ok(data, path);
    res.end(JSON.stringify({ MediaContainer: data }));
  }).listen(0, "127.0.0.1");
  await once(plex, "listening");
  const base = "http://127.0.0.1:8080";
  const { token } = await (await page.request.get(base + "/api/auth/token")).json();
  const saved = await page.request.post(base + "/api/v1/catalog/connections", {
    headers: { Authorization: "Bearer " + token },
    data: { name: "Fixture", kind: "plex", apiKey: "fixture-secret",
      url: "http://127.0.0.1:" + plex.address().port },
  });
  assert.ok(saved.ok(), "save fixture " + saved.status());
  await page.reload();
  await savedRules.locator("summary").click();
  await button(savedRules,"Movie night").click();
  await page.locator('button[aria-pressed="true"]').filter({hasText:"Movies"}).waitFor();
  await button(savedRules,"Remove collection Movie night").click();
  await button(savedRules,"Movie night").waitFor({state:"detached"});
  console.log("PASS: saved collection restored the movie filter after reload and included new Plex titles");
  await button(page, "A Cut Above").first().click();
  const details = page.locator(".library-detail");
  for (const [cut, id] of [["Extended", "91"], ["Director's Cut", "92"]]) {
    const link = details.getByRole("link", { name: "Watch on Plex · " + cut });
    assert.ok((await link.getAttribute("href")).endsWith("%2F" + id));
  }
  assert.ok(await details.evaluate(el => el.scrollWidth <= el.clientWidth + 1));
  console.log("PASS: two Plex cuts retained distinct viewer links on mobile");
} finally {
  plex?.close();
  shutdown();
  await browser?.close();
}
