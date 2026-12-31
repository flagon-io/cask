"use client";

import { useEffect, useRef, useState } from "react";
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
  if (monitor.can_replace_pack || monitor.can_arm_pack_stall) return <>
    <Button variant="secondary" disabled={busy} onClick={() => setOpen(true)}>{monitor.can_arm_pack_stall ? "Set pack stall recovery" : "Replace pack"}</Button>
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
  const stall = !!monitor.can_arm_pack_stall;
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
        if (data && !!data.on_stall === stall) setPlan(data);
        else setError(error?.detail ?? "Could not review the current pack.");
      } catch {
        if (!signal.aborted) setError("Could not reach monitoring.");
      }
    })();
    return () => controller.abort();
  }, [id, stall]);

  async function save() {
    if (busy || !plan) return;
    setBusy(true);
    try {
      const api = await authenticatedApiClient();
      const {data, error} = await api.PUT("/api/v1/monitors/{id}/pack/replacement", {
        params: {path: {id}, header: {"If-Match": '"rev-' + plan.revision + '"'}},
        body: {review: plan.review, on_stall: plan.on_stall},
      });
      if (data) close();
      else setError(error?.detail ?? "Review the pack again before continuing.");
    } catch {
      setError("Could not confirm the change. Check Wanted before retrying.");
    } finally {
      setBusy(false);
    }
  }

  return <Review title={stall ? "Set pack stall recovery" : "Replace season pack"} busy={busy} close={close} error={error}
    commit={stall ? "Allow one pack replacement" : "Search for another pack"} disabled={!plan || !!error || stall !== !!plan.on_stall} apply={() => void save()}>
    <strong>{monitor.media.title} · Season {monitor.media.season_number}</strong>
    {!plan && !error && <p role="status">Checking pack episodes…</p>}
    {plan && <>
      {plan.release && <p className="block-note">{plan.release}</p>}
      {stall ? <p>Watch together for a stall on {plan.waiting?.join(", ")}</p> : <p>Search together for {plan.failed_labels?.join(", ") || episodeList(plan.failed)}</p>}
      {plan.kept.length > 0 && <p>Keep existing files for {plan.kept_labels?.join(", ") || episodeList(plan.kept)}</p>}
      {stall ? <>
        <p>After two hours of unchanged active progress on every waiting episode, Cask will check the library again and search for another pack for the missing episodes. Pauses and outages restart the timer.</p>
        <p>The original download stays in the client. Both packs can finish and use disk space. This approval covers one replacement and counts toward the two automatic retries.</p>
      </> : <>
      <p className="muted">Cask will skip this pack for the same seasons and may download another full pack.
        Only the failed episodes will be imported. The original transfer stays in your client.</p>
      {monitor.auto_replace && <p className="muted">This manual search turns off automatic pack retries.</p>}
      </>}
    </>}
  </Review>;
}

function PackDialog({monitor, close}: {monitor: Schema["Monitor"]; close: () => void}) {
  const [options, setOptions] = useState<Schema["PackOptions"]>();
  const original = monitor.media.season_number!;
  const [season, setSeason] = useState(original);
  const span = monitor.media.pack_span;
  const episodes = options?.episodes ?? [];
  const [picks, setPicks] = useState<Record<number, number[]>>({});
  const selected = picks[season] ?? [];
  const select = (numbers: number[]) => setPicks({...picks, [season]: numbers});
  const groups = Object.entries(picks).filter(([,ns])=>ns.length).map(([s,ns])=>({season:Number(s), episodes:ns})).sort((a,b)=>a.season-b.season);
  const count = groups.reduce((total,p)=>total+p.episodes.length,0);
  const revision = useRef<number | undefined>(undefined);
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
        if (data && data.season === season) {
          if (revision.current !== undefined && data.revision !== revision.current) {
            setPicks({});
            setError("Pack changed. Review your selections again.");
          }
          revision.current = data.revision;
          setOptions(data);
        }
        else setError(error?.detail ?? "Could not load episodes.");
      } catch {
        if (!signal.aborted) setError("Could not reach monitoring.");
      }
    })();
    return () => controller.abort();
  }, [id, original, season]);

  async function save() {
    if (busy || !options || !count) return;
    const [first, ...additional] = groups;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const {data, error} = await api.PUT("/api/v1/monitors/{id}/pack", {
        params: {path: {id}, header: {"If-Match": '"rev-' + options.revision + '"'}},
        body: {episodes: first.episodes, season: span ? first.season : undefined, additional_seasons: additional.length ? additional : undefined},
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
    commit={count === 1 ? "Add 1 episode" : `Add ${count} episodes`}
    disabled={!options || !count || count > 250}
    apply={() => void save()}
  >
    <strong>{monitor.media.title} · Season {season}</strong>
    {span && <div className="actions">
      {(span.listed ?? Array.from({length:span.last-span.first+1}, (_,i) => span.first+i)).map(n =>
        <Button key={n} variant="secondary" disabled={busy || season === n}
          onClick={() => {setSeason(n); setOptions(undefined); setError("");}}>Season {n}</Button>)}
    </div>}
    {span && count > 0 && <div>
      <strong>Selected across seasons ({count}/250)</strong>
      {groups.map(p=><p key={p.season}>Season {p.season} / {episodeList(p.episodes)}</p>)}
      <Button variant="secondary" disabled={busy} onClick={()=>setPicks({})}>Clear all seasons</Button>
    </div>}
    <p className="muted">Cask checks the original transfer and skips episodes already in your library. No new download will start.</p>
    {!options && !error && <p role="status">Checking aired episodes…</p>}
    {options && (episodes.length === 0
      ? <p>All aired episodes in this season are already monitored.</p>
      : <>
        <div className="actions">
          <Button variant="secondary" disabled={busy || count - selected.length + episodes.length > 250}
            onClick={() => select(episodes.map(ep => ep.number))}>Select all</Button>
          <Button variant="secondary" disabled={busy || !selected.length} onClick={() => select([])}>{span ? "Clear season" : "Clear"}</Button>
        </div>
        <div className="episode-list">
          {episodes.map(ep => (
            <Label key={ep.number}>
              <input type="checkbox" checked={selected.includes(ep.number)}
                disabled={busy || (count >= 250 && !selected.includes(ep.number))}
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
