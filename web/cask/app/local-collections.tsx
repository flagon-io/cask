"use client";

import { useEffect, useRef, useState } from "react";
import { BookOpen, Newspaper, Disc3, Headphones, LibraryBig, PanelsTopLeft, RefreshCw, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Panel } from "@/components/ui/panel";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { PublicationWatches } from "./publication-watches";
import "./local-collections.css";

type Page = components["schemas"]["CollectionPage"];
type Kind = Page["kind"];
const shelves = {
  music: { label: "Music", icon: Disc3, hint: "Use one folder per album. For two discs, try Album [tracks-10+8] with CD 1 and CD 2 subfolders." },
  books: { label: "Books", icon: BookOpen, hint: "Use one EPUB, PDF, MOBI, AZW3 or FB2 file per edition. A file counts as present regardless of its audio edition." },
  audiobooks: { label: "Audiobooks", icon: Headphones, hint: "Use one folder per edition. Add [chapters-12] for twelve numbered chapter files." },
  magazines: { label: "Magazines", icon: Newspaper, hint: "Use one folder per magazine, e.g. Orbit {issn-0317-8471}/Orbit #12.pdf. Duplicate issues need review." },
  comics: { label: "Comics", icon: PanelsTopLeft, hint: "Use a separate folder for each volume. Add [issues-6] for six numbered issues starting at #1." },
};
const labels = { complete: "Complete", incomplete: "Missing", conflict: "Check files", unverified: "Unknown coverage" };
const endpoint = "/api/v1/catalog/collections";

export function LocalCollections() {
  const [open, setOpen] = useState(false);
  return <>
    <Button variant="ghost" aria-label="Other libraries" title="Music, books, audiobooks, magazines and comics" onClick={() => setOpen(true)}>
      <LibraryBig size={17} />
    </Button>
    {open && <CollectionBrowser close={() => setOpen(false)} />}
  </>;
}

function CollectionBrowser({ close }: {close: () => void}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [kind, setKind] = useState<Kind>("music");
  const [search, setSearch] = useState("");
  const [issues, setIssues] = useState(false);
  const [offset, setOffset] = useState(0);
  const [scan, setScan] = useState(0);
  const [refresh, reload] = useState(0);
  const started = useRef(0);
  const [page, setPage] = useState<Page>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(true);
  useEffect(() => {dialog.current?.showModal()}, []);
  useEffect(() => {
    const controller = new AbortController();
    const signal = controller.signal;
    setBusy(true);
    setError("");
    const timer = setTimeout(async () => {
      const refresh = scan !== started.current;
      started.current = scan;
      try {
        const api = await authenticatedApiClient();
        const params = { query: {kind, q:search.trim(), issues, offset} };
        const result = refresh ? await api.POST(endpoint, {params, signal})
          : await api.GET(endpoint, {params, signal, cache:"no-store"});
        if (!result.data) throw Error();
        if (!signal.aborted) setPage(result.data);
      } catch {
        if (!signal.aborted) setError(refresh ?
          "Scan failed. Check the folder, permissions and library size. The last successful scan is unchanged." :
          "Could not load this library. Try again.");
      } finally {
        if (!signal.aborted) {setBusy(false);setScanning(false)}
      }
    }, search && scan===started.current ? 200 : 0);
    return () => {clearTimeout(timer); controller.abort()};
  }, [kind, search, issues, offset, scan, refresh]);
  const data = page?.kind===kind ? page : undefined;
  const latest = data?.history[0];
  const [scanning,setScanning] = useState(false);
  return <Panel className="collection-browser" ref={dialog} onClose={close} aria-label="Other libraries">
    <header>
      <div><small>LOCAL INVENTORY</small><h2>Other libraries</h2></div>
      <Button variant="ghost" aria-label="Close libraries" onClick={close}><X size={18}/></Button>
    </header>
    <div className="collection-tabs">
      {(Object.keys(shelves) as Kind[]).map(key => {
        const {label,icon: Icon}=shelves[key];
        return <Button key={key} variant="secondary" aria-pressed={key===kind} disabled={scanning}
          onClick={()=>{setKind(key); setSearch(""); setOffset(0); setIssues(false); setScan(0); started.current=0}}>
          <Icon size={16}/>{label}
        </Button>
      })}
    </div>
    <div className="collection-scan">
      <div><strong>{latest ? latest.titles+" titles / "+latest.files+" files" : shelves[kind].label}</strong>
        <small>{latest ? new Date(latest.checked_at).toLocaleString() : "Scan the "+kind+" folder in your library."}</small></div>
      <Button disabled={busy} onClick={()=>{setScanning(true);setOffset(0);setScan(v=>v+1)}}><RefreshCw size={14}/>{scanning?"Scanning...":"Scan folder"}</Button>
    </div>
    <p>{shelves[kind].hint} Coverage checks filenames and nonempty files only.</p>
    {error && <p role="alert">{error}</p>}
    {data?.watches && (kind==="books" || kind==="magazines") &&
      <PublicationWatches key={kind} kind={kind} report={data.watches} scanned={!!latest}
        busy={busy} reload={()=>reload(v=>v+1)} />}
    {data && latest && <>
      <details>
        <summary>Scan history ({data.history.length})</summary>
        {data.history.map(h=><p key={h.checked_at}>{new Date(h.checked_at).toLocaleString()} / {h.complete} complete, {h.incomplete} incomplete, {h.conflicts} conflicts, {h.titles-h.complete-h.incomplete-h.conflicts} unknown</p>)}
      </details>
      <div className="collection-search">
        <Input type="search" maxLength={100} aria-label="Search collection" placeholder="Title, creator or ID" value={search}
          disabled={scanning} onChange={e=>{setSearch(e.target.value);setOffset(0)}}/>
        <label><input type="checkbox" checked={issues} disabled={scanning} onChange={e=>{setIssues(e.target.checked);setOffset(0)}}/> Needs review</label>
      </div>
      <ul aria-busy={busy}>
        {data.items.map((item,i)=><li key={i}>
          <div><strong>{item.title}</strong><small>{[item.creator,item.provider_id].filter(Boolean).join(" / ")}</small>
            <small>{item.files} {item.files===1?"file":"files"} / {item.formats?.join(", ").toUpperCase()}</small>
          </div>
          <div data-state={item.state}><span>{labels[item.state]}{item.missing ? " ("+item.missing+")" : ""}</span>
          {item.gaps && <small>{item.gaps.join(", ")}{(item.missing??0)>item.gaps.length?"...":""}</small>}</div>
        </li>)}
      </ul>
      <footer>
        <Button variant="secondary" disabled={busy||offset===0} onClick={()=>setOffset(offset-50)}>Previous</Button>
        <span aria-live="polite">{data.total ? (offset+1)+"-"+(offset+data.items.length)+" of "+data.total : "No matches"}</span>
        <Button variant="secondary" disabled={busy||offset+50>=data.total} onClick={()=>setOffset(offset+50)}>Next</Button>
      </footer>
    </>}
  </Panel>
}
