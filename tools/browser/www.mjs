// Run after building web/www. Only the public site starts, with no media services.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { existsSync } from "node:fs";
import { setTimeout as sleep } from "node:timers/promises";
import { chromium } from "playwright";

const base = "http://127.0.0.1:13109";
const server = spawn(process.execPath, ["web/www/.next/standalone/server.js"], {
  env: { ...process.env, HOSTNAME: "127.0.0.1", PORT: "13109" },
  stdio: "inherit",
});
let browser;
try {
  for (let i=0; i<80 && server.exitCode===null; i++) {
    if ((await fetch(base).catch(()=>null))?.ok) break;
    await sleep(125);
  }
  assert.equal(server.exitCode, null);
  browser = await chromium.launch();
  for (const width of [1440, 390, 768, 320]) {
    const page = await browser.newPage({viewport: {width, height: 940}, reducedMotion:"reduce"});
    const errors = [];
    page.on("pageerror", err=>errors.push(err.message));
    page.on("response", res=>{if(!res.ok()) errors.push(res.url())});
    await page.route("**/*", route=>{
      if (new URL(route.request().url()).origin===base) return route.continue();
      errors.push(route.request().url());
      return route.abort();
    });
    page.setDefaultTimeout(5000);
    await page.goto(base, {waitUntil:"networkidle"});
    assert.equal(await page.locator('link[rel="canonical"]').evaluate(link=>link.href), "https://cask.flagon.io/");
    await page.evaluate(()=>Promise.all([...document.images].map(img=>{img.loading="eager";return img.decode()})));
    if (process.env.WWW_SCREENSHOTS)
      await page.screenshot({path:process.env.WWW_SCREENSHOTS+"/site-"+width+".png"});
    for (const heading of ["Your media.", "Press play.", "Keep what"]) {
      assert.ok((await page.locator("h1").textContent()).startsWith(heading));
      assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth <= innerWidth));
      for(const href of await page.locator('a[href*="/blob/main/docs/"]').evaluateAll(links=>links.map(a=>a.href)))
        assert.ok(existsSync(href.split("/blob/main/")[1]),href);
      await page.getByRole("button",{name:"Next highlight"}).click();
    }
    if (width<=830) await page.getByRole("button",{name:"Open menu"}).click();
    await page.getByRole("link",{name:"Installation",exact:true}).click();
    assert.equal(page.url(),base+"/#install");
    await page.evaluate(()=>Object.defineProperty(navigator,"clipboard",{value:{writeText:value=>window.copied=value}}));
    await page.getByRole("button",{name:"Copy commands"}).click();
    await page.getByText("Copied",{exact:true}).waitFor();
    assert.equal(await page.evaluate(()=>window.copied),await page.locator("code").textContent());
    await page.locator("summary").first().click();
    assert.equal(await page.locator("details[open]").count(),1);
    assert.deepEqual(errors,[]);
    await page.close();
    console.log("PASS: public site at",width);
  }
} finally {
  await browser?.close();
  server.kill();
}
