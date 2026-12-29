"use client";
import { useEffect, useMemo, useRef, useState } from "react";
import { Captions, ExternalLink, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Panel } from "@/components/ui/panel";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { matches } from "./subtitle-coverage";
import { SubtitlePanel } from "./subtitle-manager";
import { SharedSubtitleProfiles } from "./shared-subtitle-profiles";
import { SubtitleAutomation } from "./subtitle-automation";
import { ScheduleSubtitle, SubtitleSchedules } from "./subtitle-jobs";
import { Profiles, ruleName, type Rule } from "./subtitle-profiles";
import { episodeCode } from "./episode-code";

type Video = components["schemas"]["SubtitleVideo"];
type Track = components["schemas"]["PlaybackSubtitle"];
type Row = { video: Video; tracks: Track[] | null; incomplete?: boolean };
const unavailableScan = (row: Row) => !row.tracks || !!row.incomplete;
type Candidate = components["schemas"]["SubtitleCandidate"];

type SearchVideo = Pick<Video, "title" | "track" | "year">;
function label(v: SearchVideo) {
  return [
    v.title,
    v.year,
    episodeCode(v.track),
    v.track.container.toUpperCase(),
    Math.max(1, Math.round(v.track.bytes / 1048576)) + " MB",
  ]
    .filter(Boolean)
    .join(" · ");
}

