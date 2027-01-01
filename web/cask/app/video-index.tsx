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
const views = {changes:"Changes", missing:"Missing", issues:"Needs review", streams:"Stream warnings", unchecked:"Unchecked", all:"All files"};
const changes = {baseline:"First scan", added:"Added", missing:"Missing", changed:"Changed", returned:"Returned"};
const issues = {empty:"Empty file", unlabelled:"Missing show title or episode number", ambiguous:"Ambiguous episode numbers", overlap:"Overlapping episode files", parts:"Check movie part numbers and duplicate files"};

function VideoGrowth({growth}: {growth: NonNullable<Report["growth"]>}) {
  const size = (bytes: number) => (bytes/1073741824).toLocaleString(undefined, {maximumFractionDigits: 2})+" GiB";
  return <details>
    <summary>Video storage trend</summary>
    <p>{size(growth.bytes)} across all indexed movies and episodes. Net change since {new Date(growth.since).toLocaleDateString()} is {size(growth.change_bytes)}.</p>
    <small>{growth.projected_bytes == null
      ? "Scan over at least seven days to see a projection."
      : "In 30 days at this rate, indexed videos would total "+size(growth.projected_bytes)+"."}</small>
    <small>Totals count each file path, including hardlinks. Check free space separately in System health.</small>
  </details>;
}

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

  useEffect(() => {
    if ((page?.settings.interval !== "watch" && !page?.settings.streams && !page?.inspecting) || busy || writing) return;
    const controller = new AbortController();
    const { signal } = controller;
    let timer: ReturnType<typeof setTimeout>;
    async function refreshWatch() {
      try {
        if (document.hidden) return;
        const api = await authenticatedApiClient();
        const {data,response} = await api.GET(endpoint, {
          params:{query:{view, q:search, offset}}, cache:"no-store", signal,
        });
        if (signal.aborted || response.status === 409) return;
        if (!data) throw Error();
        setPage(data);
        setError(previous => previous === "Could not refresh file history. Showing the last results." ? "" : previous);
      } catch {
        if (!signal.aborted) setError("Could not refresh file history. Showing the last results.");
      } finally {
        if (!signal.aborted) timer = setTimeout(refreshWatch, 5000);
      }
    }
    timer = setTimeout(refreshWatch, page?.watch_status === "starting" ? 500 : 5000);
    return () => { clearTimeout(timer); controller.abort(); };
  }, [page?.settings.interval, page?.settings.streams, page?.inspecting, page?.watch_status, busy, writing, view, search, offset]);

  async function update(interval?: Interval, streams=!!page?.settings.streams, inspect=false) {
    if (!page) return;
    setWriting(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      if (interval) {
        const {data} = await api.PUT(endpoint, {body:{interval,streams:interval!=="manual" && streams,revision:page.settings.revision}});
        if (!data) return setError("Could not save the schedule. Reload to check for another change.");
        setPage({...page, settings:data, watch_status:data.interval === "watch" ? "starting" : undefined});
      } else {
        const nextView=inspect && (view==="changes" || view==="missing") ? "all" : view;
        const {data} = await api.POST(inspect ? `${endpoint}/streams` : endpoint, {params:{query:{view:nextView,q:search,offset:0}}});
        if (inspect && !data) return setError("Could not check streams. A check may already be running. Reload and try again.");
        setView(nextView);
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
          <small>{page.last_scan ? "Last scan " + new Date(page.last_scan).toLocaleString() : page.settings.interval === "watch" ? "Waiting for media folders" : "Start with a first scan"}</small>
        </div>
        <Button disabled={busy || writing} onClick={() => void update()}>{writing ? "Working..." : "Scan files"}</Button>
      </div>
      {page.growth && <VideoGrowth growth={page.growth}/>}
      {page.failed && <p role="alert">The last scan failed. Check the media mount. Showing the last complete inventory.</p>}
      <div className="collection-search">
        <strong>Scan schedule</strong>
        <SelectField aria-label="Scan schedule" value={page.settings.interval} disabled={busy || writing}
          onValueChange={value => void update(value as Interval)}>
          <SelectItem value="manual">Manual</SelectItem>
          <SelectItem value="watch">Watch folders</SelectItem>
          <SelectItem value="hourly">Hourly</SelectItem>
          <SelectItem value="daily">Daily</SelectItem>
        </SelectField>
      </div>
      {page.settings.interval !== "manual" && <label className="monitor-check">
        <input type="checkbox" disabled={writing || busy} checked={!!page.settings.streams}
          onChange={e=>void update(page.settings.interval,e.target.checked)}/>
        Inspect indexed video and audio streams in the background
      </label>}
      <div className="collection-scan">
        <div><strong>{page.stream_warnings} stream {page.stream_warnings===1 ? "warning" : "warnings"}</strong>
          <small>{page.unchecked} unchecked / {page.present} present</small>
        </div>
        <Button variant="secondary" disabled={writing || busy || page.inspecting || !page.present || page.failed}
          onClick={()=>void update(undefined,false,true)}>{page.inspecting ? "Inspecting..." : "Inspect streams"}</Button>
      </div>
      <p>Inspect up to 500 indexed videos per batch, starting with unchecked files. This reads local files across the library, including files outside your search. No downloads or conversions.</p>
      {page.settings.interval === "watch" && <>
        <p role="status">{page.watch_status === "active"
          ? "Watching movie and TV folders. Changes are grouped into scans, with a full check every 15 minutes."
          : page.watch_status === "fallback"
            ? "Folder notifications unavailable. Cask will scan every 15 minutes and retry notifications. Check the mount and system watch limit."
            : "Starting folder notifications..."}</p>
        <p>Each batch scans the library. For busy libraries or network mounts, consider an hourly or daily schedule. Watching never starts downloads.</p>
      </>}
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
            {e.streams && <>
              <small>{e.streams.state==="rescan" ? "File changed or unavailable. Scan files again." :
                e.streams.state==="unknown" ? "Could not verify video format" :
                e.streams.state==="no_audio" ? "No recognized main audio track" : "Video and audio recognized"}</small>
              {e.streams.video && <small>{e.streams.width} x {e.streams.height} / {e.streams.video.toUpperCase()} / {e.streams.audio?.toUpperCase() ?? "No main audio"}</small>}
              {e.streams.video && <small>Audio tracks {e.streams.audio_tracks} / Subtitles {e.streams.subtitles}</small>}
              <small>Inspected {new Date(e.streams.checked).toLocaleString()}</small>
            </>}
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
