import assert from "node:assert/strict";
import {chromium} from "playwright";
import {run, startCask, session, button, shutdown} from "./transfer-setup.mjs";

let browser;
try {
  run("node",["arr-fixture.mjs"],{CASK_FIXTURE_BROWSE:"1"});
  await startCask(2);
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  const page=await session(browser,true);
  const errors=[];
  page.on("pageerror",e=>errors.push(e.message));
  const feed=page.locator(".title-feed");
  const grid=feed.locator(".cover");
  const card=name=>button(feed,"Details for "+name);
  const top=button(page,"Back to top");
  const bottom=()=>feed.locator(".feed-footer").scrollIntoViewIfNeeded();
  const popular=name=>page.getByRole("region",{name:"Popular "+name,exact:true});
  const search=page.getByLabel("Find movies and series");
  const calls=[];
  let fail=false,delay=false;
  const started=Promise.withResolvers(),release=Promise.withResolvers();
  await page.route("**/api/v1/discovery/search?*",async route=>{
    const q=new URL(route.request().url()).searchParams;
    const n=Number(q.get("page"));
    if(n>1){
      calls.push(n);
      if(fail && n===3){
        fail=false;
        return route.fulfill({status:503,json:{detail:"Temporary failure"}});
      }
      if(delay && n===2){
        delay=false;
        started.resolve();
        await release.promise;
      }
    }
    await route.continue();
  });
  await popular("movies").waitFor();
  const longService="International Adventure and Documentary Channel";
  const services=page.getByRole("region",{name:"Streaming catalogs"});
  await button(services,longService).waitFor();
  for(const width of [1440,768,320,390]){
    await page.setViewportSize({width,height:800});
    await page.evaluate(()=>document.fonts.ready);
    const tiles=await services.locator(".stream-rail button").evaluateAll(nodes=>nodes.map(el=>{
      const label=el.querySelector(".stream-label"), logo=el.querySelector(".stream-logo");
      const box=label.getBoundingClientRect(), art=logo.getBoundingClientRect();
      return {name:el.getAttribute("aria-label"),title:el.title,width:el.offsetWidth,clipped:label.scrollWidth>label.clientWidth,
        overflow:getComputedStyle(label).textOverflow,lines:box.height/parseFloat(getComputedStyle(label).lineHeight),
        aligned:art.bottom<=box.top&&Math.abs(art.x+art.width/2-box.x-box.width/2)<1};
    }));
    assert.equal(new Set(tiles.map(t=>t.width)).size,1);
    assert.ok(tiles.every(t=>t.aligned&&t.lines===1&&t.name===t.title&&t.overflow==="ellipsis"));
    assert.equal(tiles.find(t=>t.name===longService).clipped,true);
    for(const name of ["All services","Netflix"])assert.equal(tiles.find(t=>t.name===name).clipped,false);
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  }
  console.log("PASS: uniform service buttons, single-line ellipsis and full accessible provider names at 320, 390, 768 and 1440px");
  await bottom();
  await card("Film 21").waitFor();
  assert.equal(await card("Film 20").count(),0);
  await bottom();
  await card("Film 58").waitFor();
  await top.click();
  await button(page.locator(".browse-tools"),"Series").click();
  await popular("series").waitFor();
  await bottom();
  await card("Show 21").waitFor();
  await bottom();
  await card("Show 58").waitFor();
  assert.equal(await card("Film 21").count(),0);
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  await top.click();
  await button(popular("series"),"View all").click();
  await card("Show 1").waitFor();
  calls.length=0;
  fail=true;
  await bottom();
  await card("Show 39").waitFor();
  assert.equal(await grid.count(),40);
  await card("Fixture Discovery Series").scrollIntoViewIfNeeded();
  const before=await page.evaluate(()=>scrollY);
  await card("Fixture Discovery Series").click();
  const dialog=page.getByRole("dialog");
  await dialog.waitFor();
  await page.keyboard.press("Escape");
  await dialog.waitFor({state:"detached"});
  assert.ok(Math.abs(await page.evaluate(()=>scrollY)-before)<3,"closing details moved the series grid");
  await bottom();
  await button(feed,"Retry").waitFor();
  assert.equal(await grid.count(),40);
  await button(feed,"Retry").click();
  await card("Show 58").waitFor();
  assert.equal(await grid.count(),59);
  assert.deepEqual(calls,[2,3,3]);
  await feed.getByText("End of results").waitFor();
  console.log("PASS: mobile movie and series shelves, continuous grid, deduplication, detail return and in-place retry");

  await top.click();
  await search.fill("Sparse");
  await feed.getByText("No new matches on recent pages.").waitFor();
  assert.equal(await grid.count(),0);
  await button(feed,"Load more").press("Enter");
  await card("Fixture Discovery Movie").waitFor();
  await card("Fixture Discovery Series").waitFor();
  assert.equal(await grid.count(),2);
  await page.waitForFunction(()=>document.activeElement?.classList.contains("open-title"));
  console.log("PASS: filtered pages paused, keyboard continuation focused the first new card and kept overlapping movie and series IDs distinct");

  await page.setViewportSize({width:1440,height:900});
  await button(page,"Clear search").click();
  await popular("series").waitFor();
  delay=true;
  await button(popular("series"),"View all").click();
  await card("Show 1").waitFor();
  await bottom();
  await Promise.race([started.promise, page.waitForTimeout(10000).then(()=>{throw new Error("Missing delayed page request")})]);
  await button(page.locator(".browse-tools"),"Movies").click();
  await popular("movies").waitFor();
  release.resolve();
  await button(popular("movies"),"View all").click();
  await card("Film 1").waitFor();
  await bottom();
  await card("Film 39").waitFor();
  assert.equal(await card("Show 21").count(),0);
  assert.equal(await grid.count(),40);
  await bottom();
  await card("Film 58").waitFor();
  await top.click();
  await button(page,"Netflix").click();
  await feed.getByRole("heading",{name:"Popular on Netflix"}).waitFor();
  await card("Fixture Discovery Movie").waitFor();
  await card("Fixture Second Movie").waitFor();
  await feed.getByText("End of results").waitFor();
  assert.equal(await grid.count(),2);
  console.log("PASS: desktop switch discarded stale results and Netflix loaded both pages");

  await page.reload();
  await popular("movies").waitFor();
  await page.setViewportSize({width:320,height:800});
  const browse = button(page,"Browse streaming services");
  await browse.evaluate(el => window.scrollBy(0, el.getBoundingClientRect().y - 30));
  const beforeFilter = await browse.boundingBox();
  await button(page,"Netflix").click();
  await feed.getByRole("heading",{name:"Popular on Netflix"}).waitFor();
  await feed.getByText("End of results").waitFor();
  assert.equal((await browse.boundingBox()).y,beforeFilter.y,"a short catalog must not move the service picker");
  console.log("PASS: short catalogs preserve the mobile service picker position");
  await page.setViewportSize({width:1440,height:900});

  await page.addInitScript(()=>{delete window.IntersectionObserver;});
  await page.reload();
  await popular("movies").waitFor();
  await button(popular("movies"),"View all").click();
  await card("Film 1").waitFor();
  await bottom();
  await button(feed,"Load more").press("Enter");
  await card("Film 39").waitFor();
  await page.waitForFunction(()=>document.activeElement?.getAttribute("aria-label")==="Details for Film 21");
  assert.equal(await grid.count(),40);
  assert.deepEqual(errors,[]);
  console.log("PASS: keyboard navigation works without IntersectionObserver");
} finally {
  shutdown();
  await browser?.close();
}
