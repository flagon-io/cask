// Only for the isolated manager-to-Deluge test. No network or host mounts.
import assert from "node:assert/strict";
import {createServer} from "node:http";
import {once} from "node:events";
import {mkdir,writeFile,stat,copyFile,readFile} from "node:fs/promises";
import {button,restart,split} from "./transfer-setup.mjs";
import {seed,readBack} from "./torrent-peer.mjs";

const series="Fixture Discovery Series (2024) {tmdb-2000}";
const dir="/data/media/tv/"+series+"/Season 02";
const fileFor=n=>dir+"/"+series+" - S02E0"+n+".webm";

export async function managers(partial){
  assert.equal(split,false);
  const file="/config/integrations/sources.json";
  const routes={
    "/movies/api/v3/movie":[
      {id:1,title:"Fixture Automatic Movie",tmdbId:1003,monitored:true,hasFile:false},
      {id:2,title:"Has file",tmdbId:1001,monitored:true,hasFile:true},
      {id:3,title:"Ignored",tmdbId:1002,monitored:false,hasFile:false},
    ],
    "/shows/api/v3/series":[
      {id:1,title:"Fixture Discovery Series",tmdbId:2000,tvdbId:202,monitored:true,statistics:{episodeFileCount:0}},
    ],
  };
  if(partial){
    const show=routes["/shows/api/v3/series"][0];
    show.statistics={episodeFileCount:1,totalEpisodeCount:4};
    routes["/shows/api/v3/series/1"]=show;
    routes["/shows/api/v3/episode"]=[0,1,2,3].map(n=>({
      id:10+n,seriesId:1,seasonNumber:n?2:1,episodeNumber:n||1,
      airDateUtc:["2024-01-01","2025-01-01","2025-01-08","2025-01-15"][n]+"T12:00:00Z",
      hasFile:n===0,monitored:n!==3,
    }));
    await mkdir(dir,{recursive:true});
    await copyFile("/tmp/episode2.webm",fileFor(2));
  }
  const reads=new Set();
  const server=createServer((req,res)=>{
    assert.equal(req.method,"GET");
    assert.equal(req.headers["x-api-key"],"fixture-only");
    const path=new URL(req.url,"http://localhost").pathname;
    if(!routes[path])return res.writeHead(404).end();
    reads.add(path);
    res.setHeader("Content-Type","application/json");
    res.end(JSON.stringify(routes[path]));
  });
  server.listen(0,"127.0.0.1");
  await once(server,"listening");
  const sources=["movies","shows"].map(id=>({
    id,name:id,kind:id==="movies"?"radarr":"sonarr",apiKey:"fixture-only",
    url:"http://127.0.0.1:"+server.address().port+"/"+id,
  }));
  // A populated local library makes the comparison complete.
  await mkdir("/data/media/Movies",{recursive:true});
  await writeFile("/data/media/Movies/Existing (2020) {tmdb-102}.mkv","fixture",{flag:"wx"});
  await mkdir("/config/integrations",{recursive:true});
  await writeFile(file,JSON.stringify({sources}),{mode:0o600,flag:"wx"});
  return {server,reads,file,episodes:routes["/shows/api/v3/episode"]};
}

