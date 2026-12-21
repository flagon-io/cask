import { mkdir, writeFile } from "node:fs/promises";
import { join } from "node:path";
const dir = join(process.env.CASK_CONFIG_PATH ?? "./config", "integrations");
const base = process.env.CASK_FIXTURE_BASE ?? "http://arr-fixture:7878";
await mkdir(dir, { recursive: true });
await writeFile(join(dir, "sources.json"), JSON.stringify({ sources: [
  {id:"movies",name:"Movies",kind:"radarr",url:base+"/radarr",apiKey:"fixture-only-not-a-real-secret"},
  {id:"shows",name:"Series",kind:"sonarr",url:base+"/sonarr",apiKey:"fixture-only-not-a-real-secret"},
  {id:"unavailable",name:"Unavailable",kind:"radarr",url:base+"/unavailable",apiKey:"fixture-only-not-a-real-secret"}
]}), { mode: 0o600 });
