// Run from the repo root with locally built images. Never attach a live
// installation or expose Docker to the test browser.
import assert from "node:assert/strict";
import {execFileSync,spawn} from "node:child_process";
import {randomUUID} from "node:crypto";
import {createInterface} from "node:readline";
import {once} from "node:events";
import {setTimeout as sleep} from "node:timers/promises";

const project="cask-transfer-"+randomUUID();
const series=process.argv.includes("--series");
const loseReply=process.argv.includes("--lose-reply");
const env=Object.fromEntries(Object.entries(process.env).filter(([key])=>!(/^(COMPOSE_|CASK_|PUID$|PGID$|UMASK$)/i.test(key))));
Object.assign(env,{
  COMPOSE_DISABLE_ENV_FILE:"1",CASK_TEST_IMAGE:process.env.CASK_TEST_IMAGE??"cask:local",
  CASK_TEST_BROWSER_IMAGE:"cask:test-split-browser",CASK_ALLOW_SIGNUP:"true",
  CASK_INITIAL_APPROVAL:"approval_required",
  CASK_MANAGERS_READ_ONLY:"true",CASK_TMDB_READ_TOKEN:"fixture-tmdb-token",
  CASK_TMDB_URL:"http://fixture:7878/tmdb",CASK_BASE_URL:"http://api:8080",
  CASK_TEST_ACQUISITION_URL:loseReply?"http://fixture:8121":"http://acquisition:8084",
  CASK_CATALOG_VIEWERS:"*",CASK_PLAYBACK_VIEWERS:"*",
});
const args=["compose","-p",project,"-f","compose.split.yml","-f","compose.split-shared.yml","-f","tests/compose.transfer.yml"];
function compose(...command){
  return execFileSync("docker",[...args,...command],{env,encoding:"utf8",timeout:120000,stdio:["ignore","pipe","inherit"]}).trim();
}
const config=JSON.parse(compose("config","--format","json"));
assert.equal(config.name,project);
const network=config.networks.default;
assert.equal(network.name,project+"_default");
assert.equal(network.driver,"bridge");
assert.equal(network.internal,true);
assert.ok(!network.external);
for(const s of Object.values(config.services)){
  assert.ok(!s.network_mode);
  assert.deepEqual(Object.keys(s.networks),["default"]);
  assert.ok(!s.ports?.length);
  assert.ok(s.volumes.every(v=>v.type==="volume"&&!config.volumes[v.source].external&&config.volumes[v.source].name.startsWith(project+"_")));
}
const up=(...services)=>compose("up","-d","--no-build","--pull","never","--wait","--wait-timeout","70",...services);
const started=service=>execFileSync("docker",["inspect","--format","{{.State.StartedAt}}",compose("ps","-q",service)],{env,encoding:"utf8",timeout:10000}).trim();
function restart(service){
  const before=started(service);
  compose("restart","--no-deps",service);
  assert.notEqual(started(service),before);
}
async function waitHealthy(service){
  for(let n=0;n<45;n++){
    const status=compose("ps","--status","running","--format","json",service);
    if(status && JSON.parse(status).Health==="healthy")return;
    await sleep(500);
  }
  throw new Error(service+" did not recover");
}
try{
  up("fixture");
  compose("exec","-T","fixture","mkdir","-p","/data/media","/data/torrents");
  up();
  const original=compose("ps","-q","acquisition");
  assert.ok(original);
  const fixtureStart=started("fixture");
  const webStart=started("web");
  const flags=["--split"];
  if(series)flags.push("--series");
  if(loseReply)flags.push("--lose-reply");
  const child=spawn("docker",[...args,"exec","-T","fixture","timeout","420s","node","transmission.mjs",...flags],{env,stdio:["pipe","pipe","inherit"]});
  const exit=once(child,"close");
  const steps=["stop-acquisition","restart-domains","restore-acquisition","restart-gateway"];
  if(loseReply)steps.unshift("receipt-saved");
  for await(const line of createInterface({input:child.stdout})){
    if(!line.startsWith("SPLIT ")){
      console.log(line);
      continue;
    }
    const action=line.slice(6);
    assert.equal(action,steps.shift());
    if(action==="receipt-saved"){
      restart("acquisition");
      await waitHealthy("acquisition");
      console.log("Restarted Acquisition before Discovery received its submission response");
    }else if(action==="stop-acquisition"){
      compose("stop","acquisition");
      assert.equal(compose("ps","--status","running","-q","acquisition"),"");
      console.log("Acquisition stopped during the live transfer");
    }else if(action==="restart-domains"){
      for(const service of ["discovery","catalog","notifications"])restart(service);
      console.log("Restarted the independent domain services while Acquisition remained down");
    }else if(action==="restore-acquisition"){
      up("--no-deps","--force-recreate","acquisition");
      assert.notEqual(compose("ps","-q","acquisition"),original);
      // The API health check includes Acquisition and may already have
      // failed its retry threshold. Wait for the next successful probe.
      await waitHealthy("api");
      assert.equal(started("fixture"),fixtureStart);
      assert.equal(started("web"),webStart);
      console.log("Acquisition and the gateway recovered with the original web session");
    }else{
      for(const service of ["web","api"]){
        restart(service);
        await waitHealthy(service);
      }
      assert.equal(started("fixture"),fixtureStart);
      console.log("Restarted web and API separately before the member reopened playback");
    }
    child.stdin.write("OK "+action+"\n");
  }
  const [code]=await exit;
  assert.equal(code,0,"split transfer fixture failed");
  assert.equal(steps.length,0);
}finally{
  compose("down","--volumes","--timeout","12");
}
