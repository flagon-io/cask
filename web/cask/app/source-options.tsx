"use client";
import { SelectField, SelectItem } from "@/components/ui/select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

import { Plus, X } from "lucide-react";
import { useId } from "react";
import type { components } from "@/lib/generated/api";

type Schema = components["schemas"];
type Config = Schema["AcquisitionConnectionConfig"];

function categoryProblem(primary?: number, extra: number[] = []) {
  if (!extra.length) return "";
  if (!primary) return "Choose a primary ID or remove the extra IDs.";
  const ids = [primary, ...extra];
  if (ids.some(n => !Number.isInteger(n) || n < 1 || n > 9999999))
    return "Enter an ID from 1 to 9999999.";
  return new Set(ids).size !== ids.length ? "Choose each ID only once." : "";
}

export function validCategoryLists(config: Config) {
  return !categoryProblem(config.movie_category, config.additional_movie_categories ?? []) &&
    !categoryProblem(config.series_category, config.additional_series_categories ?? []);
}

export function SourceOptions({
  adapter,
  config,
  caps, detect, detecting, detection, fill,
  update,
}: {
  adapter: Schema["AcquisitionAdapter"];
  config: Config;
  caps?: Schema["AcquisitionCapabilities"];
  fill: (mapping: Schema["CategoryMapping"]) => void;
  detect?: () => void;
  detecting: boolean;
  detection: string;
  update: (config: Config) => void;
}) {
  const list = useId();
  const categories = caps?.categories ?? [];
  const movie = caps?.mapping?.movie_category;
  const tv = caps?.mapping?.series_category;
  const canFill = (movie&&!config.movie_category)||(tv&&!config.series_category);
  const proxy = config.flaresolverr_url !== undefined;
  const canFilter = adapter.capabilities.includes("media_categories");
  const rss = adapter.id === "torrent_rss";
  if (!rss && !adapter.capabilities.includes("flaresolverr")) return null;

  return (
    <div className="source-options span-two">
      {rss && <small className="span-two">Cask searches up to 5,000 feed entries locally. Public sources can use v1 magnets or same-origin torrent files. Searches may read matching .torrent files to verify missing hashes.</small>}
      {rss && <div className="span-two">
        <Label>Search history (days)
          <Input aria-label="Search history (days)" type="number" min={0} max={30} step={1}
            placeholder="Off" value={config.rss_history_days || ""}
            onChange={e=>update({...config,rss_history_days:Number(e.target.value)})}/>
        </Label>
        <small>Leave blank to search only the current feed. Enter 1 to 30 days to let previews and automatic downloads use past listings and their last reported seeder counts. Cask saves titles and potentially signed torrent links in /config. Old links can expire. Changing the connection clears its history.</small>
      </div>}
      {(rss || adapter.id==="torznab")&&<Label className="span-two">Private tracker origin (optional)
        <Input type="url" autoComplete="off" maxLength={300} placeholder="https://tracker.example" value={config.private_tracker_origin ?? ""}
          onChange={e=>update({...config,private_tracker_origin:e.target.value})}/>
        <small>Use only for a dedicated private source. Enter the HTTPS origin without a passkey or path. Requires a private torrent file. The client receives up to 16 announce URLs on this origin, including the primary. Leave blank for public sources.</small>
      </Label>}
      {(adapter.id==="torznab" || (rss && config.private_tracker_origin)) && <div className="span-two client-grant">
        <Label className="check-label"><input type="checkbox" checked={!!config.inspect_private_enclosures}
          onChange={e=>update({...config,inspect_private_enclosures:e.target.checked})}/>{rss ? "Inspect private torrents without a listed hash" : "Inspect Torznab torrents without a listed hash"}</Label>
        <small>Searches and previews may fetch up to eight matching torrent files per source. Trackers may count each read as a download. Cask verifies the name and size before selection.{config.private_tracker_origin && " Private torrents must also match the trusted tracker."}</small>
      </div>}
      {!rss && <Label>
        Connection method
        <SelectField
          value={proxy ? "proxy" : "direct"}
          onValueChange={(next) =>
            update({
              ...config,
              flaresolverr_url: next === "proxy" ? "" : undefined,
            })
          }
        >
          <SelectItem value="direct">Direct</SelectItem>
          <SelectItem value="proxy">FlareSolverr</SelectItem>
        </SelectField>
      </Label>}
      <Label>
        Indexer priority
        <Input type="number" min={1} max={50} aria-label="Indexer priority" placeholder="25"
          value={config.priority||""}
          onChange={e=>update({...config,priority:e.target.value===""?undefined:Number(e.target.value)})}/>
        <small>Lower numbers rank first in manual searches. Blank uses 25. Editing a source changes its revision. Review any pinned automation after saving.</small>
      </Label>
      <Label>
        Hourly query limit
        <Input type="number" min={0} max={10000} aria-label="Hourly query limit"
          placeholder="Unlimited" value={config.hourly_queries ?? ""}
          onChange={(e) => update({ ...config, feed_hourly_limit: Number(e.target.value) > 0 ? config.feed_hourly_limit : undefined, interactive_reserve: Number(e.target.value) > 0 ? config.interactive_reserve : undefined, hourly_queries: e.target.value === "" ? undefined : Number(e.target.value) })}
        />
        <small>Searches, feed pages and final release checks share this budget. Resets on the UTC hour. Blank or zero means unlimited.</small>
      </Label>
      <Label>
        Search page limit
        <Input type="number" min={1} max={100} step={1} aria-label="Search page limit"
          placeholder="10 pages" value={config.search_pages || ""}
          onChange={e => update({...config, search_pages:e.target.value === "" ? undefined : Number(e.target.value)})}/>
        <small>Rank up to {(config.search_pages || 10) * 50} listings per movie or TV query. {rss ? 'Cask reads the feed once per search and again before download.' : 'Each page costs one query, including when checking a release again before download.'}</small>
      </Label>
      {canFilter && (
        <Label>
          Feed page limit
          <Input type="number" min={1} max={20} step={1} aria-label="Feed page limit"
            placeholder="4 pages" value={config.feed_pages ?? ""}
            onChange={e => update({...config, feed_pages:e.target.value === "" ? undefined : Number(e.target.value)})}/>
          <small>Check up to {(config.feed_pages ?? 4) * 50} recent releases. Each page costs one query. Checks stop at the previous checkpoint.</small>
        </Label>
      )}
      {canFilter && <Label className="check-label span-two">
        <input type="checkbox" checked={!!config.resume_feed} onChange={e=>update({...config,resume_feed:e.target.checked})}/>
        Resume missed feed pages across up to five checks
      </Label>}
      {!!config.hourly_queries && (
        <Label>
          Reserve for manual searches
          <Input type="number" min={0} max={config.hourly_queries} aria-label="Reserve for manual searches"
            placeholder="None" value={config.interactive_reserve ?? ""}
            onChange={e => update({ ...config, interactive_reserve: e.target.value === "" ? undefined : Number(e.target.value) })}
          />
          <small>Feeds and automatic searches can use up to {Math.max(0, config.hourly_queries - (config.interactive_reserve ?? 0))} queries per hour. Manual searches and rule previews can use any remaining queries.</small>
        </Label>
      )}
      {!!config.hourly_queries && (canFilter || rss) && (
        <Label>
          Hourly feed limit
          <Input type="number" min={0} max={Math.max(0, config.hourly_queries - (config.interactive_reserve ?? 0))}
            aria-label="Hourly feed limit" placeholder="Share automatic budget" value={config.feed_hourly_limit ?? ""}
            onChange={e => update({ ...config, feed_hourly_limit: e.target.value === "" ? undefined : Number(e.target.value) })}/>
          <small>Limit scheduled feed pages across movies and TV to leave room for title and pack searches. Blank or zero shares the full automatic budget.</small>
        </Label>
      )}
      {proxy && (
        <Label>
          FlareSolverr URL
          <Input
            type="url"
            aria-label="FlareSolverr URL"
            placeholder="http://flaresolverr:8191"
            value={config.flaresolverr_url}
            required
            maxLength={2048}
            autoComplete="off"
            onChange={(e) =>
              update({ ...config, flaresolverr_url: e.target.value })
            }
          />
          <small>
            Use a trusted private service. FlareSolverr can log this source’s
            search terms and API key. Protect its logs.
          </small>
        </Label>
      )}
      {canFilter && (
        <Label>
          Episode query format
          <SelectField aria-label="Episode query format" value={config.episode_query ?? "standard"}
            onValueChange={value => update({
              ...config,
              episode_query: value === "1x02" || value === "01x02" || value === "tvsearch" ? value : undefined,
            })}>
            <SelectItem value="standard">S01E02 (default)</SelectItem>
            <SelectItem value="1x02">1x02</SelectItem>
            <SelectItem value="01x02">01x02</SelectItem>
            <SelectItem value="tvsearch">Structured TV search</SelectItem>
          </SelectField>
          <small>{config.episode_query === "tvsearch"
            ? "Sends the title, season and episode separately. Check for TV support under Test connection. Season packs omit the episode."
            : "Use the spelling your indexer expects for single episodes. Packs, combined files and numbers above 99 keep the standard format."}</small>
        </Label>
      )}
      {canFilter && (
        <details open={!!config.movie_category || !!config.series_category || !validCategoryLists(config)}>
          <summary>Movie and TV categories</summary>
          <small>
            Leave blank to search all categories.{" "}
            {detect ? "Detect top-level names such as Movies, Películas or Serien. Only unambiguous matches fill blank fields. Review the IDs before saving." : categories.length
              ? "Choose an advertised category or enter an ID."
              : "Test this source, then edit it to see suggested IDs."}
          </small>
          {detect && <Button type="button" variant="secondary" onClick={detect}
            disabled={detecting || !config.url.trim() || (proxy && !config.flaresolverr_url?.trim()) || (!!config.movie_category && !!config.series_category)}>
            {detecting ? "Reading categories…" : "Detect categories"}
          </Button>}
          {detect && detection && <small role="status">{detection}</small>}
          {canFill&&<Button type="button" variant="secondary" onClick={()=>fill({movie_category:movie,series_category:tv})}>Fill advertised categories</Button>}
          <datalist id={list}>
            {categories.map((category) => (
              <option key={category.id} value={category.id}>
                {category.name}
              </option>
            ))}
          </datalist>
          <div className="form-grid">
            {(["movie_category", "series_category"] as const).map((field) => {
              const movie = field === "movie_category";
              const label = movie ? "Movie" : "TV";
              const key = movie ? "additional_movie_categories" : "additional_series_categories";
              const extra = config[key] ?? [];
              const change = (values: number[]) => update({...config, [key]:values.length ? values : undefined});
              const problem = categoryProblem(config[field], extra);
              return <div key={field} className="category-list">
                <Label>{label} category
                  <Input type="number" inputMode="numeric" list={list} min={1} max={9999999}
                    placeholder="All categories" value={config[field] ?? ""}
                    onChange={e=>update({...config, [field]:e.target.value === "" ? undefined : Number(e.target.value)})}/>
                </Label>
                {extra.map((id,i)=><div className="category-row" key={i}>
                  <Input type="number" inputMode="numeric" list={list} min={1} max={9999999}
                    required aria-label={label+" ID "+(i+2)} value={id || ""} placeholder="Category ID"
                    onChange={e=>change(extra.map((v,n)=>n===i ? Number(e.target.value) : v))}/>
                  <Button type="button" variant="ghost" aria-label={"Remove "+label+" ID "+(i+2)}
                    onClick={()=>change(extra.filter((_,n)=>n!==i))}><X size={15}/></Button>
                </div>)}
                {problem && <small role="alert" className="error">{problem}</small>}
                {!!config[field] && extra.length < 7 && <Button type="button" variant="ghost" disabled={!!problem}
                  onClick={()=>change([...extra,0])}><Plus size={14}/>Add {label} ID</Button>}
              </div>;
            })}
          </div>
        </details>
      )}
    </div>
  );
}

