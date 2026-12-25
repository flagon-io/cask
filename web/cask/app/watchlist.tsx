"use client";

import { useEffect, useState } from "react";
import { Bookmark, BookmarkCheck } from "lucide-react";
import { Button } from "@/components/ui/button";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Media = components["schemas"]["Media"];
type List = components["schemas"]["Watchlist"];
const path = "/api/v1/discovery/watchlist";

export function useWatchlist() {
  const [list, setList] = useState<List>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [refresh, reload] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    const signal = controller.signal;
    setBusy(true);
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        const { data } = await api.GET(path, {signal, cache:"no-store"});
        if (signal.aborted) return;
        if (!data) throw new Error();
        setList(data);
        setError("");
      } catch {
        if (!signal.aborted) setError("Could not refresh your watchlist.");
      } finally {
        if (!signal.aborted) setBusy(false);
      }
    })();
    return () => controller.abort();
  }, [refresh]);

  const has = (media: Media) => !!list?.items.some(m => m.kind === media.kind && m.tmdbId === media.tmdbId);
  async function toggle(media: Media) {
    if (busy || !list) return;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = await api.PUT(path, {body:{
        revision:list.revision, kind:media.kind, tmdb_id:media.tmdbId,
        action:has(media)?"remove":"save",
      }});
      if (data) setList(data);
      else setError(error?.detail ?? "Could not update your watchlist.");
    } catch {
      setError("Connection interrupted. Refresh to check your watchlist.");
    } finally {
      setBusy(false);
    }
  }
  return {list,busy,error,has,toggle,refresh:()=>reload(v=>v+1)};
}

export type WatchlistState = ReturnType<typeof useWatchlist>;

export function WatchlistError({watch}:{watch:WatchlistState}) {
  if (!watch.error) return null;
  return <div className="notice error" role="alert">{watch.error}{" "}
    <Button variant="secondary" disabled={watch.busy} onClick={watch.refresh}>Refresh watchlist</Button>
  </div>;
}

export function SaveTitle({watch,media}:{watch:WatchlistState;media:Media}) {
  const saved=watch.has(media);
  const Icon=saved?BookmarkCheck:Bookmark;
  return <Button variant="secondary" className="save-title" aria-pressed={saved}
    disabled={!watch.list||watch.busy} onClick={()=>void watch.toggle(media)}>
    <Icon size={16}/>{saved?"Remove from watchlist":"Add to watchlist"}
  </Button>;
}
