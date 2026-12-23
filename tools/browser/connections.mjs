import assert from "node:assert/strict";

export async function checkConnections(page) {
  const route = "**/api/auth/plex";
  const message = "Plex did not list an owned media server. Sign in with the account that claimed this server, then check that it is online.";
  await page.route(route, r => r.fulfill({ status:403, json:{message} }));
  const viewport = page.viewportSize();
  const group = page.getByRole("group", { name:"Connect a playback server" });
  const buttons = ["Plex","Jellyfin","Emby"].map(name => group.getByRole("button", { name:"Connect " + name, exact:true }));
  const personal = page.getByRole("region",{name:"Plex sign-in"});
  await personal.getByRole("button",{name:"Link Plex account"}).waitFor();
  const geometry = () => Promise.all(buttons.map(button => button.boundingBox()));
  for (const width of [viewport.width,390,320]) {
    await page.setViewportSize({ width, height:760 });
    await buttons[0].scrollIntoViewIfNeeded();
    assert.ok(await personal.evaluate(el => el.scrollWidth <= el.clientWidth + 1));
    const before = await geometry();
    await buttons[0].click();
    await group.getByRole("alert").getByText(message).waitFor();
    const after = await geometry();
    for (let i=0; i<after.length; i++) {
      const {x,y,width:w,height:h} = after[i];
      assert.ok(x >= 0 && x+w <= width && y === after[0].y);
      assert.deepEqual([x,w,h],[before[i].x,before[i].width,before[i].height],"Error must not resize or displace a service button");
      assert.ok(await buttons[i].evaluate(b => b.scrollWidth <= b.clientWidth));
    }
    assert.ok(await group.evaluate(el => el.scrollWidth <= el.clientWidth));
    if (process.env.CASK_BROWSER_SCREENSHOT)
      await page.screenshot({path:process.env.CASK_BROWSER_SCREENSHOT+"-plex-"+width+".png"});
    if (width===320) {
      await group.getByRole("button",{name:"Enter server details manually"}).click();
      const editor = page.getByRole("dialog");
      assert.equal(await editor.getByRole("combobox",{name:"Service"}).getAttribute("data-value"),"plex");
      await editor.getByLabel("Plex token").waitFor();
      await editor.getByRole("button",{name:"Close editor"}).click();
      await editor.waitFor({state:"detached"});
    } else {
      await group.getByRole("button",{name:"Dismiss Plex error"}).click();
    }
    await group.getByRole("alert").waitFor({state:"detached"});
  }
  await page.unroute(route);
  await page.setViewportSize(viewport);
  console.log("PASS: stable Plex errors, manual recovery and all service buttons at desktop, 390 and 320px");
}
