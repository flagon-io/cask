import assert from "node:assert/strict";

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
    const items=[0,1,3].map(season=>({
      id:String(season+1).repeat(32),status:"approved",season,createdAt:new Date().toISOString(),
      media:{title:"Season fixture",kind:"series",tmdbId:2000,year:"2024"},
      episode_progress:{tracked:1,available:1},
    }));
    await page.route("**/api/v1/requests?*",route=>route.fulfill({json:{items,total:items.length}}));
    await page.route("**/api/v1/playback/titles/series-2000",route=>route.fulfill({json:{tracks}}));
    await page.route("**/api/v1/playback/files/*/format",route=>{
      probes.push(new URL(route.request().url()).pathname.split("/").at(-2));
      return route.fulfill({json:{mime:"video/webm",video:"vp9",audio:"opus",subtitles:[]}});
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
    await page.route("**/api/v1/me",route=>route.fulfill({json:{admin:false,catalogAccess:true,playback_access:false}}));
    await page.reload();
    await page.getByRole("heading",{name:"Season fixture · Season 1"}).waitFor();
    assert.equal(await options.count(),0);
    console.log("PASS: request playback scopes specials and seasons, handles missing files and hides controls without playback access");
  } finally {
    await page.close();
  }
}
