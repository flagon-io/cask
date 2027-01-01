// Only used by the network-isolated Docker fixtures. Initialize empty
// daemons before Cask starts, then observe transfers through their own APIs.
import assert from "node:assert/strict";
import {once} from "node:events";
import {mkdir,readFile} from "node:fs/promises";
import {setTimeout as sleep} from "node:timers/promises";
import {run,split} from "./transfer-setup.mjs";

async function ready(child,probe){
  for(let i=0;i<60;i++){
    assert.equal(child.exitCode,null,"test client exited during startup");
    if(await probe().catch(()=>false))return;
    await sleep(250);
  }
  throw new Error("Disposable client did not become ready");
}

export async function deluge(){
  assert.equal(split,false);
  const dir="/tmp/deluge";
  await mkdir(dir);
  const start=()=>run("deluged",["-d","-c",dir]);
  let daemon=start();
  // Web builds its first host list from the daemon's local credentials.
  // Wait for the daemon to initialize the shared test profile first.
  await ready(daemon,async()=>(await readFile(dir+"/auth","utf8")).startsWith("localclient:"));
  const web=run("deluge-web",["-d","-c",dir,"-i","127.0.0.1"]);
  const url="http://127.0.0.1:8112";
  let cookie="";
  async function rpc(method,...params){
    const response=await fetch(url+"/json",{method:"POST",signal:AbortSignal.timeout(3000),
      headers:{"content-type":"application/json",cookie},body:JSON.stringify({id:1,method,params})});
    assert.equal(response.status,200);
    if(method==="auth.login")cookie=response.headers.get("set-cookie").split(";")[0];
    const data=await response.json();
    assert.ok(!data.error,"fixture RPC failed: "+method);
    return data.result;
  }
  await ready(web,()=>fetch(url).then(r=>r.ok));
  assert.equal(await rpc("auth.login","deluge"),true);
  const [[host]]=await rpc("web.get_hosts");
  const connect=()=>ready(daemon,async()=>{
    if(!await rpc("web.connected"))await rpc("web.connect",host);
    return rpc("web.connected");
  });
  await connect();
  const ratioLimit=process.argv.includes("--protect-seeding")||process.argv.includes("--tracker-goals")?1/1024:process.argv.includes("--inherit-ratio")?10:0;
  await rpc("core.set_config",{...(ratioLimit?{stop_seed_at_ratio:true,stop_seed_ratio:ratioLimit,remove_seed_at_ratio:true}:{}),download_location:"/data/torrents",random_port:false,
    ...(process.argv.includes("--large-watch")?{max_active_seeding:128,max_active_limit:128}:{}),
    move_completed:!process.argv.includes("--series"),move_completed_path:"/data/torrents/default",
    ...(process.argv.includes("--private-tracker")?{enc_out_policy:2}:{}),
    listen_ports:[51413,51413],dht:false,utpex:false,lsd:false,upnp:false,natpmp:false});
  async function restart(){
    await rpc("web.disconnect");
    const stopped=once(daemon,"exit",{signal:AbortSignal.timeout(20000)});
    daemon.kill("SIGTERM");
    assert.deepEqual(await stopped,[0,null]);
    daemon=start();
    // The fixture owns this disposable daemon. Cask only observes it.
    await connect();
  }
  async function transfers(){
    const rows=await rpc("core.get_torrents_status",{},["state","progress","time_added","total_done","total_wanted","total_uploaded","ratio","save_path","stop_at_ratio","remove_at_ratio","stop_ratio","seeding_time"]);
    return Object.entries(rows).map(([hashString,t])=>({
      hashString,percentDone:t.progress/100,addedDate:t.time_added,downloadDir:t.save_path,
      status:t.state==="Downloading"?4:t.state==="Seeding"?6:0,
      state:t.state,downloadedEver:t.total_done,leftUntilDone:t.total_wanted-t.total_done,
      uploadedEver:t.total_uploaded,uploadRatio:t.ratio,
      stopAtRatio:t.stop_at_ratio,removeAtRatio:t.remove_at_ratio,stopRatio:t.stop_ratio,seedSeconds:t.seeding_time,
    }));
  }
  // Only the isolated fixture assigns a label. Cask must just observe it.
  async function label(hash){
    await rpc("core.enable_plugin","Label");
    await ready(daemon,async()=>(await rpc("core.get_enabled_plugins")).includes("Label"));
    await rpc("label.add","household");
    await rpc("label.set_torrent",hash,"household");
  }
  async function populate(){
    // Populate the disposable daemon only after the movie has finished.
    // These paused placeholders have no peers or payload.
    for(let i=1;i<=101;i++){
      const hash=i.toString(16).padStart(40,"0");
      const result=await rpc("core.add_torrent_magnet","magnet:?xt=urn:btih:"+hash+"&dn=Queue"+i,{add_paused:true});
      assert.equal(result,hash);
    }
  }
  async function verifyRatioDefaults(){
    const settings=await rpc("core.get_config_values",["stop_seed_at_ratio","remove_seed_at_ratio","stop_seed_ratio"]);
    assert.equal(settings.stop_seed_at_ratio,true);
    assert.equal(settings.remove_seed_at_ratio,true);
    assert.equal(settings.stop_seed_ratio,ratioLimit);
    return settings.stop_seed_ratio;
  }
  // Only the offline fixture simulates a user retiring a completed job.
  async function retire(hash){
    assert.ok((await transfers()).some(j=>j.hashString===hash&&j.status===6));
    await rpc("core.remove_torrent",hash,false);
    for(let i=0;i<30;i++){
      if(!(await transfers()).some(j=>j.hashString===hash))return;
      await sleep(200);
    }
    throw new Error("Fixture torrent was not retired");
  }
  // The fixture seeds pre-existing data before the application is started.
  async function verifySelection(id){
    const t=await rpc("core.get_torrent_status",id,["file_priorities","file_progress","progress","is_finished","state"]);
    assert.equal(t.is_finished,true);
    assert.equal(t.progress,100);
    assert.equal(t.state,"Seeding");
    assert.deepEqual(t.file_priorities,[1,1,1,0]);
    assert.deepEqual(t.file_progress.slice(0,3),[1,1,1]);
    assert.ok(t.file_progress[3]<1);
  }
  async function addExisting(release,download_location,selective=false){
    const options={download_location,move_completed:false};
    if(selective)options.file_priorities=[1,1,1,0];
    const id=await rpc("core.add_torrent_file",release.title+".torrent",release.metainfo.toString("base64"),options);
    assert.equal(id,release.hash);
    await ready(daemon,async()=>(await transfers()).some(t=>t.hashString===id&&t.status===6));
    if(selective){
      // Deluge may report Seeding on the queue before its per-file
      // completion snapshot catches up. Wait for both observations.
      await ready(daemon,async()=>{
        const state=await rpc("core.get_torrent_status",id,["is_finished","progress","state"]);
        return state.is_finished && state.progress===100 && state.state==="Seeding";
      });
      await verifySelection(id);
    }
  }
  return {transfers,restart,label,populate,verifyRatioDefaults,retire,addExisting,verifySelection};
}
