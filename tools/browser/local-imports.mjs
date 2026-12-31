// Disposable shared mount, generated videos and loopback TMDB only.
import assert from "node:assert/strict";
import {mkdir,stat,writeFile,symlink} from "node:fs/promises";
import {chromium} from "playwright";
import {run,startCask,session,button,restart,shutdown,video} from "./transfer-setup.mjs";

const base="http://127.0.0.1:8080";
const intake="/data/torrents/imports/";
const api=base+"/api/v1/monitors/local-imports";
let browser;
try{
  await mkdir(intake+"batch",{recursive:true});
  const show="Fixture Discovery Series (2024)/Season 02";
  await mkdir(intake+show,{recursive:true});
  const movieFolder="Fixture Second Movie (2026) Extended Edition";
  await mkdir(intake+movieFolder);
  const movie=movieFolder+"/Fixture.Second.Movie.2026.Extended.720p.webm";
  const combined="Fixture.Discovery.Series.S03E01E02.webm";
  const set="Fixture.Discovery.Movie.2025.Directors.Cut";
  const discs=[set+".Disc.1.of.2.webm",set+".Disc.2.of.2.webm"];
  const sources=[combined,"feature.webm","batch/S02E01.webm","batch/return.webm",movie,show+"/S02E03.webm"];
  const missing="Unfinished.Movie.2021.CD1.of.2.webm";
  for(const name of [...sources,...discs,missing,"batch/sample.webm"])await writeFile(intake+name,video,{flag:"wx"});
  await symlink(intake+"feature.webm",intake+"alias.webm");
  run("node",["arr-fixture.mjs"]);
  const app=await startCask(2);
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  const owner=await session(browser,true);
  const member=await session(browser,false);
  const auth=async p=>({Authorization:"Bearer "+(await (await p.request.get(base+"/api/auth/token")).json()).token});
  const headers=await auth(member);
  for(const sub of ["files","jobs"])assert.equal((await member.request.get(api+"/"+sub,{headers})).status(),403);
  await owner.bringToFront();
  await owner.goto(base+"/#library");
  await owner.reload();
  await button(owner,"Import files").click();
  const dialog=owner.getByRole("dialog",{name:"Import files"});
  const [list]=await Promise.all([
    owner.waitForResponse(r=>r.url()===api+"/files"),
    button(dialog,"Scan folder").click()
  ]);
  assert.equal(list.status(),200);
  const files=await list.json();
  assert.deepEqual(files.files.map(f=>f.name).sort(),[...sources,set,missing].sort());
  const incomplete=dialog.getByRole("checkbox",{name:/Unfinished.*Missing disc 2 of 2/});
  await incomplete.waitFor();
  assert.ok(await incomplete.isDisabled());
  assert.deepEqual(files.files.find(f=>f.name===set).parts,discs);
  await dialog.getByText("2 discs in one movie folder",{exact:true}).waitFor();
  assert.ok(!JSON.stringify(files).includes("/data/"));
  await button(dialog,"Select visible").click();
  const [match]=await Promise.all([
    owner.waitForResponse(r=>r.url()===api+"/match"),
    button(dialog,"Auto-match selected (7)").click()
  ]);
  assert.equal(match.status(),200);
  assert.equal((await member.request.post(match.url(),{headers,data:match.request().postDataJSON()})).status(),403);
  const matches=(await match.json()).items;
  assert.deepEqual(matches.flatMap(i=>i.choice?[i.choice.tmdb_id]:[]).sort(),[1000,1001,2000,2000]);
  const single=matches.find(i=>i.choice?.tmdb_id===1001).choice;
  assert.equal(single.movie_edition,"extended");
  const movieSet=matches.find(i=>i.choice?.tmdb_id===1000).choice;
  assert.equal(movieSet.part_count,2);
  assert.equal(movieSet.movie_edition,"directors_cut");
  const span=matches.find(i=>i.choice?.season===3).choice;
  assert.equal(span.episode,1);
  assert.equal(span.episode_end,2);
  await dialog.getByText("S03E01-E02 in one file",{exact:true}).waitFor();
  await dialog.getByText(/3 files need manual matching/).waitFor();
  await dialog.getByText(/Fixture Second Movie.*TMDB 1001/).waitFor();
  await dialog.getByText(/Fixture Discovery Series.*Unselected.*TMDB 2000/).waitFor();
  assert.ok(await dialog.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  await dialog.getByRole("checkbox",{name:/feature.webm/}).check();
  await button(dialog,"Match selected (1)").click();
  await dialog.getByLabel("Find a title").fill("#1003");
  await dialog.getByRole("button",{name:/Fixture Automatic Movie.*TMDB 1003/}).click();
  // Reassign the combined file manually and keep its exact range.
  await button(dialog.getByRole("listitem").filter({hasText:combined}),"Remove").click();
  await button(dialog,"Select visible").click();
  await button(dialog,"Match selected (3)").click();
  await dialog.getByLabel("Find a title").fill("#2000");
  await dialog.getByRole("button",{name:/Fixture Discovery Series.*TMDB 2000/}).click();
  await dialog.getByText("S03E01-E02 in one file",{exact:true}).waitFor();
  assert.ok(await dialog.getByLabel("episode for batch/S02E01.webm").isDisabled());
  await dialog.getByLabel("season for batch/return.webm").fill("2");
  await dialog.getByLabel("episode for batch/return.webm").fill("2");
  const [response]=await Promise.all([
    owner.waitForResponse(r=>r.url()===api+"/review"),
    button(dialog,"Review destinations").click(),
  ]);
  assert.equal(response.status(),200);
  const preview=await response.json();
  assert.equal(preview.items.length,7);
  const parts=preview.items.find(i=>i.name===set).parts;
  assert.deepEqual(parts.map(p=>p.name),discs);
  for(const [i,part] of parts.entries()){
    assert.ok(part.destination.endsWith(" - Disc "+(i+1)+" of 2 {edition-Director's Cut}.webm"));
    await dialog.getByText(part.destination,{exact:true}).waitFor();
  }
  assert.ok(preview.items.find(i=>i.name===movie).destination.endsWith(" {edition-Extended}.webm"));
  const conflict={choices:[{...single,movie_edition:"theatrical"}]};
  assert.equal((await owner.request.post(response.url(),{headers:await auth(owner),data:conflict})).status(),409);
  const wrongCut={choices:[{...movieSet,movie_edition:"theatrical"}]};
  assert.equal((await owner.request.post(response.url(),{headers:await auth(owner),data:wrongCut})).status(),409);
  const unconfirmed={choices:[{...movieSet,part_count:undefined}]};
  assert.equal((await owner.request.post(response.url(),{headers:await auth(owner),data:unconfirmed})).status(),409);
  const double=preview.items.find(v=>v.name===combined);
  assert.ok(double.destination.endsWith("S03E01-E02.webm"));
  assert.equal(double.episode_title,"E01 Double feature / E02 Finale");
  const truncated={choices:[{...span,episode_end:undefined}]};
  assert.equal((await owner.request.post(response.url(),{headers:await auth(owner),data:truncated})).status(),409);
  assert.ok(preview.shared);
  assert.equal((await member.request.post(response.url(),{headers,data:response.request().postDataJSON()})).status(),403);
  const queue=button(dialog,"Queue imports (7)");
  await queue.waitFor();
  assert.ok(await queue.isDisabled());
  assert.ok(await dialog.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  await dialog.getByLabel(/I verified the titles/).check();
  const [saved]=await Promise.all([
    owner.waitForResponse(r=>r.url()===api&&r.request().method()==="PUT"),
    queue.click(),
  ]);
  assert.equal(saved.status(),200);
  const data=saved.request().postDataJSON();
  assert.equal((await member.request.put(api,{headers,data})).status(),403);
  assert.equal((await owner.request.put(api,{headers:await auth(owner),data})).status(),200);
  await dialog.getByText("imported",{exact:true}).nth(6).waitFor({timeout:55000});
  assert.equal(await dialog.getByRole("listitem").count(),7);
  for(const item of preview.items.flatMap(v=>v.parts??[v])){
    const dst=await stat("/data/media/"+item.destination,{bigint:true});
    const src=await stat(intake+item.name,{bigint:true});
    assert.equal(dst.dev,src.dev);
    assert.equal(dst.ino,src.ino);
  }
  console.log("PASS: admin-only mixed batch, automatic movie and episode suggestions, manual episode assignment, replay and hardlinks");
  await restart(app,null,null,2);
  await owner.reload();
  await button(owner,"Import files").click();
  await button(dialog,"Recent jobs").click();
  await dialog.getByText("imported",{exact:true}).nth(6).waitFor();
  await button(dialog,"Files").click();
  await button(dialog,"Scan folder").click();
  await dialog.getByLabel(/Show queued and previously imported files/).check();
  await dialog.getByRole("checkbox",{name:/feature.webm.*imported/}).waitFor();
  await member.bringToFront();
  await member.goto(base+"/#library");
  await member.reload();
  await button(member,"Fixture Second Movie").waitFor();
  await button(member,"Fixture Automatic Movie").waitFor();
  assert.equal(await button(member,"Import files").count(),0);
  await button(member,"Fixture Discovery Movie").click();
  await button(member,"Watch in Cask").click();
  const moviePlayer=member.getByRole("dialog",{name:/Playing Fixture Discovery Movie/});
  await button(moviePlayer,"Next Director's Cut / Part 2 of 2").click();
  await moviePlayer.getByText("Director's Cut / Part 2 of 2",{exact:true}).waitFor();
  await member.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
  console.log("PASS: split movie reviewed as one job, both hardlinks verified and the second disc played after restart");
  await member.goto(base+"/#library");
  await member.reload();
  await button(member,"Fixture Discovery Series").click();
  await button(member,"Watch in Cask").click();
  const player=member.getByRole("dialog",{name:/Playing Fixture Discovery Series/});
  await player.getByText("S02E01",{exact:true}).waitFor();
  await button(player,"Next S02E02").click();
  await player.getByText("S02E02",{exact:true}).waitFor();
  await button(player,"Next S02E03").click();
  await player.getByText("S02E03",{exact:true}).waitFor();
  await button(player,"Next S03E01-E02").click();
  await player.getByText("S03E01-E02",{exact:true}).waitFor();
  await member.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
  console.log("PASS: local import history and member playback of single and combined episodes survived restart without a download client");
}finally{
  shutdown();
  await browser?.close();
}
