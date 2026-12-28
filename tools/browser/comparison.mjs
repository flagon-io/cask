// Only run in the disposable browser image with external networking disabled.
import assert from "node:assert/strict";
import {mkdir, writeFile} from "node:fs/promises";
import {createServer} from "node:http";
import {once} from "node:events";
import {chromium} from "playwright";
import {run, startCask, session, button, shutdown} from "./transfer-setup.mjs";

const apiKey = "fixture-only";
const calls = [];
const series={id:5,title:"Coverage series",tvdbId:205,tmdbId:305,monitored:true,statistics:{episodeFileCount:2,totalEpisodeCount:4}};
const episodeReads=[];
const routes = {
  "/shows/api/v3/series/5":series,
  "/shows/api/v3/episode?seriesId=5":[1,2,3,4].map(id=>({
    id,seriesId:5,seasonNumber:id===4?0:1,episodeNumber:id,monitored:id!==4,hasFile:id<=2,airDateUtc:"2025-01-01T00:00:00Z",
  })),
  "/movies/api/v3/movie": [
    {id:1, title:"Shared movie", tmdbId:100, hasFile:true, monitored:true},
    {id:2, title:"Missing movie", tmdbId:101, hasFile:false, monitored:true},
  ],
  "/shows/api/v3/series": [{id:1,title:"First series",tvdbId:201,tmdbId:301},series],
  "/other/api/v3/series": [{id:1,title:"Second series",tvdbId:201,tmdbId:302}],
};
const managers = createServer((req,res) => {
  calls.push(req.method);
  if(req.url.includes('/episode?'))episodeReads.push(req.url);
  if (req.method !== "GET" || req.headers["x-api-key"] !== apiKey || !routes[req.url]) {
    res.writeHead(403);
    return res.end();
  }
  res.setHeader("Content-Type","application/json");
  res.end(JSON.stringify(routes[req.url]));
});
let browser;
try {
  managers.listen(0,"127.0.0.1");
  await once(managers,"listening");
  const sources = ["movies","shows","other"].map(id => ({
    id, name:"Fixture "+id, kind:id==="movies"?"radarr":"sonarr", apiKey,
    url:"http://127.0.0.1:"+managers.address().port+"/"+id,
  }));
  await mkdir("/config/integrations",{recursive:true});
  await writeFile("/config/integrations/sources.json",JSON.stringify({sources}),{mode:0o600});
  await mkdir("/data/media/Movies",{recursive:true});
  await writeFile("/data/media/Movies/Shared movie (2024) {tmdb-100}.mkv","fixture");
  await writeFile("/data/media/Movies/Local movie (2024) {tmdb-102}.mkv","fixture");
  const folder="/data/media/TV/Coverage series {tmdb-305}";
  await mkdir(folder,{recursive:true});
  for(const n of [1,3])await writeFile(folder+"/Coverage.S01E0"+n+".mkv","fixture");
  run("node",["arr-fixture.mjs"]);
  await startCask(2);
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  const page=await session(browser,true);
  await button(page,"Settings").click();
  const report=page.waitForResponse(r=>r.url().includes("/api/v1/catalog/comparison"));
  await page.getByRole("button",{name:/Compare libraries/}).click();
  const response=await report;
  assert.equal(response.status(),200);
  const data=await response.json();
  assert.ok(data.managers_read_only);
  assert.deepEqual(data.counts,{shared:2,library_only:1,manager_only:1,conflict:1});
  await page.getByText("Radarr and Sonarr writes blocked.").waitFor();
  assert.equal(episodeReads.length,0);
  const coverage=page.locator(".compare-group").filter({hasText:"Coverage series"});
  await coverage.locator("summary").click();
  const read=page.waitForResponse(r=>r.url().includes("/comparison/episodes"));
  await button(coverage,"Check episodes").click();
  const checked=await read;
  assert.equal(checked.status(),200);
  await coverage.getByText("2 in Sonarr / 2 in library / 2 file differences").waitFor();
  assert.equal(episodeReads.length,1);
  const table=coverage.getByRole("table",{name:"Episode coverage"});
  await table.getByText("S00E04").waitFor();
  await coverage.getByRole("combobox",{name:"Season coverage"}).click();
  await page.getByRole("option",{name:"Season 1",exact:true}).click();
  assert.equal(await table.getByText("S00E04").count(),0);
  await coverage.getByRole("combobox",{name:"Episode filter"}).click();
  await page.getByRole("option",{name:"File differences (2)"}).click();
  await table.getByText("S01E01").waitFor({state:"hidden"});
  assert.equal(await table.locator("tbody tr").count(),2);
  await table.locator("tr").filter({hasText:"S01E02"}).getByText("No file",{exact:true}).waitFor();
  await table.locator("tr").filter({hasText:"S01E03"}).getByText("File",{exact:true}).waitFor();
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  assert.equal(episodeReads.length,1);
  console.log("PASS: matching file totals exposed both episode discrepancies with one series read and mobile filters");
  await button(page,"ID conflict 1").click();
  const groups=page.locator(".compare-group");
  await groups.locator("summary").first().click();
  await groups.getByText(/TMDB 301/).waitFor();
  await groups.getByText(/TMDB 302/).waitFor();
  assert.equal(await groups.count(),1);
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  await button(page,"Manager only 1").click();
  await groups.locator("summary").filter({hasText:"Missing movie"}).click();
  await groups.getByText(/Monitored .*0 files/).waitFor();
  const member=await session(browser,false);
  const base="http://127.0.0.1:8080";
  const {token}=await (await member.request.get(base+"/api/auth/token")).json();
  const denied=await member.request.get(base+"/api/v1/catalog/comparison",{
    headers:{Authorization:"Bearer "+token,"X-Cask-Admin":"true"},
  });
  assert.equal(denied.status(),403);
  const deniedEpisodes=await member.request.get(checked.url(),{headers:{Authorization:"Bearer "+token,"X-Cask-Admin":"true"}});
  assert.equal(deniedEpisodes.status(),403);
  assert.equal(episodeReads.length,1);
  assert.ok(calls.length>=3 && calls.every(method=>method==="GET"));
  console.log("PASS: mobile manager comparison, conflicting IDs, missing files, member denial and GET-only upstream traffic");
} finally {
  await browser?.close();
  shutdown();
  managers.close();
}
