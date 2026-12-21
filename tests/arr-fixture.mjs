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
createServer((req,res) => {
  if (req.url === "/healthz") { res.writeHead(200); return res.end("ok"); }
  if (req.method !== "GET") { res.writeHead(405); return res.end(); }
  const url = new URL(req.url, "http://fixture");
  if (url.pathname.startsWith("/tmdb/")) {
    if (req.headers.authorization !== "Bearer fixture-tmdb-token") { res.writeHead(401); return res.end(); }
    const movie = {id:1000,title:"Fixture Discovery Movie",release_date:"2025-01-01",overview:"A fictional movie for automated testing."};
    const series = {id:2000,name:"Fixture Discovery Series",first_air_date:"2024-01-01"};
    const other = {id:1001,title:"Fixture Second Movie",release_date:"2026-01-01"};
    const items = url.pathname.includes("/tv") ? [series] : [movie,other];
    const path = url.pathname.slice(5);
    let body;
    if (path === "/configuration") body={images:{}};
    else if (path.startsWith("/search/") || path.endsWith("/popular")) body={results:items.filter(v=>!url.searchParams.get("query") || (v.title ?? v.name).toLowerCase().includes(url.searchParams.get("query").toLowerCase())),total_pages:1};
    else if (path === "/movie/1000") body=movie;
    else if (path === "/movie/1001") body=other;
    else if (path === "/tv/2000") body=series;
    if(!body){res.writeHead(404);return res.end();}
    res.writeHead(200,{"Content-Type":"application/json"});return res.end(JSON.stringify(body));
  }
  if (req.headers["x-api-key"] !== "fixture-only-not-a-real-secret") { res.writeHead(403); return res.end(); }
  if (!routes[req.url]) {res.writeHead(503); return res.end();}
  res.writeHead(200, {"Content-Type":"application/json"});
  res.end(JSON.stringify(routes[req.url]));
}).listen(Number(process.env.FIXTURE_PORT ?? 7878), "0.0.0.0");
