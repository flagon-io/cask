import assert from "node:assert/strict";
import { mkdir, writeFile, readFile, stat } from "node:fs/promises";
import { chromium } from "playwright";
import { button, session, startCask, shutdown, run, video } from "./transfer-setup.mjs";

const root = "/data/media/";
let browser;
try {
  const movie = root+"Films/First Light (2024).webm";
  await mkdir(root+"Films",{recursive:true});
  await mkdir(root+"Shows",{recursive:true});
  await writeFile(movie,video,{flag:"wx"});
  const before=await stat(movie);
  process.env.CASK_MOVIE_FOLDERS="Films";
  process.env.CASK_TV_FOLDERS="Shows";
  run("node",["arr-fixture.mjs"]);
  await startCask(2);
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  const owner=await session(browser,true);
  await button(owner,"Library").click();
  const state=owner.getByRole("region",{name:"Media folders"});
  await state.getByText("Watching media folders").waitFor();
  await state.getByText("1 movie file · 0 TV files").waitFor();
  await button(owner,"First Light").waitFor();
  assert.ok(await owner.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  const viewer=await session(browser,false);
  await viewer.bringToFront();
  await button(viewer,"Library").click();
  await button(viewer,"First Light").waitFor();
  assert.equal(await button(viewer,"File history").count(),0);
  const episode=root+"Shows/Still River/Season 01/Still River.S01E01.webm";
  await mkdir(root+"Shows/Still River/Season 01",{recursive:true});
  await writeFile(episode,video,{flag:"wx"});
  await button(viewer,"Still River").waitFor({timeout:30000});
  await button(viewer,"First Light").click();
  await button(viewer,"Watch in Cask").click();
  await viewer.waitForFunction(()=>document.querySelector("video")?.currentTime>0.3);
  assert.equal((await stat(movie)).mtimeMs,before.mtimeMs);
  assert.deepEqual(await readFile(movie),video);
  assert.deepEqual(await readFile(episode),video);
  console.log("PASS: fresh startup, custom roots, live member library refresh and playback without a manual scan or import");
} finally {
  await browser?.close();
  shutdown();
}
