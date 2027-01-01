// Each run owns two disposable Compose projects. No host ports or external network.
import assert from "node:assert/strict";
import {execFileSync} from "node:child_process";
import {randomUUID} from "node:crypto";
import {chmodSync, mkdirSync, mkdtempSync, readFileSync, rmdirSync, unlinkSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {join} from "node:path";

const project="cask-companion-test-"+randomUUID();
const restored=project+"-restore";
const env={...process.env,CASK_TEST_IMAGE:process.env.CASK_TEST_IMAGE||"cask:local",CASK_COMPANION_PORT:"18081",CASK_COMPANION_BASE_URL:"http://127.0.0.1:18081"};
// Generate a sample on the host via stdout. Docker only ever mounts it read-only.
const sample=execFileSync("docker",["run","--rm","--network","none","--read-only","--pull","never",
  "--tmpfs","/data:ro","--tmpfs","/config:ro","--entrypoint","ffmpeg",env.CASK_TEST_IMAGE,
  "-nostdin","-loglevel","error","-f","lavfi","-i","testsrc2=size=320x180:rate=24","-t","16",
  "-c:v","libvpx-vp9","-threads","2","-deadline","realtime","-cpu-used","8","-b:v","180k","-f","webm","pipe:1"],
  {timeout:30000,maxBuffer:4<<20});
const library=mkdtempSync(join(tmpdir(),"cask-test-media-"));
const movies=join(library,"Movies");
const movie=join(movies,"Restored Movie (2025) {tmdb-9845}.webm");
mkdirSync(movies);
writeFileSync(movie,sample,{flag:"wx"});
// The container UID may differ from the runner's UID on Linux.
chmodSync(movie,0o644);
chmodSync(movies,0o755);
chmodSync(library,0o755);
env.CASK_COMPANION_LIBRARY=library;
const fixture={email:randomUUID()+"@example.test",password:randomUUID(),apiKey:randomUUID()};
const script=readFileSync(new URL("./companion-session.mjs",import.meta.url),"utf8");
const run=(bin,args,input)=>execFileSync(bin,args,{input,env,encoding:"utf8",timeout:150000}).trim();
function compose(name,...args) {
  return run("docker",["compose","-p",name,"-f","compose.companion.yml","-f","compose.companion-library.yml","-f","tests/companion-isolation.yml",...args]);
}
function tool(...args) {
  return run(process.execPath,["tools/companion.mjs",...args]);
}
function verify(name,first=false) {
  compose(name,"up","-d","--no-build","--pull","never","--wait","--wait-timeout","120");
  const check=tool("check",name);
  assert.match(check,/Library mounted read-only/);
  console.log(check);
  const container=compose(name,"ps","-q","companion");
  const input=script+"\nawait verify("+JSON.stringify(fixture)+","+first+");";
  console.log(run("docker",["exec","-i",container,"node","--input-type=module"],input));
}
let backup;
try {
  verify(project,true);
  assert.throws(()=>tool("backup",project),/Stop the companion/);
  compose(project,"stop");
  backup=tool("backup",project);
  assert.match(backup,/^cask-companion-backup-[0-9a-f-]{36}$/);
  verify(project);
  compose(project,"stop");
  compose(restored,"create","--no-build","--pull","never");
  console.log(tool("restore",restored,backup));
  assert.throws(()=>tool("restore",restored,backup),/empty destination/);
  verify(restored);
  assert.ok(sample.equals(readFileSync(movie)));
  console.log("PASS: unchanged read-only media and restored viewing position");
  console.log("PASS: cold backup, restart, restore into separate storage, refusal to overwrite");
} finally {
  for(const name of [project,restored]) compose(name,"down","-v");
  if(/^cask-companion-backup-[0-9a-f-]{36}$/.test(backup))
    run("docker",["volume","rm",backup]);
  unlinkSync(movie);
  rmdirSync(movies);
  rmdirSync(library);
}
