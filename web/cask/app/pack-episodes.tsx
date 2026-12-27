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
  if (monitor.can_replace_pack) return <>
    <Button variant="secondary" disabled={busy} onClick={() => setOpen(true)}>Replace pack</Button>
    {open && <ReplacePackDialog monitor={monitor} close={() => {
      setOpen(false);
      refresh();
    }} />}
  </>;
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

function episodeList(numbers: number[]) {
  return numbers.map(n => "E" + String(n).padStart(2, "0")).join(", ");
}

function ReplacePackDialog({monitor, close}: {monitor: Schema["Monitor"]; close: () => void}) {
  const [plan, setPlan] = useState<Schema["PackReplacementReview"]>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const id = monitor.id;
  useEffect(() => {
    const controller = new AbortController();
    const {signal} = controller;
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        const {data, error} = await api.GET("/api/v1/monitors/{id}/pack/replacement", {
          params: {path: {id}}, signal, cache: "no-store",
        });
        if (signal.aborted) return;
        if (data) setPlan(data);
        else setError(error?.detail ?? "Could not review the current pack.");
      } catch {
        if (!signal.aborted) setError("Could not reach monitoring.");
      }
    })();
    return () => controller.abort();
  }, [id]);

  async function save() {
    if (busy || !plan) return;
    setBusy(true);
    try {
      const api = await authenticatedApiClient();
      const {data, error} = await api.PUT("/api/v1/monitors/{id}/pack/replacement", {
        params: {path: {id}, header: {"If-Match": '"rev-' + plan.revision + '"'}},
        body: {review: plan.review},
      });
      if (data) close();
      else setError(error?.detail ?? "Review the pack again before continuing.");
    } catch {
      setError("Could not confirm the change. Check Wanted before retrying.");
    } finally {
      setBusy(false);
    }
  }

  return <Review title="Replace season pack" busy={busy} close={close} error={error}
    commit="Search for another pack" disabled={!plan || !!error} apply={() => void save()}>
    <strong>{monitor.media.title} · Season {monitor.media.season_number}</strong>
    {!plan && !error && <p role="status">Checking pack episodes…</p>}
    {plan && <>
      {plan.release && <p className="block-note">{plan.release}</p>}
      <p>Search together for {plan.failed_labels?.join(", ") || episodeList(plan.failed)}</p>
      {plan.kept.length > 0 && <p>Keep existing files for {plan.kept_labels?.join(", ") || episodeList(plan.kept)}</p>}
      <p className="muted">Cask will skip this pack for the same seasons and may download another full pack.
        Only the failed episodes will be imported. The original transfer stays in your client.</p>
      {monitor.auto_replace && <p className="muted">This manual search turns off automatic pack retries.</p>}
    </>}
  </Review>;
}

function PackDialog({monitor, close}: {monitor: Schema["Monitor"]; close: () => void}) {
  const [options, setOptions] = useState<Schema["PackOptions"]>();
  const original = monitor.media.season_number!;
  const [season, setSeason] = useState(original);
  const span = monitor.media.pack_span;
  const episodes = options?.episodes ?? [];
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
          params: {path: {id}, query: {season: season === original ? undefined : season}}, signal, cache: "no-store",
        });
        if (signal.aborted) return;
        if (data && data.season === season) setOptions(data);
        else setError(error?.detail ?? "Could not load episodes.");
      } catch {
        if (!signal.aborted) setError("Could not reach monitoring.");
      }
    })();
    return () => controller.abort();
  }, [id, original, season]);

  async function save() {
    if (busy || !options || !selected.length) return;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const {data, error} = await api.PUT("/api/v1/monitors/{id}/pack", {
        params: {path: {id}, header: {"If-Match": '"rev-' + options.revision + '"'}},
        body: {episodes: selected, season: season === original ? undefined : season},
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
    <strong>{monitor.media.title} · Season {season}</strong>
    {span && <div className="actions">
      {(span.listed ?? Array.from({length:span.last-span.first+1}, (_,i) => span.first+i)).map(n =>
        <Button key={n} variant="secondary" disabled={busy || season === n}
          onClick={() => {setSeason(n); setOptions(undefined); select([]); setError("");}}>Season {n}</Button>)}
    </div>}
    <p className="muted">Cask checks the original transfer and skips episodes already in your library. No new download will start.</p>
    {!options && !error && <p role="status">Checking aired episodes…</p>}
    {options && (episodes.length === 0
      ? <p>All aired episodes in this season are already monitored.</p>
      : <>
        <div className="actions">
          <Button variant="secondary" disabled={busy || episodes.length > 250}
            onClick={() => select(episodes.map(ep => ep.number))}>Select all</Button>
          <Button variant="secondary" disabled={busy || !selected.length} onClick={() => select([])}>Clear</Button>
        </div>
        <div className="episode-list">
          {episodes.map(ep => (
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
        {episodes.length > 250 && <small>Choose up to 250 episodes at a time.</small>}
      </>)}
  </Review>;
}
