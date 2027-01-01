// A fixture Torznab source and loopback BitTorrent v1 seeder for generated video.
// The client must obtain the payload through piece requests. The fixture
// never writes a file in the download or library directories.
import assert from "node:assert/strict";
import {createHash} from "node:crypto";
import {once} from "node:events";
import {createServer} from "node:http";
import {createServer as createTLS} from "node:https";
import {readFile} from "node:fs/promises";
import {connect} from "node:net";

const privateMode=process.argv.includes("--private-tracker");
const pieceSize=65536;
const digest=bytes=>createHash("sha1").update(bytes).digest();
function word(n){
  const value=Buffer.alloc(4);
  value.writeUInt32BE(n);
  return value;
}
const str=s=>s.length+":"+s;

export function torrent(name,files,port=8443){
  const data=Buffer.concat(files.map(f=>f.bytes));
  const pieces=[];
  for(let i=0;i<data.length;i+=pieceSize)pieces.push(digest(data.subarray(i,i+pieceSize)));
  const layout=files.length===1?"6:lengthi"+data.length+"e":
    "5:filesl"+files.map(f=>"d6:lengthi"+f.bytes.length+"e4:pathl"+f.name.split("/").map(str).join("")+"ee").join("")+"e";
  const info=Buffer.concat([
    Buffer.from("d"+layout+"4:name"+str(name)+"12:piece lengthi"+pieceSize+"e6:pieces"+pieces.length*20+":"),
    ...pieces,Buffer.from(privateMode?"7:privatei1e6:source"+str(port===8443?"Fixture":"Second")+"e":"e"),
  ]);
  const hash=digest(info);
  const announce="https://127.0.0.1:"+port+"/announce?passkey=fixture";
  const tiers=privateMode&&process.argv.includes("--series") ? "13:announce-listll"+str(announce)+"el"+str("https://127.0.0.1:8443/announce/backup?passkey=fixture")+"ee" : "";
  return {data,info,metadataRequests:0,hash:hash.toString("hex"),count:pieces.length,fetches:0,bytesSent:0,
    metainfo:Buffer.concat([Buffer.from(privateMode?"d8:announce"+str(announce)+tiers+"4:info":"d4:info"),info,Buffer.from("e")])};
}

export async function indexer(releases,host="127.0.0.1",port=8120,onRecent){
  const cookie=process.argv.includes("--rss-cookie");
  const server=cookie?createTLS({key:await readFile("/tmp/tracker.key"),cert:await readFile("/tmp/tracker.crt")}):createServer();
  server.on("request",(req,res)=>{
    const url=new URL(req.url,"http://localhost");
    const q=url.searchParams;
    if(process.argv.includes("--rss")){
      if(req.method!=="GET")return res.writeHead(405).end();
      if(cookie&&(req.headers.cookie!=="uid=27; session=fixture-session"||url.search))return res.writeHead(403).end();
      if(req.url===(cookie?"/releases.rss":"/releases.rss?apikey=fixture-key")){
        const entries=releases.filter(r=>!r.rolledOff).map(r=>'<item><title>'+r.title+'</title>'+
          (r.magnet?'<torrent:magnetURI>magnet:?xt=urn:btih:'+r.hash+'</torrent:magnetURI>':
            (process.argv.includes("--derive-hash")?"":'<torrent:infoHash>'+r.hash+'</torrent:infoHash>')+'<enclosure url="/files/'+r.hash+'.torrent" length="'+r.metainfo.length+'"/>')+
          '<torrent:contentLength>'+r.data.length+'</torrent:contentLength><torrent:seeds>'+(r.seeders??12)+'</torrent:seeds></item>');
        return res.end('<rss version="2.0" xmlns:torrent="urn:fixture"><channel>'+entries.join("")+'</channel></rss>');
      }
      const release=releases.find(r=>req.url==="/files/"+r.hash+".torrent");
      if(!release)return res.writeHead(403).end();
      release.fetches++;
      return res.writeHead(200,{"content-type":"application/x-bittorrent"}).end(release.metainfo);
    }
    if(url.pathname!=="/api"||q.get("apikey")!=="fixture-key")return res.writeHead(403).end();
    if(q.get("t")==="get"){
      const release=releases.find(r=>r.hash===q.get("id"));
      if(!release)return res.writeHead(404).end();
      release.fetches++;
      return res.writeHead(200,{"content-type":"application/x-bittorrent"}).end(release.metainfo);
    }
    const recent=onRecent && q.get("t")==="search" && !q.has("q");
    if(recent)onRecent();
    const item=releases.filter(r=>recent||r.query===q.get("q")).map(release=>'<item><title>'+release.title+'</title>'+
      (privateMode?'<attr name="magneturl" value="magnet:?xt=urn:btih:'+release.hash+'"/>':"")+
      (release.magnet?'<link>magnet:?xt=urn:btih:'+release.hash+'</link>':'<enclosure url="/api?t=get&amp;id='+release.hash+'"/>')+
      '<attr name="infohash" value="'+release.hash+'"/><size>'+release.data.length+'</size>'+
      '<attr name="seeders" value="'+(release.seeders??12)+'"/><attr name="tmdbid" value="'+release.tmdb+'"/></item>').join("");
    res.end("<rss><channel>"+item+"</channel></rss>");
  });
  await once(server.listen(port,host),"listening");
  return server;
}

