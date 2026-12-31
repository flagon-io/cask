import { createHash } from "node:crypto";
import { existsSync } from "node:fs";
import { createServer } from "node:http";

const movieHash="0123456789abcdef0123456789abcdef01234567";
const combinedName="fixture.S03E01-E02.mkv";
const combinedInfo=`d6:lengthi1200000000e4:name${combinedName.length}:${combinedName}12:piece lengthi16777216e6:pieces1440:${"x".repeat(1440)}e`;
const combinedHash=createHash("sha1").update(combinedInfo).digest("hex");
const combinedTorrent=Buffer.from(`d4:info${combinedInfo}e`);
const packHash="c".repeat(40);
const packFiles=[1,2,3].map(n=>{
  const bytes=Number(process.env["CASK_FIXTURE_PACK_BYTES_"+n]);
  return {name:"fixture.S02E0"+n+(bytes?".webm":".mkv"),size:bytes||7};
});
const episodeHash="b".repeat(40);
const dailyHash="e".repeat(40);
const nzbJobs=new Map();
const nzbReleases=[
  {id:"movie",title:"Fixture Already Available",year:2024,tmdb:1002,dir:"job",segment:"fixture@example.test"},
  {id:"prequel",title:"Fixture Prequel",year:1998,tmdb:4010,dir:"prequel",segment:"prequel@example.test"},
].map(r=>({...r,name:r.title.replaceAll(" ",".")+"."+r.year+".1080p.WEB"}));
const autoHash="a".repeat(40);
let householdReleaseAt;
const queuedHashes=new Map();
const restartTest=process.env.CASK_FIXTURE_PACK_RESTART==="true";
let packHeld=restartTest, packAdds=0, packSearches=0;
let nzbHeld=restartTest, nzbAdds=0, nzbSearches=0;
const routes = {
  "/radarr/api/v3/movie": [
    {id: 1, title: "Fixture Movie", year: 2024, tmdbId: 100, monitored: true, hasFile: true},
    {id: 2, title: "Fixture Missing", year: 2025, tmdbId: 101, monitored: true, hasFile: false},
  ],
  "/sonarr/api/v3/series": [
    {id: 1, title: "Fixture Series", year: 2023, tvdbId: 200, monitored: true, statistics: {episodeFileCount: 12}},
  ],
};
function feed(url) {
    // With a release delay the first feed poll occurs while the household
    // movie is still searching. Its notice must not bypass that delay.
    if(householdReleaseAt&&url.searchParams.get("t")==="search"&&!url.searchParams.has("q"))
      return '<rss><channel><item><guid>household-announcement</guid><title>Fixture.Automatic.Movie.2024.1080p.WEB</title><attr name="tmdbid" value="1003"/></item></channel></rss>';
    if(url.searchParams.get("t")==="search" && !url.searchParams.has("q"))
      return '<rss><channel><item><guid>fixture-announcement</guid><title>Fixture.Discovery.Movie.2025.1080p</title><attr name="tmdbid" value="1000"/></item></channel></rss>';
    if(url.searchParams.get("t")==="caps")return ('<caps><limits max="100"/><searching><search available="yes"/></searching><categories><category id="2000" name="Películas"/></categories></caps>');
    if (url.searchParams.get("q")==="Paged Linux") {
      const offset=Number(url.searchParams.get("offset")??0);
      const limit=Number(url.searchParams.get("limit")??25);
      const items=Array.from({length:Math.min(limit,26-offset)},(_,i)=>
        `<item><title>Paged Linux ${offset+i+1}</title><guid>release-${offset+i}</guid><size>123456</size></item>`);
      return `<rss xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel><torznab:response total="26" offset="${offset}"/>${items.join("")}</channel></rss>`;
    }
    if(url.searchParams.get("t")==="search"&&url.searchParams.get("q")==="Fixture Linux"){
      return ('<rss xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel><torznab:response total="1" offset="0"/><item><title>Fixture Linux ISO</title><guid>https://fixture.invalid/private?key=fixture-indexer-key</guid><pubDate>Mon, 21 Dec 2026 10:00:00 +0000</pubDate><torznab:attr name="size" value="1000000"/><torznab:attr name="seeders" value="10"/></item></channel></rss>');
    }
    if(url.searchParams.get("q")==="Fixture Discovery Series S03E01"){
      return `<rss><channel><item><title>Fixture.Discovery.Series.S03E01E02.1080p.WEB</title><enclosure url="/torznab/api?t=get&amp;id=combined"/><attr name="infohash" value="${combinedHash}"/><size>1200000000</size><attr name="seeders" value="12"/><attr name="tmdbid" value="2000"/></item></channel></rss>`;
    }
    if(url.searchParams.get("q")==="Fixture Discovery Series S02"){
      packSearches++;
      return `<rss><channel><item><title>Fixture.Discovery.Series.S02.COMPLETE.1080p.WEB</title><link>magnet:?xt=urn:btih:${packHash}</link><size>1700000000</size><attr name="seeders" value="12"/><attr name="tmdbid" value="2000"/></item></channel></rss>`;
    }
    if(["Fixture Discovery Series S00E01","Fixture Discovery Series 0x01"].includes(url.searchParams.get("q"))){
      return `<rss><channel><item><title>Fixture.Discovery.Series.S00E01.1080p.WEB</title><link>magnet:?xt=urn:btih:${"a".repeat(40)}</link><size>750000000</size><attr name="seeders" value="12"/><attr name="tmdbid" value="2000"/></item></channel></rss>`;
    }
    if(url.searchParams.get("q")==="Fixture Discovery Series 13"){
      return `<rss xmlns:torznab="urn:test"><channel><item><title>[Fans] Fixture Discovery Series - 013v2 [1080p WEB]</title><link>magnet:?xt=urn:btih:${episodeHash}</link><size>750000000</size><torznab:attr name="seeders" value="12"/><torznab:attr name="tmdbid" value="2000"/></item></channel></rss>`;
    }
    if(url.searchParams.get("q")==="Fixture Discovery Series 2024.01.01"){
      return `<rss xmlns:torznab="urn:test"><channel><item><title>Fixture.Discovery.Series.2024.01.01.1080p.WEB</title><link>magnet:?xt=urn:btih:${dailyHash}</link><size>750000000</size><torznab:attr name="seeders" value="12"/><torznab:attr name="tmdbid" value="2000"/></item></channel></rss>`;
    }
    if(["Fixture Discovery Series S01E01","Fixture Discovery Series 1x01"].includes(url.searchParams.get("q"))){
      return (`<rss xmlns:torznab="urn:test"><channel><item><title>Fixture.Discovery.Series.S01E01.1080p.WEB</title><link>magnet:?xt=urn:btih:${episodeHash}</link><size>750000000</size><torznab:attr name="seeders" value="12"/><torznab:attr name="tmdbid" value="2000"/></item></channel></rss>`);
    }
    if(url.searchParams.get("q")==="Fixture Second Movie 2026"){
      return (`<rss xmlns:torznab="urn:test"><channel><item><title>Fixture.Second.Movie.2026.1080p</title><link>magnet:?xt=urn:btih:${movieHash}&amp;tr=https://fixture.invalid/private</link><size>2147483648</size><torznab:attr name="seeders" value="14"/></item>
      <item><title>Fixture.Second.Movie.2026.720p</title><link>magnet:?xt=urn:btih:${autoHash}</link><size>1000000000</size><attr name="seeders" value="6"/></item></channel></rss>`);
    }
    if(url.searchParams.get("q")==="Fixture Automatic Movie 2024"){
      const published=householdReleaseAt?`<pubDate>${new Date(householdReleaseAt).toUTCString()}</pubDate>`:"";
      const item=(hash,tag,seeders,size,tmdb)=>`<item><title>Fixture.Automatic.Movie.2024.1080p.${tag}</title>${published}<link>magnet:?xt=urn:btih:${hash}</link><size>${size}</size><torznab:attr name="seeders" value="${seeders}"/><torznab:attr name="tmdbid" value="${tmdb}"/></item>`;
      return (`<rss xmlns:torznab="urn:test"><channel>${item(movieHash,"Wrong",220,2000000000,999)}${item(movieHash,"Large",100,30000000000,1003)}${item(autoHash,"WEB",14,2147483648,1003)}</channel></rss>`);
    }
    return ("<rss><channel/></rss>");
}

