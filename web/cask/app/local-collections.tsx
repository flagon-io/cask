"use client";

import { useEffect, useRef, useState } from "react";
import { BookOpen, Newspaper, Disc3, Headphones, PanelsTopLeft, RefreshCw, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Panel } from "@/components/ui/panel";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { AlbumComparison } from "./collection-metadata";
import { CollectionInbox } from "./collection-inbox";
import { PublicationWatches } from "./publication-watches";
import "./local-collections.css";

type Page = components["schemas"]["CollectionPage"];
type Kind = Page["kind"];
const shelves = {
  music: { label: "Music", icon: Disc3, hint: "Use one folder per album. Cask checks track and disc tags against numbered files and optional totals such as [tracks-10+8]." },
  books: { label: "Books", icon: BookOpen, hint: "Cask reads EPUB and FB2 titles, authors and ISBNs. Other book formats use filenames. Audiobooks have their own inventory." },
  audiobooks: { label: "Audiobooks", icon: Headphones, hint: "Use one folder per edition. Cask checks numbered files or timed chapters inside one audio file. Add [chapters-12] to check an expected count." },
  magazines: { label: "Magazines", icon: Newspaper, hint: "Use one folder per magazine, e.g. Orbit {issn-0317-8471}/Orbit #12.pdf. Duplicate issues need review." },
  comics: { label: "Comics", icon: PanelsTopLeft, hint: "Use one folder per volume. Add [issues-6] for six whole issues. Use [issues-101-106] for a later run. Label collected editions #1-3. Extras like #1.5 do not fill gaps." },
};
const labels = { complete: "Complete", incomplete: "Missing", conflict: "Check files", unverified: "Unknown coverage" };
const endpoint = "/api/v1/catalog/collections";

function EmbeddedDetails({item}: {item: Page["items"][number]}) {
  const m = item.metadata;
  if (!m) return null;
  const tags = [
    m.title !== item.title && m.title, m.creator !== item.creator && m.creator,
    m.narrator && "Read by " + m.narrator, m.language, m.publisher, m.codecs?.join(", ").toUpperCase()
  ].filter(Boolean);
  return <>
    {!!tags.length && <small>{tags.join(" / ")}</small>}
    {m.album_artist_ids?.map(id => <small key={id}>Album artist {id}</small>)}
    {m.album_artist_id && <small>Album artist {m.album_artist_id}</small>}
    {m.release_group && <small>MusicBrainz release group {m.release_group}</small>}
    {!!m.chapters && (m.chapter_titles?.length ? <details>
      <summary>{m.chapters} embedded chapters</summary>
      <ol>{m.chapter_titles.map((title, i) => <li key={i}>{title}</li>)}</ol>
      {m.chapters > m.chapter_titles.length && <small>Showing the first {m.chapter_titles.length} chapters</small>}
    </details> : <small>{m.chapters} embedded chapters across files</small>)}
    {!!m.unreadable && <small>Could not read metadata from {m.unreadable} {m.unreadable === 1 ? "file" : "files"}. Check the original.</small>}
    {!!m.pending && <small>{m.pending} awaiting inspection</small>}
  </>;
}

export function LocalCollections() {
  const [selected, select] = useState<Kind>();
  return <>
    <div className="collection-shortcuts" role="group" aria-label="Local collections">
      {(Object.keys(shelves) as Kind[]).map(key => {
        const { label, icon: Icon } = shelves[key];
        return <Button key={key} variant="ghost" aria-haspopup="dialog" onClick={() => select(key)}>
          <Icon size={16} /> {label}
        </Button>;
      })}
    </div>
    {selected && <CollectionBrowser initial={selected} close={() => select(undefined)} />}
  </>;
}

function CollectionBrowser({ initial, close }: { initial: Kind; close: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [kind, setKind] = useState<Kind>(initial);
  const [search, setSearch] = useState("");
  const [issues, setIssues] = useState(false);
  const [offset, setOffset] = useState(0);
  const [scan, setScan] = useState(0);
  const [refresh, reload] = useState(0);
  const started = useRef(0);
  const remaining = useRef(0);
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
      let next = false;
      try {
        const api = await authenticatedApiClient();
        const params = { query: {kind, q:search.trim(), issues, offset} };
        const result = refresh ? await api.POST(endpoint, {params, signal})
          : await api.GET(endpoint, {params, signal, cache:"no-store"});
        if (!result.data) throw Error();
        if (!signal.aborted) {
          setPage(result.data);
          const pending = result.data.history[0]?.pending ?? 0;
          if (refresh && pending && remaining.current) {
            if (pending < remaining.current) {
              remaining.current = pending;
              next = true;
              setScan(v => v + 1);
            } else setError("Inspection paused. Check that FFprobe is available and scan again.");
          }
        }
      } catch {
        if (!signal.aborted) setError(refresh ?
          "Scan failed. Check the folder, permissions and library size. The last successful scan is unchanged." :
          "Could not load this library. Try again.");
      } finally {
        if (!signal.aborted && !next) {
          remaining.current = 0;
          setBusy(false);
          setScanning(false);
        }
      }
    }, search && scan===started.current ? 200 : 0);
    return () => {clearTimeout(timer); controller.abort()};
  }, [kind, search, issues, offset, scan, refresh]);
  const data = page?.kind===kind ? page : undefined;
  const latest = data?.history[0];
  const [scanning,setScanning] = useState(false);
  return <Panel className="collection-browser" ref={dialog} onClose={close} aria-label="Local collections">
    <header>
      <div><small>LOCAL COLLECTIONS</small><h2>{shelves[kind].label}</h2></div>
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
    <p>{shelves[kind].hint}</p>
    {!!latest?.pending && <div className="collection-scan">
      <small role="status">{latest.pending} files left to inspect</small>
      {scanning ? <Button variant="secondary" onClick={() => { remaining.current = 0; }}>Stop after batch</Button>
        : <Button disabled={busy} onClick={() => {
          remaining.current = latest.pending ?? 0;
          setScanning(true);
          setOffset(0);
          setScan(v => v + 1);
        }}>Read remaining tags</Button>}
    </div>}
    {error && <p role="alert">{error}</p>}
    {data?.watches &&
      <PublicationWatches key={kind} kind={kind} report={data.watches} scanned={!!latest}
        busy={busy} reload={()=>reload(v=>v+1)} />}
    {!!data?.watches?.items.length && <CollectionInbox key={kind + data.watches.revision} kind={kind} disabled={busy}
      rescan={() => {setScanning(true); setOffset(0); setScan(v => v+1)}} />}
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
        {data.items.map((item,i)=><li key={JSON.stringify([item.title,item.creator,item.provider_id,i])}>
          <div><strong>{item.title}</strong><small>{[item.creator,item.provider_id].filter(Boolean).join(" / ")}</small>
            <EmbeddedDetails item={item} />
            {kind === "music" && <AlbumComparison key={JSON.stringify(item)} item={item}/>}
            {!!item.reading_order?.length && item.state !== "conflict" && <details>
              <summary>{kind==="audiobooks" ? "Chapter files" : "Reading order"}</summary>
              <ol>{item.reading_order.map(name => <li key={name}>{name}</li>)}</ol>
              {item.files > item.reading_order.length && <small>Showing the first {item.reading_order.length} files</small>}
            </details>}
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
