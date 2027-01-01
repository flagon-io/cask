// Run on the Docker host. Only operate on isolated companion projects.
import {execFileSync} from "node:child_process";
import {randomUUID} from "node:crypto";
import {readFileSync} from "node:fs";

function requireState(ok, message) {
  if (!ok) throw new Error(message);
}
function docker(...args) {
  return execFileSync("docker",args,{encoding:"utf8",timeout:30000,stdio:["ignore","pipe","pipe"]}).trim();
}
function metadata(name) {
  return JSON.parse(docker("volume","inspect",name))[0];
}
const label="io.flagon.cask.companion";
const [action,project="cask-companion",snapshot,...extra]=process.argv.slice(2);
function main() {
  requireState(["check","backup","restore"].includes(action) && /^cask-companion(?:-[a-z0-9-]+)?$/.test(project) &&
    (action==="restore" ? /^cask-companion-backup-[0-9a-f-]{36}$/.test(snapshot) : snapshot===undefined) && !extra.length,
    "Usage: node tools/companion.mjs check|backup [project] or restore <new-project> <backup-volume>");
  const id=docker("compose","-p",project,"-f","compose.companion.yml","ps","-aq","companion");
  requireState(/^[a-f0-9]{12,64}$/.test(id),"Expected exactly one companion container in that project.");
  const c=JSON.parse(docker("inspect",id))[0];
  const env=new Set(c.Config.Env);
  const config=c.Mounts.find(m=>m.Destination==="/config");
  const library=c.Mounts.find(m=>m.Destination==="/library");
  requireState(c.Config.Labels["com.docker.compose.project"]===project && c.Config.Labels["com.docker.compose.service"]==="companion" &&
    c.HostConfig.ReadonlyRootfs && !c.HostConfig.Privileged && c.HostConfig.NetworkMode!=="host" &&
    !c.HostConfig.PublishAllPorts && Object.values(c.HostConfig.PortBindings??{}).every(list=>list.every(b=>b.HostIp==="127.0.0.1")),
    "Expected an isolated companion with a read-only root and loopback-only ports.");
  for (const setting of ["MANAGERS_READ_ONLY=true","CLIENTS_READ_ONLY=true","ALLOW_SIGNUP=false","OPENSUBTITLES_DOWNLOADS=false"])
    requireState(env.has("CASK_"+setting),"Unexpected setting for CASK_"+setting.split("=")[0]);
  requireState(config?.Type==="volume" && config.RW && config.Name===project+"_companion-config" &&
    metadata(config.Name).Labels?.[label]==="config","Expected a dedicated companion configuration volume.");
  const tmp=c.HostConfig.Tmpfs??{};
  requireState(library && !library.RW && ["/downloads","/data"].every(path=>tmp[path]?.split(",").includes("ro")) &&
    c.Mounts.every(m=>m===config || m===library || (m.Type==="tmpfs" && m.Destination in tmp)) &&
    Object.keys(tmp).every(k=>["/tmp","/downloads","/data"].includes(k)), "Unexpected storage layout. Check the read-only mounts.");
  if(action==="check"){
    console.log("Manager and client locks enabled. Storage and port checks passed.");
    console.log(library.Type==="bind"?"Library mounted read-only.":"No host library mounted.");
    requireState(c.State.Running && c.State.Health?.Status==="healthy","Companion is stopped or unhealthy.");
    console.log("Companion is healthy.");
    return;
  }
  const restore=action==="restore";
  requireState(["created","exited"].includes(c.State.Status) && !docker("ps","-q","--filter","volume="+config.Name),
    "Stop the companion and all users of its configuration before copying.");
  const backup=restore?snapshot:"cask-companion-backup-"+randomUUID();
  if(restore){
    const info=metadata(backup);
    requireState(info.Labels?.[label]==="backup" && info.Labels?.["io.flagon.cask.source"]!==project &&
      !docker("ps","-q","--filter","volume="+backup),"Expected an unused backup from a different companion project.");
  } else {
    docker("volume","create","--label",label+"=backup","--label","io.flagon.cask.source="+project,backup);
  }
  const [source,target]=restore?[backup,config.Name]:[config.Name,backup];
  try {
    execFileSync("docker",["run","--rm","-i","--network","none","--read-only","--pull","never",
      "--mount","type=volume,src="+source+",dst=/source,readonly,volume-nocopy",
      "--mount","type=volume,src="+target+",dst=/target,volume-nocopy",
      "--tmpfs","/config:ro","--tmpfs","/data:ro","--entrypoint","node",c.Image,"--input-type=module","-",action],
      {input:readFileSync(new URL("./companion-copy.mjs",import.meta.url)),stdio:["pipe","inherit","inherit"],timeout:600000});
  } catch {
    throw new Error("Copy failed. Leave the original intact. Do not use the incomplete destination "+target);
  }
  console.log(restore?"Restored and verified "+project:backup);
}
try {main()} catch(error) {
  console.error(error.cmd?"Docker inspection failed. Check the project, volume and Docker access.":error.message);
  process.exitCode=1;
}
