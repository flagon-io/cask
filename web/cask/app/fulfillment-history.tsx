"use client";

import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Panel } from "@/components/ui/panel";
import { authenticatedApiClient, pageLinks, type PageLinks } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Event = components["schemas"]["FulfillmentEvent"];

export const milestone: Record<Event["status"], string> = {
  monitoring: "Monitoring", queued: "Queued", waiting: "Tracking download",
  submitted: "Download submitted", importing: "Importing", imported: "Imported",
  available: "Already available", delegated: "Sent to manager", already_managed: "Already managed",
  blocked: "Blocked", needs_review: "Needs review", cancelled: "Stopped",
  retrying: "Retry scheduled", reconciling: "Checking submission",
  import_failed: "Import failed", client_failed: "Download failed",
  stall_retry: "Download stalled. Alternative scheduled",
  automatic_retry: "Download failed · Alternative scheduled", skipped: "Release skipped",
  unavailable: "Transfer check unavailable", stalled: "Download stalled", removed: "Tracking removed",
};

function title({media:m}: Event) {
  let text = m.title + (m.year ? " (" + m.year + ")" : "");
  const number = (n: number) => String(n).padStart(2, "0");
  if (m.episode_number) {
    text += " · S" + number(m.season_number ?? 0) + "E" + number(m.episode_number);
    if (m.episode_end) text += "–E" + number(m.episode_end);
  } else if (m.season_number) text += " · Season " + m.season_number;
  return text;
}

export function FulfillmentHistory() {
  const [open, setOpen] = useState(false);
  return <>
    <Button variant="secondary" onClick={() => setOpen(true)}>Job history</Button>
    {open && <HistoryDialog close={() => setOpen(false)} />}
  </>;
}

function HistoryDialog({close}: {close: () => void}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [query, setQuery] = useState("");
  const [failures, setFailures] = useState(false);
  const [page, setPage] = useState<string>();
  const [links, setLinks] = useState<PageLinks>({});
  const [result, setResult] = useState<components["schemas"]["FulfillmentPage"]>();
  const [error, setError] = useState("");
  const [revision, reload] = useState(0);
  useEffect(() => { dialog.current?.showModal(); }, []);
  useEffect(() => {
    const controller = new AbortController();
    const {signal} = controller;
    setError("");
    setResult(undefined);
    const timer = window.setTimeout(async () => {
      try {
        const api = await authenticatedApiClient(page);
        const {data, error, response} = await api.GET("/api/v1/fulfillment-history", {
          params: {query: {query: query.trim() || undefined, failures, limit: 10}},
          cache: "no-store", signal,
        });
        if (signal.aborted) return;
        if (!data) { setError(error?.detail ?? "Could not load job history."); return; }
        setResult(data);
        setLinks(pageLinks(response));
        dialog.current?.querySelector(".panel-body")?.scrollTo(0, 0);
      } catch {
        if (!signal.aborted) setError("Could not reach job history.");
      }
    }, 200);
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [query, failures, page, revision]);
  return <Panel ref={dialog} className="title-dialog conversation" aria-label="Job history"
    onCancel={e => { e.preventDefault(); close(); }}>
    <div className="dialog-top"><h2>Job history</h2><Button variant="secondary" onClick={close}>Done</Button></div>
    <div className="panel-body">
      <Input type="search" aria-label="Filter job history" placeholder="Title, episode, release or error"
        maxLength={120} value={query} onChange={e => { setQuery(e.target.value); setPage(undefined); }} />
      <label className="monitor-check">
        <input type="checkbox" checked={failures} onChange={e => { setFailures(e.target.checked); setPage(undefined); }} />
        Failures and interruptions only
      </label>
      <small>Up to 2,048 recent changes across monitors and requests. Newest first.</small>
      {error ? <p role="alert">{error}</p> : !result ? <p role="status">Loading history…</p> :
        !result.items.length ? <p role="status">No matching job changes.</p> :
        <ol aria-label="Job changes">{result.items.map(item => <li key={item.id}>
          <small><time dateTime={item.at}>{new Date(item.at).toLocaleString()}</time>
            {item.request ? " · Request" : " · Monitor"}{item.season_pack && " · Season pack"}</small>
          <strong>{title(item)}</strong>
          <p>{milestone[item.status]}</p>
          {item.detail && <p>{item.detail}</p>}
          {item.release && <small>{item.release}</small>}
        </li>)}</ol>}
    </div>
    <div className="panel-foot"><div className="actions">
      <Button variant="secondary" disabled={!result || !links.prev} onClick={() => setPage(links.prev)}>Previous</Button>
      <Button variant="secondary" onClick={() => {setPage(undefined); reload(v => v+1);}}>Refresh history</Button>
      <Button variant="secondary" disabled={!result || !links.next} onClick={() => setPage(links.next)}>Next</Button>
    </div></div>
  </Panel>;
}
