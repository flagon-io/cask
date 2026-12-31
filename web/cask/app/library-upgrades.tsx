"use client";
import { useScoreBaselines } from "./score-baseline";

import { useEffect, useRef, useState } from "react";
import { ArrowUpCircle, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Panel } from "@/components/ui/panel";
import { SelectField, SelectItem } from "@/components/ui/select";
import {
  authenticatedApiClient,
  pageLinks,
  type PageLinks,
} from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { EmbeddedTracks } from "./embedded-tracks";
import { UpgradeFilename, versionDetails } from "./monitor-maintenance";
import { editionLabels } from "./movie-editions";
import { defaultLimits, QualityFields, validLimits, UpgradeScore, validUpgradeScore } from "./quality-fields";
import { InstalledSource, sourceOptions, type Origin } from "./installed-source";
import "./library-matches.css";

type S = components["schemas"];
type Target = S["LibraryUpgradeChoice"]["target"];
const title = "Upgrade library videos";

type PickedVideo = S["LibraryMovie"];

const selectionLimit = 100;
const batchSize = 12;

function overlaps(a: PickedVideo, b: PickedVideo) {
  if (a.tmdb_id !== b.tmdb_id) return false;
  if (!a.episode || !b.episode) return !a.episode && !b.episode;
  return a.season === b.season && a.episode <= (b.episode_end ?? b.episode)
    && b.episode <= (a.episode_end ?? a.episode);
}

// Require a manual pick when two local copies cover the same title or episode.
function BulkPick({ rows, picked, change, busy, label }: {
  rows: PickedVideo[];
  picked: PickedVideo[];
  change: (picks: PickedVideo[]) => void;
  busy: boolean;
  label: string;
}) {
  const unique = rows.filter(row => !rows.some(other => row !== other && overlaps(row, other)));
  const available = unique.filter(row => !picked.some(p => overlaps(row, p)));
  const next = available.slice(0, selectionLimit - picked.length);
  return <div className="match-tabs">
    <Button variant="secondary" disabled={busy || !next.length}
      onClick={() => change([...picked, ...next])}>
      {label} ({next.length})
    </Button>
    {unique.length < rows.length && <small>Choose overlapping files or editions individually.</small>}
    {next.length < available.length && <small>Selection limited to the first {selectionLimit} videos.</small>}
  </div>;
}

function videoKey(row: PickedVideo) {
  return row.track_id ?? row.item_id;
}

function episodeLabel(row: PickedVideo) {
  if (!row.episode) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  return " S" + pad(row.season ?? 0) + "E" + pad(row.episode)
    + (row.episode_end ? "-E" + pad(row.episode_end) : "");
}

