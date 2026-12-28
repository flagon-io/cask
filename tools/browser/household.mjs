// Isolated household acceptance scenario. The receiver outlives Cask restarts.
import assert from "node:assert/strict";
import {once} from "node:events";
import {mkdir,writeFile} from "node:fs/promises";
import {createServer} from "node:http";
import {setTimeout as sleep} from "node:timers/promises";

const base = "http://127.0.0.1:8080";
const events = ["request.submitted","request.approved","request.imported"];

async function api(page,path,options={},expected=200){
  const {token}=await (await page.request.get(base+"/api/auth/token")).json();
  const response=await page.request.fetch(base+"/api/v1/"+path,{
    ...options, headers:{Origin:base,Authorization:"Bearer "+token,...options.headers},
  });
  assert.equal(response.status(),expected,path);
  return response.json();
}

export async function household(video){
  await mkdir("/data/media/movies",{recursive:true});
  await writeFile("/data/media/movies/Fixture Already Available (2024) {tmdb-1002}.webm",video,{flag:"wx"});
  const received=[];
  let rejected;
  const server=createServer(async (req,res)=>{
    if(req.method!=="POST" || !req.url.startsWith("/api/webhooks/"))return res.writeHead(404).end();
    let body="";
    for await(const part of req)body+=part;
    const [embed]=JSON.parse(body).embeds;
    const id=embed.footer.text;
    if(!rejected){
      rejected=id;
      return res.writeHead(503).end();
    }
    received.push({id,title:embed.title});
    res.writeHead(200,{"Content-Type":"application/json"}).end(JSON.stringify({id:"fixture-message"}));
  });
  server.listen(8186,"127.0.0.1");
  await once(server,"listening");
  let requestID;
  return {
    close(){server.close();server.closeAllConnections();},
    async prepare(owner,member){
      assert.equal((await api(owner,"discovery/media/movie/1002")).availability,"on_server");
      await api(member,"requests",{method:"POST",data:{kind:"movie",tmdbId:1002}},409);
      const detail=await api(owner,"discovery/media/movie/1003");
      assert.equal(detail.availability,"no_match");
      assert.ok((await api(owner,"fulfillment-routes")).routes.every(r=>!r.is_enabled));
      await api(owner,"notification-destinations/018fa07f-8b59-7893-9fa9-4607fe9d81bb",{
        method:"PUT",headers:{"If-None-Match":"*"},
        data:{name:"Household",media_kind:"movie",approval_filter:"manual",is_enabled:true,
          webhook_url:"https://discord.com/api/webhooks/123456789012345678/fixture-secret-not-a-real-token",events},
      });
    },
    async replay(member,created){
      requestID=(await created.json()).id;
      assert.ok(requestID);
      const data=created.request().postDataJSON();
      assert.equal(data.tmdbId,1003);
      assert.equal(data.subtitle_requirements.length,1);
      await api(member,"requests",{method:"POST",data},409);
    },
    async verify(owner){
      const requests=await api(owner,"requests");
      assert.equal(requests.total,1);
      assert.equal(requests.items[0].id,requestID);
      const inventory=await api(owner,"catalog/inventory");
      const matches=inventory.items.filter(item=>item.tmdbId===1003);
      assert.equal(matches.length,1);
      assert.equal(matches[0].fileCount,1);
      assert.equal((await api(owner,"discovery/media/movie/1003")).availability,"on_server");
      let deliveries;
      for(let i=0;i<20;i++){
        deliveries=(await api(owner,"notifications")).deliveries;
        if(deliveries.length===3 && deliveries.every(d=>d.status==="delivered"))break;
        await sleep(500);
      }
      assert.deepEqual(deliveries.map(d=>d.event_type).sort(),[...events].sort());
      assert.deepEqual(received.map(m=>m.title).sort(),["Media requested","Movie imported","Request approved"]);
      assert.equal(new Set(received.map(m=>m.id)).size,3);
      for(const d of deliveries){
        assert.equal(d.status,"delivered");
        const key="Event "+d.event_id;
        assert.equal(d.attempts,key===rejected?2:1);
        assert.equal(received.filter(m=>m.id===key).length,1);
      }
      assert.ok(received.some(m=>m.id===rejected));
    },
  };
}