// Mirror Acquisition's Unix path rules before showing a mount translation.
// Lengths on the service boundary are UTF-8 bytes, including separators.
export function downloadPathProblem(config: Config) {
  const root = config.remote_download_root ?? "";
  const fields = [
    ["Client folder", root, "root"],
    ["Cask subfolder", config.download_subfolder, "local"],
    ["Movie subfolder", config.movie_folder, "route"],
    ["TV subfolder", config.series_folder, "route"],
  ] as const;
  const bytes = (value: string) => new TextEncoder().encode(value).length;
  for (const [label, path, role] of fields) {
    if (!path) continue;
    const absolute = role === "root";
    if (!root) return "Enter the client folder before setting subfolders.";
    if (absolute && (!path.startsWith("/") || path === "/"))
      return "Use an absolute client folder such as /downloads.";
    if (!absolute && path.startsWith("/"))
      return label + " must be relative. Remove the leading slash.";
    if (/^\p{White_Space}|\p{White_Space}$/u.test(path))
      return label + " cannot start or end with whitespace.";
    if (/[\\:\p{Cc}]/u.test(path))
      return label + " cannot contain backslashes, colons or control characters.";
    if ((absolute ? path.slice(1) : path).split("/").some(p => !p || p === "." || p === ".."))
      return label + " cannot contain . or .. segments, repeated slashes or a trailing slash.";
    const routed = role === "route";
    if (bytes(path) > (routed ? 512 : 1024) || (routed && bytes(root + "/" + path) > 1024))
      return label + " is too long. Shorten the path.";
  }
  return "";
}

