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
    const services = Array.from({length:18}, (_, i) => ({
      id:i+1, name:i === 1 ? "Amazon Prime Video" : "Studio "+i,
    }));
    await page.route("**/api/v1/discovery/watch-providers**", route =>
      route.fulfill({json:{items:services}}));
    await page.goto(base);
    const tiles = page.locator(".added-tile:has(.added-main)");
    await tiles.nth(items.length-1).waitFor();
    for (const width of [1440, 390, 320]) {
      await page.setViewportSize({width, height:850});
      const providers = page.locator(".stream-rail button");
      await providers.last().waitFor();
      const prime = page.getByRole("button",{name:"Amazon Prime Video",exact:true});
      await page.evaluate(()=>document.fonts.ready);
      assert.equal(await prime.getAttribute("title"), "Amazon Prime Video");
      const fit = await prime.locator(".stream-label").evaluate(el => {
        const css = getComputedStyle(el);
        return el.scrollWidth > el.clientWidth && css.overflow === "hidden" &&
          css.textOverflow === "ellipsis" && css.whiteSpace === "nowrap";
      });
      assert.ok(fit, "Long service label should truncate within its button at "+width+"px");
      await providers.first().hover();
      const inset = await providers.first().evaluate(async el => {
        const logo = el.querySelector(".stream-logo");
        await Promise.all(logo.getAnimations().map(a => a.finished));
        return logo.getBoundingClientRect().top - el.parentElement.getBoundingClientRect().top;
      });
      assert.ok(inset >= 4, "Selected service outline clipped at "+width+"px");
      await providers.first().focus();
      for (const key of ["Tab", "Shift+Tab"]) {
        for (let step = 1; step <= services.length; step++) {
          await page.keyboard.press(key);
          const index = key === "Tab" ? step : services.length - step;
          const visible = await providers.nth(index).evaluate(el => {
            const rail = el.parentElement;
            const box = rail.getBoundingClientRect();
            const rect = el.getBoundingClientRect();
            const fade = innerWidth > 690 ? 54 : 20;
            const left = rail.scrollLeft > 2 ? fade : 0;
            const right = rail.scrollWidth - rail.clientWidth - rail.scrollLeft > 2 ? fade : 0;
            return el === document.activeElement && rect.left >= box.left + left - 1 &&
              rect.right <= box.right - right + 1;
          });
          assert.ok(visible, key+" clipped service "+index+" at "+width+"px");
        }
      }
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
      const actions = tiles.locator("button");
      const count = items.length * 2;
      assert.equal(await actions.count(), count);
      await actions.first().focus();
      for (const key of ["Tab", "Shift+Tab"]) {
        for (let step = 1; step < count; step++) {
          await page.keyboard.press(key);
          const index = key === "Tab" ? step : count - 1 - step;
          const visible = await actions.nth(index).evaluate(el => {
            const rect = el.closest(".added-tile").getBoundingClientRect();
            const rail = el.closest(".activity-track").getBoundingClientRect();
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
