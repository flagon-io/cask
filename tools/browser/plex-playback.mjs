// Offline only. Simulate a Plex library that shares a differently mounted
// folder with Cask. Never visit the generated Plex URL.
import assert from "node:assert/strict";
import {createServer} from "node:http";
import {mkdir,writeFile} from "node:fs/promises";
import {chromium} from "playwright";
import {run,startCask,session,button,shutdown,video} from "./transfer-setup.mjs";
import {choose} from "./select.mjs";

let down=false,browser,page;
const base="http://127.0.0.1:8080";
const name="Two Players";
const fixture=createServer((req,res)=>{
  assert.equal(req.method,"GET");
  assert.equal(req.headers["x-plex-token"],"fixture-only");
  if(down){res.writeHead(503);res.end("temporary fixture outage");return;}
  const url=new URL(req.url,base);
  const reply=body=>res.end(JSON.stringify({MediaContainer:body}));
  switch(url.pathname){
    case "/identity":return reply({machineIdentifier:"cinema"});
    case "/library/sections":return reply({size:1,Directory:[{key:"2",type:"show"}]});
    case "/library/sections/2/all":return reply({size:1,Metadata:[{
      ratingKey:"91",type:"show",title:name,year:2024,leafCount:1,Guid:[{id:"tmdb://2000"}],
      Location:[{path:"/nas/media/TV/Two Players (2024)"}]
    }]});
    case "/library/metadata/91/allLeaves":return reply({size:1,totalSize:1,Metadata:[
      {type:"episode",ratingKey:"95",parentIndex:1,index:1}
    ]});
    default:res.writeHead(404);res.end();
  }
});
try{
  await new Promise(resolve=>fixture.listen(8433,"127.0.0.1",resolve));
  const dir="/data/media/TV/Two Players (2024)";
  await mkdir(dir,{recursive:true});
  for(const n of [1,2])await writeFile(dir+"/Two Players S01E0"+n+".webm",video);
  process.env.CASK_PLEX_LIBRARY_ROOT="/nas/media";
  process.env.CASK_INTEGRATIONS_FILE="/config/plex-fixture.json";
  await writeFile(process.env.CASK_INTEGRATIONS_FILE,JSON.stringify({sources:[
    {id:"cinema",name:"Cinema",url:"http://127.0.0.1:8433",apiKey:"fixture-only",kind:"plex"}
  ]}));
  run("node",["arr-fixture.mjs"]);
  await startCask(2);
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  page=await session(browser,true);
  const open=async()=>{
    await page.goto(base+"/#library");
    await page.reload();
    await button(page,name).first().click();
  };
  await open();
  const dialog=page.getByRole("dialog").first();
  const link=dialog.getByRole("link",{name:"Watch on Plex"});
  await link.waitFor();
  assert.ok((await link.getAttribute("href")).endsWith("%2F95"));
  await dialog.getByText("Player preferences",{exact:true}).click();
  await choose(dialog.getByLabel("Preferred player",{exact:true}),"plex");
  await button(dialog,"Save player preferences").click();
  await dialog.getByText("Preferred player · Plex",{exact:true}).waitFor();
  await choose(dialog.getByLabel("Episode to play"),{label:/S01E02/});
  await link.waitFor({state:"detached"});
  await button(dialog,"Watch in Cask").waitFor();
  down=true;
  await open();
  await dialog.getByText("Plex unavailable · Cinema",{exact:true}).waitFor();
  await dialog.getByText("Fallback player · Cask",{exact:true}).waitFor();
  assert.equal(await link.count(),0);
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  await button(dialog,"Watch in Cask").click();
  await page.waitForFunction(()=>document.querySelector("video")?.currentTime>0.35);
  await button(page,"Close player").click();
  down=false;
  await open();
  await link.waitFor();
  await dialog.getByText("Preferred player · Plex",{exact:true}).waitFor();
  console.log("PASS: exact Plex episode, saved preference, outage fallback, local playback and recovery");
} catch (error) {
  if(page)console.log((await page.locator("body").innerText()).slice(-800));
  throw error;
} finally{
  await browser?.close();
  fixture.close();
  shutdown();
}
