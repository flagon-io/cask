// Local news server and matching Newznab releases for isolated NZBGet
// browser tests. No upstream connections or stored downloads.
import {createServer as http} from "node:http";
import {createServer as tcp} from "node:net";
import {createInterface} from "node:readline";
import {crc32} from "node:zlib";
import {readFile} from "node:fs/promises";
import {once} from "node:events";

const editions=process.argv.includes("--collections")||process.argv.includes("--linked-cuts");
export const release=editions?"Fixture.Automatic.Movie.2024.Extended.1080p.WEB":"Fixture.Automatic.Movie.2024.1080p.WEB";
const reordered=process.argv.includes("--reordered");
const listed=process.argv.includes("--listed");
const multi=listed||process.argv.includes("--multi");
const gaps=process.argv.includes("--gaps");
const absolute=process.argv.includes("--absolute");
const irregular=process.argv.includes("--irregular");
export const mappedTitle=n=>"Fixture.Discovery.Series.-.0"+(n===1?13:15)+".1080p.WEB";
const linked=process.argv.includes("--linked-series");
const numbered=linked||process.argv.includes("--numbered-day");
const daily=process.argv.includes("--daily");
export const doubleTitle="Fixture.Discovery.Series.2025.01.01.Parts.1-2.1080p.WEB";
export const dailyTitle=n=>numbered?"Fixture.Discovery.Series.S02E0"+n+".1080p.WEB":"Fixture.Discovery.Series.2025.01.01."+
  (process.argv.includes("--named")?(n===1?"Morning.Report":"Evening.Report"):"Part."+n)+".1080p.WEB";
const partial=process.argv.includes("--partial");
export const seasonTitle=listed?"Fixture.Discovery.Series.Seasons.4-5.and.2.COMPLETE.1080p.WEB":multi?"Fixture.Discovery.Series.Seasons.2-4.COMPLETE.1080p.WEB":gaps?"Fixture.Discovery.Series.-.013-016.Batch.1080p.WEB":partial?"Fixture.Discovery.Series.-.013-014.Batch.1080p.WEB":absolute?"Fixture.Discovery.Series.-.013-015.Batch.1080p.WEB":"Fixture.Discovery.Series.S02.COMPLETE.1080p.WEB";
export const firstTitle=(listed?seasonTitle.replace("Seasons.4-5.and.2","S02+S04+S05"):multi?seasonTitle.replace("Seasons.2-4","S02-S04"):seasonTitle)+".First";
export const episodeName=n=>absolute?"Fixture.Discovery.Series.-.0"+(reordered?[14,15,13,16][n]:gaps?[14,13,15,16][n]:12+n)+".webm":"Fixture.Discovery.Series.S02E0"+n+".webm";
const checksum=bytes=>crc32(bytes).toString(16).padStart(8,"0");

function article(video,number,start,end,name){
  const part=video.subarray(start,end);
  const lines=[
    "=ybegin part="+number+" total=2 line=128 size="+video.length+" name="+name,
    "=ypart begin="+(start+1)+" end="+end,
  ];
  let line="";
  for(const byte of part){
    const n=(byte+42)&255;
    // Escape line terminators, NUL, the escape byte and NNTP's leading dot.
    if(n===0||n===10||n===13||n===61||n===46)line+="="+String.fromCharCode(n+64);
    else line+=String.fromCharCode(n);
    if(line.length>=128){lines.push(line);line="";}
  }
  if(line)lines.push(line);
  lines.push("=yend size="+part.length+" part="+number+" pcrc32="+checksum(part)+
    (number===2?" crc32="+checksum(video):""),".","");
  return Buffer.from(lines.join("\r\n"),"latin1");
}