function SeriesVideos({ item, picked, change, busy }: {
  item: S["Item"];
  picked: PickedVideo[];
  change: (picks: PickedVideo[]) => void;
  busy: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [videos, setVideos] = useState<PickedVideo[]>();
  const [season, setSeason] = useState(0);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    if (!open) return;
    const ctrl = new AbortController();
    setFailed(false);
    setVideos(undefined);
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        const { data } = await api.GET("/api/v1/playback/titles/{key}", {
          params: { path: { key: item.id.replace(/^cask:library:/, "") } },
          signal: ctrl.signal,
          cache: "no-store",
        });
        if (!data) throw Error();
        if (ctrl.signal.aborted) return;
        const rows = data.tracks.flatMap((t) => t.episode ? [{
          item_id: item.id, tmdb_id: item.tmdbId!, track_id: t.id,
          season: t.season ?? 0, episode: t.episode, episode_end: t.episode_end,
        }] : []);
        setSeason(rows[0]?.season ?? 0);
        setVideos(rows);
      } catch {
        if (!ctrl.signal.aborted) setFailed(true);
      }
    })();
    return () => ctrl.abort();
  }, [open, item.id, item.tmdbId]);
  const seasons = Array.from(new Set(videos?.map((v) => v.season ?? 0)));
  const visible = videos?.filter(v => v.season === season) ?? [];
  const eligible = visible.filter(v => !v.episode_end || (season && v.episode_end - v.episode! < 8));
  const count = picked.filter((p) => p.item_id === item.id).length;
  return (
    <div className="match-origin">
      <Button variant="secondary" aria-expanded={open} disabled={busy || !item.tmdbId}
        onClick={() => setOpen(!open)}>
        {item.title} ({item.year}) {count > 0 && " / " + count + " selected"}
      </Button>
      {open && <>
        {failed ? <p role="alert">Could not read the episode list. Reopen the series to retry.</p>
          : !videos ? <p role="status">Loading episodes...</p>
          : videos.length === 0 ? <p>No numbered videos found.</p>
          : <>
            <SelectField aria-label={"Season of " + item.title} value={String(season)}
              disabled={busy} onValueChange={(value) => setSeason(Number(value))}>
              {seasons.map((n) => <SelectItem value={String(n)} key={n}>
                {n === 0 ? "Specials" : "Season " + n}
              </SelectItem>)}
            </SelectField>
            <BulkPick rows={eligible} picked={picked} change={change} busy={busy} label="Select season" />
            {visible.map((v) => {
              const checked = picked.some((p) => p.track_id === v.track_id);
              const unsupported = !eligible.includes(v);
              return <label key={v.track_id} className="monitor-check">
                <input type="checkbox" checked={checked}
                  disabled={busy || unsupported || (!checked && (picked.length >= selectionLimit || picked.some(p => overlaps(p, v))))}
                  onChange={() => change(checked ? picked.filter((p) => p.track_id !== v.track_id) : [...picked, v])} />
                {item.title}{episodeLabel(v)}{unsupported && " (unsupported range)"}
              </label>;
            })}
          </>}
      </>}
    </div>
  );
}

export function LibraryUpgrades() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button
        variant="secondary"
        aria-label={title}
        title={title}
        onClick={() => setOpen(true)}
      >
        <ArrowUpCircle size={17} /> Upgrade videos
      </Button>
      {open && <UpgradePanel close={() => setOpen(false)} />}
    </>
  );
}

