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
  const url = new URL(req.url, "http://fixture");
  if (req.method !== "GET" && !(req.method==="POST" && ["/radarr/api/v3/movie","/sonarr/api/v3/series"].includes(url.pathname))) { res.writeHead(405); return res.end(); }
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
    const series = {id:2000,name:"Fixture Discovery Series",first_air_date:"2024-01-01",external_ids:{tvdb_id:202},number_of_seasons:2};
    const other = {id:1001,title:"Fixture Second Movie",release_date:"2026-01-01"};
    const available={id:1002,title:"Fixture Already Available",release_date:"2024-01-01"};
    const automated={id:1003,title:"Fixture Automatic Movie",release_date:"2024-01-01"};
    const newSeries={id:2002,name:"Fixture Delegated Series",external_ids:{tvdb_id:203},number_of_seasons:2};
    const librarySeries={id:2001,name:"Fixture Library Series",external_ids:{tvdb_id:201},number_of_seasons:3};
    const items = url.pathname.includes("/tv") ? [series,librarySeries,newSeries] : [movie,other,available,automated];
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
    else if (path === "/tv/2002") body=newSeries;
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