export async function serveNews(video,series,missing=false,onSearch=()=>{}){
  const upgrade=process.argv.includes("--upgrade");
  const adopt=process.argv.includes("--adopt");
  const parts=[];
  function file(name,video){
    const half=Math.floor(video.length/2);
    const segments=[article(video,1,0,half,name),article(video,2,half,video.length,name)].map((part,i)=>{
      const id=parts.push(part);
      return '<segment bytes="'+part.length+'" number="'+(i+1)+'">'+id+'@movie.test</segment>';
    }).join("");
    return '<file poster="fixture" date="1700000000" subject="&quot;'+name+'&quot; yEnc (1/2)"><groups><group>test</group></groups><segments>'+segments+'</segments></file>';
  }
  const singleTitle=irregular?mappedTitle:dailyTitle;
  const releases=upgrade?[
    {title:release.replace("1080p","720p"),data:await readFile("/tmp/fallback.webm")},
    {title:release+".Silent",data:await readFile("/tmp/silent.webm")},
    {title:release,data:video},
    ...(process.argv.includes("--recover-backup")?[{title:release+".REPACK",data:video}]:[]),
  ].map(r=>({...r,names:[r.title+".webm"]})):process.argv.includes("--double")?[
    {title:dailyTitle(1),names:[dailyTitle(1)+".webm"]},
    {title:doubleTitle,names:[doubleTitle+".webm"]},
  ]:linked||daily||irregular?[2,1].map(n=>({title:singleTitle(n),names:[singleTitle(n)+".webm"]})):series?[
    {title:firstTitle,names:[firstTitle+".bin"]},
    {title:seasonTitle,names:multi?[...[1,2,3].map(episodeName),...(listed?["Fixture.Discovery.Series.S04E02.webm","Fixture.Discovery.Series.S05E01.webm"]:["Fixture.Discovery.Series.S03E01.webm","Fixture.Discovery.Series.S03E02.webm"]),"Fixture.Discovery.Series.S04E01.webm"]:(reordered?[2,0,1,3]:gaps?[1,0,2,3]:absolute&&!partial?[1,2,3]:[1,2]).map(episodeName)},
  ]:[{title:release,names:editions?[release.replace("Extended","Theatrical")+".webm",release+".webm"]:[release+".webm"]}];
  const nzbs=releases.map(r=>'<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">'+r.names.map(name=>file(name,r.data??video)).join("")+'</nzb>');
  const stats={fetches:0,articles:parts.map(()=>0)};
  const hold=Promise.withResolvers();
  const news=tcp(socket=>{
    socket.on("error",()=>socket.destroy());
    socket.write("200 ready\r\n");
    const commands=createInterface({input:socket,crlfDelay:Infinity});
    // Readline forwards input errors separately when NZBGet closes a peer
    // during a write. Limit disconnect handling to the affected connection.
    commands.on("error",error=>{
      if(error.code!=="EPIPE"&&error.code!=="ECONNRESET")throw error;
      socket.destroy();
    });
    commands.on("line",async command=>{
      if(command==="QUIT")return socket.end("205 closing\r\n");
      const match=/^(ARTICLE|BODY) <([1-9][0-9]*)@movie\.test>$/.exec(command);
      if(!match||Number(match[2])>parts.length)return socket.write("500 unsupported\r\n");
      const [,type,id]=match;
      stats.articles[id-1]++;
      if(missing&&Number(id)<=2)return socket.write("430 No such article\r\n");
      if(Number(id)===parts.length)await hold.promise;
      if(!socket.writable)return;
      const key=id+" <"+id+"@movie.test>";
      socket.write(type==="ARTICLE"?"220 "+key+" article\r\nMessage-ID: <"+id+"@movie.test>\r\n\r\n":"222 "+key+" body\r\n");
      socket.write(parts[id-1]);
    });
  });
  let individual=false;
  function offerMovie(mkv){addRelease(release+".REPACK",mkv);}
  function offerEpisode(){
    individual=true;
    addRelease((reordered?"Fixture.Discovery.Series.-.013":"Fixture.Discovery.Series.S02E02")+".1080p.WEB");
  }
  function addRelease(title,mkv){
    const name=title+(mkv?".mkv":".webm");
    releases.push({title,names:[name],data:mkv??video});
    nzbs.push('<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">'+file(name,mkv??video)+'</nzb>');
    stats.articles.push(0,0);
  }
  let publishedAt, fetchedAt;
  // A listing without a GUID uses its original publication time as part of its identity.
  const published=new Date(Date.now()-3600000).toUTCString();
  const indexer=http((req,res)=>{
    const url=new URL(req.url,"http://localhost");
    const q=url.searchParams;
    if(process.argv.includes("--mixed-sources") && url.pathname==="/torznab"){
      return res.end("<rss><channel/></rss>");
    }
    const two=process.argv.includes("--two-sources"),second=two&&url.pathname==="/second/api";
    if(!second&&url.pathname!=="/api"||q.get("apikey")!=="fixture-key")return res.writeHead(403).end();
    if(two&&!second)return res.end("<rss><channel/></rss>");
    if(q.get("t")==="get"){
      if(multi&&!listed&&q.get("id")==="renamed"){
        stats.fetches++;
        return res.end(nzbs[0].replaceAll(".First.",".Renamed."));
      }
      const index=releases.findIndex((_,i)=>q.get("id")==="fixture"+i);
      if(index<0)return res.writeHead(404).end();
      fetchedAt=Date.now();
      stats.fetches++;
      return res.end(nzbs[index]);
    }
    const query=listed?"Fixture Discovery Series S02+S04+S05":multi?"Fixture Discovery Series S02-S04":irregular?(/^Fixture Discovery Series (13|15)$/.test(q.get("q"))?q.get("q"):"no match"):numbered?(/^Fixture Discovery Series S02E0[12]$/.test(q.get("q"))?q.get("q"):"no match"):daily?"Fixture Discovery Series 2025.01.01":gaps?"Fixture Discovery Series 13-16":partial?"Fixture Discovery Series 13-14":absolute?"Fixture Discovery Series 13-15":series?"Fixture Discovery Series S02":"Fixture Automatic Movie 2024";
    if(q.get("q")===query)onSearch();
    // The replacement is only indexed under the spelled-out season label.
    // A repeat of the exact search still returns the excluded first NZB.
    const fallback=multi&&q.get("q")==="Fixture Discovery Series";
    // A usable listing exists only on page twelve, past the default depth. Both
    // preview and submission must repeat the same scoped search.
    if((listed&&fallback)||(process.argv.includes("--named")&&q.get("q")===query)){
      const offset=Number(q.get("offset"));
      if(offset<550&&offset%50===0){
        const other=Array.from({length:50},(_,n)=>'<item><guid>'+(offset+n)+'</guid><title>Other.Series.S01E01.1080p.WEB</title><size>9000000</size></item>').join("");
        return res.end('<rss><channel><response offset="'+offset+'" total="552"/>'+other+'</channel></rss>');
      }
      if(offset!==550)return res.writeHead(400).end();
    }
    const separate=individual && q.get("q")===(reordered?"Fixture Discovery Series 13":"Fixture Discovery Series S02E02");
    const publication=process.argv.includes("--subtitles") && q.get("q")===query
      ? "<pubDate>"+new Date(publishedAt??=Date.now()).toUTCString()+"</pubDate>" : "";
    const items=separate||q.get("q")===query||fallback?releases.map((r,i)=>
      individual && separate!==(i===releases.length-1)?"":
      (multi&&!fallback&&i===1)||(upgrade&&(adopt?i!==(releases.length===4&&stats.fetches?3:2):i>stats.fetches))?"":
      '<item>'+publication+'<title>'+r.title+'</title><enclosure url="/api?t=get&amp;id=fixture'+i+'"/><size>'+(r.data??video).length*r.names.length+'</size><attr name="tmdbid" value="'+(series?2000:1003)+'"/></item>').filter(Boolean):[];
    if(multi&&!listed&&stats.fetches&&q.get("q")===query){
      // A smaller listing outranks the replacement but repeats the failed articles.
      items.push('<item><title>'+firstTitle.replace(".First",".Renamed")+'</title><enclosure url="/api?t=get&amp;id=renamed"/><size>'+video.length+'</size><attr name="tmdbid" value="2000"/></item>');
    }
    if(upgrade && items.length>1){
      const offset=Number(q.get("offset"));
      return res.end('<rss><channel><response offset="'+offset+'" total="'+items.length+'"/>'+items[offset]+'</channel></rss>');
    }
    const body=items.join("");
    res.end("<rss><channel>"+(second?body.replaceAll('<item>', '<item><pubDate>'+published+'</pubDate>').replaceAll('url="/api?', 'url="/second/api?'):body)+"</channel></rss>");
  });
  await Promise.all([once(news.listen(8119,"127.0.0.1"),"listening"),once(indexer.listen(8120,"127.0.0.1"),"listening")]);
  return {get publishedAt(){return publishedAt;},get fetchedAt(){return fetchedAt;},stats,offerMovie,offerEpisode,release:hold.resolve,close(){hold.resolve();news.close();indexer.close();}};
}
