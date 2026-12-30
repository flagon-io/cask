"use client";
import { Input } from "@/components/ui/input";
import { Panel } from "@/components/ui/panel";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Rows } from "./skeletons";

import { useEffect, useRef, useState } from "react";
import { ArrowLeft, Check, X } from "lucide-react";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { SourceRows } from "./source-rows";
import { Poster } from "./explore";
import type { RequestMode } from "./permissions";
import { RequestSubtitles, type Rule } from "./subtitle-profiles";

type Collection = components["schemas"]["Collection"];
type Result = components["schemas"]["CollectionResult"];

function status({ media, monitored }: Collection["items"][number]) {
  if (media.availability === "on_server") return "In library";
  if (media.request_blocked) return "Blocked";
  if (media.requestStatus)
    return media.requestStatus === "approved" ? "Approved" : "Requested";
  if (monitored) return "Monitored";
  if (media.availability === "managed") return "Managed";
  return "";
}
function released({ media }: Collection["items"][number]) {
  return (
    !!media.release_date &&
    media.release_date <= new Date().toISOString().slice(0, 10)
  );
}

export function CollectionPicker({
  onMonitorMovies,
  subject,
  id,
  name,
  requestQuality,
  policy,
  back,
  close,
  onRequested,
}: {
  onMonitorMovies?: (selection: import("./monitors").MovieSelection) => void;
  subject: string;
  id: number;
  name: string;
  policy?: RequestMode;
  requestQuality?: "standard"|"4k";
  back: () => void;
  close: () => void;
  onRequested: (data: Result) => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const [list, setList] = useState<Collection>();
  const [filter, setFilter] = useState("");
  const [chosen, choose] = useState<number[]>([]);
  const [subtitles, setSubtitles] = useState<Rule[]>([]);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [attempt, retry] = useState(0);
  const enabled = !!policy && policy !== "disabled";
  const selectable = enabled || !!onMonitorMovies;
  useEffect(() => {
    const node = ref.current;
    node?.showModal();
    const controller = new AbortController();
    const { signal } = controller;
    setError("");
    void (async () => {
      try {
        const c = await authenticatedApiClient();
        const { data, error } = await c.GET(
          "/api/v1/discovery/collections/{id}",
          { params: { path: { id } }, signal, cache: "no-store" },
        );
        if (signal.aborted) return;
        if (!data) {
          setError(error?.detail ?? "Could not load this collection.");
          return;
        }
        setList(data);
        choose(
          selectable && data.items.length <= 100
            ? data.items
                .filter((v) => !status(v) && released(v))
                .map((v) => v.media.tmdbId)
            : [],
        );
      } catch {
        if (!signal.aborted) setError("Could not load this collection.");
      }
    })();
    return () => {
      controller.abort();
      node?.close();
    };
  }, [id, attempt, selectable]);
  async function submit() {
    if (busy || !chosen.length || !enabled) return;
    setBusy(true);
    setError("");
    try {
      const c = await authenticatedApiClient();
      const { data, error } = await c.POST(
        "/api/v1/requests/collections/{id}",
        { params: { path: { id } }, body: { request_quality:requestQuality, movie_ids: chosen, subtitle_requirements: subtitles.length ? subtitles : undefined } },
      );
      if (data) onRequested(data);
      else setError(error?.detail ?? "Could not request these movies.");
    } catch {
      setError("Connection lost. Retry to check for existing requests.");
    } finally {
      setBusy(false);
    }
  }
  const available = list?.items.filter((v) => !status(v)) ?? [];
  const query = filter.trim().toLowerCase();
  const visible = list?.items.filter(({media}) =>
    !query || (media.title+" "+(media.year ?? "")).toLowerCase().includes(query)
  ) ?? [];
  const selected = new Set(chosen);
  const shown = visible.filter(v=>!status(v)).map(v=>v.media.tmdbId);
  const shownIDs = new Set(shown);
  const clear = shown.some(id=>selected.has(id));
  const movies = available.map(v => v.media).filter(m => selected.has(m.tmdbId));
  const count = list?.items.length ?? 0;
  const upcoming = available.filter(
    (v) => selected.has(v.media.tmdbId) && !released(v),
  ).length;
  return (
    <Panel
      className="title-dialog collection"
      ref={ref}
      aria-labelledby="collection-title"
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) close();
      }}
    >
      <header>
        <div className="dialog-top">
          <Button className="back-film" disabled={busy} onClick={back}>
            <ArrowLeft size={16} />
            Movie details
          </Button>
          <Button
            className="icon-button"
            disabled={busy}
            aria-label="Close collection"
            onClick={close}
          >
            <X size={19} />
          </Button>
        </div>
        <h2 id="collection-title">{list?.name ?? name}</h2>
        {list && (
          <div className="film-count">
            <small>
              {count} {count === 1 ? "film" : "films"} ·{" "}
              {
                list.items.filter((v) => v.media.availability === "on_server")
                  .length
              }{" "}
              in library{count > 20 && ` · ${chosen.length} selected`}
            </small>
            {selectable && shown.length > 0 && (
              <Button
                disabled={busy}
                onClick={() =>
                  choose(
                    clear
                      ? chosen.filter(id=>!shownIDs.has(id))
                      : [...chosen, ...visible.filter(v=>!status(v) && released(v)).map(v=>v.media.tmdbId)],
                  )
                }
              >
                {clear ? query ? "Clear shown" : "Clear selection" : query ? "Select shown releases" : "Select released"}
              </Button>
            )}
          </div>
        )}
        {count>20 && <Input type="search" value={filter} disabled={busy}
          aria-label="Filter collection titles" placeholder="Filter by title or year"
          onChange={e=>setFilter(e.target.value)}/>}
      </header>
      <div className="films">
        {enabled && available.length > 0 && (
          <RequestSubtitles subject={subject} rules={subtitles} change={setSubtitles} busy={busy} />
        )}
        {!list && !error && <Rows label="Loading movies" posters/>}
        {list && !count && <p>No movies listed yet.</p>}
        {query && !visible.length && <p>No matching titles.</p>}
        <SourceRows key={id + ":" + query} items={visible}>{v => {
          const { media } = v;
          const label = status(v);
          const checked = selected.has(media.tmdbId);
          return (
            <Label className="film-option" key={media.tmdbId}>
              <Poster media={media} />
              <span>
                <strong>{media.title}</strong>
                <small>
                  {released(v)
                    ? media.year
                    : media.release_date
                      ? "Upcoming · " + media.release_date
                      : "Date to be announced"}
                </small>
              </span>
              {label ? (
                <small>{label}</small>
              ) : selectable ? (
                <span className="film-check">
                  <input
                    type="checkbox"
                    aria-label={media.title}
                    checked={checked}
                    disabled={busy}
                    onChange={() =>
                      choose(
                        checked
                          ? chosen.filter((n) => n !== media.tmdbId)
                          : [...chosen, media.tmdbId],
                      )
                    }
                  />
                  <Check size={14} strokeWidth={3} aria-hidden />
                </span>
              ) : null}
            </Label>
          );
        }}</SourceRows>
      </div>
      <footer>
        {error && (
          <div role="alert" className="notice error">
            {error}{" "}
            {!list && (
              <Button onClick={() => retry((n) => n + 1)}>Retry</Button>
            )}
          </div>
        )}
        {list && (
          <div className="film-action">
            <small>
              {!enabled
                ? "Requests are disabled for this account."
                : !available.length
                  ? "Every movie is already covered."
                  : upcoming
                    ? `Includes ${upcoming} with a future or unknown date.`
                    : policy === "auto_approve"
                      ? "Automatically approved"
                      : "Requires approval"}
            </small>
            {onMonitorMovies && list.items.length > 0 && (
              <Button variant="secondary" disabled={busy || movies.some(m => !m.year)}
                onClick={() => onMonitorMovies({source:"collection",source_id:id,name:list.name,items:movies,sample:movies[0] ?? list.items[0].media})}>
                {movies.length ? "Monitor selected" : "Follow future movies"}
              </Button>
            )}
            {onMonitorMovies && movies.some(m => !m.year) && <small>Monitoring requires a year for every movie.</small>}
            {requestQuality && <small>Requests use {requestQuality==="4k"?"4K (2160p)":"standard (720p or 1080p)"} quality.</small>}
            {onMonitorMovies && subtitles.length > 0 && <small>Subtitle preferences apply to requests only.</small>}
            {enabled && available.length > 0 && (
              <Button
                disabled={!chosen.length || busy}
                onClick={() => void submit()}
              >
                {busy
                  ? "Requesting…"
                  : chosen.length
                    ? `Request ${chosen.length} ${chosen.length === 1 ? "movie" : "movies"}`
                    : "Select movies"}
              </Button>
            )}
          </div>
        )}
      </footer>
    </Panel>
  );
}