export async function stageWanted({app,owner,member,fixture,chooseFile,gap,movie,pack,transfers,waitForTorrent}){
  await owner.bringToFront();
  const base="http://127.0.0.1:8080";
  await button(owner,"Settings").click();
  const report=owner.waitForResponse(r=>r.url().includes("/api/v1/catalog/comparison"));
  await owner.getByRole("button",{name:/Compare libraries/}).click();
  const comparison=await (await report).json();
  if(gap){
    assert.equal(comparison.counts.shared,1);
    const group=owner.locator(".compare-group").filter({hasText:"Fixture Discovery Series"});
    await group.locator("summary").first().click();
    await button(group,"Check episodes").click();
  }else assert.equal(comparison.counts.manager_only,4);
  const panel=owner.locator(gap?".episode-comparison .stage-wanted":".stage-wanted");
  await panel.locator("summary").first().click();
  await button(panel,gap?"Select 1 episode":"Select 2 titles").click();
  if(gap)await panel.getByText(/S02E01 \/ 2025-01-01/).waitFor();
  for(const kind of gap?["Series"]:["Movie","Series"]){
    const controls=panel.locator("details").filter({hasText:kind+" quality"}).first();
    await controls.locator("summary").first().click();
    await controls.getByLabel("Min MiB",{exact:true}).fill("1");
    await controls.locator("summary").first().click();
  }
  await panel.getByLabel("Import completed videos after resuming").check();
  if(!gap)await panel.getByLabel("Prefer season packs").check();
  assert.ok(await owner.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  const path=gap?"/api/v1/monitors/sonarr-episodes":"/api/v1/monitors/manager-selection";
  const [response]=await Promise.all([
    owner.waitForResponse(r=>r.url().endsWith(path)),
    button(panel,gap?"Stage 1 paused":"Stage 2 paused").click(),
  ]);
  assert.equal(response.status(),200,JSON.stringify(await response.json()));
  await panel.getByText(gap?/^1 staged in Wanted/:/^2 staged in Wanted/).waitFor();
  const body=response.request().postDataJSON();
  const post=async(page,data)=>{
    const {token}=await (await page.request.get(base+"/api/auth/token")).json();
    return page.request.post(base+path,{headers:{Authorization:"Bearer "+token},data});
  };
  assert.equal((await post(member,body)).status(),403);
  if(gap){
    const ep=fixture.episodes[1];
    ep.monitored=false;
    assert.equal((await post(owner,body)).status(),409);
    ep.monitored=true;
    for(const n of [2,3]){
      const episodes=[{episode:n,sonarr_id:10+n,air_date_utc:fixture.episodes[n].airDateUtc}];
      assert.equal((await post(owner,{...body,selection:{...body.selection,episodes}})).status(),409);
    }
  }else assert.equal((await post(owner,{...body,items:body.items.map(i=>({...i,tmdb_id:1001}))})).status(),409);
  assert.equal((await (await post(owner,body)).json()).count,0);
  assert.equal(fixture.reads.size,gap?4:2);
  app=await restart(app);
  await owner.goto(base+"/#wanted");
  await owner.reload();
  if(gap){
    const row=owner.locator("article.monitor-row");
    await button(row,"Resume").waitFor();
    assert.equal(await row.count(),1);
    assert.match(await row.innerText(),/S02E01/);
    assert.deepEqual(await transfers(),[]);
    assert.equal(gap.fetches,0);
    await writeFile(fixture.file,JSON.stringify({sources:[]}));
    await restart(app);
    await owner.reload();
    await button(row,"Resume").click();
    await waitForTorrent(gap,240);
    const peer=await seed(gap);
    peer.finish();
    try{
      if(chooseFile)await chooseFile(member,gap,row);
      await row.getByText("Imported",{exact:true}).waitFor({timeout:90000});
    }
    finally{peer.close();}
    assert.equal((await transfers()).length,1);
    assert.ok(await readBack(gap)>0);
    assert.ok((await stat(fileFor(1))).nlink>=2);
    assert.ok((await readFile(fileFor(1))).equals(await readFile("/tmp/movie.webm")));
    assert.deepEqual(await readFile(fileFor(2)),await readFile("/tmp/episode2.webm"));
    await assert.rejects(stat(fileFor(3)),{code:"ENOENT"});
    console.log("PASS: only the verified Sonarr gap survived restart paused and resumed to a seeding Deluge import");
    return;
  }
  const film=owner.locator("article.monitor-row").filter({hasText:"Fixture Automatic Movie"});
  const follow=owner.locator(".follow-row").filter({hasText:"Fixture Discovery Series"});
  await button(film,"Resume").waitFor();
  await button(follow,"Resume discovery").waitFor();
  assert.deepEqual(await transfers(),[]);
  assert.equal(pack.fetches+movie.fetches,0);
  console.log("PASS: read-only manager selection survived restart paused, denied member and stale IDs and ignored repeats");

  // Retire only the generated connections in this disposable test installation.
  await writeFile(fixture.file,JSON.stringify({sources:[]}));
  await restart(app);
  await owner.reload();
  await button(film,"Resume").click();
  await button(follow,"Resume discovery").click();
  for(const release of [movie,pack]){
    await waitForTorrent(release,240);
    const peer=await seed(release);
    peer.finish();
    try{
      const monitors=release===movie?[film]:[1,2,3].map(n=>owner.locator("article.monitor-row").filter({hasText:"S02E0"+n}));
      for(const row of monitors)await row.getByText("Imported",{exact:true}).waitFor({timeout:90000});
    }finally{peer.close();}
    assert.equal(release.fetches,1);
    assert.ok(await readBack(release)>0);
  }
  assert.equal((await transfers()).length,2);
  const title="Fixture Automatic Movie (2024) {tmdb-1003}";
  assert.ok((await stat("/data/media/movies/"+title+"/"+title+".webm")).nlink>=2);
  console.log("PASS: explicit resume after retiring the fixture managers imported a movie and three episodes and kept both torrents seeding");
}
