"use client";

import { useContext, useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Panel } from "@/components/ui/panel";
import { authenticatedApiClient, pageLinks, type PageLinks } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { milestone } from "./fulfillment-history";
import { episodeCode, PlaybackAccess, RequestPlayback } from "./playback";
import { containsEpisode } from "./episode-code";
import { matches, readSubtitleInventory } from "./subtitle-coverage";
import { ruleName } from "./subtitle-profiles";
import { WatchSession } from "./watch-session";
import { SubtitleBatch } from "./subtitle-batch";

type Schema = components["schemas"];
const states: Record<Schema["RequestEpisode"]["status"], string> = {
  upcoming: "Upcoming", searching: "Searching", active: "In progress",
  submitted: "Submitted", available: "Available", attention: "Needs attention",
  paused: "Paused", removed: "Tracking removed",
};

export function RequestEpisodes({item}: {item: Schema["Request"]}) {
  const [open, setOpen] = useState(false);
  if (item.media.kind !== "series" || item.status !== "approved" || item.fulfillment) return null;
  return <>
    <Button variant="secondary" onClick={() => setOpen(true)}>Episode history</Button>
    {open && <EpisodeDialog item={item} close={() => setOpen(false)} />}
  </>;
}

function EpisodeDialog({item, close}: {item: Schema["Request"]; close: () => void}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [query, setQuery] = useState("");
  const [page, setPage] = useState<string>();
  const [links, setLinks] = useState<PageLinks>({});
  const [result, setResult] = useState<Schema["RequestEpisodePage"]>();
  const [revision, refresh] = useState(0);
  const [error, setError] = useState("");
  useEffect(() => { dialog.current?.showModal(); }, []);
  useEffect(() => {
    const controller = new AbortController();
    const {signal} = controller;
    setError("");
    setResult(undefined);
    const timer = window.setTimeout(async () => {
      try {
        const api = await authenticatedApiClient(page);
        const {data, error, response} = await api.GET("/api/v1/requests/{id}/episodes", {
          params: {path: {id: item.id}, query: {query: query.trim() || undefined, limit: 10}},
          signal, cache: "no-store",
        });
        if (signal.aborted) return;
        if (!data) { setError(error?.detail ?? "Could not load episode history."); return; }
        setResult(data);
        setLinks(pageLinks(response));
        dialog.current?.querySelector(".panel-body")?.scrollTo(0, 0);
      } catch {
        if (!signal.aborted) setError("Could not reach episode history.");
      }
    }, 200);
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [item.id, query, page, revision]);

  return <Panel ref={dialog} className="title-dialog conversation episode-history" aria-label="Episode history"
    onCancel={e => { e.preventDefault(); close(); }}>
    <div className="dialog-top"><h2>Episode history</h2><Button variant="secondary" onClick={close}>Done</Button></div>
    <div className="panel-body">
      <h3>{item.media.title} · {item.season === undefined ? "Regular seasons" : item.season === 0 ? "Specials" : "Season " + item.season}</h3>
      <Input type="search" aria-label="Filter episodes" placeholder="Episode name, S01E02 or status"
        maxLength={120} value={query} onChange={e => {setQuery(e.target.value); setPage(undefined);}} />
      <small>Expand an episode to see recent changes since approval.</small>
      {error ? <p role="alert">{error}</p> : !result ? <p role="status">Loading episodes…</p> :
        !result.items.length ? <p role="status">{query.trim() ? "No matching episodes." : "No tracked episodes yet."}</p> :
        <EpisodeRows item={item} rows={result.items} close={close} />}
    </div>
    <div className="panel-foot"><div className="actions">
      <Button variant="secondary" disabled={!result || !links.prev} onClick={() => setPage(links.prev)}>Previous</Button>
      <Button variant="secondary" onClick={() => {setPage(undefined); refresh(n => n+1);}}>Refresh</Button>
      <Button variant="secondary" disabled={!result || !links.next} onClick={() => setPage(links.next)}>Next</Button>
    </div></div>
  </Panel>;
}

type Episode = Schema["RequestEpisode"];
type Inventory = Awaited<ReturnType<typeof readSubtitleInventory>>;

function EpisodeRows({item, rows, close}: {item: Schema["Request"]; rows: Episode[]; close:()=>void}) {
  const play = useContext(WatchSession);
  const {allowed, admin} = useContext(PlaybackAccess);
  const [videos, setVideos] = useState<Schema["PlaybackTrack"][]>([]);
  const [attempt, check] = useState(0);
  const [results, setResults] = useState<Record<string, Inventory>>({});
  const rules = item.subtitle_requirements;
  const available = rows.filter(row => row.status === "available");
  const enabled = allowed && !!rules?.length && available.length > 0;
  const pending = available.filter(row => results[episodeCode(row)] === undefined).length;
  useEffect(() => {
    if (!enabled || !attempt) return;
    const ctrl = new AbortController();
    const signal = ctrl.signal;
    void (async () => {
      const files = new Map<string, Inventory>();
      let tracks: Schema["PlaybackTrack"][] = [];
      try {
        const client = await authenticatedApiClient();
        const {data} = await client.GET("/api/v1/playback/titles/{key}", {
          params: {path: {key: "series-" + item.media.tmdbId}},
          cache: "no-store",
          signal: AbortSignal.any([signal, AbortSignal.timeout(15000)]),
        });
        tracks = data?.tracks ?? [];
      } catch {
        // Report unavailable coverage without changing episode availability.
      }
      if (signal.aborted) return;
      setVideos(tracks);
      for (const row of rows) {
        if (signal.aborted) return;
        if (row.status !== "available") continue;
        // Match the file opened by RequestPlayback. Combined episodes share
        // a probe, and alternate copies cannot contribute tracks to it.
        const file = tracks.find(t => (t.season ?? 0) === row.season && containsEpisode(t, row.episode));
        if (file && !files.has(file.id)) files.set(file.id, await readSubtitleInventory(file.id, signal));
        if (signal.aborted) return;
        const inventory = file ? files.get(file.id) ?? null : null;
        setResults(prev => ({...prev, [episodeCode(row)]: inventory}));
      }
    })();
    return () => ctrl.abort();
  }, [attempt, enabled, item.media.tmdbId, rows]);

  function report(row: Episode) {
    if (!enabled || !attempt || !rules || row.status !== "available") return null;
    const result = results[episodeCode(row)];
    if (result === undefined) return <small>Checking subtitles…</small>;
    if (!result) return <small>Could not check subtitles</small>;
    const gaps = rules.filter(rule => !result.tracks.some(t => matches(t, rule.language, rule.kind)));
    if (!gaps.length) return <small>Requested subtitles available</small>;
    return <small className={result.incomplete ? "muted" : "error"}>
      {result.incomplete ? "Could not verify" : "Missing"} · {gaps.map(ruleName).join(", ")}
    </small>;
  }

  return <>
    {enabled && <div className="requested-tracks">
      <Button variant="secondary" disabled={!!attempt && pending > 0}
        onClick={() => {setResults({}); check(n => n + 1);}}>
        {attempt ? "Recheck subtitles" : "Check requested subtitles"}
      </Button>
      <small role="status">{attempt && pending ? `Checking ${available.length - pending + 1} of ${available.length}` :
        "Checks the playback file for each available episode on this page."}</small>
      {admin && !pending && rules?.map(rule => {
        const missing = available.flatMap(row => {
          const result = results[episodeCode(row)];
          if (!result || result.incomplete || result.tracks.some(t => matches(t, rule.language, rule.kind))) return [];
          const candidates = videos.filter(v => (v.season ?? 0) === row.season && containsEpisode(v, row.episode));
          const [video] = candidates;
          if (candidates.length !== 1 || (video.episode_end && video.episode_end !== video.episode)) return [];
          return [video];
        });
        return <section className="subtitle-manager episode-import" key={rule.language + rule.kind}>
          {!!missing.length && <strong>{ruleName(rule)} · {missing.length} missing</strong>}
          <SubtitleBatch title={item.media.title} videos={videos} missing={missing} tag={rule.language} kind={rule.kind}
            label={episodeCode} added={(id, track) => {
              const video = videos.find(v => v.id === id);
              if (!video) return;
              const key = episodeCode({season: video.season, episode: video.episode});
              setResults(previous => {
                const result = previous[key];
                if (!result || result.tracks.some(t => t.id === track.id)) return previous;
                return {...previous, [key]: {...result, tracks: [...result.tracks, track]}};
              });
            }}/>
        </section>;
      })}
    </div>}
    {rows.map(row => {
      const code = episodeCode(row);
      return <details key={code}>
        <summary>{code}{row.name && " · " + row.name}<small>{states[row.status]}</small>{report(row)}</summary>
        {play && ["active","submitted","searching"].includes(row.status) &&
          <Button size="sm" onClick={()=>{
            play({title:item.media.title+" · "+code,request:item.id,tmdb:item.media.tmdbId,season:row.season,episode:row.episode});
            close();
          }}>Watch {code} when ready</Button>}
        {row.status === "available" && <RequestPlayback item={item} episode={row} />}
        {!row.history.length ? <p>No recent changes recorded.</p> :
          <ol aria-label={code + " history"}>{row.history.map(change => <li key={change.id}>
            {milestone[change.status]}
            <small><time dateTime={change.at}>{new Date(change.at).toLocaleString()}</time></small>
          </li>)}</ol>}
      </details>;
    })}
  </>;
}