export function ClientPaths({
  canRoute,
  config,
  update,
}: {
  canRoute: boolean;
  config: Config;
  update: (config: Config) => void;
}) {
  const usenet = config.kind === "sabnzbd" || config.kind === "nzbget";
  const remote = config.remote_download_root ?? "";
  const folder = config.download_subfolder ?? "";
  const folderID = useId();
  const problem = downloadPathProblem(config);
  const movies = config.movie_folder ?? "";
  const series = config.series_folder ?? "";
  const samples = canRoute ? [
    { label: "Movies", path: movies ? `${movies}/Film.mkv` : "Film.mkv" },
    { label: "TV", path: series ? `${series}/Show.S01E01.mkv` : "Show.S01E01.mkv" },
  ] : [{ label: "Completed file", path: "Film.mkv" }];
  return (
    <div className="source-options span-two">
      <details>
        <summary>Download folders{problem ? " · Check paths" : remote && " · Custom"}</summary>
        {usenet&&<small>Map the completed folder only. On shared installations, Cask looks in /data/usenet/complete. Your client controls unpacking and categories.</small>}
        {canRoute && !movies && !series && (
          <Button
            type="button"
            variant="secondary" className="folder-preset"
            onClick={() => update({
              ...config,
              remote_download_root: remote || "/data/torrents",
              movie_folder: "movies",
              series_folder: "tv",
            })}
          >
            {remote ? "Use movies and tv subfolders" : "Use Unraid folders"}
          </Button>
        )}
        <small>Client folder is the path inside the download client. Cask subfolder maps it into your downloads mount.</small>
        <div className="form-grid">
          <Label>
            Client folder
            <Input
              value={remote}
              placeholder={usenet?"/data/usenet/complete":"/data/torrents"}
              maxLength={1024}
              required={!!folder || !!movies || !!series}
              onChange={(e) => update({ ...config, remote_download_root: e.target.value })}
            />
          </Label>
          <Label>
            Cask subfolder
            <Input
              value={folder}
              placeholder="Optional"
              maxLength={1024}
              aria-describedby={folderID}
              onChange={(e) => update({ ...config, download_subfolder: e.target.value })}
            />
          </Label>
        </div>
        {canRoute && (
          <>
            <div className="form-grid">
              <Label>
                Movie subfolder
                <Input
                  value={movies}
                  placeholder="Client default"
                  maxLength={512}
                  onChange={(e) => update({ ...config, movie_folder: e.target.value })}
                />
              </Label>
              <Label>
                TV subfolder
                <Input
                  value={series}
                  placeholder="Client default"
                  maxLength={512}
                  onChange={(e) => update({ ...config, series_folder: e.target.value })}
                />
              </Label>
            </div>
            <small>Applies to new downloads only. Leave a subfolder blank to let the client choose.</small>
          </>
        )}
        <div id={folderID} className="mapping-example" aria-live="polite">
          {problem ? <small className="error">{problem}</small> : remote ? <>
            <small>Examples show the client path and where Cask reads it inside the downloads folder.</small>
            {samples.map(({ label, path }) => (
              <small key={label}>
                <strong>{label}</strong>
                <code>{remote}/{path}</code>
                <code>{folder ? folder + "/" : ""}{path}</code>
              </small>
            ))}
          </> : <small>Use a relative subfolder inside the downloads folder.</small>}
        </div>
        <small>
          Imports require storage setup in Compose or Unraid. Review rules and monitors after saving changes.
        </small>
      </details>
    </div>
  );
}
