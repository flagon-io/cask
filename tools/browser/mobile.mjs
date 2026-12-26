import assert from "node:assert/strict";

// Exercise the production build on a touch viewport with each initial fetch
// paused. Keep this context separate from the desktop browser journey.
export async function mobileChecks(browser, desktop, base) {
  const context = await browser.newContext({
    storageState: await desktop.context().storageState(),
    isMobile: true,
    hasTouch: true,
    viewport: { width: 390, height: 844 },
    reducedMotion: "reduce",
  });
  const page = await context.newPage();
  page.setDefaultTimeout(12000);
  const button = (name) => page.getByRole("button", { name, exact: true });
  const gate = async (pattern) => {
    const pending = Promise.withResolvers();
    await page.route(
      pattern,
      async (route) => {
        await pending.promise;
        await route.continue();
      },
      { times: 1 },
    );
    return { release: pending.resolve };
  };
  const settings = await gate("**/api/v1/discovery/settings");
  const search = await gate("**/api/v1/discovery/search**");
  const bounds = async () => {
    await page.evaluate(() => document.fonts.ready);
    const hero = await page.locator(".featured-title").boundingBox();
    const poster = await page
      .locator(".shelf .cover .poster")
      .first()
      .boundingBox();
    assert.ok(hero && poster);
    return { hero, poster };
  };
  try {
    await page.goto(base, { waitUntil: "domcontentloaded" });
    await page.locator(".sidebar .account-avatar").waitFor();
    await page.locator(".bone-tools").waitFor();
    const early = await bounds();
    settings.release();
    await page.getByLabel("Release status").waitFor();
    await page.locator(".bone-covers").waitFor();
    const loading = await bounds();
    // Only search is gated. Other shelves can finish and detach their
    // skeletons while Chromium is resolving the computed style.
    const motion = await page.locator(".bone-covers .poster.bone").evaluateAll(
      posters => posters.map(el => getComputedStyle(el).animationName),
    );
    assert.ok(motion.length > 0, "Missing gated poster skeletons");
    for (const name of motion) assert.equal(name, "none");
    search.release();
    await page.locator(".open-title").first().waitFor();
    const ready = await bounds();
    for (const stage of [early, loading]) {
      for (const region of ["hero", "poster"])
        for (const key of ["x", "y", "width", "height"]) {
          assert.ok(
            Math.abs(stage[region][key] - ready[region][key]) < 4,
            JSON.stringify({ stage, ready, region, key }),
          );
        }
    }
    const manifest = await page.evaluate(async () => {
      const url = document.querySelector("link[rel=manifest]").href;
      const m = await (await fetch(url)).json();
      const apple = document.querySelector("link[rel=apple-touch-icon]").href;
      const sizes = await Promise.all(
        [apple, ...m.icons.map((i) => i.src)].map(async (src) => {
          const img = new Image();
          img.src = src;
          await img.decode();
          return [img.naturalWidth, img.naturalHeight];
        }),
      );
      return { display: m.display, sizes };
    });
    assert.deepEqual(manifest, {
      display: "standalone",
      sizes: [
        [180, 180],
        [192, 192],
        [512, 512],
        [512, 512],
      ],
    });
    await page.setViewportSize({ width: 320, height: 640 });
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    await button("Account settings").click();
    const account = page.getByRole("dialog", { name: "Account" });
    await account.waitFor();
    assert.ok(
      await account.evaluate((el) => el.scrollWidth <= el.clientWidth + 1),
    );
    await account.getByRole("button", { name: "Install Cask" }).waitFor();
    await page.keyboard.press("Escape");
    await account.waitFor({ state: "detached" });
    await page.waitForFunction(
      () =>
        document.activeElement?.getAttribute("aria-label") ===
        "Account settings",
    );
    console.log(
      "PASS: mobile slow loading geometry, reduced motion, install assets and account focus",
    );
  } finally {
    settings.release();
    search.release();
    await context.close();
  }
}