// One peer per connection. Both directions use the same v1 wire framing.
async function openPeer(release,id,localAddress,onReady,onMessage,metadata=false,incoming){
  // Transmission tracks known seeds by address. The receiver must be a
  // distinct peer, also confined to the loopback network.
  const socket=incoming?await incoming():connect({host:"127.0.0.1",port:51413,localAddress});
  socket.setTimeout(30000,()=>socket.destroy(new Error("Peer handshake timed out")));
  if(!incoming)await once(socket,"connect");
  const accepted=Promise.withResolvers();
  socket.once("error",accepted.reject);
  socket.once("close",()=>accepted.reject(new Error("Peer closed before handshake")));
  const hash=Buffer.from(release.hash,"hex");
  const handshake=Buffer.concat([Buffer.from("\x13BitTorrent protocol"),Buffer.alloc(8),hash,Buffer.from(id)]);
  const send=(type,...body)=>{
    const payload=Buffer.concat([Buffer.from([type]),...body]);
    socket.write(Buffer.concat([word(payload.length),payload]));
  };
  let buffer=Buffer.alloc(0),ready=false;
  socket.on("data",chunk=>{
    buffer=Buffer.concat([buffer,chunk]);
    if(!ready){
      if(buffer.length<68)return;
      assert.ok(buffer.subarray(28,48).equals(hash));
      buffer=buffer.subarray(68);
      ready=true;
      socket.setTimeout(0);
      onReady(send);
      accepted.resolve();
    }
    while(buffer.length>=4){
      const length=buffer.readUInt32BE();
      assert.ok(length<=65536);
      if(buffer.length<length+4)break;
      const msg=buffer.subarray(4,length+4);
      buffer=buffer.subarray(length+4);
      if(length)onMessage(send,msg);
    }
  });
  if(metadata)handshake[25]|=0x10; // BEP 10 extension protocol
  socket.write(handshake);
  await accepted.promise;
  return {socket,send};
}

// Announce half the pieces first so the browser can verify partial progress
// and restart Cask with a live connection. HAVE messages release the rest.
export async function seed(release,edgesOnly=false){
  let available=edgesOnly?16:Math.floor(release.count/2),remoteMetadataID;
  const tail=edgesOnly?Math.floor((release.data.length-512*1024)/pieceSize):release.count;
  if(edgesOnly)assert.ok(tail>available);
  const {socket,send}=await openPeer(release,"-CS0001-123456789012","127.0.0.1",send=>{
    const bits=Buffer.alloc(Math.ceil(release.count/8));
    for(let i=0;i<release.count;i++)if(i<available||i>=tail)bits[i>>3]|=128>>(i%8);
    send(5,bits);
    if(release.magnet){
      assert.ok(release.info.length<=16384);
      send(20,Buffer.from([0]),Buffer.from("d1:md11:ut_metadatai1ee13:metadata_sizei"+release.info.length+"ee"));
    }
    send(1);
  },(send,msg)=>{
    // BEP 9. The generated movie fits in one metadata block. A peer
    // advertises its own message ID for replies in the extension handshake.
    if(release.magnet&&msg[0]===20){
      const body=msg.subarray(2).toString("latin1");
      if(msg[1]===0){
        const match=/11:ut_metadatai([0-9]+)e/.exec(body);
        if(match)remoteMetadataID=Number(match[1]);
      }else if(msg[1]===1){
        assert.ok(remoteMetadataID>0&&remoteMetadataID<=255);
        assert.match(body,/8:msg_typei0e/);
        assert.match(body,/5:piecei0e/);
        release.metadataRequests++;
        send(20,Buffer.from([remoteMetadataID]),Buffer.from("d8:msg_typei1e5:piecei0e10:total_sizei"+release.info.length+"ee"),release.info);
      }
      return;
    }
    if(msg[0]!==6)return;
    assert.equal(msg.length,13);
    const piece=msg.readUInt32BE(1),offset=msg.readUInt32BE(5),size=msg.readUInt32BE(9);
    const start=piece*pieceSize+offset;
    assert.ok((piece<available||piece>=tail)&&size>0&&size<=16384&&offset+size<=pieceSize&&start+size<=release.data.length);
    send(7,msg.subarray(1,9),release.data.subarray(start,start+size));
    release.bytesSent+=size;
  },release.magnet,release.incoming);
  return {
    finish(){
      assert.ok(!socket.destroyed);
      while(available<tail)send(4,word(available++));
    },
    close(){socket.destroy();},
  };
}

// Verify that import left the client able to serve a complete piece to
// another peer. Request blocks only from the generated torrent.
export async function readBack(release){
  const block=16384;
  const pending=new Set([0,block,2*block,3*block]);
  let choked=true;
  const complete=Promise.withResolvers();
  const {socket}=await openPeer(release,"-CS0002-123456789012","127.0.0.2",send=>send(2),(send,msg)=>{
    // Request unresolved blocks once per transition to unchoked.
    if(msg[0]===0)choked=true;
    if(msg[0]===1&&choked){
      choked=false;
      for(const offset of pending)send(6,word(0),word(offset),word(block));
    }
    if(msg[0]!==7)return;
    assert.equal(msg.readUInt32BE(1),0);
    const offset=msg.readUInt32BE(5);
    // A late response after a choke can duplicate a reissued block.
    // Validate every response and count each expected offset once.
    assert.ok(offset<pieceSize&&offset%block===0);
    pending.delete(offset);
    assert.ok(msg.subarray(9).equals(release.data.subarray(offset,offset+block)));
    if(!pending.size)complete.resolve(pieceSize);
  });
  const timer=setTimeout(()=>complete.reject(new Error("No upload from completed torrent")),30000);
  try{return await complete.promise;}
  finally{clearTimeout(timer);socket.destroy();}
}
