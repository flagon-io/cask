"use client";

import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Panel } from "@/components/ui/panel";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { episodeCode } from "./episode-code";
import { editions } from "./movie-editions";
import { TitlePicker } from "./deluge-import";
import { videoSize } from "./monitor-maintenance";
import "./local-collections.css";

type S = components["schemas"];
type FileRow = S["LocalImportSource"];
type Pick = { file: FileRow; label: string; choice: S["LocalImportChoice"] };
const endpoint = "/api/v1/monitors/local-imports";

export function LocalImports() {
  const [open, setOpen] = useState(false);
  return <>
    <Button variant="secondary" aria-haspopup="dialog" onClick={() => setOpen(true)}>Import files</Button>
    {open && createPortal(<ImportPanel close={() => setOpen(false)} />, document.body)}
  </>;
}

function Destination({item}: {item:S["LocalImportPreview"]}) {
  if (!item.parts?.length) return <small>{item.destination}</small>;
  return <>
    <strong>{item.parts.length} discs in one movie folder</strong>
    {item.parts.map((part,i)=><div key={part.name}>
      <small>Disc {i+1} / {videoSize(part.size)} / {part.name}</small>
      <div>{part.destination}</div>
    </div>)}
  </>;
}

function JobList() {
  const [jobs, setJobs] = useState<S["LocalImportJob"][]>();
  const [error, setError] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    const signal = controller.signal;
    let timer: ReturnType<typeof setTimeout>;
    async function load() {
      try {
        const api = await authenticatedApiClient();
        const {data} = await api.GET(`${endpoint}/jobs`, {signal, cache:"no-store"});
        if (signal.aborted) return;
        if (!data) throw Error();
        setError(false);
        setJobs(data.items);
        if (data.items.some(j => j.status === "importing" || j.status === "queued")) timer = setTimeout(load, 3000);
      } catch {
        if (!signal.aborted) { setError(true); timer = setTimeout(load, 10000); }
      }
    }
    void load();
    return () => { controller.abort(); clearTimeout(timer); };
  }, []);
  return <>
    {error && <p role="alert">Could not refresh jobs. Retrying shortly.</p>}
    {!jobs && !error && <p role="status">Loading jobs...</p>}
    {jobs?.length === 0 && <p>No local imports yet.</p>}
    <ul>{jobs?.map(j => <li key={j.id}>
      <div><strong>{j.name}</strong><Destination item={j}/>
        <small>{new Date(j.updated_at).toLocaleString()}</small>
        {j.message && <p role="alert">{j.message} Scan and review again to retry.</p>}
      </div><span data-state={j.status === "imported" ? "complete" : j.status}>{j.status}</span>
    </li>)}</ul>
  </>;
}

