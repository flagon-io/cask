import assert from "node:assert/strict";
import {choose} from "./select.mjs";

// Exercise the season picker independently of the single-movie transfer.
// All playlist, request history and codec responses here are synthetic.
export async function testRequestPlaybackScope(context, base) {
  const page = await context.newPage();
  try {
    await page.setViewportSize({width:320,height:680});
    const probes=[];
    const tracks=[0,1,2].map(season=>({
      id:String(season+1).repeat(64),container:"webm",bytes:500000,episode:1,season,
    }));
    tracks.push({...tracks[2],id:"4".repeat(64),episode:2},{...tracks[2],id:"5".repeat(64),episode:3});
    const items=[0,1,2,3].map(season=>({
      id:String(season+1).repeat(32),status:"approved",season,createdAt:new Date().toISOString(),
      media:{title:"Season fixture",kind:"series",tmdbId:2000,year:"2024"},
      episode_progress:{tracked:season===2?3:1,available:season===2?3:1},
      subtitle_requirements:season===2?[{language:"fr",kind:"full"},{language:"fr",kind:"forced"}]:undefined,
    }));
    await page.route("**/api/v1/requests?*",route=>route.fulfill({json:{items,total:items.length}}));
    await page.route("**/api/v1/playback/titles/series-2000",route=>route.fulfill({json:{tracks}}));
    await page.route("**/api/v1/playback/files/*/format",route=>{
      const id=new URL(route.request().url()).pathname.split("/").at(-2);
      probes.push(id);
      if(id===tracks[4].id)return route.fulfill({status:503,json:{detail:"Probe failed"}});
      const subtitles=id===tracks[2].id?[{id:"a",language:"fr-ca",format:"srt",variant:"forced"}]:
        id===tracks[3].id?[{id:"b",language:"fra",format:"vtt"}]:[];
      return route.fulfill({json:{mime:"video/webm",video:"vp9",audio:"opus",subtitles,subtitle_search:true}});
    });
    await page.goto(base+"/#requests");
    const options=page.getByRole("button",{name:"Playback",exact:true});
    await options.first().waitFor();
    assert.deepEqual(probes,[]);
    for (const season of [0,1,3]){
      const name=season===0?"Specials":"Season "+season;
      const row=page.locator(".request-row").filter({hasText:"Season fixture · "+name});
      await row.getByRole("button",{name:"Playback",exact:true}).click();
      const dialog=page.getByRole("dialog",{name:"Request playback"});
      if(season===3)await dialog.getByText(/No matching local video/).waitFor();
      else await dialog.getByRole("button",{name:"Watch in Cask"}).waitFor();
      assert.equal(await dialog.getByLabel("Episode to play").count(),0);
      assert.ok(await dialog.evaluate(d=>d.scrollWidth<=d.clientWidth+1));
      await dialog.getByRole("button",{name:"Close playback options"}).click();
    }
    assert.deepEqual(probes,[tracks[0].id,tracks[1].id]);
    const seasonTwo=page.locator(".request-row").filter({hasText:"Season fixture · Season 2"});
    await seasonTwo.getByRole("button",{name:"Playback",exact:true}).click();
    const dialog=page.getByRole("dialog",{name:"Request playback"});
    const coverage=dialog.getByRole("region",{name:"Requested subtitles"});
    await coverage.getByText(/Available .*French .*Forced only/).waitFor();
    await coverage.getByText(/Missing .*French .*Full dialogue/).waitFor();
    assert.equal(await dialog.getByRole("button",{name:"Search OpenSubtitles"}).count(),0);
    await choose(dialog.getByLabel("Episode to play"),"1");
    await coverage.getByText(/Missing .*French .*Forced only/).waitFor();
    await coverage.getByText(/Available .*French .*Full dialogue/).waitFor();
    assert.ok(await dialog.evaluate(d=>d.scrollWidth<=d.clientWidth+1));
    await choose(dialog.getByLabel("Episode to play"),"2");
    await coverage.getByText(/Could not check subtitles/).waitFor();
    assert.equal(await coverage.getByText(/Available|Missing/).count(),0);
    assert.deepEqual(probes,tracks.map(t=>t.id));
    await dialog.getByRole("button",{name:"Close playback options"}).click();
    console.log("PASS: per-episode subtitle checks distinguish forced, dialogue and unavailable files");
    await page.route("**/api/v1/me",async route=>route.fulfill({json:{...(await (await route.fetch()).json()),admin:false,catalogAccess:true,playback_access:false}}));
    await page.reload();
    await page.getByRole("heading",{name:"Season fixture · Season 1"}).waitFor();
    assert.equal(await options.count(),0);
    console.log("PASS: request playback scopes specials and seasons, handles missing files and hides controls without playback access");

    // All provider calls stay inside the browser fixture. Only the selected
    // episode and missing track may enter the reviewed download flow.
    await page.route("**/api/v1/me",async route=>route.fulfill({json:{...(await (await route.fetch()).json()),admin:true,catalogAccess:true,playback_access:true}}));
    const searches=[], downloads=[];
    const selection="a".repeat(64);
    await page.route("**/api/v1/playback/files/*/subtitle-search**",route=>{
      const url=new URL(route.request().url());
      searches.push([url.pathname.split("/").at(-2),Object.fromEntries(url.searchParams)]);
      return route.fulfill({json:{downloads_enabled:true,results:[{
        selection,release:"Season fixture S02E01",downloads:1,match_score:10,url:"https://example.test/subtitles",
      }]}});
    });
    await page.route("**/api/v1/playback/files/*/subtitle-download",route=>{
      downloads.push([new URL(route.request().url()).pathname.split("/").at(-2),route.request().postDataJSON()]);
      return route.fulfill({json:{id:"new",language:"fr",format:"vtt",imported:true}});
    });
    await page.reload();
    await seasonTwo.getByRole("button",{name:"Playback",exact:true}).click();
    const search=dialog.getByRole("button",{name:"Search OpenSubtitles"});
    await search.waitFor();
    assert.deepEqual(searches,[]);
    await search.click();
    const review=dialog.getByRole("button",{name:"Review download"});
    await review.click();
    const confirm=page.getByRole("dialog",{name:"Review subtitle download"});
    await confirm.getByText(/S02E01/).first().waitFor();
    await confirm.getByRole("button",{name:"Cancel"}).click();
    assert.deepEqual(downloads,[]);
    await review.click();
    await confirm.getByRole("button",{name:"Download and import"}).click();
    await coverage.getByText(/Available .*French .*Full dialogue/).waitFor();
    assert.equal(await search.count(),0);
    assert.deepEqual(searches,[[tracks[2].id,{language:"fr",kind:"full"}]]);
    assert.deepEqual(downloads,[[tracks[2].id,{language:"fr",kind:"full",selection}]]);
    assert.ok(await dialog.evaluate(d=>d.scrollWidth<=d.clientWidth+1));
    console.log("PASS: missing subtitle search and confirmed import are scoped to the selected file and requirement");
  } finally {
    await page.close();
  }
}
