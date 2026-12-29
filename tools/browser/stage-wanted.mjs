// Only for the isolated manager-to-Deluge test. No network or host mounts.
import assert from "node:assert/strict";
import {createServer} from "node:http";
import {once} from "node:events";
import {mkdir,writeFile,stat} from "node:fs/promises";
import {button,restart,split} from "./transfer-setup.mjs";
import {seed,readBack} from "./torrent-peer.mjs";

export async function managers(){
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
  return {server,reads,file};
}

export async function stageWanted({app,owner,member,fixture,movie,pack,transfers,waitForTorrent}){
  await owner.bringToFront();
  const base="http://127.0.0.1:8080";
  await button(owner,"Settings").click();
  const report=owner.waitForResponse(r=>r.url().includes("/api/v1/catalog/comparison"));
  await owner.getByRole("button",{name:/Compare libraries/}).click();
  const comparison=await (await report).json();
  assert.equal(comparison.counts.manager_only,4);
  const panel=owner.locator(".stage-wanted");
  await panel.locator("summary").click();
  await button(panel,"Select 2 titles").click();
  for(const kind of ["Movie","Series"]){
    const controls=panel.locator("details").filter({hasText:kind+" quality"}).first();
    await controls.locator("summary").first().click();
    await controls.getByLabel("Min MiB",{exact:true}).fill("1");
    await controls.locator("summary").first().click();
  }
  await panel.getByLabel("Import completed videos after resuming").check();
  await panel.getByLabel("Prefer season packs").check();
  assert.ok(await owner.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  const path="/api/v1/monitors/manager-selection";
  const [response]=await Promise.all([
    owner.waitForResponse(r=>r.url().endsWith(path)),
    button(panel,"Stage 2 paused").click(),
  ]);
  assert.equal(response.status(),200);
  await panel.getByText(/^2 staged in Wanted/).waitFor();
  const body=response.request().postDataJSON();
  const post=async(page,data)=>{
    const {token}=await (await page.request.get(base+"/api/auth/token")).json();
    return page.request.post(base+path,{headers:{Authorization:"Bearer "+token},data});
  };
  assert.equal((await post(member,body)).status(),403);
  assert.equal((await post(owner,{...body,items:body.items.map(i=>({...i,tmdb_id:1001}))})).status(),409);
  assert.equal((await (await post(owner,body)).json()).count,0);
  assert.equal(fixture.reads.size,2);
  app=await restart(app);
  await owner.goto(base+"/#wanted");
  await owner.reload();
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