type Picked = { video: SearchVideo; candidate: Candidate; rule: Rule };
function Provider({
  video,
  rule,
  review,
}: {
  video: SearchVideo;
  rule: Rule;
  review: (picked: Picked) => void;
}) {
  const id = video.track.id;
  const [enabled, enable] = useState(false);
  const [scope, setScope] = useState<string>();
  const [results, setResults] = useState<Candidate[]>();
  const [busy, setBusy] = useState(false);
  const [error, fail] = useState(false);
  const active = useRef<AbortController | null>(null);
  useEffect(() => () => active.current?.abort(), []);
  async function search() {
    const ctrl = new AbortController();
    active.current = ctrl;
    setBusy(true);
    setResults(undefined);
    setScope(undefined);
    fail(false);
    try {
      const api = await authenticatedApiClient();
      const { data } = await api.GET(
        "/api/v1/playback/files/{id}/subtitle-search",
        {
          params: { path: { id }, query: rule },
          cache: "no-store",
          signal: ctrl.signal,
        },
      );
      if (!data) throw Error();
      enable(!!data.downloads_enabled);
      setScope(data.schedule_key);
      setResults(data.results);
    } catch {
      if (!ctrl.signal.aborted) fail(true);
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="sq-provider">
      <Button variant="secondary" disabled={busy} onClick={search}>
        {busy ? "Searching…" : "Search OpenSubtitles"}
      </Button>
      <small>
        {ruleName(rule)} · Sends TMDB ID, episode and subtitle filters only.
      </small>
      {error && (
        <p role="alert">
          Search unavailable. Check the API key or retry later.
        </p>
      )}
      {results?.length === 0 && <p>No matching releases found.</p>}
      {enabled && scope && <ScheduleSubtitle key={scope} title={label(video)}
        plan={{video:id, language:rule.language, kind:rule.kind, schedule_key:scope}} />}
      {results?.map((r, i) => (
        <div key={i}>
          <a href={r.url} target="_blank" rel="noopener noreferrer">
            {r.release} <ExternalLink size={13} />
            <small>
              {r.match_reasons?.length ? r.match_reasons.join(" · ") : "No comparable release labels"}
            </small>
            <small>
              {r.downloads.toLocaleString()} downloads
              {r.accessible ? " · SDH" : ""}
              {r.forced ? " · Forced" : ""}
            </small>
          </a>
          {enabled &&
            (r.selection ? (
              <Button
                variant="secondary"
                onClick={() => review({ video, candidate: r, rule })}
              >
                Review download
              </Button>
            ) : (
              <small>Use the provider site for this release.</small>
            ))}
        </div>
      ))}
    </div>
  );
}

function Download({
  picked,
  close,
  done,
}: {
  picked: Picked;
  close: () => void;
  done: (track: Track) => void;
}) {
  const { video, candidate, rule } = picked;
  const ref = useRef<HTMLDialogElement>(null);
  const [busy, setBusy] = useState(false);
  const [problem, fail] = useState("");
  useEffect(() => {
    ref.current?.showModal();
  }, []);
  async function submit() {
    if (!candidate.selection || busy) return;
    setBusy(true);
    fail("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = await api.POST(
        "/api/v1/playback/files/{id}/subtitle-download",
        {
          params: { path: { id: video.track.id } },
          body: { ...rule, selection: candidate.selection },
        },
      );
      if (data) {
        done(data);
        return;
      }
      fail(
        error?.detail ??
          "Download unavailable. Check your configuration and quota.",
      );
    } catch {
      fail("Could not confirm the import. Rescan before using more quota.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Panel
      ref={ref}
      className="title-dialog monitor-dialog maintenance-dialog subtitle-manager"
      aria-label="Review subtitle download"
      onCancel={(e) => {
        e.preventDefault();
        e.stopPropagation();
        if (!busy) close();
      }}
    >
      <div className="dialog-top">
        <h2>Review download</h2>
      </div>
      <div className="panel-body">
        <p>{label(video)}</p>
        <strong>{candidate.release}</strong>
        {!!candidate.match_reasons?.length && <p>{candidate.match_reasons.join(" · ")}</p>}
        <p>
          {ruleName(rule)}
          {candidate.accessible && rule.kind === "full" ? " · SDH" : ""}
        </p>
        <p>
          This uses OpenSubtitles download quota, even if the file fails
          validation. Check the release and timing for your copy.
        </p>
        <p>
          The imported track is shared with everyone who can play this video.
          Existing tracks stay in place.
        </p>
        {problem && <p role="alert">{problem}</p>}
      </div>
      <div className="panel-foot">
        <div className="actions">
          <Button variant="secondary" disabled={busy} onClick={close}>
            Cancel
          </Button>
          <Button disabled={busy} onClick={() => void submit()}>
            {busy ? "Downloading…" : "Download and import"}
          </Button>
        </div>
      </div>
    </Panel>
  );
}

export function RequestedSubtitleSearch({ title, track, rule, imported }: {
  title: string;
  track: Video["track"];
  rule: Rule;
  imported: (subtitle: Track) => void;
}) {
  const [picked, pick] = useState<Picked>();
  return (
    <>
      <Provider video={{title, track}} rule={rule} review={pick} />
      {picked && <Download picked={picked} close={() => pick(undefined)}
        done={subtitle => { pick(undefined); imported(subtitle); }} />}
    </>
  );
}

export function SubtitleQueue({ subject }: { subject: string }) {
  const [open, show] = useState(false);
  return (
    <>
      <Button variant="secondary" onClick={() => show(true)}>
        <Captions size={16} />
        Subtitle queue
      </Button>
      {open && <Queue subject={subject} close={() => show(false)} />}
    </>
  );
}

async function inspect(video: Video, signal: AbortSignal): Promise<Row> {
  try {
    const api = await authenticatedApiClient();
    const { data, response } = await api.GET(
      "/api/v1/playback/files/{id}/format",
      {
        params: { path: { id: video.track.id } },
        cache: "no-store",
        signal: AbortSignal.any([signal, AbortSignal.timeout(15000)]),
      },
    );
    if (response.status === 401 || response.status === 403)
      throw new DOMException("Session expired", "SecurityError");
    if (data) return { video, tracks: data.subtitles ?? [], incomplete: data.subtitle_scan_incomplete };
  } catch (e) {
    if (
      signal.aborted ||
      (e instanceof DOMException && e.name === "SecurityError")
    )
      throw e;
  }
  return { video, tracks: null };
}

type BatchItem = { planned: boolean; video: Video; rule: Rule; candidate?: Candidate; status: string; selected: boolean };

function BatchSearch({ initial, close, update }: {
  initial: BatchItem[];
  close: () => void;
  update: (row: Row) => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const stop = useRef(false);
  const [items, setItems] = useState(initial);
  const planned = items.filter(item => item.planned).length;
  const requirements = Array.from(new Map(initial.map(item =>
    [item.rule.language + "/" + item.rule.kind, item.rule] as const
  )).values());
  const [phase, setPhase] = useState<"ready" | "searching" | "review" | "importing" | "done">("ready");
  const [problem, fail] = useState("");
  const busy = phase === "searching" || phase === "importing";
  const selected = items.filter((item) => item.selected).length;
  useEffect(() => {
    ref.current?.showModal();
    return () => { stop.current = true; };
  }, []);
  function patch(index: number, changes: Partial<BatchItem>) {
    setItems((all) => all.map((item, i) => i === index ? { ...item, ...changes } : item));
  }
  async function run(download: boolean) {
    if (busy || planned === 0 || planned > 10) return;
    stop.current = false;
    fail("");
    setPhase(download ? "importing" : "searching");
    try {
      for (const [i, { video, rule, candidate, selected }] of items.entries()) {
        if (stop.current || !items[i].planned || (download && !selected)) continue;
        const id = video.track.id;
        const api = await authenticatedApiClient();
        if (stop.current) break;
        if (!download) {
          patch(i, { status: "Searching…" });
          const { data } = await api.GET("/api/v1/playback/files/{id}/subtitle-search", {
            params: { path: { id }, query: rule }, cache: "no-store",
            signal: AbortSignal.timeout(15000),
          });
          if (!data) throw Error();
          if (!data.downloads_enabled) {
            fail("Enable OpenSubtitles downloads on Catalog before importing.");
            patch(i, { status: "Downloads disabled" });
            break;
          }
          const exact = data.results.filter((r) => r.match_score === 100);
          const match = exact.length === 1 && exact[0].selection ? exact[0] : undefined;
          patch(i, {
            candidate: match, selected: !!match,
            status: match ? "Same release name" : exact.length ? "Needs individual review" : "No exact match",
          });
          continue;
        }
        if (!candidate?.selection) continue;
        patch(i, { status: "Checking existing tracks…" });
        const fresh = await inspect(video, AbortSignal.timeout(16000));
        if (stop.current) break;
        if (!fresh.tracks) {
          patch(i, { status: "Video unavailable" });
          continue;
        }
        if (fresh.tracks.some((t) => matches(t, rule.language, rule.kind))) {
          update(fresh);
          patch(i, { status: "Already covered" });
          continue;
        }
        if (fresh.incomplete) {
          update(fresh);
          patch(i, { status: "Could not verify missing tracks" });
          continue;
        }
        patch(i, { status: "Importing…" });
        const { data, error } = await api.POST("/api/v1/playback/files/{id}/subtitle-download", {
          params: { path: { id } }, body: { ...rule, selection: candidate.selection },
          signal: AbortSignal.timeout(30000),
        });
        if (!data) {
          patch(i, { status: "Check before retrying" });
          fail(error?.detail ?? "Import stopped. Check your provider quota before retrying.");
          break;
        }
        update({ video, tracks: [...fresh.tracks, data] });
        patch(i, { status: "Imported" });
      }
    } catch {
      fail("Stopped after a connection problem. Rescan before retrying.");
    } finally {
      setItems((all) => all.map((item) => ({
        ...item,
        status: item.status.endsWith("…") ? "Result unknown" :
          download && item.candidate && item.status === "Same release name" ? "Skipped" : item.status,
      })));
      setPhase(download ? "done" : "review");
    }
  }
  return (
    <Panel ref={ref} className="title-dialog monitor-dialog maintenance-dialog sq"
      aria-label="Batch subtitle search"
      onCancel={(e) => { e.preventDefault(); e.stopPropagation(); if (!busy) close(); }}>
      <div className="dialog-top"><h2>Batch subtitle search</h2></div>
      <div className="panel-body">
        {phase === "ready" && <>
          <p>Choose up to ten searches. Each sends the TMDB ID, episode numbers and subtitle filters to OpenSubtitles. The first missing requirement per video is selected by default.</p>
          {requirements.length > 1 && (
            <div className="actions">
              {requirements.map(rule => (
                <Button variant="secondary" key={rule.language + rule.kind} onClick={() => setItems(items.map(item => ({
                  ...item, planned: item.rule.language === rule.language && item.rule.kind === rule.kind,
                })))}>
                  Only {ruleName(rule)}
                </Button>
              ))}
              {items.length <= 10 && <Button variant="secondary" onClick={() => setItems(items.map(item => ({...item, planned:true})))}>Select all</Button>}
            </div>
          )}
          <Button variant="ghost" onClick={() => setItems(items.map(item => ({...item, planned:false})))}>Clear selection</Button>
        </>}
        {phase === "review" && <p>Only unique release-name matches are selected. Check timing after import. Each download uses provider quota and adds a shared track.</p>}
        <ul>
          {items.map((item, i) => phase !== "ready" && !item.planned ? null : (
            <li key={item.video.track.id + "/" + item.rule.language + "/" + item.rule.kind}>
              <div>
                <strong>{label(item.video)}</strong>
                {phase === "ready" ? (
                  <label className="check-label">
                    <input type="checkbox" checked={item.planned} disabled={!item.planned && planned >= 10}
                      aria-label={label(item.video) + " · " + ruleName(item.rule)}
                      onChange={e => patch(i, { planned: e.target.checked })} />
                    {ruleName(item.rule)}
                  </label>
                ) : <small>{ruleName(item.rule)} · {item.status}</small>}
                {item.candidate && (phase === "review" ? (
                  <label className="check-label">
                    <input type="checkbox" checked={item.selected}
                      onChange={(e) => patch(i, { selected: e.target.checked })} />
                    {item.candidate.release}{item.candidate.accessible ? " · SDH" : ""}
                  </label>
                ) : <small>{item.candidate.release}</small>)}
              </div>
            </li>
          ))}
        </ul>
        {problem && <p role="alert">{problem}</p>}
      </div>
      <div className="panel-foot">
        <div className="actions">
          {busy ? (
            <Button variant="secondary" onClick={() => { stop.current = true; }}>Stop after current</Button>
          ) : (
            <>
              <Button variant="secondary" onClick={close}>Close batch</Button>
              {phase === "ready" && <Button disabled={!planned || planned > 10} onClick={() => void run(false)}>Search ({planned})</Button>}
              {phase === "review" && <Button disabled={!selected || !!problem} onClick={() => void run(true)}>Import ({selected})</Button>}
            </>
          )}
        </div>
      </div>
    </Panel>
  );
}

function Queue({ subject, close }: { subject: string; close: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const active = useRef<AbortController | null>(null);
  const [rules, change] = useState<Rule[]>([{ language: "en", kind: "full" }]);
  const [rows, setRows] = useState<Row[]>([]);
  const [total, setTotal] = useState<number>();
  const [configured, configure] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, fail] = useState("");
  const [editing, edit] = useState<Row>();
  const [batch, setBatch] = useState<BatchItem[]>();
  const [picked, pick] = useState<Picked>();
  const [notice, notify] = useState("");
  const [filter, filterBy] = useState("");
  const [page, move] = useState(0);
  const [failed, showFailed] = useState(false);
  useEffect(() => {
    ref.current?.showModal();
    return () => active.current?.abort();
  }, []);
  async function scan(mode: "start" | "resume" | "retry") {
    if (active.current) return;
    const ctrl = new AbortController();
    active.current = ctrl;
    const signal = ctrl.signal;
    setBusy(true);
    fail("");
    notify("");
    move(0);
    const output = mode === "start" ? [] : [...rows];
    if (mode === "start") {
      setRows([]);
      setTotal(undefined);
      showFailed(false);
    }
    const seen = new Set(output.map((r) => r.video.track.id));
    try {
      if (mode === "retry") {
        for (const [i, row] of output.entries()) {
          if (!unavailableScan(row)) continue;
          const next = await inspect(row.video, signal);
          signal.throwIfAborted();
          output[i] = next;
          if (i % 10 === 0) setRows([...output]);
        }
      } else {
        let count = mode === "resume" ? total : undefined;
        while (count === undefined || output.length < count) {
          signal.throwIfAborted();
          const api = await authenticatedApiClient();
          const { data } = await api.GET(
            "/api/v1/playback/subtitle-inventory",
            {
              params: { query: { offset: output.length } },
              cache: "no-store",
              signal,
            },
          );
          if (!data) throw Error();
          if (
            (count !== undefined && count !== data.total) ||
            (!data.videos.length && data.total > output.length)
          )
            throw new Error("changed");
          count = data.total;
          setTotal(count);
          configure(data.configured);
          for (const video of data.videos) {
            signal.throwIfAborted();
            if (seen.has(video.track.id)) throw new Error("changed");
            const row = await inspect(video, signal);
            signal.throwIfAborted();
            seen.add(video.track.id);
            output.push(row);
            if (
              output.length < 10 ||
              output.length % Math.max(10, Math.ceil(output.length / 100)) === 0
            )
              setRows([...output]);
          }
        }
      }
    } catch (e) {
      if (!signal.aborted)
        fail(
          e instanceof Error && e.message === "changed"
            ? "The library changed. Start a new scan."
            : "Library unavailable. Check your connection and access, then retry.",
        );
    } finally {
      active.current = null;
      setRows(output);
      setBusy(false);
    }
  }
  const issues = useMemo(
    () =>
      rows
        .map((row) => ({
          row,
          missing: rules.filter(
            (r) => !row.tracks?.some((t) => matches(t, r.language, r.kind)),
          ),
        }))
        .filter((x) => x.missing.length),
    [rows, rules],
  );
  const unavailable = issues.filter((x) => unavailableScan(x.row)).length;
  const visible = issues.filter(
    ({ row }) =>
      failed === unavailableScan(row) &&
      row.video.title.toLowerCase().includes(filter.trim().toLowerCase()),
  );
  const index = Math.min(page, Math.max(0, Math.ceil(visible.length / 10) - 1));
  const targets = visible.slice(index * 10, index * 10 + 10)
    .filter(({ row }) => !unavailableScan(row) && row.video.searchable)
    .flatMap(({ row, missing }) => missing
      .filter((rule, i) => missing.findIndex(r => r.language === rule.language && r.kind === rule.kind) === i)
      .map((rule, i) => ({
        video: row.video, rule, planned: i === 0, status: "Not searched", selected: false,
      })));
  const complete = total !== undefined && rows.length === total && !error;
  return (
    <Panel
      ref={ref}
      className="title-dialog monitor-dialog maintenance-dialog subtitle-manager sq"
      aria-label="Subtitle queue"
      onCancel={(e) => {
        e.preventDefault();
        e.stopPropagation();
        close();
      }}
    >
      <div className="dialog-top">
        <h2>Subtitle queue</h2>
        <Button
          size="icon"
          variant="ghost"
          aria-label="Close subtitle queue"
          onClick={close}
        >
          <X size={18} />
        </Button>
      </div>
      <div className="panel-body">
        <p>
          Check local movies and episodes for every selected track. Closing this
          window stops the scan.
        </p>
        <SubtitleSchedules />
        <Profiles
          subject={subject}
          rules={rules}
          change={(next) => {
            change(next);
            move(0);
          }}
        />
        <SharedSubtitleProfiles
          rules={rules}
          change={(next) => {
            change(next);
            move(0);
          }}
        />
        <SubtitleAutomation rules={rules} />
        {total !== undefined && (
          <>
            {notice && <p role="status">{notice}</p>}
            <div className="sq-summary">
              <small role="status">
                {rows.length} of {total} checked · {rows.length - issues.length}{" "}
                covered
              </small>
              <progress value={rows.length} max={total || 1} />
              <div className="sq-tools">
                <Button
                  variant="ghost"
                  aria-pressed={!failed}
                  onClick={() => {
                    showFailed(false);
                    move(0);
                  }}
                >
                  Missing ({issues.length - unavailable})
                </Button>
                <Button
                  variant="ghost"
                  aria-pressed={failed}
                  onClick={() => {
                    showFailed(true);
                    move(0);
                  }}
                >
                  Unavailable ({unavailable})
                </Button>
              </div>
            </div>
            {issues.length > 0 && (
              <Input
                aria-label="Filter subtitle queue"
                placeholder="Filter by title"
                value={filter}
                onChange={(e) => {
                  filterBy(e.target.value);
                  move(0);
                }}
              />
            )}
            {complete && configured && !busy && targets.length > 0 && (
              <Button variant="secondary" onClick={() => setBatch(targets)}>
                Find exact matches ({targets.filter(item => item.planned).length})
              </Button>
            )}
            {failed && unavailable > 0 && (
              <Button
                variant="secondary"
                disabled={busy}
                onClick={() => scan("retry")}
              >
                Retry unavailable
              </Button>
            )}
            {complete && !busy && !visible.length && (
              <p>
                {total === 0
                  ? "No local videos found."
                  : filter
                    ? "No matching titles."
                    : failed
                      ? "All files were readable."
                      : unavailable
                        ? "No missing tracks on readable files."
                        : "Every video has the requested tracks."}
              </p>
            )}
            <ul>
              {visible
                .slice(index * 10, index * 10 + 10)
                .map(({ row, missing }) => (
                  <li key={row.video.track.id}>
                    <div>
                      {label(row.video)}
                      {row.incomplete ? <small>Incomplete subtitle scan. Could not verify {missing.map(ruleName).join(", ")}.</small> : row.tracks ? (
                        <>
                          <small>{missing.map(ruleName).join(" • ")}</small>
                          <div className="sq-tools">
                            <Button
                              variant="secondary"
                              onClick={() => {
                                active.current?.abort();
                                edit(row);
                              }}
                            >
                              Manage
                            </Button>
                            <details>
                              <summary>Find subtitles</summary>
                              {!configured ? (
                                <small>
                                  Set CASK_OPENSUBTITLES_API_KEY on Catalog to
                                  enable search.
                                </small>
                              ) : !row.video.searchable ? (
                                <small>
                                  Search requires a matched movie or a single
                                  matched episode.
                                </small>
                              ) : (
                                missing.map((rule) => (
                                  <Provider
                                    key={rule.language + rule.kind}
                                    video={row.video}
                                    review={(selection) => {
                                      active.current?.abort();
                                      notify("");
                                      pick(selection);
                                    }}
                                    rule={rule}
                                  />
                                ))
                              )}
                            </details>
                          </div>
                        </>
                      ) : (
                        <small>Couldn’t read this video.</small>
                      )}
                    </div>
                  </li>
                ))}
            </ul>
            {visible.length > 10 && (
              <div className="sq-tools">
                <Button
                  variant="secondary"
                  disabled={!index}
                  onClick={() => move(index - 1)}
                >
                  Previous
                </Button>
                <small>
                  Page {index + 1} of {Math.ceil(visible.length / 10)}
                </small>
                <Button
                  variant="secondary"
                  disabled={(index + 1) * 10 >= visible.length}
                  onClick={() => move(index + 1)}
                >
                  Next
                </Button>
              </div>
            )}
          </>
        )}
      </div>
      <div className="panel-foot">
        {error && <p role="alert">{error}</p>}
        <div className="actions">
          {busy ? (
            <Button variant="secondary" onClick={() => active.current?.abort()}>
              Pause
            </Button>
          ) : (
            <>
              {total !== undefined && !complete && !error && (
                <Button variant="secondary" onClick={() => scan("resume")}>
                  Resume
                </Button>
              )}
              <Button onClick={() => scan("start")}>
                {total === undefined ? "Scan library" : "Rescan"}
              </Button>
            </>
          )}
        </div>
      </div>
      {batch && (
        <BatchSearch initial={batch} close={() => setBatch(undefined)}
          update={(fresh) => setRows((all) => all.map((r) =>
            r.video.track.id === fresh.video.track.id ? fresh : r
          ))}
        />
      )}
      {picked && (
        <Download
          picked={picked}
          close={() => pick(undefined)}
          done={(track) => {
            setRows((prev) =>
              prev.map((r) =>
                r.video.track.id !== picked.video.track.id ||
                r.tracks?.some((t) => t.id === track.id)
                  ? r
                  : { ...r, tracks: [...(r.tracks ?? []), track] },
              ),
            );
            notify("Subtitle imported for " + label(picked.video) + ".");
            pick(undefined);
          }}
        />
      )}
      {editing && (
        <SubtitlePanel
          id={editing.video.track.id}
          name={label(editing.video)}
          tracks={editing.tracks ?? []}
          close={() => edit(undefined)}
          changed={(tracks) => {
            edit({ ...editing, tracks });
            setRows((prev) =>
              prev.map((r) =>
                r.video.track.id === editing.video.track.id
                  ? { ...r, tracks }
                  : r,
              ),
            );
          }}
        />
      )}
    </Panel>
  );
}
