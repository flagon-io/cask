// Loopback only. The browser test image has no external network. Trust the
// disposable certificate only in the test instance of Cask.
import assert from "node:assert/strict";
import {createServer} from "node:http";
import {createServer as secureServer} from "node:https";
import {readFile} from "node:fs/promises";
import {once} from "node:events";

export async function subtitleProvider(){
  const stats={searches:0,downloads:0,files:0};
  const automatic=process.argv.includes("--auto-subtitles");
  const provider=secureServer({
    key:await readFile("/tmp/provider.key"),cert:await readFile("/tmp/provider.crt"),
  },async(req,res)=>{
    const url=new URL(req.url,"https://"+req.headers.host);
    if(url.hostname==="www.opensubtitles.com"){
      assert.equal(url.pathname,"/download/movie.srt");
      assert.equal(req.headers.authorization,undefined);
      assert.equal(req.headers["api-key"],undefined);
      stats.files++;
      res.end("1\n00:00:00,000 --> 00:00:12,000\nBonjour Cask\n");
      return;
    }
    assert.equal(req.headers["api-key"],"fixture-key");
    res.setHeader("content-type","application/json");
    if(url.pathname==="/api/v1/subtitles"){
      const episode=Number(url.searchParams.get("episode_number"));
      if(automatic && episode){
        assert.equal(url.searchParams.get("parent_tmdb_id"),"2000");
        assert.equal(url.searchParams.get("season_number"),"2");
        assert.ok(episode>=1&&episode<=3);
      }else assert.equal(url.searchParams.get("tmdb_id"),"1003");
      assert.equal(url.searchParams.get("languages"),"fr");
      stats.searches++;
      // No release at initial review, one exact match at the scheduled check.
      res.end(JSON.stringify({data:!automatic&&stats.searches===1?[]:[{attributes:{
        release:episode?"Fixture Discovery Series (2024) {tmdb-2000} - S02E0"+episode:"Fixture Automatic Movie (2024) {tmdb-1003}",language:"fr",
        url:"https://www.opensubtitles.com/fr/subtitles/51",files:[{file_id:51}],
      }}]}));
      return;
    }
    assert.equal(url.pathname,"/api/v1/download");
    assert.equal(req.method,"POST");
    assert.equal(req.headers.authorization,"Bearer fixture-token");
    let body="";
    for await (const chunk of req)body+=chunk;
    assert.deepEqual(JSON.parse(body),{file_id:51,sub_format:"srt"});
    stats.downloads++;
    res.end(JSON.stringify({link:"https://www.opensubtitles.com/download/movie.srt"}));
  });
  const proxy=createServer();
  proxy.on("connect",(req,socket,head)=>{
    assert.ok(["api.opensubtitles.com:443","www.opensubtitles.com:443"].includes(req.url));
    socket.write("HTTP/1.1 200 OK\r\n\r\n");
    if(head.length)socket.unshift(head);
    provider.emit("connection",socket);
  });
  proxy.listen(8184,"127.0.0.1");
  await once(proxy,"listening");
  return {stats,close:()=>proxy.close()};
}
