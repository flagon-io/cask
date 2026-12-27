import assert from "node:assert/strict";
import {execFileSync} from "node:child_process";
import {setTimeout as sleep} from "node:timers/promises";

function docker(...args) {
  return execFileSync("docker",args,{encoding:"utf8",timeout:60000}).trim();
}

// Never resolve by service name. Both IDs must be explicitly marked as fixtures.
export function packRestart(page,base) {
  const {CASK_TEST_CONTAINER:app,CASK_TEST_CLIENT:client}=process.env;
  if(app===undefined&&client===undefined)return null;
  for(const [id,label] of [[app,"pack-restart"],[client,"pack-client"]]){
    assert.match(id??"",/^[a-f0-9]{64}$/);
    assert.equal(docker("inspect","--type","container","--format",
      '{{index .Config.Labels "io.flagon.cask.test"}}',id),label);
  }
  const state=(release=false,kind="pack")=>JSON.parse(docker("exec",client,"node","-e",
    'fetch("http://127.0.0.1:7878/test/"+process.argv[2],{method:process.argv[1]}).then(r=>r.text()).then(console.log)',
    release?"POST":"GET",kind));
  const started=id=>docker("inspect","--format","{{.State.StartedAt}}",id);
  const clientStart=started(client);
  const restart=async(view="Wanted",resource="monitors")=>{
    const before=started(app);
    docker("restart","--time","15",app);
    assert.notEqual(started(app),before);
    assert.equal(started(client),clientStart);
    for(let i=0;i<60;i++){
      const ready=await Promise.all(["/healthz","/api/auth/get-session"].map(path=>
        page.request.get(base+path,{timeout:2000}).catch(()=>null)));
      if(ready.every(r=>r?.ok())){
        assert.ok((await ready[1].json())?.session,"the original browser session must survive restart");
        const loaded=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/v1/"+resource);
        assert.equal(new URL(page.url()).hash,"#"+view.toLowerCase());
        await page.reload();
        const response=await loaded;
        assert.equal(response.status(),200);
        await page.getByRole("heading",{name:view,exact:true}).waitFor();
        return;
      }
      await sleep(500);
    }
    throw new Error("Cask did not recover after restart");
  };
  const downloading=async()=>{
    for(const code of ["S02E01","S02E02"]){
      await page.locator("article.monitor-row").filter({hasText:code})
        .getByText(/50%/).waitFor({timeout:60000});
    }
  };
  let accepted;
  return {
    async duringNZB(row){
      const before=state(false,"nzb");
      assert.equal(before.adds,1);
      assert.ok(before.held&&before.searches>0);
      await restart("Requests","requests");
      await row.getByText(/Download progress .*37%/).waitFor();
      const released={...before,held:false};
      assert.deepEqual(state(true,"nzb"),released);
      return ()=>assert.deepEqual(state(false,"nzb"),released);
    },
    async duringDownload(){
      await downloading();
      accepted=state();
      assert.equal(accepted.adds,1);
      assert.ok(accepted.held&&accepted.searches>0);
      await restart();
      await downloading();
      assert.deepEqual(state(true),{...accepted,held:false});
      console.log("PASS: both episodes recovered the active transfer after Cask restarted");
    },
    async afterFailure(row){
      await restart();
      await row.getByText("Import failed",{exact:true}).waitFor();
    },
    verify(){
      assert.deepEqual(state(),{...accepted,held:false});
      console.log("PASS: two container restarts and a failed import retry kept one pack submission without another search");
    },
  };
}
