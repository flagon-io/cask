"use client";

import { useEffect, useRef, useState } from "react";
import { ListPlus } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { AccountControls, type useWatchAccount } from "./account-watchlist";
import type { WatchlistState } from "./watchlist";

type Preview = components["schemas"]["ListPreview"];
const pageSize = 50;
const key = (m: Preview["items"][number]) => m.kind + m.tmdbId;

export function WatchlistImport({watch,onMonitorMovies,onOpen,account}:{
  account:ReturnType<typeof useWatchAccount>;
  onOpen:(media:Preview["items"][number])=>void;
  watch:WatchlistState;
  onMonitorMovies?:(selection:import("./monitors").MovieSelection)=>void;
}) {
  const [filter,setFilter] = useState("");
  const [monitoring,setMonitoring] = useState(false);
  const [open,setOpen] = useState(false);
  const [pending,setPending] = useState<"preview"|"follow"|"save">();
  const busy = !!pending;
  const [error,setError] = useState("");
  const [id,setId] = useState("");
  const [preview,setPreview] = useState<Preview>();
  const [selected,setSelected] = useState<string[]>([]);
  const following = watch.list?.following;
  const spaces = 100 - (watch.list?.items.length ?? 0);
  const remaining = monitoring ? preview?.items.length ?? 0 : spaces;
  const movies = preview?.items.filter(m=>m.kind==="movie" && m.year) ?? [];
  const available = monitoring ? movies : preview?.items.filter(m=>!watch.has(m)) ?? [];
  const chosen = new Set(selected);
  const titles = available.filter(m=>chosen.has(key(m)));
  const query = filter.trim().toLowerCase();
  const rows = monitoring ? movies : preview?.items ?? [];
  const visible = rows.filter(m=>!query || (m.title+" "+(m.year ?? "")).toLowerCase().includes(query));
  // Render progressively, but filter and select across the entire provider list.
  const [limit,setLimit] = useState(pageSize);
  const more = useRef<HTMLButtonElement>(null);
  const hasMore = limit < visible.length;
  useEffect(() => {
    const node = more.current;
    if (!node || !hasMore || !window.IntersectionObserver) return;
    const observer = new IntersectionObserver(entries => {
      if (entries.some(entry => entry.isIntersecting)) setLimit(limit + pageSize);
    }, {rootMargin:"240px"});
    observer.observe(node);
    return () => observer.disconnect();
  }, [limit,hasMore,query,monitoring,preview,open]);
  const keys = visible.filter(m=>monitoring || !watch.has(m)).map(key);
  const missing = keys.filter(k=>!chosen.has(k));
  const clear = keys.some(k=>chosen.has(k));
  const valid = /^[1-9]\d{0,9}$/.test(id) && Number(id)<=2147483647;

  async function load() {
    if (!valid || busy) return;
    setError("");
    setPending("preview");
    setFilter(""); setLimit(pageSize);
    setMonitoring(false);
    setPreview(undefined);
    try {
      const api = await authenticatedApiClient();
      const {data,error} = await api.POST("/api/v1/discovery/watchlist/preview",{body:{list_id:Number(id)}});
      if (!data) return setError(error?.detail ?? "Could not load this TMDB list.");
      setPreview(data);
      const available = data.items.filter(m=>!watch.has(m));
      setSelected(available.length<=spaces ? available.map(key) : []);
    } catch {
      setError("Could not reach Discovery. Try again.");
    } finally { setPending(undefined); }
  }

  async function follow(list_id:number) {
    if (!watch.list || busy || watch.busy) return;
    setPending("follow");
    setError("");
    try {
      const api = await authenticatedApiClient();
      const {data,error} = await api.PUT("/api/v1/discovery/watchlist/follow",{
        body:{revision:watch.list.revision,list_id}
      });
      if (!data) setError(error?.detail ?? "Could not change daily imports.");
    } catch {
      setError("Connection interrupted. Check daily imports before retrying.");
    } finally {
      watch.refresh();
      setPending(undefined);
    }
  }

  async function save() {
    if (busy || !preview || !watch.list || !titles.length) return;
    setPending("save");
    setError("");
    try {
      const api = await authenticatedApiClient();
      const {data,error} = await api.PUT("/api/v1/discovery/watchlist/import",{body:{
        list_id:preview.list_id, revision:watch.list.revision,
        titles:titles.map(m=>({kind:m.kind,tmdb_id:m.tmdbId})),
      }});
      if (!data) return setError(error?.detail ?? "Could not add these titles.");
      setOpen(false);
    } catch {
      setError("Connection interrupted. Check your watchlist before retrying.");
    } finally {
      watch.refresh();
      setPending(undefined);
    }
  }

  return <Dialog open={open} onOpenChange={next=>{
    if (busy) return;
    setOpen(next);
    setId("");
    setPreview(undefined);
    setError("");
  }}>
    <DialogTrigger asChild>
      <Button type="button" aria-label="Import TMDB list" title={following?.problem || "Import TMDB list"}><ListPlus size={18}/>{following?.problem && <span className="list-alert" aria-hidden="true">!</span>}</Button>
    </DialogTrigger>
    <DialogContent className="saved-searches list-import" showCloseButton={!busy}>
      <DialogTitle>Import TMDB list</DialogTitle>
      <DialogDescription>Use the number after /list/ in a public TMDB URL. Saved titles stay private and never trigger downloads.</DialogDescription>
      {!preview&&<AccountControls account={account} disabled={busy}/>}
      {following && <div className="list-follow" role="status">
        <strong>Following {following.name || "list"} (#{following.list_id})</strong>
        <small>Last checked {new Date(following.checked).toLocaleString()}</small>
        {following.problem && <div className="notice error">{following.problem}</div>}
        <small>{following.problem ? "Retry" : "Next check"} {new Date(following.next).toLocaleString()}</small>
        <Button type="button" variant="secondary" disabled={busy || watch.busy} onClick={()=>void follow(0)}>Stop following</Button>
        <small>Stopping keeps your saved titles.</small>
      </div>}
      <div className="list-source">
        <Input aria-label="TMDB list ID" placeholder="List ID" inputMode="numeric" value={id} disabled={busy}
          onChange={e=>{setId(e.target.value.trim());setError("");setPreview(undefined);}}
          onKeyDown={e=>{if(e.key==="Enter"){e.preventDefault();void load();}}}/>
        <Button type="button" variant="secondary" onClick={()=>void load()} disabled={!valid || busy || watch.busy || !watch.list}>
          {pending==="preview" ? "Loading…" : "Preview"}
        </Button>
      </div>
      {watch.error && <Button type="button" variant="secondary" onClick={watch.refresh}>Refresh watchlist</Button>}
      {error && <div role="alert" className="notice error">{error}</div>}
      {preview && <>
        <strong>{preview.name || "List " + preview.list_id}</strong>
        {!preview.items.length ? <small>No eligible movies or series.</small> : <>
          {onMonitorMovies && movies.length>0 && <Button type="button" variant="secondary" disabled={busy}
            onClick={()=>{
              setError("");
              setMonitoring(!monitoring);
              setFilter(""); setLimit(pageSize);
              setSelected(monitoring || movies.length>100 ? [] : movies.map(key));
            }}>
            {monitoring ? "Back to watchlist" : "Set up movie monitoring"}
          </Button>}
          {monitoring && <small>Only movies with a premiere year are shown. Monitoring leaves your watchlist unchanged.</small>}
          {rows.length>20 && <Input type="search" value={filter} disabled={busy}
            aria-label="Filter list titles" placeholder="Filter by title or year"
            onChange={e=>{setFilter(e.target.value); setLimit(pageSize);}}/>}
          <div className="list-count">
            <small aria-live="polite">{titles.length} selected{query && " · "+visible.length+" shown"}{!monitoring && " · "+remaining+" spaces"}</small>
            {keys.length>0 && <Button type="button" variant="secondary"
              disabled={busy || watch.busy || (!clear && titles.length+missing.length>remaining)}
              onClick={()=>setSelected(clear ? selected.filter(k=>!keys.includes(k)) : [...selected,...missing])}>
              {query ? clear ? "Clear shown" : "Select shown" : clear ? "Clear all" : "Select all"}
            </Button>}
          </div>
          <div className="list-choices" key={String(monitoring)+query}>
            {!visible.length && <small>No matching titles.</small>}
            {visible.slice(0,limit).map(m=>{
              const saved = !monitoring && watch.has(m);
              const checked = chosen.has(key(m));
              return <div key={key(m)}><label>
                <input type="checkbox" checked={saved || checked} disabled={saved || busy || (!checked && titles.length>=remaining)}
                  onChange={()=>setSelected(checked ? selected.filter(k=>k!==key(m)) : [...selected,key(m)])}/>
                <span>{m.title} {m.year && "("+m.year+")"}<br/><small>{m.kind==="movie"?"Movie":"Series"}{saved && " · Already saved"}</small></span>
              </label>
              {!monitoring&&<Button type="button" size="sm" variant="ghost" disabled={busy} aria-label={"Details for "+m.title}
                onClick={()=>{setOpen(false);onOpen(m)}}>View details</Button>}</div>;
            })}
            {hasMore && <Button ref={more} type="button" variant="secondary" onClick={()=>setLimit(limit+pageSize)}>
              Show more titles ({limit} of {visible.length})
            </Button>}
          </div>
          {monitoring && onMonitorMovies ? <Button type="button" disabled={busy} onClick={()=>{
            setOpen(false);
            onMonitorMovies({source:"list",source_id:preview.list_id,name:preview.name || "List "+preview.list_id,items:titles,sample:titles[0] ?? movies[0]});
          }}>{titles.length ? "Monitor selected" : "Follow future movies"}</Button> :
          <Button type="button" onClick={()=>void save()} disabled={busy || watch.busy || !titles.length || titles.length>remaining}>
            {pending==="save" ? "Saving…" : "Add to watchlist"}
          </Button>}
        </>}
        {!monitoring && !following && <div className="list-follow">
          <small>Following saves future additions daily. Add the current selection separately.</small>
          <Button type="button" variant="secondary" disabled={busy || watch.busy} onClick={()=>void follow(preview.list_id)}>Follow new titles</Button>
        </div>}
      </>}
    </DialogContent>
  </Dialog>;
}