function UpgradePanel({ close }: { close: () => void }) {
  const panel = useRef<HTMLDialogElement>(null);
  const [series, setSeries] = useState(false);
  const category = series ? "series" : "movies";
  const [query, setQuery] = useState("");
  const [page, setPage] = useState<string>();
  const [links, setLinks] = useState<PageLinks>({});
  const [items, setItems] = useState<S["Item"][]>();
  const [picked, setPicked] = useState<S["LibraryMovie"][]>([]);
  const [review, setReview] = useState<S["LibraryUpgradeCandidate"][]>();
  const [targets, setTargets] = useState<Record<string, Target | undefined>>(
    {},
  );
  const [settings, setSettings] = useState<S["MovieAutomationSettings"]>();
  const [source, setSource] = useState("");
  const [client, setClient] = useState("");
  const [bySource, setBySource] = useState(false);
  const [installed, setInstalled] = useState<Record<string, Origin | undefined>>({});
  const [limits, setLimits] = useState(() => defaultLimits());
  const [score, setScore] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const scores = useScoreBaselines(() => setConfirmed(false));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [added, setAdded] = useState(0);
  const [processed, setProcessed] = useState(0);
  const [between, setBetween] = useState(false);
  const batch = picked.slice(0, batchSize);
  const remaining = picked.length - batch.length;
  const movies = series ? [] : items?.flatMap(item => item.tmdbId ?
    (item.movie_editions?.length ? item.movie_editions : [""]).map(cut => ({
      item_id: item.id, tmdb_id: item.tmdbId!, movie_edition: cut || undefined,
    })) : []) ?? [];

  useEffect(() => {
    panel.current?.showModal();
  }, []);
  useEffect(() => {
    if (review || between) return;
    const controller = new AbortController();
    const signal = controller.signal;
    const timer = setTimeout(
      async () => {
        try {
          const api = await authenticatedApiClient(page);
          const { data, response } = await api.GET(
            "/api/v1/catalog/inventory",
            {
              params: {
                query: {
                  kind: series ? "series" : "movie",
                  match_state: "metadata",
                  query,
                  limit: 12,
                },
              },
              signal,
              cache: "no-store",
            },
          );
          if (signal.aborted) return;
          if (
            !data?.sources?.some(
              (s) => s.kind === "local" && s.status === "connected",
            )
          )
            throw Error();
          setItems(data.items ?? []);
          setLinks(pageLinks(response));
        } catch {
          if (!signal.aborted)
            setError(
              "Cannot read local videos. Refresh Library and try again.",
            );
        }
      },
      query ? 250 : 0,
    );
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [query, page, review, series, between]);

  function browse(q: string, link?: string) {
    setItems(undefined);
    setLinks({});
    setError("");
    setQuery(q);
    setPage(link);
  }

  async function inspect() {
    setError("");
    setBusy(true);
    try {
      const api = await authenticatedApiClient();
      const [{ data, error }, { data: setup }] = await Promise.all([
        api.POST("/api/v1/monitors/library-upgrades/review", {
          body: { targets: batch },
        }),
        api.GET("/api/v1/movie-automation", { cache: "no-store" }),
      ]);
      if (!data) {
        setError(error?.detail ?? "Could not inspect the selected videos.");
        return;
      }
      if (!setup?.endpoints_available || !setup.can_import) {
        setError("Check download connections and import folders in Settings.");
        return;
      }
      const first = setup.endpoints.sources?.find(s => s.binding === source)
        ?? setup.endpoints.sources?.[0];
      const compatible = setup.endpoints.clients?.filter(c => c.protocol === first?.protocol);
      setSource(first?.binding ?? "");
      setClient(compatible?.find(c => c.binding === client)?.binding ?? compatible?.[0]?.binding ?? "");
      setBetween(false);
      setSettings(setup);
      setTargets({});
      setInstalled({});
      setConfirmed(false);
      setReview(data.items);
    } catch {
      setError(
        "Could not inspect the selected videos. Check your connections.",
      );
    } finally {
      setBusy(false);
    }
  }

  const sources = settings?.endpoints.sources ?? [];
  const current = sources.find((s) => s.binding === source);
  const tiers = limits.quality_tiers ?? [];
  const choices: S["LibraryUpgradeChoice"][] = [];
  for (const row of review ?? []) {
    const { item_id, tmdb_id, movie_edition, file, problem } = row;
    const origin = installed[videoKey(row)];
    const target = bySource
      ? file && sourceOptions(file, limits).some(o => o.origin === origin) ? "source_order" : undefined
      : targets[videoKey(row)];
    if (target && file && !problem)
      choices.push({
        item_id,
        tmdb_id,
        movie_edition,
        season: row.season, episode: row.episode, episode_end: row.episode_end, track_id: row.track_id,
        target,
        baseline: target === "score" ? scores.baseline(file, limits, Number(score)) : undefined,
        installed_source: bySource ? origin : undefined,
        upgrade_score: target === "recover" ? undefined : Number(score) || undefined,
        version_id: file.id,
        replacement_stem: file.replacement_stem,
      });
  }
  const recovering = choices.some(c => c.target === "recover");
  const upgrading = choices.some(c => c.target !== "recover");
  const clients = (settings?.endpoints.clients ?? []).filter(
    (c) => current && c.protocol === current.protocol &&
      (!recovering || settings?.endpoints.deluge_queues?.some(q => q.binding === c.binding)),
  );
  const ready =
    confirmed &&
    choices.length > 0 && choices.every(c => c.target !== "score" || c.baseline) &&
    clients.some((c) => c.binding === client) &&
    (!upgrading || validUpgradeScore(limits, Number(score))) &&
    validLimits(limits);
  function advance(count: number) {
    setAdded(added + count);
    setProcessed(processed + batch.length);
    setPicked(picked.slice(batch.length));
    setConfirmed(false);
    setTargets({});
    setError("");
    setBetween(true);
    setReview(undefined);
  }

  async function save() {
    if (!ready || busy) return;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = await api.PUT(
        "/api/v1/monitors/library-upgrades",
        {
          body: {
            targets: choices,
            confirm: confirmed,
            rule: {
              ...limits,
              copy_to_library: true,
              source_binding: source,
              client_binding: client,
            },
          },
        },
      );
      if (!data) {
        setError(
          error?.detail ?? "Review these files again before starting upgrades.",
        );
        return;
      }
      advance(data.count);
    } catch {
      setError("Could not confirm the change. Check Wanted before retrying.");
    } finally {
      setBusy(false);
      setConfirmed(false);
    }
  }

  return (
    <Panel
      ref={panel}
      aria-labelledby="library-upgrade-title"
      className="title-dialog monitor-dialog match-panel"
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) close();
      }}
    >
      <div className="dialog-top">
        <h2 id="library-upgrade-title">{title}</h2>
        <Button
          aria-label="Close"
          variant="ghost"
          size="icon"
          disabled={busy}
          onClick={close}
        >
          <X size={16} />
        </Button>
      </div>
      <div
        className="panel-body"
        key={between ? "done" : review ? "review" : "pick"}
      >
        {between ? (
          <>
            <p role="status">
              Monitoring {added} {added === 1 ? "video" : "videos"} in Wanted.
              {" "}{processed - added} skipped.{" "}
              <a href="#wanted" onClick={close}>Open Wanted</a>
            </p>
            {picked.length > 0 && <>
              <p>{picked.length} remaining. Closing this window clears the remaining selection.</p>
              <div className="match-tabs">
                <Button disabled={busy} onClick={inspect}>Inspect next ({batch.length})</Button>
                <Button disabled={busy} variant="secondary" onClick={() => {
                  setError(""); setItems(undefined); setBetween(false);
                }}>Edit remaining selection</Button>
              </div>
            </>}
          </>
        ) : !review ? (
          <>
            <p>
              Choose up to {selectionLimit} matched movies or episode files across pages.
              Inspect and approve up to {batchSize} at a time. Inspection starts no downloads.
            </p>
            <div className="match-tabs">
              <Button variant={series ? "secondary" : "default"} aria-pressed={!series} disabled={busy}
                onClick={() => { if (series) { setSeries(false); browse(""); } }}>Movies</Button>
              <Button variant={series ? "default" : "secondary"} aria-pressed={series} disabled={busy}
                onClick={() => { if (!series) { setSeries(true); browse(""); } }}>Episodes</Button>
              {!!picked.length && <Button variant="ghost" disabled={busy}
                onClick={() => setPicked([])}>Clear selection ({picked.length})</Button>}
            </div>
            <Input
              type="search"
              aria-label={"Search local " + category}
              placeholder={"Search local " + category}
              maxLength={200}
              value={query}
              disabled={busy}
              onChange={(e) => browse(e.target.value)}
            />
            {!items && !error && <p role="status">Loading {category}...</p>}
            {items?.length === 0 && <p>No matched {category} found.</p>}
            {movies.length > 0 && <BulkPick rows={movies} picked={picked} change={setPicked} busy={busy} label="Select movie page" />}
            {items?.map((item) => series ? (
              <SeriesVideos key={item.id} item={item} picked={picked} change={setPicked} busy={busy} />
            ) :
              (item.movie_editions?.length ? item.movie_editions : [""]).map(
                (cut) => {
                  const choice = {
                    item_id: item.id,
                    tmdb_id: item.tmdbId!,
                    movie_edition: cut || undefined,
                  };
                  const selected = picked.find(
                    (p) => !p.episode && p.tmdb_id === item.tmdbId,
                  );
                  const checked =
                    selected?.item_id === item.id &&
                    selected.movie_edition === choice.movie_edition;
                  return (
                    <label key={item.id + cut} className="monitor-check">
                      <input
                        type="checkbox"
                        checked={checked}
                        disabled={
                          busy ||
                          !item.tmdbId ||
                          (!checked && (picked.length >= selectionLimit || !!selected))
                        }
                        onChange={() =>
                          setPicked(
                            checked
                              ? picked.filter((p) => p !== selected)
                              : [...picked, choice],
                          )
                        }
                      />
                      {item.title} ({item.year}) {cut && editionLabels([cut])}
                    </label>
                  );
                },
              ),
            )}
            <div className="match-tabs">
              {links.prev && (
                <Button
                  variant="secondary"
                  disabled={busy}
                  onClick={() => browse(query, links.prev)}
                >
                  Previous
                </Button>
              )}
              {links.next && (
                <Button
                  variant="secondary"
                  disabled={busy}
                  onClick={() => browse(query, links.next)}
                >
                  Next
                </Button>
              )}
              <Button disabled={busy || !picked.length} onClick={inspect}>
                {busy
                  ? "Inspecting..."
                  : (remaining ? "Inspect first " : "Inspect selected ") + "(" + batch.length + ")"}
              </Button>
            </div>
          </>
        ) : (
          <>
            <label className="monitor-check">
              <input type="checkbox" checked={bySource} disabled={busy} onChange={e => {
                setBySource(e.target.checked);
                setTargets({});
                setInstalled({});
                setConfirmed(false);
                setLimits({...limits, quality_tiers: undefined, quality_cutoff: undefined});
              }} />
              Use source groups for upgrades
            </label>
            {bySource ? <>
              <p>Set the source order under Release filters and profiles. Confirm the current source of each file you want to upgrade. Cask verifies resolution from the video. Source labels come from filenames or your review.</p>
            </> : <p>Choose a higher resolution, a better score at the current resolution or recovery for each video. Skipped files stay unchanged.</p>}
            {remaining > 0 && <p>{remaining} more selected for later review.</p>}
            {!bySource && review.length > 1 && <div className="match-tabs">
              <SelectField aria-label="Set targets for this batch" value="" disabled={busy}
                onValueChange={value => {
                  if (!value) return;
                  const next: Record<string, Target> = {};
                  for (const row of review) {
                    if (!row.file || row.problem || value === "skip") continue;
                    if (value === "recover") {
                      next[videoKey(row)] = value;
                    } else if (row.file.quality === "720p") next[videoKey(row)] = value as Target;
                    else if (row.file.quality === "1080p" && value !== "1080p") next[videoKey(row)] = "2160p";
                  }
                  setTargets(next);
                  setConfirmed(false);
                }}>
                <SelectItem value="">Set targets for this batch</SelectItem>
                <SelectItem value="1080p">1080p for all 720p videos</SelectItem>
                <SelectItem value="2160p">2160p for all eligible videos</SelectItem>
                <SelectItem value="2160p_via_1080p">2160p, accept 1080p while waiting</SelectItem>
                <SelectItem value="recover">Watch eligible files for loss</SelectItem>
                <SelectItem value="skip">Skip all</SelectItem>
              </SelectField>
              <small>Recovery keeps the current resolution. Manually matched titles must stay linked in Library.</small>
            </div>}
            {review.map((row) => (
              <div key={videoKey(row)} className="match-origin">
                <strong>
                  {row.title}{episodeLabel(row)} ({row.year}){" "}
                  {row.movie_edition && editionLabels([row.movie_edition])}
                </strong>
                {row.file && (
                  <>
                    <span>{versionDetails(row.file)}</span>
                    <UpgradeFilename file={row.file} recovery={!bySource && targets[videoKey(row)] === "recover"} />
                    <EmbeddedTracks file={row.file} />
                  </>
                )}
                {row.problem ? (
                  <span>{row.problem}</span>
                ) : (
                  row.file && (bySource ? (
                    <InstalledSource file={row.file} limits={limits} busy={busy}
                      name={row.title + episodeLabel(row)} value={installed[videoKey(row)]}
                      change={v => {
                        setInstalled({...installed, [videoKey(row)]: v});
                        setConfirmed(false);
                      }} />
                  ) : (
                    <SelectField
                      aria-label={"Upgrade target for " + row.title + episodeLabel(row)}
                      disabled={busy}
                      value={targets[videoKey(row)] ?? "skip"}
                      onValueChange={(v) => {
                        setConfirmed(false);
                        setTargets({
                          ...targets,
                          [videoKey(row)]:
                            v === "skip" ? undefined : (v as Target),
                        });
                      }}
                    >
                      <SelectItem value="skip">Skip</SelectItem>
                      {row.file.quality === "720p" && (
                        <SelectItem value="1080p">1080p</SelectItem>
                      )}
                      {row.file.quality !== "2160p" && <SelectItem value="2160p">2160p</SelectItem>}
                      <SelectItem value="score">Better score at {row.file.quality}</SelectItem>
                      <SelectItem value="recover">Recover if missing ({row.file.quality})</SelectItem>
                    {row.file.quality === "720p" && (
                      <SelectItem value="2160p_via_1080p">2160p, accept 1080p while waiting</SelectItem>
                    )}
                    </SelectField>
                  ))
                )}
                {row.file && !row.problem && !bySource && targets[videoKey(row)] === "score" &&
                  scores.fields(row.file, limits, Number(score), busy)}
              </div>
            ))}
            {(bySource || choices.length > 0) && (
              <fieldset
                disabled={busy}
                className="match-origin"
                onChange={() => setConfirmed(false)}
              >
                <legend>{recovering ? "Download settings" : "Upgrade settings"}</legend>
                {recovering && <p>Choose a torrent source and writable Deluge client. Enable automatic searches separately in Wanted under File check schedule. A manual file check only reports missing videos.</p>}
                <SelectField
                  aria-label="Upgrade source"
                  value={source}
                  onValueChange={(v) => {
                    setConfirmed(false);
                    setSource(v);
                    const protocol = sources.find(
                      (s) => s.binding === v,
                    )?.protocol;
                    setClient(
                      settings?.endpoints.clients?.find(
                        (c) => c.protocol === protocol && (!recovering || settings.endpoints.deluge_queues?.some(q => q.binding === c.binding)),
                      )?.binding ?? "",
                    );
                  }}
                >
                  {sources.map((s) => (
                    <SelectItem key={s.binding} value={s.binding}>
                      {s.name}
                    </SelectItem>
                  ))}
                </SelectField>
                <SelectField
                  aria-label="Upgrade client"
                  value={client}
                  onValueChange={(v) => {
                    setConfirmed(false);
                    setClient(v);
                  }}
                >
                  {clients.map((c) => (
                    <SelectItem key={c.binding} value={c.binding}>
                      {c.name}
                    </SelectItem>
                  ))}
                </SelectField>
                {!clients.length && (
                  <p>
                    Configure a compatible source and download client in
                    Settings.
                  </p>
                )}
                <details key={String(bySource)} open={bySource || undefined}>
                  <summary>Release filters and profiles</summary>
                  <QualityFields
                    value={limits}
                    change={(v) => {
                      setConfirmed(false);
                      if (bySource && (v.quality_cutoff !== limits.quality_cutoff || v.quality_tiers?.join("|") !== tiers.join("|"))) setInstalled({});
                      setLimits(v);
                    }}
                    perFileResolution allowSourceOrder={bySource}
                    series={series}
                    usenet={current?.protocol === "usenet"}
                  />
                </details>
                {upgrading && <UpgradeScore required={choices.some(c => c.target === "score")} limits={limits} value={score} disabled={busy}
                  change={(value) => { setConfirmed(false); setScore(value); }} />}
                {!validLimits(limits) && <p>Check your release filters.</p>}
              </fieldset>
            )}
            {choices.length > 0 && (
              <label className="monitor-check">
                <input
                  type="checkbox"
                  disabled={busy}
                  checked={confirmed}
                  onChange={(e) => setConfirmed(e.target.checked)}
                />
                {upgrading && "Allow Cask to download upgrades and replace files selected for upgrades automatically. Keep originals for rollback in Wanted. "}
                {recovering && "Watch recovery selections for loss. Allow same-resolution downloads only when missing and recovery is enabled."}
              </label>
            )}
            <div className="match-tabs">
              <Button
                variant="secondary"
                disabled={busy}
                onClick={() => {
                  setReview(undefined);
                  setError("");
                  setItems(undefined);
                }}
              >
                Change selection
              </Button>
              {!!remaining && !choices.length && <Button variant="secondary" disabled={busy}
                onClick={() => advance(0)}>Skip this batch</Button>}
              <Button disabled={busy || !ready} onClick={save}>
                {recovering ? "Start monitoring" : "Start upgrades"} ({choices.length})
              </Button>
            </div>
          </>
        )}
        {error && <p role="alert">{error}</p>}
      </div>
    </Panel>
  );
}
