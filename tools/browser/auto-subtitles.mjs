import assert from "node:assert/strict";
import {setTimeout as sleep} from "node:timers/promises";
import {button} from "./transfer-setup.mjs";
import {choose} from "./select.mjs";
import {subtitleProvider} from "./subtitle-provider.mjs";

const base="http://127.0.0.1:8080";
const playback=base+"/api/v1/playback";
const url=playback+"/subtitle-automation";
async function auth(page){
  const {token}=await (await page.request.get(base+"/api/auth/token")).json();
  return {Authorization:"Bearer "+token};
}
async function editor(owner){
  const page=await owner.context().newPage();
  await page.goto(base);
  await button(page,"Library").click();
  await button(page,"Subtitle queue").click();
  const queue=page.getByRole("dialog",{name:"Subtitle queue"});
  await queue.getByText("Automatic library subtitles",{exact:true}).click();
  return {page,queue};
}
export async function automaticSubtitles(){
  const {stats,close}=await subtitleProvider();
  return {close,
    async enable(owner,member){
      const {page,queue}=await editor(owner);
      await queue.getByText("Off",{exact:true}).waitFor();
      await choose(queue.getByLabel("Language 1",{exact:true}),"fr");
      await queue.getByLabel("Daily search limit").fill("4");
      for(const name of ["Upgrade provider tracks to exact release matches","Sync new dialogue tracks to local audio"]){
        const input=queue.getByLabel(name);
        assert.equal(await input.isChecked(),false);
        await input.check();
      }
      await button(queue,"Review library rule").click();
      await queue.getByText(/French .*Full dialogue/).first().waitFor();
      await button(queue,"Allow automatic downloads").click();
      await queue.getByText("Enabled",{exact:true}).waitFor();
      const headers=await auth(member);
      assert.equal((await member.request.get(url,{headers})).status(),403);
      const data={enabled:false,revision:0,scope:"both",daily_limit:4,rules:[{language:"fr",kind:"full"}]};
      assert.equal((await member.request.put(url,{headers,data})).status(),403);
      assert.equal((await page.request.put(url,{headers:await auth(page),data})).status(),409);
      await page.close();
    },
    async verify(owner,member,renameAndRestart){
      let report;
      for(let i=0;i<80;i++){
        report=await (await owner.request.get(url,{headers:await auth(owner)})).json();
        if(report.recent?.filter(r=>r.status==="imported").length===4)break;
        await sleep(2000);
      }
      assert.equal(report.recent?.filter(r=>r.status==="imported").length,4,JSON.stringify(report));
      assert.equal(report.auto_sync,true);
      assert.equal(report.upgrade,true);
      assert.ok(report.recent.every(r=>r.message.includes("Kept provider timing")));
      assert.deepEqual(stats,{searches:4,downloads:4,files:4});
      const videos=new Set(),captions=new Set();
      for(const renamed of [false,true]){
        if(renamed)await renameAndRestart();
        const headers=await auth(member);
        for(const [key,n] of [["movie-1003",1],["series-2000",3]]){
          const {tracks}=await (await member.request.get(playback+"/titles/"+key,{headers})).json();
          assert.equal(tracks.length,n);
          for(const track of tracks){
            const file=playback+"/files/"+track.id;
            const {subtitles}=await (await member.request.get(file+"/format",{headers})).json();
            const sub=subtitles.find(t=>t.language==="fr"&&t.imported);
            assert.ok(sub);
            if(renamed){
              assert.ok(!videos.has(track.id));
              assert.ok(captions.has(sub.id));
            }else{
              videos.add(track.id);
              captions.add(sub.id);
            }
            const vtt=await (await member.request.get(file+"/subtitles/"+sub.id,{headers})).text();
            assert.match(vtt,/Bonjour Cask/);
          }
        }
      }
      assert.equal(videos.size,4);
      assert.deepEqual(stats,{searches:4,downloads:4,files:4});
      console.log('PASS: movie and three episodes retained French captions after renaming and restart without a second provider charge');
      const {page,queue}=await editor(owner);
      await queue.getByText(/Daily search limit reached/).waitFor();
      await button(queue,"Stop library rule").click();
      await queue.getByText("Off",{exact:true}).waitFor();
      await page.close();
      console.log("PASS: library subtitle rule survived restart, imported French for the movie and three Deluge episodes and stopped at the daily quota");
    },
  };
}