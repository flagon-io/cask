"use client";

import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Panel } from "@/components/ui/panel";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import "./local-collections.css";

type Report = components["schemas"]["VideoIndexPage"];
type Interval = Report["settings"]["interval"];
const endpoint = "/api/v1/catalog/video-index";
const views = {changes:"Changes", missing:"Missing", issues:"Needs review", all:"All files"};
const changes = {baseline:"First scan", added:"Added", missing:"Missing", changed:"Changed", returned:"Returned"};
const issues = {empty:"Empty file", unlabelled:"Missing show folder or episode number", ambiguous:"Ambiguous episode numbers", overlap:"Overlapping episode files"};

export function VideoIndex() {
  const [open, setOpen] = useState(false);
  return <>
    <Button variant="secondary" aria-haspopup="dialog" onClick={() => setOpen(true)}>File history</Button>
    {open && createPortal(<Files close={() => setOpen(false)} />, document.body)}
  </>;
}

function Files({close}: {close: () => void}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [page, setPage] = useState<Report>();
  const [view, setView] = useState<keyof typeof views>("changes");
  const [search, setSearch] = useState("");
  const [offset, setOffset] = useState(0);
  const [busy, setBusy] = useState(true);
  const [writing, setWriting] = useState(false);
  const [refresh, reload] = useState(0);
  const [error, setError] = useState("");
  useEffect(() => { dialog.current?.showModal() }, []);
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    setBusy(true);
    setError("");
    const timer = setTimeout(async () => {
      try {
        const api = await authenticatedApiClient();
        const {data} = await api.GET(endpoint, { params:{query:{view, q:search, offset}}, cache:"no-store", signal });
        if (!data) throw Error();
        if (!signal.aborted) setPage(data);
      } catch {
        if (!signal.aborted) setError("Could not load file history. A scan may still be running.");
      } finally { if (!signal.aborted) setBusy(false); }
    }, search ? 200 : 0);
    return () => { clearTimeout(timer); controller.abort(); };
  }, [view, search, offset, refresh]);

  async function update(interval?: Interval) {
    if (!page) return;
    setWriting(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      if (interval) {
        const {data} = await api.PUT(endpoint, {body:{interval,revision:page.settings.revision}});
        if (!data) return setError("Could not save the schedule. Reload to check for another change.");
        setPage({...page, settings:data});
      } else {
        const {data} = await api.POST(endpoint, {params:{query:{view,q:search,offset:0}}});
        if (!data) return setError("Scan failed or already running. Check the library folders and permissions. The previous scan is still available.");
        setPage(data);
        setOffset(0);
      }
    } catch { setError("Could not reach the library. Reload to check the result."); }
    finally { setWriting(false); }
  }

  return <Panel className="collection-browser" ref={dialog} onClose={close} aria-label="File history">
    <header><div><small>LOCAL MOVIES AND TV</small><h2>File history</h2></div>
      <Button variant="ghost" aria-label="Close file history" onClick={close}><X size={18}/></Button>
    </header>
    <p>Compare files across scans, including videos added outside Cask. Scanning leaves your media untouched.</p>
    {error && <p role="alert">{error} <Button variant="secondary" onClick={() => reload(n => n+1)}>Reload</Button></p>}
    {page && <>
      <div className="collection-scan">
        <div><strong>{page.present} present / {page.missing} missing</strong>
          <small>{page.issues} need review</small>
          <small>{page.last_scan ? "Last scan " + new Date(page.last_scan).toLocaleString() : "Start with a first scan"}</small>
        </div>
        <Button disabled={busy || writing} onClick={() => void update()}>{writing ? "Working..." : "Scan files"}</Button>
      </div>
      {page.failed && <p role="alert">The last scan failed. Check the media mount. Showing the last complete inventory.</p>}
      <div className="collection-search">
        <strong>Scan schedule</strong>
        <SelectField aria-label="Scan schedule" value={page.settings.interval} disabled={busy || writing}
          onValueChange={value => void update(value as Interval)}>
          <SelectItem value="manual">Manual</SelectItem>
          <SelectItem value="hourly">Hourly</SelectItem>
          <SelectItem value="daily">Daily</SelectItem>
        </SelectField>
      </div>
      <div className="collection-tabs">
        {(Object.keys(views) as (keyof typeof views)[]).map(key =>
          <Button variant="secondary" key={key} disabled={writing} aria-pressed={view===key}
            onClick={() => {setOffset(0);setView(key)}}>{views[key]}</Button>)}
      </div>
      <Input type="search" maxLength={100} aria-label="Search video paths" placeholder="Search video paths" value={search}
        disabled={writing} onChange={e => {setOffset(0);setSearch(e.target.value)}}/>
      {view==="changes" && <p>Up to 10,000 recent changes. Moving a file can appear as a missing file and a new one.</p>}
      {view==="missing" && <p>Check the storage mount before replacing a file. For Cask imports, review recovery options in Wanted or Requests.</p>}
      {!busy && !error && <>
        {!page.entries.length && <p>No matching files or changes.</p>}
        <ul>{page.entries.map((e,i) => <li key={i}>
          <div><bdi>{e.file}</bdi>
            <small>{e.kind==="movie"?"Movie":"Series"} / {e.bytes.toLocaleString()} bytes</small>
            <small>{new Date(e.at).toLocaleString()}</small>
          </div>
          <div data-state={e.change==="missing" || e.issue ? "review" : "complete"}>
            {changes[e.change]}{e.issue && <small>{issues[e.issue]}</small>}
          </div>
        </li>)}</ul>
        <footer><Button variant="secondary" disabled={!offset || writing} onClick={() => setOffset(offset-50)}>Previous</Button>
          <span>{page.total} results</span>
          <Button variant="secondary" disabled={offset+50>=page.total || writing} onClick={() => setOffset(offset+50)}>Next</Button>
        </footer>
      </>}
    </>}
    {busy && <p role="status">Loading file history...</p>}
  </Panel>;
}
