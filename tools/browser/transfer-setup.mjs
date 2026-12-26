// Only run inside the browser test image with external networking disabled.
import assert from "node:assert/strict";
import {spawn} from "node:child_process";
import {randomUUID} from "node:crypto";
import {mkdir,readFile} from "node:fs/promises";
import {networkInterfaces} from "node:os";
import {setTimeout as sleep} from "node:timers/promises";

assert.equal(process.cwd(),"/test");
assert.ok(Object.values(networkInterfaces()).flat().every(a=>a.internal));
const base="http://127.0.0.1:8080";
for(const dir of ["/data/media","/data/torrents","/data/usenet/complete"])await mkdir(dir,{recursive:true});

const children=new Set();
function run(command,args,env={}){
  const child=spawn(command,args,{stdio:"ignore",env:{...process.env,...env}});
  children.add(child);
  child.once("exit",()=>children.delete(child));
  return child;
}
async function startCask(expectedChildren=3){
  const app=run("/opt/cask/entrypoint.sh",[],{
    CASK_SHARED_DATA_DIR:"/data",CASK_TMDB_READ_TOKEN:"fixture-tmdb-token",
    CASK_TMDB_URL:"http://127.0.0.1:7878/tmdb",CASK_BASE_URL:base,
    CASK_MANAGERS_READ_ONLY:"true",CASK_ALLOW_SIGNUP:"true",CASK_PLAYBACK_VIEWERS:"*",CASK_CATALOG_VIEWERS:"*",
  });
  for(let i=0;i<80;i++){
    assert.equal(children.size,expectedChildren,"fixture exited during startup");
    const response=await fetch(base+"/api/auth/cask/setup",{signal:AbortSignal.timeout(1500)}).catch(()=>null);
    if(response?.ok)return app;
    await sleep(250);
  }
  throw new Error("Cask did not become ready");
}
const button=(page,name)=>page.getByRole("button",{name,exact:true});

async function session(browser,owner){
  const page=await browser.newPage({viewport:{width:390,height:800}});
  page.setDefaultTimeout(12000);
  const headers={Origin:base};
  if(owner)headers["x-cask-setup-token"]=(await readFile("/config/setup-token","utf8")).trim();
  const data={email:randomUUID()+"@example.test",name:owner?"Fixture owner":"Fixture member",password:randomUUID()};
  const result=await page.request.post(base+"/api/auth/sign-up/email",{headers,data});
  assert.ok(result.ok(),"sign up failed "+result.status());
  await page.goto(base);
  return page;
}
function shutdown(){
  for(const child of children)child.kill();
}
export {run,startCask,button,session,shutdown};
