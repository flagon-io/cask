import assert from "node:assert/strict";

// Force overflow even when the fixture library fits on one screen.
export async function checkShelves(desktop, base) {
  const page = await desktop.context().browser().newPage({
    storageState: await desktop.context().storageState(),
  });
  const items = Array.from({length:16}, (_, i) => ({
    id:"local:"+i, sourceId:"local", title:"Shelf title "+i, kind:"movie", fileState:"has_files",
  }));
  try {
    await page.route("**/api/v1/catalog/inventory**", route =>
      route.fulfill({json:{items, sources:[], total:items.length}}));
    await page.goto(base);
    const tiles = page.locator("button.added-tile");
    await tiles.nth(items.length-1).waitFor();
    for (const width of [1440, 390, 320]) {
      await page.setViewportSize({width, height:850});
      for (const tile of [tiles.first(), tiles.nth(5), tiles.last()]) {
        await tile.evaluate(el => el.scrollIntoView({inline:"start", behavior:"instant"}));
        await tile.hover();
        const gaps = await tile.evaluate(async el => {
          const art = el.querySelector(".art-frame");
          await Promise.all(art.getAnimations().map(a => a.finished));
          const frame = art.getBoundingClientRect();
          const rail = el.parentElement.getBoundingClientRect();
          return [frame.left-rail.left, rail.right-frame.right, frame.top-rail.top];
        });
        assert.ok(gaps.every(gap => gap >= 3.5), "Clipped poster at "+width+"px: "+gaps);
      }
      // Tab can land on a sliver of the next poster without scrolling it.
      await tiles.first().focus();
      for (const key of ["Tab", "Shift+Tab"]) {
        for (let step = 1; step < items.length; step++) {
          await page.keyboard.press(key);
          const index = key === "Tab" ? step : items.length - 1 - step;
          const visible = await tiles.nth(index).evaluate(el => {
            const rect = el.getBoundingClientRect();
            const rail = el.parentElement.getBoundingClientRect();
            return el === document.activeElement && rect.left >= rail.left + 3.5 &&
              rect.right <= rail.right - 3.5;
          });
          assert.ok(visible, key+" clipped poster "+index+" at "+width+"px");
        }
      }
    }
  } finally {
    await page.close();
  }
}
