"use client";

import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Panel } from "@/components/ui/panel";
import { authenticatedApiClient, pageLinks, type PageLinks } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { milestone } from "./fulfillment-history";
import { episodeCode, RequestPlayback } from "./playback";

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
        result.items.map(row => {
          const code = episodeCode(row);
          return <details key={code}>
            <summary>{code}{row.name && " · " + row.name}<small>{states[row.status]}</small></summary>
            {row.status === "available" && <RequestPlayback item={item} episode={row} />}
            {!row.history.length ? <p>No recent changes recorded.</p> :
              <ol aria-label={code + " history"}>{row.history.map(change => <li key={change.id}>
                {milestone[change.status]}
                <small><time dateTime={change.at}>{new Date(change.at).toLocaleString()}</time></small>
              </li>)}</ol>}
          </details>;
        })}
    </div>
    <div className="panel-foot"><div className="actions">
      <Button variant="secondary" disabled={!result || !links.prev} onClick={() => setPage(links.prev)}>Previous</Button>
      <Button variant="secondary" onClick={() => {setPage(undefined); refresh(n => n+1);}}>Refresh</Button>
      <Button variant="secondary" disabled={!result || !links.next} onClick={() => setPage(links.next)}>Next</Button>
    </div></div>
  </Panel>;
}