createServer(async (req,res) => {
  if(req.url.startsWith("/maze/")){
    if(req.method!=="GET"||req.headers.authorization){res.writeHead(403);return res.end();}
    const root="http://127.0.0.1:7878/maze/shows/91";
    if(req.url==="/maze/lookup/shows?thetvdb=202"){
      res.writeHead(301,{Location:root});
      return res.end();
    }
    const episodes=["Morning Report","Evening Report"].map((name,i)=>({
      name,id:300+i,season:2,number:i+1,type:"regular",airdate:"2025-01-01",
      airtime:i?"20:00":"",airstamp:i?"2025-01-02T03:00:00Z":"2025-01-01T14:00:00Z",
      _links:{show:{href:root}},
    }));
    if(req.url==="/maze/shows/91?embed=episodes")return res.end(JSON.stringify({id:91,externals:{thetvdb:202},_embedded:{episodes}}));
    const match=/^\/maze\/shows\/91\/episodebynumber\?number=([12])&season=2$/.exec(req.url);
    if(match)return res.end(JSON.stringify(episodes[Number(match[1])-1]));
    res.writeHead(404);return res.end();
  }
  // Fixed fixture responses only. Never fetch a supplied URL.
  if (req.url === "/browser/v1") {
    try {
      let raw="";
      for await(const chunk of req){raw+=chunk;if(raw.length>16384)throw Error();}
      const input=JSON.parse(raw);
      const target=new URL(input.url);
      const q=target.searchParams;
      // The provisioned indexer accepts only x-form single-episode queries.
      if (/ S0[01]E01$/.test(q.get("q"))) throw Error();
      const tv=q.get("q")==="Fixture Discovery Series 13" || / (S[0-9]+(E[0-9]+)?|[0-9]+x[0-9]+|[0-9]{4}[.][0-9]{2}[.][0-9]{2})$/.test(q.get("q"));
      const categories=q.has("q") ? [tv?"5000,5070":"2000"] : ["2000","5000,5070"];
      if(req.method!=="POST"||input.cmd!=="request.get"||target.pathname!=="/torznab/api"||
        q.get("apikey")!=="fixture-indexer-key"||q.get("t")==="search"&&!categories.includes(q.get("cat")))throw Error();
      const response='<html><body><div id="webkit-xml-viewer-source-xml">'+feed(target)+'</div></body></html>';
      res.setHeader("Content-Type","application/json");
      return res.end(JSON.stringify({status:"ok",solution:{status:200,url:input.url,response}}));
    }catch{res.writeHead(400);return res.end();}
  }
  if (req.url === "/healthz") { res.writeHead(200); return res.end("ok"); }
  if(restartTest&&req.url==="/test/nzb"&&req.socket.remoteAddress==="127.0.0.1"){
    if(req.method==="POST"&&nzbJobs.has("SABnzbd_nzo_prequel"))nzbHeld=false;
    return res.end(JSON.stringify({held:nzbHeld,adds:nzbAdds,searches:nzbSearches}));
  }
  if(restartTest&&req.url==="/test/pack"&&req.socket.remoteAddress==="127.0.0.1"){
    if(req.method==="POST"&&queuedHashes.has(packHash))packHeld=false;
    return res.end(JSON.stringify({held:packHeld,adds:packAdds,searches:packSearches}));
  }
  if (req.url.startsWith("/discord/api/webhooks/")) {
    const url=new URL(req.url,"http://fixture");
    if(req.method!=="POST"||url.searchParams.get("wait")!=="true"||!url.pathname.includes("fixture-secret")){res.writeHead(400);return res.end();}
    try{
      let raw="";for await(const chunk of req){raw+=chunk;if(raw.length>8192){res.writeHead(413);return res.end();}}
      const message=JSON.parse(raw);
      if(message.username!=="Cask"||message.allowed_mentions?.parse?.length!==0||message.embeds?.length!==1||!message.embeds[0].footer.text.startsWith("Event ")){res.writeHead(400);return res.end();}
      // Publish the release once, when the pending household request arrives.
      // Earlier profile previews and duplicate notifications cannot move its age.
      if(Number(process.env.CASK_FIXTURE_AUTO_BYTES)>0&&message.embeds[0].title==="Media requested"&&message.embeds[0].description==="Fixture Automatic Movie")
        householdReleaseAt??=Date.now();
      res.writeHead(200,{"Content-Type":"application/json"});return res.end(JSON.stringify({id:"fixture-message"}));
    }catch{res.writeHead(400);return res.end();}
  }
  const url = new URL(req.url, "http://fixture");
  if (["/torznab/api","/newznab/api"].includes(url.pathname)) {
    if(req.method!=="GET"||url.searchParams.get("apikey")!=="fixture-indexer-key"){res.writeHead(403);return res.end();}
    if(url.searchParams.get("t")==="get"){
      if(url.pathname==="/torznab/api"&&url.searchParams.get("id")==="combined")
        return res.end(`d7:comment6:secret4:info${combinedInfo}e`);
      const nzb=nzbReleases.find(r=>r.id===url.searchParams.get("id"));
      if(url.pathname==="/newznab/api"&&nzb)
        return res.end("<nzb><file><segments><segment bytes='7' number='1'>"+nzb.segment+"</segment></segments></file></nzb>");
      res.writeHead(404);return res.end();
    }
    res.setHeader("Content-Type","application/xml");
    const nzb=nzbReleases.find(r=>url.searchParams.get("q")===r.title+" "+r.year);
    if(url.pathname==="/newznab/api"&&nzb){
      if(nzb.id==="prequel")nzbSearches++;
      return res.end(`<rss><channel><item><title>${nzb.name}</title><enclosure url="/newznab/api?t=get&amp;id=${nzb.id}"/><size>1600000000</size><attr name="tmdbid" value="${nzb.tmdb}"/></item></channel></rss>`);
    }
    return res.end(feed(url));
  }
  if(url.pathname.startsWith("/qbittorrent/api/v2/torrents/")){
    if(req.headers.authorization!=="Bearer qbt_1234567890123456789012345678"){res.writeHead(403);return res.end();}
    if(req.method==="POST"&&url.pathname.endsWith("/add")){
      const form=await new Response(req,{headers:{"Content-Type":req.headers["content-type"]}}).formData();
      const hash=form.has("torrents")&&Buffer.from(await form.get("torrents").arrayBuffer()).equals(combinedTorrent)?combinedHash:String(form.get("urls")).split("magnet:?xt=urn:btih:")[1];
      const dest=form.get("savepath");
      if(hash===packHash)packAdds++;
      if(dest!=="/torrents/complete/"+([combinedHash,packHash,episodeHash,dailyHash].includes(hash)?"tv":"movies")||[...form].length!==2||![movieHash,autoHash,episodeHash,packHash,combinedHash,dailyHash].includes(hash)||queuedHashes.has(hash)){res.writeHead(409);return res.end();}
      queuedHashes.set(hash,dest);
      return res.end(JSON.stringify({success_count:1,failure_count:0,pending_count:0,added_torrent_ids:[hash]}));
    }
    if(req.method!=="GET"){res.writeHead(405);return res.end();}
    res.setHeader("Content-Type","application/json");
    if(url.pathname.endsWith("/files")){
      const hash=url.searchParams.get("hash");
      if(hash===packHash&&queuedHashes.has(hash))return res.end(JSON.stringify(packFiles.map(file=>({...file,progress:1,priority:1}))));
      return res.end(JSON.stringify(queuedHashes.has(hash)?[{name:hash===dailyHash?"Fixture.Discovery.Series.2024-01-01.mkv":hash===combinedHash?"fixture.S03E01-E02.mkv":hash===episodeHash?"fixture.S01E01.mkv":"fixture.mkv",size:7,progress:1,priority:1}]:[]));
    }
    if(!url.pathname.endsWith("/info")){res.writeHead(404);return res.end();}
    const hash=url.searchParams.get("hashes");
    if(packHeld&&hash===packHash&&queuedHashes.has(hash))
      return res.end(JSON.stringify([{hash,state:"downloading",save_path:queuedHashes.get(hash),progress:0.5,amount_left:850000000}]));
    if(hash)return res.end(JSON.stringify(queuedHashes.has(hash)?[{hash,state:"stalledUP",save_path:queuedHashes.get(hash),progress:1,amount_left:0}]:[]));
    return res.end(JSON.stringify([{hash:"fixture-hash",name:"Fixture Torrent",state:"downloading",progress:0.5,size:1000000,dlspeed:1000,eta:500}]));
  }
  if(url.pathname==="/transmission/rpc"){
    if(req.method!=="POST"){res.writeHead(405);return res.end();}
    if(req.headers["x-transmission-session-id"]!=="fixture-session"){res.writeHead(409,{"X-Transmission-Session-Id":"fixture-session"});return res.end();}
    let raw="";for await(const chunk of req)raw+=chunk;
    if(JSON.parse(raw).method!=="torrent_get"){res.writeHead(400);return res.end();}
    res.setHeader("Content-Type","application/json");return res.end(JSON.stringify({jsonrpc:"2.0",id:1,result:{torrents:[{hash_string:"fixture-hash",name:"Fixture Transmission",status:6,percent_done:1}]}}));
  }
  if(url.pathname==="/deluge/json"){
    if(req.method!=="POST"){res.writeHead(405);return res.end();}
    let raw="";for await(const chunk of req)raw+=chunk;
    const rpc=JSON.parse(raw);
    let result;
    if(rpc.method==="auth.login"&&rpc.params[0]==="deluge"){
      res.setHeader("Set-Cookie","_session_id=fixture-deluge-session; Path=/deluge");result=true;
    }else if(req.headers.cookie?.includes("_session_id=fixture-deluge-session")){
      if(rpc.method==="web.connected")result=true;
      if(rpc.method==="core.get_torrent_status"&&[movieHash,autoHash,episodeHash].includes(rpc.params[0])){
        const episode=rpc.params[0]===episodeHash;
        const bytes=Number(process.env.CASK_FIXTURE_AUTO_BYTES);
        const video=rpc.params[0]===autoHash&&bytes>0;
        const path=episode?"fixture.S01E01.mkv":video?"automatic.webm":"fixture.mkv";
        result={is_finished:true,state:"Seeding",progress:100,save_path:"/data/torrents/"+(episode?"tv":"movies"),files:[{path,size:video?bytes:7,index:0}],file_progress:[1]};
      }
      if(rpc.method==="core.get_torrent_status"&&rpc.params[0]===combinedHash&&queuedHashes.has(combinedHash))
        result={is_finished:true,state:"Seeding",progress:100,save_path:"/data/torrents/tv",files:[{path:"fixture.S03E01-E02.mkv",index:0,size:7}],file_progress:[1]};
      if(rpc.method==="core.add_torrent_file"&&rpc.params[0]===combinedHash+".torrent"&&rpc.params[1]===combinedTorrent.toString("base64")&&rpc.params[2]?.move_completed_path==="/data/torrents/tv"){
        if(queuedHashes.has(combinedHash))throw Error("duplicate combined episode");
        queuedHashes.set(combinedHash,"/data/torrents/tv");result=combinedHash;
      }
      if(rpc.method==="core.get_torrent_status"&&rpc.params[0]===packHash && queuedHashes.has(packHash))
        result={is_finished:true,state:"Seeding",progress:100,save_path:"/data/torrents/tv",files:packFiles.map(({name,size},index)=>({path:name,index,size})),file_progress:[1,1,1]};
      if(rpc.method==="core.add_torrent_magnet"&&rpc.params[0]==="magnet:?xt=urn:btih:"+packHash){
        if(queuedHashes.has(packHash))throw Error("duplicate season pack");
        queuedHashes.set(packHash,"/data/torrents/tv");result=packHash;
      }
      if(rpc.method==="core.get_config_values"&&rpc.params[0].join(",")==="move_completed")result={move_completed:true};
      if(rpc.method==="core.get_session_state")result=[];
      if(rpc.method==="core.add_torrent_magnet"){
        const destination="/data/torrents/"+(rpc.params[0].endsWith(episodeHash)||rpc.params[0].endsWith(combinedHash)||rpc.params[0].endsWith(packHash)?"tv":"movies");
        if(rpc.params[1]?.move_completed_path!==destination||Object.keys(rpc.params[1]).length!==1){res.writeHead(400);return res.end();}
      }
      if(rpc.method==="core.add_torrent_magnet"&&rpc.params[0]==="magnet:?xt=urn:btih:"+movieHash)result=movieHash;
      if(rpc.method==="core.add_torrent_magnet"&&rpc.params[0]==="magnet:?xt=urn:btih:"+episodeHash)result=episodeHash;
      if(rpc.method==="core.add_torrent_magnet"&&rpc.params[0]==="magnet:?xt=urn:btih:"+autoHash){
        if(queuedHashes.has(autoHash)||(householdReleaseAt&&Date.now()<Math.floor(householdReleaseAt/1000)*1000+60000)){
          res.writeHead(409);return res.end();
        }
        queuedHashes.set(autoHash,"/data/torrents/movies");
        result=autoHash;
      }
      if(rpc.method==="core.get_torrents_status")result={"fixture-deluge-hash":{name:"Fixture Deluge",state:"Downloading",progress:37.5,total_size:1000000}};
    }
    if(result===undefined){res.writeHead(403);return res.end();}
    res.setHeader("Content-Type","application/json");return res.end(JSON.stringify({id:rpc.id,result,error:null}));
  }
  if(url.pathname==="/sabnzbd/api"&&url.searchParams.get("apikey")==="fixture-sab-key"){
    const mode=url.searchParams.get("mode");
    res.setHeader("Content-Type","application/json");
    if(mode==="addfile"&&req.method==="POST"){
      let body="";for await(const chunk of req){body+=chunk;if(body.length>8192){res.writeHead(413);return res.end();}}
      const release=nzbReleases.find(r=>r.name===url.searchParams.get("nzbname"));
      if(!release||!body.includes(release.segment)||body.includes("fixture-fetch")||body.includes("fixture-indexer-key")){res.writeHead(400);return res.end();}
      const id="SABnzbd_nzo_"+release.id;
      if(release.id==="prequel")nzbAdds++;
      if(nzbJobs.has(id)){res.writeHead(409);return res.end();}
      nzbJobs.set(id,{...release,nzo_id:id,polls:0});
      return res.end(JSON.stringify({status:true,nzo_ids:[id]}));
    }
    if(mode==="history"||mode==="queue"&&(url.searchParams.has("search")||url.searchParams.has("nzo_ids"))){
      const job=url.searchParams.has("search")?[...nzbJobs.values()].find(j=>j.name===url.searchParams.get("search")):nzbJobs.get(url.searchParams.get("nzo_ids"));
      const slots=[];
      const waiting=job?.id==="prequel"&&(nzbHeld||(!restartTest&&job.polls===0));
      if(waiting&&mode==="queue"){
        job.polls++;
        slots.push({nzo_id:job.nzo_id,status:"Downloading",mb:"100",mbleft:"63",percentage:"37"});
      }
      if(job&&!waiting&&mode==="history")
        slots.push({nzo_id:job.nzo_id,status:"Completed",storage:"/data/usenet/complete/"+job.dir});
      return res.end(JSON.stringify({[mode]:{slots,...(mode==="queue"?{paused:false}:{})}}));
    }
  }
  if(url.pathname==="/sabnzbd/api"){
    if(req.method!=="GET"||url.searchParams.get("mode")!=="queue"||url.searchParams.get("apikey")!=="fixture-sab-key"){res.writeHead(403);return res.end();}
    res.setHeader("Content-Type","application/json");return res.end(JSON.stringify({queue:{paused:false,slots:[{nzo_id:"fixture-id",filename:"Fixture Usenet",status:"Downloading",percentage:"25",mb:"100",timeleft:"0:01:20"}]}}));
  }
  if(url.pathname.startsWith("/tmdb/4/")){
    const path=url.pathname.slice(7);
    const respond=data=>{res.writeHead(200,{"Content-Type":"application/json"});res.end(JSON.stringify(data));};
    if(req.method==="POST"&&req.headers.authorization==="Bearer fixture-tmdb-token"){
      if(path==="/auth/request_token")return respond({success:true,request_token:"temporary-fixture"});
      if(path==="/auth/access_token")return respond({success:true,access_token:"fixture-watch-access",account_id:"fixture-watch-owner"});
    }
    if(req.method==="GET"&&req.headers.authorization==="Bearer fixture-watch-access"&&url.searchParams.get("page")==="1"){
      const pages={page:1,total_pages:1,total_results:1};
      if(path==="/account/fixture-watch-owner/movie/watchlist")return respond({...pages,total_results:2,results:[{id:1003,title:"Fixture Automatic Movie",release_date:"2024-01-01"},{id:1001,title:"Fixture Second Movie",release_date:"2026-01-01"}]});
      if(path==="/account/fixture-watch-owner/tv/watchlist")return respond({...pages,results:[{id:2000,name:"Fixture Discovery Series",first_air_date:"2024-01-01"}]});
    }
    res.writeHead(403);return res.end();
  }
  if (req.method !== "GET" && !(req.method==="POST" && ["/radarr/api/v3/movie","/sonarr/api/v3/series"].includes(url.pathname))) { res.writeHead(405); return res.end(); }
  if (url.pathname.startsWith("/plex/") || url.pathname.startsWith("/emby/") || url.pathname.startsWith("/jellyfin/")) {
    let body;
    if(url.pathname.startsWith("/plex/") && req.headers["x-plex-token"]==="fixture-plex-token"){
      if(url.pathname==="/plex/photo/:/transcode" && url.searchParams.get("url")==="/library/metadata/42/thumb"){
        res.writeHead(200,{"Content-Type":"image/png"});
        return res.end(Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=","base64"));
      }
      if(url.pathname==="/plex/identity")body={MediaContainer:{machineIdentifier:"cinema"}};
      if(url.pathname==="/plex/library/sections")body={MediaContainer:{size:1,Directory:[{key:"1",type:"movie"}]}};
      if(url.pathname==="/plex/library/sections/1/all"&&url.searchParams.get("includeGuids")==="1")body={MediaContainer:{size:1,totalSize:1,offset:0,Metadata:[{ratingKey:"42",type:"movie",Genre:[{tag:"Adventure"}],addedAt:1700000000,title:"Fixture Already Available",Guid:[{id:"tmdb://1002"}]}]}};
    }
    if(url.pathname==="/emby/Items"&&req.headers["x-emby-token"]==="fixture-emby-token")body={Items:[{ServerId:"fixture",Id:"42",Type:"Movie",Name:"Fixture Movie",Genres:["Adventure"],ProviderIds:{Tmdb:"100"}}],StartIndex:0,TotalRecordCount:1};
    if(url.pathname==="/jellyfin/Items"&&req.headers.authorization==='MediaBrowser Token="fixture-jellyfin-token"')body={Items:[{ServerId:"fixture",Id:"0123456789abcdef0123456789abcdef",Type:"Series",Name:"Fixture Library Series",ProviderIds:{Tmdb:"2001",Tvdb:"201"}}],StartIndex:0,TotalRecordCount:1};
    if(!body){res.writeHead(403);return res.end();}
    res.writeHead(200,{"Content-Type":"application/json"});return res.end(JSON.stringify(body));
  }
  if (url.pathname.startsWith("/tmdb/")) {
    if (req.headers.authorization !== "Bearer fixture-tmdb-token") { res.writeHead(401); return res.end(); }
    const archive={id:9001,title:"Archive Feature",release_date:"1997-01-02"};
    const movie = {id:1000,title:"Fixture Discovery Movie",release_date:"2025-01-01",overview:"A fictional movie for automated testing.",genre_ids:[18],vote_average:8.2,runtime:103,genres:[{name:"Drama"}]};
    const episodeGroups={id:2000,results:[
      ...(process.env.CASK_FIXTURE_ORDER==="irregular"?[{type:2,id:"abcdef0123456789abcdef01",name:"Broadcast sequence"}]:[]),
      {type:2,id:"0123456789abcdef01234567",name:"Include specials"},
    ]};
    const series = {id:2000,original_language:"ja",name:"Fixture Discovery Series",first_air_date:"2024-01-01",external_ids:{tvdb_id:202},number_of_seasons:3};
    const other = {id:1001,title:"Fixture Second Movie",release_date:"2026-01-01"};
    const available={id:1002,title:"Fixture Already Available",release_date:"2024-01-01"};
    const automated={id:1003,original_language:"ja",runtime:100,title:"Fixture Automatic Movie",release_date:"2024-01-01"};
    const newSeries={id:2002,name:"Fixture Delegated Series",first_air_date:"2024-01-01",external_ids:{tvdb_id:203},number_of_seasons:2};
    const librarySeries={id:2001,name:"Fixture Library Series",first_air_date:"2024-01-01",external_ids:{tvdb_id:201},number_of_seasons:3};
    const items = url.pathname.includes("/tv") ? [series,librarySeries,newSeries] : [movie,other,available,automated];
    const path = url.pathname.slice(5);
    let body;
    if (path === "/configuration") body={images:{}};
    else if(path==="/list/43") body={id:43,name:"Festival selections",item_count:100,items:Array.from({length:100},(_,i)=>({id:10010+i,title:"Film number "+(i+1),media_type:"movie"}))};
    else if(path==="/list/42") body={id:"42",name:"Favorites",item_count:3,items:[archive,{id:9002,name:"Weekly Feature",media_type:"tv"},{...archive,id:9003,adult:true}]};
    else if(path==="/list/44") body={id:44,name:"Weekend picks",item_count:3,items:[archive,automated,{id:9002,name:"Weekly Feature",media_type:"tv",first_air_date:"2020-05-01"}]};
    else if(path==="/list/45" || path==="/list/46"){
      const follow=path==="/list/45";
      const items=Array.from({length:follow?1997:2500},(_,i)=>({
        id:2000000000+i,title:"Festival film "+(i+1),release_date:"2099-05-01",media_type:"movie"
      }));
      if(follow){
        items.unshift(archive);
        if(existsSync("/tmp/new-list-movie"))items.push(automated,{id:1003,name:"Another Series",media_type:"tv",first_air_date:"2024-01-01"});
      }
      const page=Number(url.searchParams.get("page"));
      body={id:follow?45:46,name:follow?"Movie nights":"Next century",item_count:items.length,page,items:items.slice((page-1)*20,page*20)};
    }
    else if (path==="/trending/all/day") body={results:[{...archive,media_type:"movie"}],total_pages:1};
    else if (path==="/trending/all/week") body={results:[{id:9002,name:"Weekly Feature",media_type:"tv"}],total_pages:1};
    else if (path==="/tv/9002") body={id:9002,name:"Weekly Feature"};
    else if (path.startsWith("/watch/providers/") && url.searchParams.get("watch_region")==="US") body={results:[{provider_id:8,provider_name:"Netflix"},{provider_id:350,provider_name:"Apple TV+"},{provider_id:311,provider_name:"International Adventure and Documentary Channel"},...Array.from({length:22},(_,i)=>({provider_id:400+i,provider_name:"Studio "+(i+1)}))]};
    else if(process.env.CASK_FIXTURE_BROWSE && path.startsWith("/discover/") && url.searchParams.get("sort_by")==="popularity.desc" && !url.searchParams.has("with_watch_providers")){
      const page=Number(url.searchParams.get("page"));
      const tv=path.endsWith("/tv");
      const results=Array.from({length:20},(_,i)=>{
        const n=(page-1)*19+i+1;
        return tv?{id:5000+n,name:"Show "+n,first_air_date:"2020-01-01"}:
          {id:5000+n,title:"Film "+n,release_date:"2020-01-01"};
      });
      if(page===2)results.push(tv?series:movie);
      body={results,total_pages:3};
    }
    else if(process.env.CASK_FIXTURE_BROWSE && path==="/search/multi" && url.searchParams.get("query")==="Sparse"){
      const page=Number(url.searchParams.get("page"));
      body={results:page<4?[{...movie,media_type:"movie",release_date:"2099-01-01"}]:
        [{...movie,media_type:"movie"},{...movie,media_type:"movie"},{...series,id:movie.id,media_type:"tv"}],total_pages:4};
    }
    else if (path.startsWith("/discover/") && url.searchParams.get("watch_region")==="US" && url.searchParams.get("with_watch_providers")==="8" && url.searchParams.get("with_watch_monetization_types")==="flatrate") body={results:[items[url.searchParams.get("page")==="2"?1:0]],total_pages:2};
    else if(path==="/movie/1001/videos") body={id:1001,results:[{name:"Fixture trailer",site:"YouTube",type:"Trailer",key:"fixture_123",official:true}]};
    else if(path==="/person/321") body={id:321,name:"Taylor Fixture",known_for_department:"Acting",biography:"A fictional performer."};
    else if(path==="/movie/1001/credits") body={id:1001,cast:[{id:321,name:"Taylor Fixture",character:"Pilot"}],crew:[{id:322,name:"River Fixture",job:"Director"}]};
    else if(path==="/person/321/combined_credits") body={id:321,cast:[{...series,media_type:"tv"}],crew:[]};
    else if(path==="/movie/1001/recommendations") body={results:url.searchParams.get("page")==="2"?[archive]:[movie,other,movie],total_pages:2};
    else if(path==="/movie/1001/similar") body={results:[automated],total_pages:1};
    else if(path==="/movie/9001")body={...archive,...(url.searchParams.get("append_to_response")==="release_dates"?{
      release_dates:{results:[{iso_3166_1:"US",release_dates:[{type:4,release_date:"2099-04-20T00:00:00.000Z"}]}]}
    }:{})};
    else if(path==="/search/movie"&&url.searchParams.get("query")==="Archive Feature")body={results:[archive],total_pages:1};
    else if(path==="/search/multi")body={results:[...[movie,other,available,automated].map(m=>({...m,media_type:"movie"})),{...series,media_type:"tv"},{...newSeries,media_type:"tv"}].filter(v=>(v.title??v.name).toLowerCase().includes(url.searchParams.get("query").toLowerCase())),total_pages:1};
    else if(path.startsWith("/discover/")&&!url.searchParams.has("with_watch_providers"))body={results:[...items,{id:4001,title:"Fixture Upcoming Movie",release_date:"2099-02-01"}],total_pages:1};
    else if (path.startsWith("/search/") || path.endsWith("/popular")) body={results:items.filter(v=>!url.searchParams.get("query") || (v.title ?? v.name).toLowerCase().includes(url.searchParams.get("query").toLowerCase())),total_pages:1};
    else if (path === "/movie/1000") body={...movie,belongs_to_collection:{id:77,name:"Fixture Collection"}};
    else if (path === "/collection/77") body={id:77,name:"Fixture Collection",parts:[movie,{id:4010,title:"Fixture Prequel",release_date:"1998-10-10"},{id:4011,title:"Fixture Sequel",release_date:"2025-10-10"},{id:4012,title:"Fixture Future",release_date:"2099-10-10"}]};
    else if (path.startsWith("/tv/2002/season/")) {
      const season_number=Number(path.split("/").pop());
      body={season_number,episodes:[{season_number,episode_number:1,name:"Season opener",air_date:"2099-01-01"}]};
      if(process.env.CASK_FIXTURE_CONTINUING && season_number===2){
        body.episodes.push({season_number,episode_number:2,name:"Return home",air_date:"2099-02-01"});
      }
    }
    else if (path === "/movie/1001" && process.env.CASK_FIXTURE_LARGE_LIST) body={...other,belongs_to_collection:{id:78,name:"Fixture retrospective"}};
    else if (path === "/collection/78" && process.env.CASK_FIXTURE_LARGE_LIST) body={
      id:78,name:"Fixture retrospective",parts:Array.from({length:1101},(_,i)=>({
        id:1900000000+i,title:"Retrospective film "+(i+1),release_date:"1999-01-01",overview:"Film ".repeat(400)
      }))
    };
    else if (path === "/movie/1001") body=other;
    else if (path === "/movie/1002") body=available;
    else if (path === "/movie/1003"){
      body=automated;
      if(process.env.CASK_FIXTURE_REGIONAL && url.searchParams.get("append_to_response")==="release_dates"){
        const day=existsSync("/tmp/postponed")?"2099-04-20":"2024-07-02";
        body={...automated,release_dates:{results:[
          {iso_3166_1:"US",release_dates:[{type:4,release_date:day+"T00:00:00Z"}]},
        ]}};
      }
    }
    else if (path === "/movie/4010") body={id:4010,title:"Fixture Prequel",release_date:"1998-10-10",runtime:100};
    else if(process.env.CASK_FIXTURE_MULTI==="list"&&path==="/tv/2000/season/5")body={season_number:5,episodes:[{season_number:5,episode_number:1,id:9051,name:"Aftermath",air_date:"2026-03-01"}]};
    else if(process.env.CASK_FIXTURE_MULTI&&path==="/tv/2000/season/4"){
      body={season_number:4,episodes:[{season_number:4,episode_number:1,id:9041,name:"Return",air_date:"2026-02-01"}]};
      if(process.env.CASK_FIXTURE_MULTI==="list")body.episodes.push({season_number:4,episode_number:2,id:9042,name:"Finale",air_date:existsSync("/tmp/postponed")?"2099-02-08":"2026-02-08"});
    }
    else if(path==="/tv/2000/season/3")body={season_number:3,episodes:[{season_number:3,episode_number:1,id:9031,name:"Double feature",air_date:"2026-01-01"},{season_number:3,episode_number:2,id:9032,name:"Finale",air_date:process.env.CASK_FIXTURE_MULTI&&existsSync("/tmp/postponed")?"2099-01-01":"2026-01-08"}]};
    else if(path==="/tv/2000/season/2"){
      body={season_number:2,episodes:[{season_number:2,episode_number:1,name:"Return",air_date:"2025-01-01"},{season_number:2,episode_number:2,name:"Departure",air_date:"2025-01-08"},{season_number:2,episode_number:3,name:"Unselected",air_date:"2025-01-15"}]};
      const lastEpisode=process.env.CASK_FIXTURE_LONG_SEASON?60:process.env.CASK_FIXTURE_LIBRARY_BATCH?14:3;
      for(let n=4;n<=lastEpisode;n++){
        body.episodes.push({season_number:2,episode_number:n,id:9011+n,name:"Episode "+n,air_date:"2025-04-01"});
      }
      if(process.env.CASK_FIXTURE_ORDER||process.env.CASK_FIXTURE_MULTI||process.env.CASK_FIXTURE_EPISODE_IDS)body.episodes.forEach(ep=>ep.id=9011+ep.episode_number);
      if(process.env.CASK_FIXTURE_LATE_BATCH)body.episodes.forEach(ep=>ep.episode_number+=1088);
      if(process.env.CASK_FIXTURE_DAILY==="manual"){
        Object.assign(body.episodes[0],{id:5101,name:"Daily Report"});
        Object.assign(body.episodes[1],{id:5102,name:"Daily Report",air_date:"2025-01-01"});
      }else if(process.env.CASK_FIXTURE_DAILY==="named"){
        Object.assign(body.episodes[0],{id:5101,name:"Morning Report"});
        Object.assign(body.episodes[1],{id:5102,name:"Evening Report",air_date:"2025-01-01"});
      }else if(process.env.CASK_FIXTURE_DAILY){
        Object.assign(body.episodes[0],{name:"Return Part 1"});
        Object.assign(body.episodes[1],{name:"Return Part 2",air_date:"2025-01-01"});
      }
      if(!process.env.CASK_FIXTURE_MULTI && process.env.CASK_FIXTURE_POSTPONE && existsSync("/tmp/postponed"))body.episodes[2].air_date="2099-02-01";
    }
    else if(path==="/tv/2000/season/1")body={season_number:1,episodes:[{season_number:1,episode_number:1,name:"Pilot",air_date:"2024-01-01"},{season_number:1,episode_number:2,name:"Tomorrow",air_date:"2099-05-02"}]};
    else if(path==="/tv/2000/episode_groups")body=episodeGroups;
    else if(path==="/tv/episode_group/0123456789abcdef01234567"||path==="/tv/episode_group/abcdef0123456789abcdef01"){
      const episodes=Array.from({length:15},(_,order)=>({
        show_id:2000,id:9000+order,order,
        season_number:order<2?1:order<12?0:2,
        episode_number:order<2?order+1:order<12?order-1:order-11,
      })).reverse();
      if(process.env.CASK_FIXTURE_LATE_BATCH)for(const ep of episodes)if(ep.season_number===2)ep.episode_number+=1088;
      if(process.env.CASK_FIXTURE_ORDER==="irregular"&&path.endsWith("234567")){
        for(const ep of episodes)if(ep.order>=13)ep.order++;
        if(process.env.CASK_FIXTURE_REORDER){
          for(const ep of episodes)if(ep.order===12||ep.order===14)ep.order=26-ep.order;
        }
        episodes.push({show_id:2000,id:9100,air_date:"2023-01-01",order:13,season_number:0,episode_number:11});
      }
      body={id:path.split("/").pop(),type:2,episode_count:episodes.length,group_count:1,groups:[{episodes}]};
      if(process.env.CASK_FIXTURE_LATE_BATCH && path.endsWith("234567")){
        const alternate=episodes.map(ep=>({...ep,order:ep.order===12?14:ep.order===14?12:ep.order}));
        body.groups=[
          {id:"000000000000000000000002",order:1,name:"Home video",episodes},
          {id:"000000000000000000000001",order:0,name:"Original broadcast",episodes:alternate},
        ];
        body.group_count=2;
        body.episode_count=episodes.length*2;
      }
    }
    else if (path === "/tv/2000") {
      body={...series,seasons:[{season_number:0,episode_count:1},{season_number:1,episode_count:2},{season_number:2,episode_count:3},{season_number:3,episode_count:2}]};
      if(process.env.CASK_FIXTURE_MULTI)body.seasons.push({season_number:4,episode_count:process.env.CASK_FIXTURE_MULTI==="list"?2:1});
      if(process.env.CASK_FIXTURE_MULTI==="list")body.seasons.push({season_number:5,episode_count:1});
      if(url.searchParams.get("append_to_response")?.includes("alternative_titles")){
        if(process.env.CASK_FIXTURE_ORDER)body.episode_groups=episodeGroups;
        body.original_name="Serie Original";
        body.alternative_titles={id:2000,results:[{title:"Serie Original"},{title:"Alternate Series"}]};
      }
    }
    else if (path === "/tv/2000/season/0") body={season_number:0,episodes:[{season_number:0,episode_number:1,name:"Behind the scenes",air_date:"2024-01-01"}]};
    else if (path === "/tv/2001") body=librarySeries;
    else if (path === "/tv/2002") body=newSeries;
    if(path==="/tv/2000/season/2" && existsSync("/tmp/sonarr-next")){
      body.episodes.push({season_number:2,episode_number:4,id:9015,name:"After handoff",air_date:"2025-01-22"});
    }
    if(path==="/tv/2000/season/3" && existsSync("/tmp/sonarr-batch")){
      for(let n=3;n<=252;n++){
        const date=new Date(Date.UTC(2030,0,n)).toISOString().slice(0,10);
        body.episodes.push({season_number:3,episode_number:n,name:"Episode "+n,air_date:date});
      }
    }
    if(!body){res.writeHead(404);return res.end();}
    res.writeHead(200,{"Content-Type":"application/json"});return res.end(JSON.stringify(body));
  }
  if (req.headers["x-api-key"] !== "fixture-only-not-a-real-secret") { res.writeHead(403); return res.end(); }
  const json=(body,status=200)=>{res.writeHead(status,{"Content-Type":"application/json"});res.end(JSON.stringify(body));};
  const radarr=url.pathname.startsWith("/radarr/"),sonarr=url.pathname.startsWith("/sonarr/");
  if (radarr||sonarr) {
    if(url.pathname.endsWith("/qualityprofile"))return json([{id:1,name:"Fixture HD"}]);
    if(url.pathname.endsWith("/rootfolder"))return json([{id:2,path:radarr?"/movies":"/series",freeSpace:500000000000,accessible:true}]);
    if(radarr&&url.pathname.endsWith("/movie/lookup/tmdb")){
      const id=Number(url.searchParams.get("tmdbId"));
      if(![1000,1001,1003].includes(id))return json({},404);
      return json({tmdbId:id,title:({1000:"Fixture Discovery Movie",1001:"Fixture Second Movie",1003:"Fixture Automatic Movie"})[id],titleSlug:"fixture-"+id,year:2025,images:[]});
    }
    if(sonarr&&url.pathname.endsWith("/series/lookup")){
      const id=Number(url.searchParams.get("term")?.split(":")[1]);
      if(![202,203].includes(id))return json([]);
      return json([{tvdbId:id,title:id===203?"Fixture Delegated Series":"Fixture Discovery Series",titleSlug:"fixture-series-"+id,seriesType:"standard",seasons:[{seasonNumber:0},{seasonNumber:1},{seasonNumber:2}]}]);
    }
    if(req.method==="POST"&&routes[url.pathname]){
      try{
        let raw="";for await(const chunk of req){raw+=chunk;if(raw.length>65536)return json({},413);}
        const p=JSON.parse(raw), identity=radarr?"tmdbId":"tvdbId";
        if(p.id||p.path||p.qualityProfileId!==1||p.rootFolderPath!==(radarr?"/movies":"/series")||p.monitored!==true||!p.titleSlug||typeof p.addOptions?.[radarr?"searchForMovie":"searchForMissingEpisodes"]!=="boolean")return json({},400);
        if(routes[url.pathname].some(r=>r[identity]===p[identity]))return json({},409);
        const created={id:routes[url.pathname].length+1,[identity]:p[identity],title:p.title,monitored:true, ...(radarr?{hasFile:false}:{statistics:{episodeFileCount:0}})};
        routes[url.pathname].push(created);
        return json(created,201);
      }catch{return json({},400);}
    }
  }
  if (!routes[url.pathname]) {res.writeHead(503); return res.end();}
  return json(routes[url.pathname]);
}).listen(Number(process.env.FIXTURE_PORT ?? 7878), "0.0.0.0");
