// Private TLS listener, local notification receiver and generated titles only.
// The Docker target runs without external networking.
import assert from "node:assert/strict";
import {createServer} from "node:tls";
import {createServer as receiver} from "node:http";
import {createInterface} from "node:readline";
import {mkdir,readFile,writeFile} from "node:fs/promises";
import {buffer} from "node:stream/consumers";
import {setTimeout as sleep} from "node:timers/promises";

export async function ircFixture(){
  let active;
  const posts=[];
  const server=createServer({key:await readFile("/tmp/irc.key"),cert:await readFile("/tmp/irc.crt")},socket=>{
    socket.on("error",()=>{});
    const lines=createInterface({input:socket});
    let pass=false;
    lines.on("line",line=>{
      if(line==="PASS fixture-server-key")pass=true;
      if(line.startsWith("USER ")&&pass)socket.write(":fixture 001 Cask :Welcome\r\nPING :test\r\n");
      if(line==="JOIN #announcements fixture-channel-key"){
        socket.write(":Cask!test@local JOIN :#announcements\r\n");
        active=socket;
      }
      assert.ok(!/^PRIVMSG|^NOTICE/.test(line));
    });
  });
  const http=receiver(async(req,res)=>{
    posts.push(JSON.parse((await buffer(req)).toString()));
    res.writeHead(200,{"Content-Type":"application/json"});
    res.end('{"id":"42"}');
  });
  await Promise.all([new Promise(resolve=>server.listen(6697,"127.0.0.1",resolve)),
    new Promise(resolve=>http.listen(8186,"127.0.0.1",resolve))]);
  await mkdir("/config/discovery",{recursive:true});
  await writeFile("/config/discovery/irc.json",JSON.stringify([{
    address:"127.0.0.1:6697",nick:"Cask",password:"fixture-server-key",
    channels:[{id:"movies",name:"#announcements",key:"fixture-channel-key",bot:"Announce",host:"fixture.local",
      pattern:"^NEW (?P<title>.+) TMDB=(?P<tmdb>[0-9]+)$"}]
  }]),{mode:0o600,flag:"wx"});
  process.env.SSL_CERT_FILE="/tmp/irc.crt";
  process.env.CASK_DISCORD_FIXTURE_URL="http://127.0.0.1:8186";
  return {
    async subscribe(owner){
      const base="http://127.0.0.1:8080";
      const {token}=await (await owner.request.get(base+"/api/auth/token")).json();
      const saved=await owner.request.put(base+"/api/v1/notification-destinations/01944444-3333-7777-8888-555555555555",{
        headers:{Authorization:"Bearer "+token,"If-None-Match":"*"},
        data:{name:"Release matches",provider:"discord",is_enabled:true,events:["release.matched"],
          webhook_url:"https://discord.com/api/webhooks/123456789012345678/fixture-secret-not-a-real-token"}
      });
      assert.equal(saved.status(),200);
    },
    send(title,bot="Announce",tmdb=1003){
      assert.ok(active&&!active.destroyed);
      active.write(":"+bot+"!bot@fixture.local PRIVMSG #announcements :NEW "+title+" TMDB="+tmdb+"\r\n");
    },
    async check(count){
      for(let i=0;i<100&&posts.length<count;i++)await sleep(100);
      assert.equal(posts.length,count);
      for(const p of posts){
        assert.equal(p.embeds[0].title,"Release announcement matched");
        assert.equal(p.embeds[0].description,"Fixture Automatic Movie");
        assert.ok(!JSON.stringify(p).includes("WEB"));
      }
    },
    close(){active?.destroy();http.close();server.close();}
  };
}
