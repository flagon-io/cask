import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {randomUUID} from "node:crypto";
import {chromium} from "playwright";

// Run only against a fresh disposable installation and a TMDB fixture.
const base=process.env.CASK_SMOKE_URL??"http://127.0.0.1:8080";
const tokenFile=process.env.CASK_SMOKE_SETUP_TOKEN_FILE??"./config/setup-token";
const browser=await chromium.launch({headless:true,executablePath:process.env.CASK_BROWSER_EXECUTABLE||undefined});
try{
  const page=await browser.newPage({viewport:{width:1280,height:900}});
  await page.goto(base);
  await page.getByRole("heading",{name:"Set up Cask",exact:true}).waitFor();
  const form=page.locator(".login-panel");
  const bounds=await form.boundingBox();
  assert.ok(bounds && bounds.width<=448 && Math.abs(bounds.x+bounds.width/2-640)<2,"setup form is centered");
  await page.getByText("Where do I find my setup code?",{exact:true}).click();
  await page.getByText('docker exec cask sh -c "cat /config/setup-token"',{exact:true}).waitFor();
  await page.getByText("Where do I find my setup code?",{exact:true}).click();
  await page.setViewportSize({width:390,height:844});
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),"setup fits mobile viewport");
  await page.setViewportSize({width:1280,height:900});
  const code=(await readFile(tokenFile,"utf8")).trim();
  await page.getByLabel("Name",{exact:true}).fill("Fixture owner");
  await page.getByLabel("Email",{exact:true}).fill(`setup-${randomUUID()}@example.test`);
  const password=page.locator('input[name="password"]');
  await password.fill("short");
  assert.equal(await password.evaluate(input=>input.validity.tooShort),true);
  await password.fill("cask42");
  assert.equal(await password.evaluate(input=>input.validity.valid),true);
  await page.getByLabel("Setup code",{exact:true}).fill(code);
  await page.getByRole("button",{name:"Create owner account"}).click();
  await page.getByRole("heading",{name:"Configure Cask",exact:true}).waitFor();
  if(process.env.CASK_TMDB_READ_TOKEN){
    await page.getByText("Your TMDB credential was supplied by your deployment.",{exact:true}).waitFor();
    assert.equal(await page.getByLabel("TMDB read access token").count(),0);
  }else{
    await page.getByLabel("TMDB read access token",{exact:true}).fill("fixture-tmdb-token");
    await page.getByRole("button",{name:"Verify and save token",exact:true}).click();
    await page.getByText("Your TMDB credential is saved.",{exact:true}).waitFor();
  }
  await page.setViewportSize({width:390,height:844});
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth));
  await page.getByRole("button",{name:"Continue",exact:true}).click();
  await page.getByRole("heading",{name:"Acquisition",exact:true}).waitFor();
  assert.equal(await page.getByRole("navigation",{name:"Main navigation"}).count(),0,"setup is a standalone flow");
  await page.getByRole("button",{name:"Add download client",exact:true}).click();
  await page.getByLabel("Type",{exact:true}).selectOption("deluge");
  await page.getByLabel("Name",{exact:true}).fill("My Deluge");
  await page.getByLabel("Endpoint URL").fill((process.env.CASK_FIXTURE_BASE??"http://arr-fixture:7878")+"/deluge");
  await page.getByLabel("Password",{exact:true}).fill("deluge");
  assert.equal(await page.getByLabel("Username",{exact:true}).count(),0);
  await page.getByRole("button",{name:"Save connection",exact:true}).click();
  const deluge=page.locator("article",{has:page.getByRole("heading",{name:"My Deluge",exact:true})});
  await deluge.getByRole("button",{name:"Test connection",exact:true}).click();
  await deluge.getByText("Transfer queue reachable",{exact:true}).waitFor();
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),"download client form fits mobile viewport");
  await page.getByRole("button",{name:"Finish later",exact:true}).click();
  await page.getByRole("heading",{name:"Discover",exact:true}).waitFor();
  assert.ok(await page.getByRole("button",{name:"Activity",exact:true}).isVisible());
  await page.getByRole("button",{name:"Settings",exact:true}).click();
  await page.getByRole("button",{name:/^Setup Metadata/}).click();
  await page.getByText(process.env.CASK_TMDB_READ_TOKEN?"Your TMDB credential was supplied by your deployment.":"Your TMDB credential is saved.",{exact:true}).waitFor();
  await page.getByRole("button",{name:"Discover",exact:true}).click();
  const movie=page.locator("article",{has:page.getByRole("heading",{name:"Fixture Second Movie",exact:true})});
  await movie.getByRole("button",{name:"Request",exact:true}).click();
  await page.getByRole("dialog").getByRole("button",{name:"Request movie",exact:true}).click();
  await page.getByRole("dialog").waitFor({state:"detached"});
  await page.getByRole("button",{name:"View requests",exact:true}).click();
  const request=page.locator("article",{has:page.getByRole("heading",{name:"Fixture Second Movie",exact:true})});
  await request.getByRole("button",{name:"Approve",exact:true}).click();
  await request.getByText("Awaiting fulfillment",{exact:true}).waitFor();
  assert.equal(await request.getByRole("button",{name:"Queue delegation",exact:true}).count(),0);
  console.log("PASS: new owner, metadata provisioning, Deluge without Arr, mobile, skip and resume, standalone request approval");
}finally{await browser.close();}
