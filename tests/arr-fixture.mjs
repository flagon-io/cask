import { createServer } from "node:http";

const routes = {
  "/radarr/api/v3/movie": [
    {id: 1, title: "Fixture Movie", year: 2024, tmdbId: 100, monitored: true, hasFile: true},
    {id: 2, title: "Fixture Missing", year: 2025, tmdbId: 101, monitored: true, hasFile: false},
  ],
  "/sonarr/api/v3/series": [
    {id: 1, title: "Fixture Series", year: 2023, tvdbId: 200, monitored: true, statistics: {episodeFileCount: 12}},
  ],
};
createServer(async (req,res) => {
  if (req.url === "/healthz") { res.writeHead(200); return res.end("ok"); }
  if (req.url.startsWith("/discord/api/webhooks/")) {
    const url=new URL(req.url,"http://fixture");
    if(req.method!=="POST"||url.searchParams.get("wait")!=="true"||!url.pathname.includes("fixture-secret")){res.writeHead(400);return res.end();}
    try{
      let raw="";for await(const chunk of req){raw+=chunk;if(raw.length>8192){res.writeHead(413);return res.end();}}
      const message=JSON.parse(raw);
      if(message.username!=="Cask"||message.allowed_mentions?.parse?.length!==0||message.embeds?.length!==1||!message.embeds[0].footer.text.startsWith("Event ")){res.writeHead(400);return res.end();}
      res.writeHead(200,{"Content-Type":"application/json"});return res.end(JSON.stringify({id:"fixture-message"}));
    }catch{res.writeHead(400);return res.end();}
  }
  if (req.method !== "GET") { res.writeHead(405); return res.end(); }
  const url = new URL(req.url, "http://fixture");
  if (url.pathname.startsWith("/plex/") || url.pathname.startsWith("/jellyfin/")) {
    let body;
    if(url.pathname.startsWith("/plex/") && req.headers["x-plex-token"]==="fixture-plex-token"){
      if(url.pathname==="/plex/library/sections")body={MediaContainer:{size:1,Directory:[{key:"1",type:"movie"}]}};
      if(url.pathname==="/plex/library/sections/1/all"&&url.searchParams.get("includeGuids")==="1")body={MediaContainer:{size:1,totalSize:1,offset:0,Metadata:[{ratingKey:"42",type:"movie",title:"Fixture Already Available",Guid:[{id:"tmdb://1002"}]}]}};
    }
    if(url.pathname==="/jellyfin/Items"&&req.headers.authorization==='MediaBrowser Token="fixture-jellyfin-token"')body={Items:[{Id:"0123456789abcdef0123456789abcdef",Type:"Series",Name:"Fixture Library Series",ProviderIds:{Tmdb:"2001",Tvdb:"201"}}],StartIndex:0,TotalRecordCount:1};
    if(!body){res.writeHead(403);return res.end();}
    res.writeHead(200,{"Content-Type":"application/json"});return res.end(JSON.stringify(body));
  }
  if (url.pathname.startsWith("/tmdb/")) {
    if (req.headers.authorization !== "Bearer fixture-tmdb-token") { res.writeHead(401); return res.end(); }
    const movie = {id:1000,title:"Fixture Discovery Movie",release_date:"2025-01-01",overview:"A fictional movie for automated testing.",vote_average:8.2,runtime:103,genres:[{name:"Drama"}]};
    const series = {id:2000,name:"Fixture Discovery Series",first_air_date:"2024-01-01"};
    const other = {id:1001,title:"Fixture Second Movie",release_date:"2026-01-01"};
    const available={id:1002,title:"Fixture Already Available",release_date:"2024-01-01"};
    const automated={id:1003,title:"Fixture Automatic Movie",release_date:"2024-01-01"};
    const librarySeries={id:2001,name:"Fixture Library Series",external_ids:{tvdb_id:201},number_of_seasons:3};
    const items = url.pathname.includes("/tv") ? [series,librarySeries] : [movie,other,available,automated];
    const path = url.pathname.slice(5);
    let body;
    if (path === "/configuration") body={images:{}};
    else if (path.startsWith("/search/") || path.endsWith("/popular")) body={results:items.filter(v=>!url.searchParams.get("query") || (v.title ?? v.name).toLowerCase().includes(url.searchParams.get("query").toLowerCase())),total_pages:1};
    else if (path === "/movie/1000") body=movie;
    else if (path === "/movie/1001") body=other;
    else if (path === "/movie/1002") body=available;
    else if (path === "/movie/1003") body=automated;
    else if (path === "/tv/2000") body=series;
    else if (path === "/tv/2001") body=librarySeries;
    if(!body){res.writeHead(404);return res.end();}
    res.writeHead(200,{"Content-Type":"application/json"});return res.end(JSON.stringify(body));
  }
  if (req.headers["x-api-key"] !== "fixture-only-not-a-real-secret") { res.writeHead(403); return res.end(); }
  if (!routes[req.url]) {res.writeHead(503); return res.end();}
  res.writeHead(200, {"Content-Type":"application/json"});
  res.end(JSON.stringify(routes[req.url]));
}).listen(Number(process.env.FIXTURE_PORT ?? 7878), "0.0.0.0");
