"use client";

import { useEffect, useState } from "react";
import { Bookmark, Pin, PinOff, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { authenticatedApiClient } from "@/lib/api-client";
import { uuidV7 } from "@/lib/uuid";
import type { components } from "@/lib/generated/api";

export type Saved = components["schemas"]["SavedSearch"];
type List = components["schemas"]["SavedSearches"];
type Settings = Omit<Saved, "id" | "name" | "pinned">;
const path = "/api/v1/discovery/saved-searches";

export function useSavedSearches() {
  const [list, setList] = useState<List>();
  const [revision, reload] = useState(0);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        const { data, error } = await api.GET(path, { signal, cache: "no-store" });
        if (signal.aborted) return;
        if (data) setList(data);
        else setError(error?.detail ?? "Could not load saved searches.");
      } catch {
        if (!signal.aborted) setError("Could not reach Discovery.");
      }
    })();
    return () => controller.abort();
  }, [revision]);

  async function save(items: Saved[]) {
    if (!list || busy) return false;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = await api.PUT(path, { body: { items, revision: list.revision } });
      if (data) {
        setList(data);
        return true;
      }
      setError(error?.detail ?? "Could not update saved searches.");
    } catch {
      setError("Connection interrupted. Reload to check your changes.");
    } finally { setBusy(false); }
    return false;
  }

  function refresh() {
    setError("");
    setList(undefined);
    reload(n => n + 1);
  }
  return { list, busy, save, refresh, error };
}

function summary(item: Settings, label: (item: Settings) => string) {
  return [item.kind === "movie" ? "Movies" : item.kind === "series" ? "Series" : "All titles",
    item.query && "“" + item.query + "”", label(item),
    item.year, item.release === "all" ? "all dates" : item.release,
    item.min_rating && item.min_rating + "+", !item.query && item.sort,
  ].filter(Boolean).join(" · ");
}

export function SavedSearches({ store, current, apply, pending, label }: {
  store: ReturnType<typeof useSavedSearches>;
  current: Settings;
  apply: (item: Saved) => void;
  pending: boolean;
  label: (item: Settings) => string;
}) {
  const { list, save, busy, refresh, error } = store;
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [remove, setRemove] = useState("");
  const items = list?.items ?? [];
  const full = items.filter(v => v.pinned).length >= 3;
  return <Dialog open={open} onOpenChange={next => {
    if (busy) return;
    setRemove("");
    setName("");
    setOpen(next);
  }}>
    <DialogTrigger asChild>
      <Button type="button" aria-label="Saved searches" title="Saved searches"><Bookmark size={18} /></Button>
    </DialogTrigger>
    <DialogContent className="saved-searches">
      <DialogTitle>Saved searches</DialogTitle>
      <DialogDescription>Private to your account. Pin up to three searches to see fresh results on Discover.</DialogDescription>
      {error && <div role="alert">{error} <Button variant="secondary" disabled={busy} onClick={refresh}>Reload</Button></div>}
      {!list && !error && <p role="status">Loading searches…</p>}
      {list && <>
        <form onSubmit={async e => {
          e.preventDefault();
          e.stopPropagation();
          if (!name.trim() || pending || busy) return;
          if (await save([{ ...current, id: uuidV7(), name: name.trim(), pinned: false }, ...items])) setName("");
        }}>
          <small>{summary(current,label)}</small>
          <div>
            <Input aria-label="Search name" placeholder="Name this search" maxLength={64} value={name} disabled={busy}
              onChange={e => setName(e.target.value)} />
            <Button type="submit" disabled={busy || pending || !name.trim() || items.length >= 20}>Save search</Button>
          </div>
        </form>
        <small>{items.length} of 20 saved · {items.filter(v => v.pinned).length} of 3 pinned</small>
        {items.map(item => <div className="saved-row" key={item.id}>
          {remove === item.id ? <>
            <span>Remove “{item.name}”?</span>
            <Button variant="secondary" disabled={busy} onClick={() => setRemove("")}>Keep</Button>
            <Button variant="destructive" disabled={busy} onClick={async () => {
              if (await save(items.filter(v => v.id !== item.id))) setRemove("");
            }}>Remove</Button>
          </> : <>
            <Button variant="ghost" className="saved-open" aria-label={"Open " + item.name}
              disabled={busy} onClick={() => { apply(item); setOpen(false); }}>
              <strong>{item.name}</strong><small>{summary(item,label)}</small>
            </Button>
            <Button variant="ghost" aria-label={(item.pinned ? "Unpin " : "Pin ") + item.name}
              disabled={busy || (!item.pinned && full)}
              onClick={() => void save(items.map(v => v.id === item.id ? {...v, pinned: !v.pinned} : v))}>
              {item.pinned ? <PinOff size={17} /> : <Pin size={17} />}
            </Button>
            <Button variant="ghost" aria-label={"Remove " + item.name} disabled={busy} onClick={() => setRemove(item.id)}>
              <Trash2 size={17} />
            </Button>
          </>}
        </div>)}
      </>}
    </DialogContent>
  </Dialog>;
}
