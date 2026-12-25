"use client";

import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { Review } from "./monitor-maintenance";

type Schema = components["schemas"];

export function PackEpisodes({monitor, busy, refresh}: {
  monitor: Schema["Monitor"];
  busy: boolean;
  refresh: () => void;
}) {
  const [open, setOpen] = useState(false);
  if (!monitor.season_pack || monitor.fulfillment.status !== "imported") return null;
  return <>
    <Button variant="secondary" disabled={busy} onClick={() => setOpen(true)}>
      Add from pack
    </Button>
    {open && <PackDialog monitor={monitor} close={() => {
      setOpen(false);
      refresh();
    }} />}
  </>;
}

function PackDialog({monitor, close}: {monitor: Schema["Monitor"]; close: () => void}) {
  const [options, setOptions] = useState<Schema["PackOptions"]>();
  const [selected, select] = useState<number[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const id = monitor.id;
  useEffect(() => {
    const controller = new AbortController();
    const {signal} = controller;
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        const {data, error} = await api.GET("/api/v1/monitors/{id}/pack", {
          params: {path: {id}}, signal, cache: "no-store",
        });
        if (signal.aborted) return;
        if (data) setOptions(data);
        else setError(error?.detail ?? "Could not load episodes.");
      } catch {
        if (!signal.aborted) setError("Could not reach monitoring.");
      }
    })();
    return () => controller.abort();
  }, [id]);

  async function save() {
    if (busy || !options || !selected.length) return;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const {data, error} = await api.PUT("/api/v1/monitors/{id}/pack", {
        params: {path: {id}, header: {"If-Match": '"rev-' + options.revision + '"'}},
        body: {episodes: selected},
      });
      if (data) close();
      else setError(error?.detail ?? "Could not add episodes.");
    } catch {
      setError("Could not confirm the change. Check Wanted before retrying.");
    } finally {
      setBusy(false);
    }
  }

  return <Review
    title="Add from season pack"
    busy={busy}
    close={close}
    error={error}
    commit={selected.length === 1 ? "Add 1 episode" : `Add ${selected.length} episodes`}
    disabled={!selected.length}
    apply={() => void save()}
  >
    <strong>{monitor.media.title} · Season {monitor.media.season_number}</strong>
    <p className="muted">Cask checks the original transfer and skips episodes already in your library. No new download will start.</p>
    {!options && !error && <p role="status">Checking aired episodes…</p>}
    {options && (options.episodes.length === 0
      ? <p>All aired episodes are already monitored.</p>
      : <>
        <div className="actions">
          <Button variant="secondary" disabled={busy || options.episodes.length > 250}
            onClick={() => select(options.episodes.map(ep => ep.number))}>Select all</Button>
          <Button variant="secondary" disabled={busy || !selected.length} onClick={() => select([])}>Clear</Button>
        </div>
        <div className="episode-list">
          {options.episodes.map(ep => (
            <Label key={ep.number}>
              <input type="checkbox" checked={selected.includes(ep.number)}
                disabled={busy || (selected.length >= 250 && !selected.includes(ep.number))}
                onChange={e => select(e.target.checked ? [...selected, ep.number] : selected.filter(n => n !== ep.number))} />
              <span>E{String(ep.number).padStart(2, "0")}</span>
              <strong>{ep.name || "Untitled episode"}</strong>
              <small>{ep.air_date}</small>
            </Label>
          ))}
        </div>
        {options.episodes.length > 250 && <small>Choose up to 250 episodes at a time.</small>}
      </>)}
  </Review>;
}
