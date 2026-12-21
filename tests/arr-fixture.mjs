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
  if (req.headers["x-api-key"] !== "fixture-only-not-a-real-secret") { res.writeHead(403); return res.end(); }
  if (!routes[req.url]) {res.writeHead(503); return res.end();}
  res.writeHead(200, {"Content-Type":"application/json"});
  res.end(JSON.stringify(routes[req.url]));
}).listen(Number(process.env.FIXTURE_PORT ?? 7878), "0.0.0.0");
