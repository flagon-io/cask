import assert from "node:assert/strict";
import {choose} from "./select.mjs";

// Use fixed revisions so a background search cannot race the review.
// Service tests exercise persistence and conflicts against the real worker.
export async function checkWantedReview(desktop, base) {
  const page = await desktop.context().browser().newPage({
    storageState: await desktop.context().storageState(),
  });
  const items = Array.from({length:8}, (_, i) => ({
    id:String(i+1), quality:"1080p",
    media:{
      title:i<6 ? "Fixture Show" : "Fixture Movie "+i, year:"2024", tmdbId:i===3 ? 2 : 1,
      kind:i<6 ? "series" : "movie", release_date:"2024-01-01",
      season_number:i<6 ? (i===2 ? 2 : 1) : undefined, episode_number:i<6 ? i+1 : undefined,
      movie_window:i===6 ? {type:"digital",region:"US"} : undefined,
    },
    rule:{source_binding:"a".repeat(64),client_binding:"b".repeat(64),quality:i===4?"720p":"1080p",copy_to_library:true},
    can_try_pack:i<5, can_reschedule:i>=6,
    fulfillment:{status:i===7 ? "cancelled" : "monitoring",revision:5+i},
  }));
  const calls = [];
  const button = name => page.getByRole("button",{name,exact:true});
  const select = (name,value) => choose(page.getByRole("combobox",{name,exact:true}),value);
  const fits = async () => assert.ok(await page.locator("dialog .panel-body").evaluate(el =>
    el.scrollWidth<=el.clientWidth && document.documentElement.scrollWidth<=innerWidth));
  try {
    await page.route(/\/api\/v1\/monitors(\?.*)?$/, route => route.fulfill({json:{
      items,total:items.length,monitor_count:items.length,file_checks:{schedule:{frequency:"manual"},revision:1},
    }}));
    await page.route("**/api/v1/monitors/batch", route => {
      const input = route.request().postDataJSON();
      calls.push(input);
      return route.fulfill({json:{count:input.targets.length}});
    });
    await page.goto(base);
    await button("Wanted").first().click();
    await button("Bulk actions").click();
    await select("Bulk action","try_pack");
    const checks = page.locator(".monitor-pick input");
    assert.ok(await button("Select matching").isDisabled());
    await checks.first().check();
    assert.ok(await button("Review (1)").isDisabled());
    for(let i=2;i<items.length;i++) assert.ok(await checks.nth(i).isDisabled());
    await button("Select matching").click();
    await page.setViewportSize({width:320,height:740});
    await button("Review (2)").click();
    await fits();
    await button("Try season pack").click();
    await page.getByText(/2 monitors updated/).waitFor();
    await button("Bulk actions").click();
    await select("Bulk action","release");
    await button("Select page").click();
    await button("Review (2)").click();
    assert.ok(await button("Update movies (0)").isDisabled());
    await select("Start searching","digital");
    assert.ok(await button("Update movies (0)").isDisabled());
    await select("Release region","US");
    await button("Update movies (1)").waitFor();
    await select("Start searching","physical");
    await select("Release region","GB");
    await fits();
    await button("Update movies (2)").click();
    await page.getByText(/Change release window · 2 monitors updated/).waitFor();
    assert.deepEqual(calls,[
      {action:"try_pack",targets:[{id:"1",revision:5},{id:"2",revision:6}]},
      {action:"release",release:{window:{type:"physical",region:"GB"}},targets:[{id:"7",revision:11},{id:"8",revision:12}]},
    ]);
  } finally {
    await page.close();
  }
}
