// A real ten-bit HEVC / E-AC-3 file, a private player and an offline peer.
import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {chromium} from "playwright";
import {indexer,torrent,seed} from "./torrent-peer.mjs";
import {run,startCask,button,row,session,configure,shutdown} from "./transfer-setup.mjs";

const title="Fixture.Automatic.Movie.2024.1080p.WEB";
const bytes=await readFile("/tmp/movie.mkv");
const movie={query:"Fixture Automatic Movie 2024",title,tmdb:1003,...torrent(title+".mkv",[{bytes}])};
const server=await indexer([movie]);
let browser,peer;
try{
  run("node",["arr-fixture.mjs"]);
  run("/torrent",[],{CASK_TORRENT_OFFLINE:"true"});
  await startCask(3);
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  const owner=await session(browser,true);
  await configure(owner,"cask_torrent");
  const member=await session(browser,false);
  const segments=new Map();
  member.on("response",res=>{
    if(!res.url().includes("/playback/transfers/"))return;
    const u=new URL(res.url());
    if(u.pathname.endsWith("/format"))console.log("Stream probe",res.status());
    if(!u.searchParams.has("segment"))return;
    const index=Number(u.searchParams.get("segment"));
    console.log("Stream segment",index,res.status());
    if(res.status()===200)segments.set(index,res.url());
  });
  await button(row(member),"Request").click();
  await button(member.getByRole("dialog"),"Request and watch").click();
  await member.getByText("Waiting for approval",{exact:true}).waitFor();
  await member.getByLabel("Watch without saving progress").check();
  await button(owner,"View requests").click();
  await button(row(owner),"Approve").click();
  await member.bringToFront();
  await member.getByText("Buffering start and index",{exact:true}).waitFor({timeout:45000});
  peer=await seed(movie,true);
  await member.getByText(/Server conversion/).waitFor({timeout:25000});
  await member.waitForFunction(()=>{
    const v=document.querySelector("video");
    return v?.videoHeight===720 && v.currentTime>0.5;
  },null,{timeout:25000});
  assert.ok(movie.bytesSent>0 && movie.bytesSent<bytes.length);
  assert.ok(segments.has(0));
  const source=new URL(segments.get(0));
  assert.equal((await fetch(source)).status,401);
  console.log("PASS: converted HEVC and E-AC-3 before the middle arrived",movie.bytesSent,bytes.length);
  peer.finish();
  await member.locator("video").evaluate(v=>{v.currentTime=16.2});
  await member.waitForFunction(()=>{
    const v=document.querySelector("video");
    return v?.videoHeight===720 && !v.seeking && v.currentTime>16.5;
  },null,{timeout:30000});
  assert.ok(segments.has(8));
  await member.keyboard.press("Escape");
  await member.locator("video").waitFor({state:"detached"});
  const {token}=await (await member.request.get(source.origin+"/api/auth/token")).json();
  const response=await member.request.get(source.origin+source.pathname.replace(/stream$/,"progress"),{headers:{Authorization:"Bearer "+token}});
  assert.equal(response.status(),200);
  assert.equal((await response.json()).progress,undefined);
  console.log("PASS: converted seek and private playback without saved position");
} finally {
  peer?.close();
  server.close();
  await browser?.close();
  shutdown();
}