function ImportPanel({close}: {close: () => void}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [history, setHistory] = useState(false);
  const [files, setFiles] = useState<FileRow[]>();
  const [query, setQuery] = useState("");
  const [showImported, setShowImported] = useState(false);
  const [marked, setMarked] = useState<FileRow[]>([]);
  const [picks, setPicks] = useState<Pick[]>([]);
  const [notes, setNotes] = useState<Record<string,string>>({});
  const [finding, setFinding] = useState(false);
  const [review, setReview] = useState<S["LocalImportReview"]>();
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => { dialog.current?.showModal(); }, []);

  async function submit(action: "scan" | "match" | "preview" | "queue") {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const choices = picks.map(p => p.choice);
      if (action === "scan") {
        const {data,error} = await api.GET(`${endpoint}/files`, {cache:"no-store"});
        if (!data) return setError(error?.detail ?? "Could not read the imports folder.");
        setFiles(data.files);
        setNotes({});
        setMarked([]);
        setPicks([]);
        setQuery("");
      } else if (action === "match") {
        const {data,error} = await api.POST(`${endpoint}/match`, {body:{source_keys:marked.map(f=>f.source_key)}});
        if (!data) return setError(error?.detail ?? "Could not match the selection.");
        const next = {...notes};
        const matches: Pick[] = [];
        for (const item of data.items) {
          const file = marked.find(f=>f.source_key===item.source_key);
          if (!file) continue;
          const choice = item.choice;
          if (!choice) {
            next[file.source_key] = item.reason ?? "Match manually.";
            continue;
          }
          delete next[file.source_key];
          const edition = choice.movie_edition && editions[choice.movie_edition];
          const label = [item.title, item.year, edition, item.episode_title, "TMDB "+choice.tmdb_id].filter(Boolean).join(" / ");
          matches.push({file, choice, label});
        }
        setNotes(next);
        setPicks([...picks,...matches]);
        setMarked([]);
        setQuery("");
      } else if (action === "preview") {
        const {data,error} = await api.POST(`${endpoint}/review`, {body:{choices}});
        if (!data) return setError(error?.detail ?? "Could not check these files.");
        setReview(data);
        setConfirmed(false);
      } else if (review && confirmed) {
        const {data,error} = await api.PUT(endpoint, {body:{choices, review_key:review.review_key, confirm:true}});
        if (!data) return setError(error?.detail ?? "Could not queue these files. Check recent jobs.");
        setReview(undefined);
        setFiles(undefined);
        setPicks([]);
        setQuery("");
        setHistory(true);
      }
      dialog.current?.scrollTo(0,0);
    } catch { setError("Could not reach local imports. Check recent jobs before retrying."); }
    finally { setBusy(false); }
  }

  const remaining = (files ?? []).filter(f => !picks.some(p => p.file === f));
  const handled = remaining.filter(f => f.last_status && f.last_status !== "failed");
  const filtered = remaining.filter(f => (showImported || !handled.includes(f) || marked.includes(f)) && [f.name,...(f.parts ?? [])].some(name=>name.toLowerCase().includes(query.trim().toLowerCase())));
  const selectable = filtered.filter(f => !f.problem && f.last_status !== "queued" && f.last_status !== "importing");
  const slots = 24 - picks.length;
  return <Panel className="collection-browser" ref={dialog} aria-label="Import files" onClose={close}>
    <header><div><small>LOCAL MOVIES AND TV</small><h2>Import files</h2></div>
      <Button variant="ghost" aria-label="Close imports" onClick={close}><X size={18}/></Button>
    </header>
    <div className="collection-tabs">{["Files", "Recent jobs"].map((tab,i) =>
      <Button key={tab} variant="secondary" disabled={busy} aria-pressed={history === !!i}
        onClick={() => {setHistory(!!i); setError("");}}>{tab}</Button>)}</div>
    {history ? <JobList/> : review ? <>
      <h3>Review destinations</h3>
      <p>Cask will {review.shared ? "hardlink" : "copy"} each file. Originals stay in place. This does not enable automatic searches.</p>
      <ol>{review.items.map((item,i) => <li key={item.name}><div>
        <strong>{i+1}. {item.name}</strong><small>{item.quality} / {videoSize(item.size)} {item.episode_title}</small>
        <Destination item={item}/>
      </div></li>)}</ol>
      <label className="monitor-check"><input type="checkbox" checked={confirmed} disabled={busy}
        onChange={e=>setConfirmed(e.target.checked)} />I verified the titles, episodes and destinations.</label>
      <footer><Button variant="secondary" disabled={busy} onClick={() => {setReview(undefined); setError("");}}>Edit matches</Button>
        <Button disabled={busy || !confirmed} onClick={() => void submit("queue")}>Queue imports ({picks.length})</Button></footer>
    </> : finding ? <>
      <p>Match the selection to one title. For multiple movies, match one movie at a time.</p>
      <ul>{marked.map(f => <li key={f.source_key}>{f.name}{f.parts && " ("+f.parts.length+" discs)"}</li>)}</ul>
      <Button variant="ghost" onClick={() => {setFinding(false); setError("");}}>Back to files</Button>
      <TitlePicker local series={marked.length > 1 || !!marked[0]?.episode} select={({label,title}) => {
        if (marked.some(f=>f.parts?.length) && (title.kind !== "movie" || title.movie_edition)) return setError("Match a split movie to one movie without an edition.");
        if (title.kind === "movie" && (marked.length !== 1 || marked[0].episode)) return setError("Choose one movie file without an episode label.");
        setPicks([...picks, ...marked.map(file => ({file, label:title.movie_edition ? label + " / " + editions[title.movie_edition as keyof typeof editions] : label, choice:{
          source_key:file.source_key, kind:title.kind, tmdb_id:title.tmdb_id, movie_edition:title.movie_edition as S["LocalImportChoice"]["movie_edition"], season:file.season, episode:file.episode, episode_end:file.episode_end, part_count:file.parts?.length,
        }}))]);
        setNotes(Object.fromEntries(Object.entries(notes).filter(([key])=>!marked.some(f=>f.source_key===key))));
        setMarked([]); setFinding(false); setError(""); setQuery("");
        dialog.current?.scrollTo(0,0);
      }}/>
    </> : <>
      <p>Place finished videos in <strong>imports</strong> under completed downloads. Select up to 24 videos or complete movie sets. Scanning stays local. Auto-match sends titles or IDs parsed from selected filenames and folders to TMDB.</p>
      <Button variant="secondary" onClick={() => void submit("scan")} disabled={busy}>{files ? "Rescan and clear matches" : "Scan folder"}</Button>
      {picks.length > 0 && <>
        <div className="collection-search"><strong>{picks.length} matched</strong>
          <Button disabled={busy || marked.length > 0 || picks.some(p=>p.choice.kind === "series" && !p.choice.episode)}
            onClick={() => void submit("preview")}>Review destinations</Button></div>
        <ol>{picks.map(({file, label, choice},i)=><li key={file.source_key}>
          <div><strong>{i+1}. {file.name}</strong><small>{label}</small>
            {file.parts && <small>{file.parts.length} discs in one movie folder</small>}
            {choice.episode_end ? <small>{episodeCode(choice)} in one file</small> : choice.kind === "series" && <div className="flex flex-wrap gap-2">
              {(["season","episode"] as const).map(k => <label key={k}>{k === "season" ? "Season" : "Episode"}
                <Input type="number" className="w-24" min={k === "season" ? 0 : 1} max={k === "season" ? 999 : 9999}
                  disabled={busy || !!file.episode} aria-label={k+" for "+file.name}
                  value={k === "episode" && !choice.episode ? "" : choice[k]} onChange={e => {
                    const n = Number(e.target.value);
                    setPicks(picks.map((p,j)=>i===j ? {...p,choice:{...choice,[k]:n}} : p));
                  }}/></label>)}
            </div>}
          </div>
          <Button variant="ghost" disabled={busy} onClick={()=>setPicks(picks.filter(p=>p.file!==file))}>Remove</Button>
        </li>)}</ol>
      </>}
      {files && <>
        <div className="collection-search">
          <Input type="search" aria-label="Filter files" placeholder="Filter by folder or filename" value={query} onChange={e=>setQuery(e.target.value)}/>
          <Button disabled={busy || !marked.length} onClick={()=>{setFinding(true); setError(""); dialog.current?.scrollTo(0,0);}}>Match selected ({marked.length})</Button>
        </div>
        <div className="actions">
          <Button variant="secondary" disabled={busy || !marked.length} onClick={()=>void submit("match")}>Auto-match selected ({marked.length})</Button>
        </div>
        <p>Use a movie title and year or a series name and episode code such as S02E01 or S02E01-E03. Label each split movie disc with its total, such as Disc 1 of 2.</p>
        {Object.keys(notes).length > 0 && <p role="status">{Object.keys(notes).length} {Object.keys(notes).length === 1 ? "file needs" : "files need"} manual matching. Select one movie or episodes of the same series and choose Match selected.</p>}
        {handled.length > 0 && <label className="monitor-check"><input type="checkbox" checked={showImported}
          onChange={e=>setShowImported(e.target.checked)}/>Show queued and previously imported files ({handled.length})</label>}
        {selectable.length > 1 && <div className="actions">
          <Button size="sm" variant="secondary" disabled={busy || marked.length >= slots}
            onClick={()=>setMarked([...new Set([...marked,...selectable])].slice(0,slots))}>Select visible</Button>
          <Button size="sm" variant="ghost" disabled={busy || !marked.length} onClick={()=>setMarked([])}>Clear selection</Button>
        </div>}
        {!filtered.length && <p>{files.length ? "No other matching files." : "No supported videos in imports."}</p>}
        <ul>{filtered.map(f=><li key={f.source_key}>
          <label className="monitor-check"><input type="checkbox" checked={marked.includes(f)} disabled={busy || !selectable.includes(f) || !marked.includes(f) && marked.length >= slots}
            onChange={e=>setMarked(e.target.checked ? [...marked,f] : marked.filter(v=>v!==f))}/>
            <span>{f.name}{f.parts && <small>{f.parts.length} discs in one movie folder</small>}<small>{videoSize(f.size)} {f.last_status && ' / '+f.last_status}</small>{(f.problem || notes[f.source_key]) && <small>{f.problem || notes[f.source_key]}</small>}</span></label>
        </li>)}</ul>
      </>}
    </>}
    {busy && <p role="status">Checking files...</p>}
    {error && <p role="alert">{error}</p>}
  </Panel>;
}
