// A TLS tracker for generated torrents only. No public network or real passkeys.
import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {createServer} from "node:https";
import {createServer as listen} from "node:net";
import {once} from "node:events";

export async function tracker(releases,port=8443){
  const peers=new Map(),seen=new Set(),failed=new Set();
  for(const release of releases){
    const connected=Promise.withResolvers();
    const listener=listen(socket=>{listener.close();connected.resolve(socket);});
    await once(listener.listen(0,"127.0.0.2"),"listening");
    const {port}=listener.address();
    peers.set(release.hash,{listener,address:Buffer.from([127,0,0,2,port>>8,port&255])});
    // Only a successful announce tells Deluge which port has this payload.
    release.incoming=async()=>{
      const deadline=AbortSignal.timeout(25000);
      return Promise.race([connected.promise,once(deadline,"abort").then(()=>{throw Error("No connection from Deluge after "+seen.size+" tracker announces")})]);
    };
  }
  const server=createServer({key:await readFile("/tmp/tracker.key"),cert:await readFile("/tmp/tracker.crt")},(req,res)=>{
    const url=new URL(req.url,"https://127.0.0.1:8443");
    assert.equal(req.headers.cookie,undefined);
    assert.ok(!req.url.includes("fixture-session"));
    assert.equal(url.searchParams.get("passkey"),"fixture");
    assert.equal(url.searchParams.has("apikey"),false);
    // info_hash holds arbitrary binary bytes, without UTF-8 conversion.
    const encoded=/[?&]info_hash=([^&]*)/.exec(url.search)?.[1];
    assert.ok(encoded);
    const raw=encoded.replace(/\+/g," ").replace(/%([a-f0-9]{2})/gi,(_,hex)=>String.fromCharCode(parseInt(hex,16)));
    const hash=Buffer.from(raw,"latin1").toString("hex");
    assert.ok(peers.has(hash));
    if(process.argv.includes("--series")){
      if(url.pathname==="/announce"){
        failed.add(hash);
        return res.writeHead(503,{"connection":"close"}).end("Unavailable");
      }
      assert.equal(url.pathname,"/announce/backup");
    }else assert.equal(url.pathname,"/announce");
    seen.add(hash);
    if(port===8444)return res.end("d8:intervali60e5:peers0:e");
    res.end(Buffer.concat([Buffer.from("d8:intervali60e5:peers6:"),peers.get(hash).address,Buffer.from("e")]));
  });
  await once(server.listen(port,"127.0.0.1"),"listening");
  return {close(){server.close();for(const p of peers.values())p.listener.close()},verify(releases){
    assert.deepEqual(seen,new Set(releases.map(r=>r.hash)));
    if(process.argv.includes("--series")){
      assert.deepEqual(failed,seen);
      console.log("PASS: Deluge reached the backup tier despite primary tracker failures");
    }
    console.log("PASS: Deluge announced each verified private torrent to the pinned HTTPS tracker");
  }};
}
