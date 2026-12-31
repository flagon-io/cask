// Only for the isolated manager-to-Deluge test. No network or host mounts.
import assert from "node:assert/strict";
import {createServer} from "node:http";
import {once} from "node:events";
import {mkdir,writeFile,stat,copyFile,readFile} from "node:fs/promises";
import {button,restart,split} from "./transfer-setup.mjs";
import {choose} from "./select.mjs";
import {seed,readBack} from "./torrent-peer.mjs";

const series="Fixture Discovery Series (2024) {tmdb-2000}";
const dir="/data/media/tv/"+series+"/Season 02";
const fileFor=n=>dir+"/"+series+" - S02E0"+n+".webm";

export async function managers(partial,acrossSeasons){
  assert.equal(split,false);
  const file="/config/integrations/sources.json";
  const orders=[{id:1,name:"Preferred WEB",cutoff:1000,items:[
    {quality:{name:"DVD"},allowed:true},
    {quality:{name:"HDTV-1080p"},allowed:true},
    {id:1000,name:"WEB",allowed:true,items:[
      {quality:{name:"WEBRip-1080p"},allowed:false},
      {quality:{name:"WEBDL-1080p"},allowed:false},
    ]},
    {quality:{name:"Bluray-1080p"},allowed:false},
  ]}];
  const formats=[
    {id:7,name:"Preferred web",specifications:["\\bweb\\b","\\bweb dl\\b"].map(value=>({
      implementation:"ReleaseTitleSpecification",required:false,negate:false,fields:[{name:"value",value}],
    }))},
    {id:9,name:"Avoid dubbed",specifications:[{implementation:"ReleaseTitleSpecification",required:true,negate:false,fields:[{name:"value",value:"\\bdubbed\\b"}]}]},
  ];
  const spec=(kind,value,required=false,negate=false)=>({
    implementation:kind+"Specification",fields:[{name:"value",value}],required,negate,
  });
  const clean=(dl,rip)=>({id:11,name:"Clean HD web",specifications:[
    spec("ReleaseTitle","\\bweb\\b",true),spec("ReleaseTitle","\\bdubbed\\b",true,true),
    spec("Resolution",1080),spec("Source",dl),spec("Source",rip),
    spec("ReleaseGroup","^FixtureTeam$",true),
    {implementation:"SizeSpecification",fields:[{name:"max",value:1},{name:"min",value:0}]},
    spec("Language",-2,true),
    {implementation:"LanguageSpecification",required:true,fields:[{name:"exceptLanguage",value:true},{name:"value",value:8}]},
  ]});
  // The last format is needed to clear the minimum on real searches.
  // Losing it on save or restart would prevent either transfer.
  const more=Array.from({length:61},(_,i)=>({
    id:20+i,name:i===60?"HD bonus":i===59?"French bonus":"Avoid group "+i,
    specifications:[spec("ReleaseTitle",i===60?"1080p":i===59?"fra":"group"+i+"$")],
  }));
  formats.push(...more);
  Object.assign(orders[0],{minFormatScore:12500,minUpgradeFormatScore:2500,cutoffFormatScore:13200,formatItems:[
    {format:7,name:"Preferred web",score:10000},{format:9,name:"Avoid dubbed",score:-10000},{format:11,name:"Clean HD web",score:2000},
    ...more.map((f,i)=>({format:f.id,name:f.name,score:i===60?1200:i===59?1000:-500})),
  ]});
  const routes={
    "/movies/api/v3/customformat":[...formats,clean(7,8)],
    "/shows/api/v3/customformat":[...formats,clean(3,4)],
    "/movies/api/v3/qualityprofile":[{...orders[0],language:{id:1,name:"English"}}],
    "/shows/api/v3/qualityprofile":orders,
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
    show.statistics={episodeFileCount:1,totalEpisodeCount:acrossSeasons?5:4};
    if(acrossSeasons){
      show.monitorNewItems="none";
      show.seasons=[1,2,3].map(seasonNumber=>({seasonNumber,monitored:seasonNumber===2}));
    }
    routes["/shows/api/v3/series/1"]=show;
    routes["/shows/api/v3/episode"]=[0,1,2,3].map(n=>({
      id:10+n,seriesId:1,seasonNumber:n?2:1,episodeNumber:n||1,
      airDateUtc:["2024-01-01","2025-01-01","2025-01-08","2025-01-15"][n]+"T12:00:00Z",
      hasFile:n===0,monitored:n!==3,
    }));
    if(acrossSeasons)routes["/shows/api/v3/episode"].push({
      id:14,seriesId:1,seasonNumber:3,episodeNumber:1,airDateUtc:"2026-01-01T12:00:00Z",hasFile:false,monitored:true,
    });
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
  return {server,reads,file,show:routes["/shows/api/v3/series/1"],episodes:routes["/shows/api/v3/episode"]};
}

export async function stageWanted({app,owner,member,fixture,chooseFile,gap,thirdGap,futureGap,movie,pack,transfers,waitForTorrent}){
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
  if(thirdGap){
    await panel.getByText(/Season 2\. New seasons stay off/).waitFor();
    const follow=panel.getByLabel("Follow newly announced episodes");
    assert.equal(await follow.isChecked(),false);
    await follow.check();
    await button(panel,"Stage subscription paused").waitFor();
    await button(panel,"Select Season 3").click();
    await button(panel,"Select Season 2").click();
    await button(panel,"Clear Season 2").click();
    assert.ok(await panel.getByLabel(/S03E01 /).isChecked());
    assert.ok(!await panel.getByLabel(/S02E01 /).isChecked());
    await button(panel,"Select 2 episodes").click();
  }else await button(panel,gap?"Select 1 episode":"Select 2 titles").click();
  if(gap)await panel.getByText(/S02E01 \/ 2025-01-01/).waitFor();
  for(const kind of gap?["Series"]:["Movie","Series"]){
    const controls=panel.locator("details").filter({hasText:kind+" quality"}).first();
    await controls.locator("summary").first().click();
    if(!gap){
      await button(controls,"Read "+(kind==="Movie"?"Radarr":"Sonarr")+" quality orders").click();
      await controls.getByRole("alert").filter({hasText:"omits 1 unsupported"}).waitFor();
      const copyLanguage=controls.getByRole("checkbox",{name:/Copy Radarr release language \(English\)/});
      if(kind==="Movie"){
        assert.equal(await copyLanguage.isChecked(),false);
        await copyLanguage.check();
      }else assert.equal(await copyLanguage.count(),0);
      const scores=controls.getByRole("group",{name:"Custom format scores"});
      const prefer=scores.getByRole("checkbox",{name:/Preferred web/});
      assert.equal(await prefer.isChecked(),false);
      const filter=scores.getByLabel("Filter scores by name");
      await filter.fill("HD bonus");
      await button(scores,"Select filtered scores").click();
      await filter.fill("");
      assert.ok(await scores.getByRole("checkbox",{name:/HD bonus/}).isChecked());
      assert.equal(await scores.getByRole("checkbox",{name:/Replace the local minimum/}).count(),0);
      await button(scores,"Clear selection").click();
      await button(scores,"Select all available scores").click();
      assert.ok(await prefer.isChecked());
      await scores.getByText(/64 selected/).waitFor();
      await scores.getByRole("checkbox",{name:/Replace the local minimum/}).check();
      await button(controls,"Use quality order and selected scores").click();
      await controls.locator("summary").filter({hasText:/^Release labels/}).click();
      const languageFilter=controls.getByRole("combobox",{name:/Release language/});
      if(kind==="Series")await choose(languageFilter,"en");
      assert.equal(await languageFilter.getAttribute("data-value"),"en");
      await controls.locator("summary").filter({hasText:/^Audio verification/}).click();
      await controls.getByLabel("Required audio languages",{exact:true}).fill("original, en");
      const editor=controls.locator("details.score-editor").filter({hasText:"Custom formats"}).last();
      await editor.locator("summary").first().click();
      await choose(editor.getByRole("combobox",{name:"Edit custom format"}),2);
      const group=editor.getByRole("group",{name:"Condition 6",exact:true});
      assert.equal(await group.getByLabel("Pattern").inputValue(),"^FixtureTeam$");
      const range=editor.getByRole("group",{name:"Condition 7",exact:true});
      assert.equal(await range.getByLabel("Over (GiB)").inputValue(),"0");
      const upper=range.getByLabel("Up to and including (GiB)");
      assert.equal(await upper.inputValue(),"1");
      const language=editor.getByRole("group",{name:"Condition 9",exact:true});
      assert.ok(await language.getByLabel(/Match any language other/).isChecked());
      const second=editor.getByRole("group",{name:"Condition 2",exact:true});
      const invert=second.getByLabel("Invert");
      assert.ok(await second.getByLabel("Required").isChecked());
      assert.ok(await invert.isChecked());
      assert.ok(await owner.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
      const sample=controls.locator("details").filter({has:owner.locator("summary").filter({hasText:"Test release labels"})}).last();
      await sample.locator("summary").first().click();
      const labels=sample.getByLabel("Sample release labels");
      await labels.fill("1080p.WEB-DL.JPN.ENG-FixtureTeam");
      const size=sample.getByLabel("Sample size (GiB)");
      assert.ok(await button(sample,"Test labels").isDisabled());
      await size.fill("1");
      assert.ok(await button(sample,"Test labels").isDisabled());
      await choose(sample.getByRole("combobox",{name:/Sample original language/}),"ja");
      await upper.fill("0.75");
      await button(sample,"Test labels").click();
      await sample.getByText(/Below minimum score.*11200 points/).waitFor();
      await upper.fill("1");
      await size.fill("1.25");
      await button(sample,"Test labels").click();
      await sample.getByText(/Below minimum score.*11200 points/).waitFor();
      await size.fill("1");
      await button(sample,"Test labels").click();
      await sample.getByText(/Label checks passed.*13200 points/).waitFor();
      await sample.getByText("Release group FixtureTeam",{exact:true}).waitFor();
      await sample.getByText("Language labels Japanese, English",{exact:true}).waitFor();
      await labels.fill("1080p.WEB-DL.JPN.FRA-FixtureTeam");
      await button(sample,"Test labels").click();
      await sample.getByText(/Required language label missing.*14200 points/).waitFor();
      for(const tag of ["ENG","JPN"]){
        await labels.fill("1080p.WEB-DL."+tag+"-FixtureTeam");
        await button(sample,"Test labels").click();
        await sample.getByText(tag==="ENG"?/Below minimum score.*11200 points/:/Required language label missing.*11200 points/).waitFor();
      }
      await labels.fill("1080p.WEB-DL.JPN.ENG.FixtureTeam-RivalTeam");
      await button(sample,"Test labels").click();
      await sample.getByText("Release group RivalTeam",{exact:true}).waitFor();
      await sample.getByText(/Below minimum score.*11200 points/).waitFor();
      await sample.getByLabel("Sample release labels").fill("1080p.WEB-DL.JPN.ENG.Dubbed-FixtureTeam");
      await button(sample,"Test labels").click();
      await sample.getByText(/Below minimum score.*1200 points/).waitFor();
      await invert.uncheck();
      await button(sample,"Test labels").click();
      await sample.getByText(/Below minimum score.*3200 points/).waitFor();
      await invert.check();
      await sample.locator("summary").first().click();
      await editor.locator("summary").first().click();
      console.log("PASS: "+kind+" imported all 64 scores, required original and additional languages, enforced the group and size range, applied the 10000-point penalty and honored an edited negation");
      await controls.getByText(/Only listed sources/).waitFor();
    }
    await controls.getByLabel("Min MiB",{exact:true}).fill("1");
    await controls.locator("summary").first().click();
  }
  await panel.getByLabel("Import completed videos after resuming").check();
  if(!gap)await panel.getByLabel("Prefer season packs").check();
  assert.ok(await owner.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  const path=gap?"/api/v1/monitors/sonarr-episodes":"/api/v1/monitors/manager-selection";
  if(thirdGap){
    fixture.show.seasons[2].monitored=true;
    const [stale]=await Promise.all([
      owner.waitForResponse(r=>r.url().endsWith(path)),
      button(panel,"Stage 2 and subscription paused").click(),
    ]);
    assert.equal(stale.status(),409);
    await panel.getByRole("alert").filter({hasText:"Refresh episodes"}).waitFor();
    assert.deepEqual(await transfers(),[]);
    fixture.show.seasons[2].monitored=false;
  }
  const [response]=await Promise.all([
    owner.waitForResponse(r=>r.url().endsWith(path)),
    button(panel,thirdGap?"Stage 2 and subscription paused":gap?"Stage 1 paused":"Stage 2 paused").click(),
  ]);
  assert.equal(response.status(),200,JSON.stringify(await response.json()));
  await panel.getByText(gap&&!thirdGap?/^1 staged in Wanted/:/^2 staged in Wanted/).waitFor();
  const body=response.request().postDataJSON();
  const post=async(page,data)=>{
    const {token}=await (await page.request.get(base+"/api/auth/token")).json();
    return page.request.post(base+path,{headers:{Authorization:"Bearer "+token},data});
  };
  assert.equal((await post(member,body)).status(),403);
  if(!gap){
    for(const rule of [body.movie_rule,body.series_rule]){
      assert.equal(rule.release_language,"en");
      assert.equal(rule.required_audio_languages,"original, en");
      assert.equal(rule.quality_cutoff,1);
      assert.equal(rule.formats.length,64);
      assert.equal(rule.formats[63].name,"HD bonus");
      assert.deepEqual(rule.formats.slice(0,3).map(f=>[f.name,f.points,f.mode,f.regex]),[["Preferred web",10000,"score",true],["Avoid dubbed",-10000,"score",true],["Clean HD web",2000,"score",undefined]]);
      assert.deepEqual(rule.formats[2].conditions.map(c=>[c.kind,c.value,!!c.required,!!c.negate]),[
        ["title","\\bweb\\b",true,false],["title","\\bdubbed\\b",true,true],
        ["resolution","1080p",false,false],["source","WEBDL",false,false],["source","WEBRip",false,false],
        ["release_group","^FixtureTeam$",true,false],["size","",false,false],
        ["language","original",true,false],["language","ja",true,false],
      ]);
      assert.equal(rule.formats[2].conditions[8].except_language,true);
      assert.deepEqual(rule.formats[2].conditions[6].size,{min_gib:0,max_gib:1});
      assert.equal(rule.score_minimum,12500);
      assert.equal(rule.upgrade_delta,2500);
      assert.deepEqual(rule.quality_tiers,["WEBRip-1080p,WEBDL-1080p","HDTV-1080p"]);
    }
    const {token}=await (await member.request.get(base+"/api/auth/token")).json();
    const read=await member.request.get(base+"/api/v1/catalog/comparison/quality-profiles?kind=movie",{headers:{Authorization:"Bearer "+token}});
    assert.equal(read.status(),403);
  }
  if(gap){
    if(thirdGap){
      assert.equal((await response.json()).subscription_added,true);
      assert.deepEqual(body.selection.subscription.seasons,[2]);
      assert.deepEqual(body.selection.episodes.map(ep=>[ep.season,ep.episode]),[[2,1],[3,1]]);
      fixture.episodes[4].hasFile=true;
      assert.equal((await post(owner,body)).status(),409);
      fixture.episodes[4].hasFile=false;
    }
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
  assert.equal(fixture.reads.size,gap?4:6);
  if(chooseFile){
    const episodes=Array.from({length:250},(_,i)=>({
      season:3,episode:i+3,sonarr_id:100+i,air_date_utc:new Date(Date.UTC(2030,0,i+3)).toISOString().replace(".000Z","Z"),
    }));
    for(const ep of episodes)fixture.episodes.push({
      id:ep.sonarr_id,seriesId:1,seasonNumber:3,episodeNumber:ep.episode,airDateUtc:ep.air_date_utc,hasFile:false,monitored:true,
    });
    fixture.show.statistics.totalEpisodeCount=fixture.episodes.length;
    await writeFile("/tmp/sonarr-batch","ready");
    const large={...body,selection:{...body.selection,season:3,episodes}};
    assert.ok(JSON.stringify(large).length>8192);
    const accepted=await post(owner,large);
    assert.equal(accepted.status(),200,JSON.stringify(await accepted.json()));
    assert.equal((await accepted.json()).count,250);
    assert.equal((await post(owner,{...large,selection:{...large.selection,episodes:[...episodes,episodes[0]]}})).status(),422);
    console.log("PASS: the public API staged 250 dated gaps in one request and rejected 251");
    // No currently monitored gaps. Higher-numbered seasons are opted in.
    fixture.show.monitorNewItems="all";
    fixture.show.seasons=[1,2,3].map(seasonNumber=>({seasonNumber,monitored:false}));
    for(const ep of fixture.episodes)ep.monitored=ep.hasFile;
    await button(owner,"Refresh episodes").click();
    await panel.locator("summary").filter({hasText:"0 potential gaps"}).click();
    await panel.getByLabel("Follow newly announced episodes").check();
    await panel.getByText(/New seasons after 3/).waitFor();
    const [only]=await Promise.all([
      owner.waitForResponse(r=>r.url().endsWith(path)),
      button(panel,"Stage subscription paused").click(),
    ]);
    assert.equal(only.status(),200,JSON.stringify(await only.json()));
    const saved=await only.json();
    assert.equal(saved.count,0);
    assert.equal(saved.subscription_added,true);
    console.log("PASS: without any gaps, staged a paused subscription for new seasons alone");
  }
  app=await restart(app);
  await owner.goto(base+"/#wanted");
  await owner.reload();
  if(gap){
    const rows=owner.locator("article.monitor-row");
    const gaps=thirdGap?[gap,thirdGap]:[gap];
    for(const release of gaps){
      const row=rows.filter({hasText:release===gap?"S02E01":"S03E01"});
      await button(row,"Resume").waitFor();
      assert.equal(release.fetches,0);
    }
    const [filtered]=await Promise.all([
      owner.waitForResponse(r=>r.url().includes("/api/v1/monitors?")&&r.url().includes("status=manager_paused")),
      choose(owner.getByRole("combobox",{name:"Monitor status"}),"manager_paused"),
    ]);
    const result=await filtered.json();
    assert.equal(result.total,chooseFile?251:gaps.length);
    if(chooseFile){
      assert.equal(result.following.length,1);
      assert.equal(result.following[0].paused,true);
      assert.equal(result.following[0].sonarr.new_seasons,true);
      assert.deepEqual(result.following[0].sonarr.seasons,[]);
    }
    assert.ok(result.items.every(m=>m.from_manager));
    assert.equal(await rows.getByText("Staged from Sonarr",{exact:true}).count(),result.items.length);
    assert.equal(await rows.count(),result.items.length);
    if(thirdGap){
      assert.equal(result.following.length,1);
      assert.ok(result.following[0].paused);
      assert.deepEqual(result.following[0].sonarr.seasons,[2]);
      assert.equal(futureGap.fetches,0);
      await writeFile("/tmp/sonarr-next","ready");
    }
    assert.deepEqual(await transfers(),[]);
    await writeFile(fixture.file,JSON.stringify({sources:[]}));
    await restart(app);
    await owner.reload();
    for(const release of gaps){
      const row=rows.filter({hasText:release===gap?"S02E01":"S03E01"});
      assert.equal(release.fetches,0);
      await button(row,"Resume").click();
      await waitForTorrent(release,240);
      const peer=await seed(release);
      peer.finish();
      try{
        if(chooseFile)await chooseFile(member,release,row);
        await row.getByText("Imported",{exact:true}).waitFor({timeout:90000});
      }finally{peer.close();}
      assert.equal(release.fetches,1);
      assert.ok(await readBack(release)>0);
    }
    assert.equal((await transfers()).length,gaps.length);
    if(thirdGap){
      const path=fileFor(1).replace("Season 02","Season 03").replace("S02E01","S03E01");
      assert.ok((await stat(path)).nlink>=2);
      assert.deepEqual(await readFile(path),await readFile("/tmp/episode3.webm"));
      const follow=owner.locator(".follow-row").filter({hasText:"New episodes only / Season 2"});
      assert.equal(futureGap.fetches,0);
      await button(follow,"Resume discovery").click();
      await waitForTorrent(futureGap,240);
      const peer=await seed(futureGap);
      peer.finish();
      try{
        await rows.filter({hasText:"S02E04"}).getByText("Imported",{exact:true}).waitFor({timeout:90000});
      }finally{peer.close();}
      assert.deepEqual(await readFile(fileFor(4)),await readFile("/tmp/episode1.webm"));
      assert.equal(futureGap.fetches,1);
      assert.ok(await readBack(futureGap)>0);
      assert.equal((await transfers()).length,3);
      assert.equal(await rows.count(),3);
      console.log("PASS: paused Sonarr subscription survived restart, skipped existing and disabled episodes, then discovered and seeded a new episode");
      console.log("PASS: staged S02E01 and S03E01 together, rejected stale season three, resumed separately into seeding hardlinks");
    }
    assert.ok((await stat(fileFor(1))).nlink>=2);
    assert.ok((await readFile(fileFor(1))).equals(await readFile("/tmp/movie.webm")));
    assert.deepEqual(await readFile(fileFor(2)),await readFile("/tmp/episode2.webm"));
    await assert.rejects(stat(fileFor(3)),{code:"ENOENT"});
    if(!thirdGap)console.log("PASS: only the verified Sonarr gap survived restart paused and resumed to a seeding Deluge import");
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
  console.log("PASS: skipped higher-scoring wrong-language releases, verified original and English audio on a movie and three episodes after manager retirement and kept both torrents seeding");
}
