// Sent on stdin to the offline, network-disabled copy container.
import fs from "node:fs";
import {createHash} from "node:crypto";

async function walk(root,target) {
  const hash=createHash("sha256");
  async function visit(relative) {
    const path=root+relative;
    const output=target+relative;
    const info=fs.lstatSync(path);
    const dir=info.isDirectory();
    if(!dir && !info.isFile()) throw Error();
    const mode=info.mode & 0o777;
    hash.update(JSON.stringify([relative,info.uid,info.gid,mode,dir?null:info.size]));
    if(dir) {
      if(target && relative) fs.mkdirSync(output,{mode:0o700});
      for(const name of fs.readdirSync(path).sort()) await visit(relative+"/"+name);
    } else {
      for await(const bytes of fs.createReadStream(path)) hash.update(bytes);
      if(target) fs.copyFileSync(path,output,fs.constants.COPYFILE_EXCL);
    }
    if(target) {
      fs.chownSync(output,info.uid,info.gid);
      fs.chmodSync(output,mode);
      fs.utimesSync(output,info.atime,info.mtime);
    }
  }
  await visit("");
  return hash.digest("hex");
}

try {
  const restore=process.argv[2]==="restore";
  const root=restore?"/source/config":"/source";
  const target=restore?"/target":"/target/config";
  if(fs.readdirSync("/target").length || !fs.lstatSync(root+"/auth.sqlite").isFile()) throw Error();
  if(restore){
    const digest=fs.readFileSync("/source/sha256","utf8");
    if(await walk(root)!==digest) throw Error();
  } else fs.mkdirSync(target,{mode:0o700});
  const before=await walk(root,target);
  if(await walk(target)!==before) throw Error();
  if(!restore) fs.writeFileSync("/target/sha256",before,{mode:0o600,flag:"wx"});
} catch {
  console.error("Expected a complete offline configuration, regular files, matching checksums and an empty destination.");
  process.exitCode=1;
}
