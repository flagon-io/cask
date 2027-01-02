// Run after building web/www. Only the public site starts, with no media services.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { existsSync, writeFileSync } from "node:fs";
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

  // Crawlers must get a complete preview from the server without hydration.
  const crawler = await browser.newPage({javaScriptEnabled:false, userAgent:"Twitterbot/1.0"});
  await crawler.route("**/*", route => new URL(route.request().url()).origin === base
    ? route.continue() : route.abort());
  await crawler.goto(base);
  const meta = key => crawler.locator(`head meta[${key.startsWith("og:") ? "property" : "name"}="${key}"]`).getAttribute("content",{timeout:3000});
  assert.equal(await meta("publisher"), "Flagon, Inc.");
  assert.equal(new URL(await meta("og:url")).href, "https://cask.flagon.io/");
  assert.equal(await meta("og:site_name"), "Cask");
  assert.equal(await meta("twitter:card"), "summary_large_image");
  for (const prefix of ["og", "twitter"]) {
    assert.equal(await meta(prefix+":title"), await crawler.title());
    assert.equal(await meta(prefix+":description"), await meta("description"));
    assert.equal(await meta(prefix+":image"), "https://cask.flagon.io/share.png");
    assert.match(await meta(prefix+":image:alt"), /Cask/);
  }
  const card = await fetch(base + "/share.png");
  assert.ok(card.ok);
  assert.equal(card.headers.get("content-type"), "image/png");
  assert.equal(await meta("og:image:type"), "image/png");
  const png = Buffer.from(await card.arrayBuffer());
  assert.equal(png.subarray(0,8).toString("hex"), "89504e470d0a1a0a");
  assert.deepEqual([png.readUInt32BE(16),png.readUInt32BE(20)], [1200,630]);
  assert.equal(await meta("og:image:width"), "1200");
  assert.equal(await meta("og:image:height"), "630");
  if (process.env.WWW_SCREENSHOTS) writeFileSync(process.env.WWW_SCREENSHOTS+"/share-card.png",png);
  await crawler.close();
  console.log("PASS: social metadata and share card");
  for (const width of [1440, 390, 320]) {
    const page = await browser.newPage({viewport:{width,height:940},reducedMotion:"no-preference"});
    page.setDefaultTimeout(5000);
    await page.goto(base, {waitUntil:"networkidle"});
    await page.mouse.move(0,0);
    const title = page.locator("h1");
    const height = ()=>page.locator(".hero").evaluate(hero=>hero.offsetHeight);
    const finish = ()=>page.evaluate(()=>{
      const bars = document.getAnimations().filter(a=>a.animationName==="progress");
      bars.forEach(a=>a.finish());
      return bars.length;
    });
    const initial = await height();
    for (const heading of ["Press play.","Keep what","Your media."]) {
      assert.equal(await finish(),1);
      await title.filter({hasText:heading}).waitFor();
      assert.equal(await height(),initial);
    }
    await page.getByRole("button",{name:"Pause highlights"}).click();
    assert.equal(await finish(),0);
    await page.getByRole("button",{name:"Play highlights"}).click();
    assert.equal(await finish(),1);
    await title.filter({hasText:"Press play."}).waitFor();
    await page.getByRole("button",{name:"Next highlight"}).click();
    await title.filter({hasText:"Keep what"}).waitFor();
    assert.equal(await finish(),0);
    await page.close();
    console.log("PASS: highlights rotate and pause at",width);
  }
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
    assert.ok(await page.getByText("In development",{exact:true}).isVisible());
    assert.ok(await page.locator("header").getByRole("link",{name:"Cask on GitHub"}).isVisible());
    const background = ()=>page.evaluate(()=>getComputedStyle(document.body).backgroundColor);
    const [light,dark] = ["rgb(251, 251, 252)","rgb(11, 12, 14)"];
    assert.equal(await background(),light);
    await page.emulateMedia({colorScheme:"dark"});
    assert.equal(await background(),dark);
    for (const [name,system,color] of [["Light","dark",light],["Dark","light",dark]]) {
      await page.emulateMedia({colorScheme:system});
      await page.getByRole("button",{name:/^Theme:/}).click();
      await page.getByRole("menuitemradio",{name}).click();
      assert.equal(await background(),color);
      await page.reload({waitUntil:"networkidle"});
      assert.equal(await background(),color);
      assert.deepEqual(await page.locator("h1").evaluate(h=>[getComputedStyle(h).color,getComputedStyle(h.closest(".hero")).backgroundColor]),["rgb(250, 249, 246)",dark]);
      await page.getByRole("button",{name:"Theme: "+name.toLowerCase()}).waitFor();
      if (process.env.WWW_SCREENSHOTS) {
        await page.evaluate(()=>Promise.all([...document.images].map(img=>{img.loading="eager";return img.decode()})));
        await page.screenshot({path:`${process.env.WWW_SCREENSHOTS}/${name.toLowerCase()}-${width}.png`,fullPage:true});
      }
    }
    await page.getByRole("button",{name:/^Theme:/}).click();
    await page.getByRole("menuitemradio",{name:"System"}).click();
    assert.equal(await background(),light);
    if (width<=830) await page.getByRole("button",{name:"Open menu"}).click();
    await page.getByRole("link",{name:"Installation",exact:true}).click();
    assert.equal(page.url(),base+"/#install");
    await page.evaluate(()=>Object.defineProperty(navigator,"clipboard",{value:{writeText:value=>window.copied=value}}));
    await page.getByRole("button",{name:"Copy commands"}).click();
    await page.getByText("Copied",{exact:true}).waitFor();
    assert.equal(await page.evaluate(()=>window.copied),await page.locator("code").textContent());
    await page.locator("summary").first().click();
    assert.equal(await page.locator("details[open]").count(),1);
    const footer = page.locator("footer");
    for (const [name,path] of [["Flagon, Inc.",""],["Terms","terms"],["Privacy","privacy"],["Contact","contact"]]) {
      const link = footer.getByRole("link",{name});
      assert.ok(await link.isVisible(),name);
      assert.equal(await link.getAttribute("href"),"https://www.flagon.io/"+path);
    }
    assert.ok(await footer.locator('img[src="/flagon-mark.svg"]').isVisible());
    if (process.env.WWW_SCREENSHOTS)
      await footer.screenshot({path:process.env.WWW_SCREENSHOTS+"/footer-"+width+".png"});
    assert.deepEqual(errors,[]);
    await page.close();
    console.log("PASS: public site at",width);
  }
} finally {
  await browser?.close();
  server.kill();
}
