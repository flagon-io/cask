// Local two-article news server and matching Newznab release for the
// isolated NZBGet browser test. No upstream connections or stored downloads.
import {createServer as http} from "node:http";
import {createServer as tcp} from "node:net";
import {createInterface} from "node:readline";
import {crc32} from "node:zlib";
import {once} from "node:events";

export const release="Fixture.Automatic.Movie.2024.1080p.WEB";
const checksum=bytes=>crc32(bytes).toString(16).padStart(8,"0");

function article(video,number,start,end){
  const part=video.subarray(start,end);
  const lines=[
    "=ybegin part="+number+" total=2 line=128 size="+video.length+" name="+release+".webm",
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

export async function serveMovie(video){
  const half=Math.floor(video.length/2);
  const parts=[article(video,1,0,half),article(video,2,half,video.length)];
  const segments=parts.map((part,i)=>'<segment bytes="'+part.length+'" number="'+(i+1)+'">'+(i+1)+'@movie.test</segment>').join("");
  const nzb='<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb"><file poster="fixture" date="1700000000" subject="&quot;'+release+'.webm&quot; yEnc (1/2)"><groups><group>test</group></groups><segments>'+segments+'</segments></file></nzb>';
  const stats={fetches:0,articles:[0,0]};
  const hold=Promise.withResolvers();
  const news=tcp(socket=>{
    socket.on("error",()=>socket.destroy());
    socket.write("200 ready\r\n");
    createInterface({input:socket,crlfDelay:Infinity}).on("line",async command=>{
      if(command==="QUIT")return socket.end("205 closing\r\n");
      const match=/^(ARTICLE|BODY) <([12])@movie\.test>$/.exec(command);
      if(!match)return socket.write("500 unsupported\r\n");
      const [,type,id]=match;
      stats.articles[id-1]++;
      if(id==="2")await hold.promise;
      if(socket.destroyed)return;
      const key=id+" <"+id+"@movie.test>";
      socket.write(type==="ARTICLE"?"220 "+key+" article\r\nMessage-ID: <"+id+"@movie.test>\r\n\r\n":"222 "+key+" body\r\n");
      socket.write(parts[id-1]);
    });
  });
  const indexer=http((req,res)=>{
    const url=new URL(req.url,"http://localhost");
    const q=url.searchParams;
    if(url.pathname!=="/api"||q.get("apikey")!=="fixture-key")return res.writeHead(403).end();
    if(q.get("t")==="get"&&q.get("id")==="fixture"){
      stats.fetches++;
      return res.end(nzb);
    }
    const item=q.get("q")==="Fixture Automatic Movie 2024"?
      '<item><title>'+release+'</title><enclosure url="/api?t=get&amp;id=fixture"/><size>'+video.length+'</size><attr name="tmdbid" value="1003"/></item>':"";
    res.end("<rss><channel>"+item+"</channel></rss>");
  });
  await Promise.all([once(news.listen(8119,"127.0.0.1"),"listening"),once(indexer.listen(8120,"127.0.0.1"),"listening")]);
  return {stats,release:hold.resolve,close(){hold.resolve();news.close();indexer.close();}};
}
