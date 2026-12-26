import assert from "node:assert/strict";

export async function checkHealth(desktop, base) {
  const page = await desktop.context().browser().newPage({
    storageState: await desktop.context().storageState(),
    viewport: {width:320, height:820},
  });
  try {
    let offline = true;
    let calls = 0;
    let storage = 0;
    await page.route("**/api/v1/acquisition/transfers", route => {
      calls++;
      return route.fulfill({json:{items:[],sources:offline ? [{name:"Deluge",status:"unavailable"}] : []}});
    });
    await page.route("**/api/v1/notifications", route => offline
      ? route.fulfill({status:503,json:{detail:"Private upstream details"}})
      : route.continue());
    await page.route("**/api/v1/storage/check", route => {
      storage++;
      return route.fulfill({json:{configured:true,downloads:true,library:true,writable:true,
        cleanup:true,exchange:true,same_filesystem:true,hardlink:true,free_bytes:8*2**30}});
    });
    await page.goto(base+"#settings");
    await page.getByRole("button",{name:/^System health Failed jobs/}).click();
    const main = page.locator("main.system-health");
    await main.getByText("Deluge is unavailable",{exact:true}).waitFor();
    await main.getByText("Status unavailable. Refresh or open this section.",{exact:true}).first().waitFor();
    assert.equal(await page.getByText("Private upstream details").count(),0);
    assert.equal(storage,0,"storage probe must be explicit");
    await main.getByRole("button",{name:"Check storage",exact:true}).click();
    await main.getByText(/8 GiB/).first().waitFor();
    assert.equal(storage,1);
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),"health fits small screens");
    offline=false;
    await main.getByRole("button",{name:"Refresh",exact:true}).click();
    await main.getByText("Deluge is unavailable").waitFor({state:"detached"});
    assert.equal(await main.getByText("Status unavailable. Refresh or open this section.",{exact:true}).count(),0);
    assert.equal(calls,2);
    await main.getByRole("button",{name:/^Download clients/}).click();
    await page.getByRole("heading",{name:"Activity",exact:true}).waitFor();
    // Render the same deep link with member permissions.
    await page.route("**/api/v1/me",async route=>route.fulfill({json:{...(await (await route.fetch()).json()),admin:false,catalogAccess:false}}));
    await page.goto("about:blank");
    const before=calls;
    await page.goto(base+"#health");
    await page.getByRole("heading",{name:"Discover",exact:true}).waitFor();
    assert.equal(await page.locator("main.system-health").count(),0);
    assert.equal(calls,before);
    console.log("PASS: admin health at 320px, partial outage, explicit storage probe, refresh, navigation and member deep link");
  } finally { await page.close(); }
}
