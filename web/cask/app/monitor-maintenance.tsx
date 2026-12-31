"use client";
import { useScoreBaselines } from "./score-baseline";

import { sonarrScope } from "./sonarr-scope";
import { InstalledSource, sourceOptions } from "./installed-source";
import { ImportUpgradeFields, useImportUpgrades } from "./import-upgrades";
import { IndexerPreferences, validSources, type Preferences } from "./indexer-preferences";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ReleaseRegion, windowLabels, type WindowType } from "./movie-dates";
import { FuturePicker, order, profileChanges, UpgradeScore, validUpgradeScore } from "./quality-fields";
import { CalendarClock, ListChecks, X } from "lucide-react";
import { Skeleton } from "@/components/ui/skeleton";
import { EmbeddedTracks } from "./embedded-tracks";
import { Button } from "@/components/ui/button";
import { Panel } from "@/components/ui/panel";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Schema = components["schemas"];
type Checks = Schema["FileChecks"];
type Frequency = Schema["CheckSchedule"]["frequency"];
type Monitor = Schema["Monitor"];
type BatchAction = Schema["MonitorBatch"]["action"] | "adopt";

export function Review({
  disabled = false,
  title,
  children,
  commit,
  error,
  busy,
  close,
  apply,
}: {
  disabled?: boolean;
  title: string;
  children: ReactNode;
  commit: string;
  error: string;
  busy: boolean;
  close: () => void;
  apply: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    ref.current?.showModal();
  }, []);
  return (
    <Panel
      ref={ref}
      className="title-dialog monitor-dialog maintenance-dialog"
      aria-labelledby="maintenance-title"
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) close();
      }}
    >
      <div className="dialog-top">
        <h2 id="maintenance-title">{title}</h2>
        <Button
          variant="ghost"
          size="icon"
          aria-label="Close"
          disabled={busy}
          onClick={close}
        >
          <X size={18} />
        </Button>
      </div>
      <div className="panel-body">{children}</div>
      <div className="panel-foot">
        {error && (
          <p className="notice error" role="alert">
            {error}
          </p>
        )}
        <div className="actions">
          <Button variant="secondary" disabled={busy} onClick={close}>
            Cancel
          </Button>
          <Button disabled={busy || disabled} onClick={apply}>
            {busy ? "Saving…" : commit}
          </Button>
        </div>
      </div>
    </Panel>
  );
}

export function RestoreSummary({ report }: { report: Schema["FileReport"] }) {
  if (!report.library_searches && !report.library_skipped && !report.restores_queued && !report.request_movies && !report.replacement_searches && !report.replacement_skipped) return null;
  return <span>
    {report.restores_queued ?? 0} queued for restoration from torrents.
    {!!report.request_movies && <> Checks included {report.request_movies} requested {report.request_movies === 1 ? "movie" : "movies"}.</>}
    {!!(report.library_searches || report.library_skipped) && <>
      {" "}Library recovery searches started {report.library_searches ?? 0}. Deferred {report.library_skipped ?? 0}.
    </>}
    {!!(report.replacement_searches || report.replacement_skipped) && <>
      {" "}New Deluge searches started {report.replacement_searches ?? 0}. Left for review or a later check {report.replacement_skipped ?? 0}.
    </>}
    {" "}Review outcomes in Wanted and Requests.
  </span>;
}

export function StreamSummary({ report }: { report: Schema["FileReport"] }) {
  if (!report.streams_ok && !report.streams_silent && !report.streams_unknown && !report.streams_deferred) return null;
  return (
    <span>
      {report.streams_ok ?? 0} with audio · {report.streams_silent ?? 0} without recognized main audio · {report.streams_unknown ?? 0} inconclusive
      {!!report.streams_deferred && ` · ${report.streams_deferred} deferred`}
      {!!report.streams_deferred && <small> Run another stream check to continue with the oldest results first.</small>}
      {!!(report.video_conversions || report.audio_conversions || report.subtitle_loss) && <>
        <br />
        Selective MKV review · {report.video_conversions ?? 0} files need video encoding · {report.audio_conversions ?? 0} need audio encoding · {report.subtitle_loss ?? 0} would lose subtitles by default
      </>}
    </span>
  );
}

const days = [
  "Sunday",
  "Monday",
  "Tuesday",
  "Wednesday",
  "Thursday",
  "Friday",
  "Saturday",
];
const time = (stamp: string) =>
  new Date(stamp).toLocaleString(undefined, {
    dateStyle: "medium",
    timeStyle: "short",
  });
export function FileSchedule({
  checks,
  busy,
  refresh,
}: {
  checks?: Checks;
  busy: boolean;
  refresh: () => void;
}) {
  const [snapshot, setSnapshot] = useState<Checks>();
  return (
    <>
      <Button
        variant="secondary"
        aria-label="File check schedule"
        title="File check schedule"
        disabled={busy || !checks}
        onClick={() => setSnapshot(checks)}
      >
        <CalendarClock size={16} />
      </Button>
      {snapshot && (
        <ScheduleForm
          original={snapshot}
          close={() => setSnapshot(undefined)}
          refresh={refresh}
        />
      )}
    </>
  );
}
function ScheduleForm({
  original,
  close,
  refresh,
}: {
  original: Checks;
  close: () => void;
  refresh: () => void;
}) {
  const [freq, setFreq] = useState<Frequency>(original.schedule.frequency);
  const [hour, setHour] = useState(
    original.schedule.frequency === "manual" ? 4 : original.schedule.hour,
  );
  const [libraryLimit, setLibraryLimit] = useState(original.schedule.library_replacements ?? 0);
  const [replacements, setReplacements] = useState(original.schedule.deluge_replacements ?? 0);
  const [restoreSets, setRestoreSets] = useState(!!original.schedule.restore_movie_sets);
  const [restore, setRestore] = useState(!!original.schedule.restore_torrents);
  const [streams, setStreams] = useState(!!original.schedule.streams);
  const [day, setDay] = useState(original.schedule.weekday);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function save() {
    setBusy(true);
    setError("");
    try {
      const c = await authenticatedApiClient();
      const { data, error } = await c.PUT(
        "/api/v1/monitors/file-checks/schedule",
        {
          params: { header: { "If-Match": '"rev-' + original.revision + '"' } },
          body: {
            frequency: freq,
            library_replacements: freq !== "manual" ? libraryLimit : 0,
            deluge_replacements: freq !== "manual" && restore ? replacements : 0,
            restore_torrents: freq !== "manual" && restore,
            restore_movie_sets: freq !== "manual" && restore && restoreSets,
            streams: freq !== "manual" && streams,
            hour: freq === "manual" ? 0 : hour,
            weekday: freq === "weekly" ? day : 0,
          },
        },
      );
      if (data) close();
      else setError(error?.detail ?? "Could not save schedule.");
    } catch {
      setError(
        "Check the connection and reopen the schedule to verify your changes.",
      );
    } finally {
      setBusy(false);
      refresh();
    }
  }
  const report = original.report;
  return (
    <Review
      title="File check schedule"
      commit="Save schedule"
      busy={busy}
      error={error}
      apply={save}
      close={close}
    >
      <p>
        Check imported videos and files managed for upgrades, including paused
        monitors. Cask skips active transfers and version changes. Manual checks
        are read-only. Check streams now includes approved movies and each disc in a split movie.
      </p>
      <div className="schedule-fields">
        <label>
          Frequency
          <SelectField
            aria-label="Frequency"
            value={freq}
            onValueChange={(v) => setFreq(v as Frequency)}
          >
            <SelectItem value="manual">Manual only</SelectItem>
            <SelectItem value="daily">Daily</SelectItem>
            <SelectItem value="weekly">Weekly</SelectItem>
          </SelectField>
        </label>
        {freq === "weekly" && (
          <label>
            Day
            <SelectField
              aria-label="Day"
              value={day}
              onValueChange={(v) => setDay(Number(v))}
            >
              {days.map((d, i) => (
                <SelectItem key={d} value={i}>
                  {d}
                </SelectItem>
              ))}
            </SelectField>
          </label>
        )}
        {freq !== "manual" && (
          <label>
            Hour (UTC)
            <SelectField
              aria-label="Hour (UTC)"
              value={hour}
              onValueChange={(v) => setHour(Number(v))}
            >
              {Array.from({ length: 24 }, (_, i) => (
                <SelectItem key={i} value={i}>
                  {String(i).padStart(2, "0")}:00
                </SelectItem>
              ))}
            </SelectField>
          </label>
        )}
      </div>
      {freq !== "manual" && (
        <>
          <label className="monitor-check version-confirm">
            <input type="checkbox" checked={restore} onChange={(e) => setRestore(e.target.checked)} />
            Restore missing videos from original torrents
          </label>
          <p>Include approved movie requests. Scheduled checks can recreate deleted copies or hardlinks from a verified download, including episodes in a pack or a missing disc in a split movie. Leave this off if you remove files on purpose.</p>
          <p>Restoring an existing torrent uses no new downloads. Missing folders, changed videos and conversions need review.</p>
          {restore && <>
            <label className="monitor-check version-confirm">
              <input type="checkbox" checked={restoreSets} onChange={e => setRestoreSets(e.target.checked)} />
              Restore multiple missing discs in a split movie
            </label>
            <p>This can restore every disc if the original movie folder still exists. Leave off to review movies missing more than one disc.</p>
            <label className="monitor-check version-confirm">
              <input type="checkbox" checked={replacements > 0} onChange={(e) => setReplacements(e.target.checked ? 1 : 0)} />
              Allow new Deluge downloads when both files are missing
            </label>
            {replacements > 0 && <>
              <label>New searches per check
                <SelectField aria-label="New searches per check" value={String(replacements)} onValueChange={v => setReplacements(Number(v))}>
                  {Array.from({length:20},(_,i) => <SelectItem key={i} value={String(i+1)}>{i+1}</SelectItem>)}
                </SelectField>
              </label>
              <p>Each search can start a new download using the original rule after Deluge confirms the old torrent is gone. Missing pack episodes count individually. This can use bandwidth and disk space.</p>
              <p>Turning this off prevents new searches on later checks. Stop existing searches in Wanted or Requests.</p>
            </>}
          </>}
          <label className="monitor-check version-confirm">
            <input type="checkbox" checked={libraryLimit > 0} onChange={e => setLibraryLimit(e.target.checked ? 1 : 0)} />
            Recover missing videos watched from Library
          </label>
          <p>Allow new Deluge downloads at the reviewed resolution for files marked Recover if missing. Remove the watch before deleting a file on purpose.</p>
          {libraryLimit > 0 && <label>Library searches per check
            <SelectField aria-label="Library searches per check" value={String(libraryLimit)} onValueChange={v => setLibraryLimit(Number(v))}>
              {Array.from({length:20},(_,i) => <SelectItem key={i} value={String(i+1)}>{i+1}</SelectItem>)}
            </SelectField>
          </label>}
          <label className="monitor-check version-confirm">
            <input type="checkbox" checked={streams} onChange={(e) => setStreams(e.target.checked)} />
            Inspect video and audio streams
          </label>
          <p>Include approved movie imports and individual discs even when restoration is off. Each run checks up to 1,000 verified files for two minutes, starting with unchecked files. Review audio and format warnings in Wanted and Requests.</p>
        </>
      )}
      {original.last && report && (
        <div className="maintenance-history">
          <strong>Last check · {time(original.last)}</strong>
          <span>
            {report.verified} verified · {report.missing} missing ·{" "}
            {report.changed} changed · {report.unavailable} inaccessible
          </span>
          <RestoreSummary report={report} />
          <StreamSummary report={report} />
          {!!(report.untracked + report.skipped) && (
            <span>
              {report.untracked} without a file record · {report.skipped}{" "}
              skipped
            </span>
          )}
        </div>
      )}
      {!!original.history?.length && (
        <details className="check-history">
          <summary>Check history ({original.history.length})</summary>
          <ol>
            {original.history.map((run, index) => (
              <li key={index} className="maintenance-history">
                <strong>{run.scheduled ? "Scheduled" : "Manual"} · {time(run.finished)}</strong>
                <span>{run.duration_ms < 1000 ? run.duration_ms + " ms" : (run.duration_ms / 1000).toFixed(1) + " s"}</span>
                {run.report ? (
                  <>
                    <span>{run.report.verified} verified · {run.report.missing} missing · {run.report.changed} changed · {run.report.unavailable} inaccessible</span>
                    <RestoreSummary report={run.report} />
                    <StreamSummary report={run.report} />
                    {!!(run.report.untracked + run.report.skipped) && (
                      <span>{run.report.untracked} without a file record · {run.report.skipped} skipped</span>
                    )}
                  </>
                ) : <strong>Timed out · No results saved</strong>}
              </li>
            ))}
          </ol>
        </details>
      )}
    </Review>
  );
}

const operations: Record<BatchAction, [string, string]> = {
  add_tag: ["Add tag", "Use tags to organize Wanted. Search rules, downloads and subscriptions stay unchanged."],
  remove_tag: ["Remove tag", "Remove one tag from these monitors. Other tags and files stay in place."],
  adopt: ["Upgrade files", "Review verified local videos."],
  schedule_metadata: [
    "Schedule metadata refresh",
    "Check TMDB for changes to these movies. The first check is due after one interval. Paused movies stay paused. Manual turns off scheduled updates.",
  ],
  refresh_movies: [
    "Refresh movie metadata",
    "Check TMDB for updated titles, dates, posters and movie details. Title or date changes reschedule active searches. Paused movies stay paused. If any lookup fails, nothing changes.",
  ],
  release: [
    "Change release window",
    "Cask verifies the new date before searching. Paused movies stay paused. Quality settings, connections and skipped releases stay the same.",
  ],
  try_pack: [
    "Try season pack",
    "Cask checks the full season has aired and at least two selected episodes are missing. Size limits apply to the whole download. Only selected missing episodes are imported. If no pack qualifies, individual searches resume.",
  ],
  connections: ["Change connections", "Choose an indexer and a compatible download client."],
  route_tags: ["Apply profiles by tag", "Review each matching profile before changing quality settings."],
  profile: ["Apply profile", "Only the quality settings change."],
  pause: [
    "Pause monitoring",
    "Stops future searches for the selected monitors. Files and current downloads stay in place.",
  ],
  resume: [
    "Resume monitoring",
    "Restores normal searches and keeps future episodes scheduled for their release dates.",
  ],
  search: [
    "Search now",
    "Starts the next search early. Library, release date and quality checks still apply.",
  ],
  space: [
    "Check space",
    "Rechecks storage for the selected downloads and imports. Transfers already in the client keep their original IDs.",
  ],
  poll: [
    "Check transfers",
    "Checks the original transfers with their download clients without submitting them again.",
  ],
  retry_imports: [
    "Retry imports",
    "Check the original transfers again, including individual episodes in a shared season pack. No new downloads will start. Review each result in Wanted.",
  ],
  restore: [
    "Restore files",
    "Rechecks each original download before copying or hardlinking it. Existing library files stay untouched. Each restore reports its own result in Wanted.",
  ],
};
function describe(m: Monitor) {
  const v = m.media;
  const two = (n: number) => String(n).padStart(2, "0");
  return (
    v.title +
    " · " +
    (v.episode_number
      ? "S" +
        two(v.season_number ?? 0) +
        "E" +
        two(v.episode_number) +
        (v.episode_end ? "–E" + two(v.episode_end) : "")
      : v.year)
  );
}

type Follow = Schema["SeasonFollow"];

export function followScope(follow: Pick<Follow, "from_season" | "start_at" | "follow_series" | "season" | "sonarr">) {
  if (follow.sonarr) return "New episodes only / "+sonarrScope(follow.sonarr);
  if (follow.from_season) return "Season " + follow.from_season + " onward";
  const from = follow.start_at;
  if (from) return "From S" + String(from.season).padStart(2, "0") + "E" + String(from.episode).padStart(2, "0");
  return follow.follow_series ? "Entire series" : follow.season===0 ? "Specials" : "Season " + follow.season;
}
function ConnectionReview({
  rows = [], follow, close, saved,
}: {
  rows?: Monitor[];
  follow?: Follow;
  close: () => void;
  saved: (count: number) => void;
}) {
  const [settings, setSettings] = useState<Schema["MovieAutomationSettings"]>();
  const [alternate, setAlternate] = useState<Schema["ProtocolClient"]>();
  const [extras, setExtras] = useState<Preferences>([]);
  const [source, setSource] = useState("");
  const [client, setClient] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    async function load() {
      try {
        const api = await authenticatedApiClient();
        const { data } = await api.GET("/api/v1/movie-automation", { signal, cache: "no-store" });
        if (!data?.endpoints_available) throw Error();
        if (!signal.aborted) setSettings(data);
      } catch {
        if (!signal.aborted) setError("Could not verify connections. Close and try again.");
      }
    }
    void load();
    return () => controller.abort();
  }, []);

  const targets = follow ? [{
    id: follow.id, revision: follow.revision, rule: follow,
    label: follow.title + " · " + followScope(follow),
  }] : rows.map(m => ({
    id: m.id, revision: m.fulfillment.revision, rule: m.rule, label: describe(m),
  }));
  const { sources = [], clients = [] } = settings?.endpoints ?? {};
  const indexer = sources.find(s => s.binding === source);
  const compatible = clients.filter(c => indexer && c.protocol === indexer.protocol);
  const ready = !!indexer && validSources(sources,indexer,extras,clients,alternate) && compatible.some(c => c.binding === client);
  const changed = (rule: typeof targets[number]["rule"]) =>
    rule?.alternate_client?.binding !== alternate?.binding || rule?.source_binding !== source || rule?.client_binding !== client ||
    (rule?.additional_sources?.length ?? 0) !== extras.length || extras.some((v,i) =>
      v.binding !== rule?.additional_sources?.[i]?.binding || v.delay_minutes !== rule?.additional_sources?.[i]?.delay_minutes ||
      (v.wait_minutes ?? 0) !== (rule?.additional_sources?.[i]?.wait_minutes ?? 0));
  const count = ready ? targets.filter(t => changed(t.rule)).length : 0;
  const needsMounts = settings && !settings.can_import && rows.some(m => m.rule?.copy_to_library);

  async function apply() {
    if (!count || busy || needsMounts) return;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = await api.POST("/api/v1/monitors/batch", {
        body: {
          action: "connections",
          connections: { source_binding: source, client_binding: client, additional_sources: extras, alternate_client: alternate, future: !!follow },
          targets: targets.map(({ id, revision }) => ({ id, revision })),
        },
      });
      if (data) saved(data.count);
      else setError(error?.detail ?? "Could not update connections. Refresh and review your selection.");
    } catch {
      setError("Connection interrupted. Refresh to verify your settings.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Review title={follow ? "Future episode connections" : "Change connections"}
      commit={ready ? "Apply changes (" + count + ")" : "Apply changes"}
      disabled={!count || !!needsMounts} busy={busy} error={error} apply={apply} close={close}>
      <p>{follow
        ? "Only new episodes will use this pair. Existing monitors keep their connections."
        : "Active searches will recheck the library. Paused and blocked titles keep their status."}
        {" "}Quality, import settings and skipped releases stay in place.</p>
      {!settings ? (
        !error && <span role="status">Checking connections…</span>
      ) : needsMounts ? (
        <strong>Configure the download and library folders for these imports first.</strong>
      ) : !sources.length || !clients.length ? (
        <strong>Enable an indexer and a download client in Settings first.</strong>
      ) : (
        <>
          <SelectField aria-label="New indexer" value={source} disabled={busy}
            onValueChange={v => { setSource(v); setExtras([]); setAlternate(undefined); setClient(""); setError(""); }}>
            <SelectItem value="">Choose an indexer</SelectItem>
            {sources.map(s => <SelectItem key={s.binding} value={s.binding}>{s.name}</SelectItem>)}
          </SelectField>
          <SelectField aria-label="New download client" value={client}
            disabled={busy || !compatible.length} className="mt-2"
            onValueChange={v => { setClient(v); setError(""); }}>
            <SelectItem value="">Choose a download client</SelectItem>
            {compatible.map(c => <SelectItem key={c.binding} value={c.binding}>{c.name}</SelectItem>)}
          </SelectField>
          <IndexerPreferences clients={clients} alternate={alternate} sources={sources} primary={indexer} values={extras}
            change={(values,other) => { setExtras(values); setAlternate(other); }}/>
          <div role="status" className="muted mt-2 text-sm">
            {indexer && !compatible.length ? "No compatible client. Choose another indexer or enable a matching client."
              : ready && !count ? "Already using these connections."
              : "Only clients matching the indexer protocol are available."}
          </div>
          <ul className="profile-targets">
            {targets.map(({id, label, rule}) => (
              <li key={id}>{label}
                <small className="track-empty">
                  {sources.find(s => s.binding === rule?.source_binding)?.name ?? "Indexer changed or missing"}
                  {rule?.additional_sources?.map(v => " + " + (sources.find(s=>s.binding===v.binding)?.name ?? "missing") + " (" + v.delay_minutes + " min age, " + (v.wait_minutes ?? 0) + " min wait)")}
                  {" → "}
                  {clients.find(c => c.binding === rule?.client_binding)?.name ?? "Client changed or missing"}
                  {rule?.alternate_client && " + " + (clients.find(c => c.binding === rule.alternate_client?.binding)?.name ?? "Client changed or missing")}
                  {ready && (changed(rule) ? " · Will change" : " · Unchanged")}
                </small>
              </li>
            ))}
          </ul>
        </>
      )}
    </Review>
  );
}

function ProfileReview({
  routing,
  rows,
  follow,
  close,
  saved,
}: {
  routing?: boolean;
  rows?: Monitor[];
  follow?: Follow;
  close: () => void;
  saved: (count: number) => void;
}) {
  const [profiles, setProfiles] = useState<Schema["QualityProfiles"]>();
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const current = profiles?.items.find((p) => p.name === name);
  const [addTag, setAddTag] = useState("");
  const routed = (rows ?? []).map(m => {
    const tags = new Set(m.tags);
    if (addTag) tags.add(addTag);
    const matches = profiles?.tag_routes?.filter(r => tags.has(r.tag)) ?? [];
    const names = new Set(matches.map(r => r.profile));
    const profile = profiles?.items.find(p => names.has(p.name));
    const problem = tags.size > 8 ? "Too many tags" : names.size > 1 ? "Conflicting profiles" :
      !profile ? "No matching tag" : "";
    return {m, tags, profile, problem};
  });
  const ready = routing ? !!profiles && routed.every(r => !r.problem) : !!current;
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    async function load() {
      try {
        const c = await authenticatedApiClient();
        const { data } = await c.GET("/api/v1/quality-profiles", {
          signal,
          cache: "no-store",
        });
        if (!data) throw Error();
        if (!signal.aborted) setProfiles(data);
      } catch {
        if (!signal.aborted)
          setError("Could not load profiles. Close and retry.");
      }
    }
    void load();
    return () => controller.abort();
  }, []);
  async function apply() {
    if (!ready || !profiles) return;
    setBusy(true);
    setError("");
    try {
      const c = await authenticatedApiClient();
      const { data, error } = await c.POST("/api/v1/monitors/batch", {
        body: {
          action: routing ? "route_tags" : "profile",
          routes_revision: routing ? profiles.revision : undefined,
          tag: routing && addTag ? addTag : undefined,
          profile: routing || !current ? undefined : {
            name: current.name,
            revision: profiles.revision,
            future: !!follow,
          },
          targets: follow
            ? [{ id: follow.id, revision: follow.revision }]
            : (rows ?? []).map((m) => ({
                id: m.id,
                tag_revision: routing ? m.tag_revision ?? 0 : undefined,
                revision: m.fulfillment.revision,
              })),
        },
      });
      if (data) saved(data.count);
      else setError(error?.detail ?? "Could not apply this profile.");
    } catch {
      setError(
        "Connection interrupted. Refresh to verify the current settings.",
      );
    } finally {
      setBusy(false);
    }
  }
  return (
    <Review
      title={
        follow
          ? "Future episode profile"
          : routing ? "Apply profiles by tag" : "Apply profile (" + rows?.length + ")"
      }
      commit={routing ? "Apply tag routes" : "Apply profile"}
      disabled={!ready}
      busy={busy}
      error={error}
      apply={apply}
      close={close}
    >
      <p>
        {follow
          ? "Only new episode monitors inherit this profile. Existing episodes keep their settings."
          : "Paused and blocked titles stay that way. Active monitors recheck the library before searching."}{" "}
        Sources, clients and import permissions stay the same.
      </p>
      {!profiles ? (
        !error && <span role="status">Loading profiles…</span>
      ) : !profiles.items.length ? (
        <strong>Save a quality profile in Automation first.</strong>
      ) : routing ? (
        !profiles.tag_routes?.length ? <p>Set up Wanted tag routes under Quality profile in Automation first.</p> : <>
          <Label>Tag to add to every selection
            <SelectField aria-label="Tag to add to every selection" value={addTag} onValueChange={setAddTag} disabled={busy}>
              <SelectItem value="">Use existing tags only</SelectItem>
              {profiles.tag_routes.map(r => <SelectItem key={r.tag} value={r.tag}>{r.tag} → {r.profile}</SelectItem>)}
            </SelectField>
          </Label>
          <p>Each title must match exactly one profile. Changes are saved together. Later tag and profile edits require a new review.</p>
          {routed.map(({m, tags, profile, problem}) => (
            <div className="maintenance-history" key={m.id}>
              <strong>{describe(m)}</strong>
              <span>{[...tags].join(" · ") || "Untagged"}</span>
              {problem || !profile || !m.rule ? <span role="alert">{problem}</span> : <>
                <strong>{profile.name} · {order(profile)}</strong>
                {profileChanges(m.rule, profile).map(c =>
                  <span key={c.field}>{c.field} · {c.before} → {c.after}</span>)}
              </>}
            </div>
          ))}
        </>
      ) : (
        <SelectField
          aria-label="Saved quality profile"
          value={name}
          onValueChange={setName}
          disabled={busy}
        >
          <SelectItem value="">Choose a profile</SelectItem>
          {profiles.items.map((p) => (
            <SelectItem key={p.name} value={p.name}>
              {p.name}
            </SelectItem>
          ))}
        </SelectField>
      )}
      {current && (
        <div className="maintenance-history">
          <strong>{order(current)}</strong>
          <span>
            {current.codec?.toUpperCase() ?? "Any codec"} · {current.min_mib}{" "}
            MiB to {current.max_gib} GiB · {current.min_seeders}+ seeders
          </span>
          <span>
            {current.formats?.length ?? 0} custom formats · Minimum score{" "}
            {current.score_minimum ?? 0}
          </span>
          {!!(current.min_mib_per_minute || current.max_mib_per_minute) && (
            <span>Runtime required · {current.min_mib_per_minute || 0}–{current.max_mib_per_minute || "∞"} MiB/min</span>
          )}
          {!!(current.torrent_delay_minutes || current.usenet_delay_minutes) && (
            <span>Minimum age · Torrent {current.torrent_delay_minutes || 0} min · Usenet {current.usenet_delay_minutes || 0} min</span>
          )}
          {!!current.required_audio_languages && <span>Required audio languages · {current.required_audio_languages}</span>}
          {current.require_tmdb && <span>Exact TMDB ID required</span>}
        </div>
      )}
      {!routing && <ul className="profile-targets">
        {follow ? (
          <li>
            {follow.title} ·{" "}
            {followScope(follow)}{" "}
            · {follow.quality}
          </li>
        ) : (
          rows?.map((m) => {
            const changes = current && m.rule ? profileChanges(m.rule, current) : undefined;
            return (
              <li key={m.id}>
                {describe(m)} · {m.quality}
                {changes && (changes.length ? (
                  <dl className="profile-diff" aria-label={`Changes for ${describe(m)}`}>
                    {changes.map(({ field, before, after }) => (
                      <div key={field}>
                        <dt>{field}</dt>
                        <dd><span>Current</span>{before}</dd>
                        <dd><span>New</span>{after}</dd>
                      </div>
                    ))}
                  </dl>
                ) : <p>No quality changes</p>)}
              </li>
            );
          })
        )}
      </ul>}
    </Review>
  );
}

export function FollowProfile({
  follow,
  busy,
  refresh,
}: {
  follow: Follow;
  busy: boolean;
  refresh: () => void;
}) {
  const [snapshot, setSnapshot] = useState<Follow>();
  const [connections, setConnections] = useState(false);
  const Editor = connections ? ConnectionReview : ProfileReview;
  const [message, setMessage] = useState("");
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button
        variant="secondary"
        disabled={busy || !!follow.future_route}
        onClick={() => {
          setMessage("");
          setConnections(false);
          setSnapshot(follow);
        }}
      >
        Future episodes
      </Button>
      <Button variant="secondary" disabled={busy}
        onClick={() => {setMessage(""); setConnections(true); setSnapshot(follow);}}>
        Connections
      </Button>
      {message && <small role="status">{message}</small>}
      {snapshot && (
        <Editor
          follow={snapshot}
          close={() => {
            setSnapshot(undefined);
            refresh();
          }}
          saved={(n) => {
            setSnapshot(undefined);
            setMessage(n ? (connections ? "Connections updated" : "Profile applied") : "Already up to date");
            refresh();
          }}
        />
      )}
    </div>
  );
}

// Keep selected revisions stable across cursor navigation and background polls.
// A review must never silently adopt a new version of a selected monitor.
export function useMonitorBatch(
  items: Monitor[],
  busy: boolean,
  eligible: (m: Monitor) => string[],
  refresh: () => void,
  tags: string[],
) {
  const [action, setAction] = useState<BatchAction>();
  const [selected, setSelected] = useState<Monitor[]>([]);
  const [review, setReview] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [success, setSuccess] = useState("");
  const [windowType, setWindowType] = useState<WindowType | "original" | "">("");
  const [region, setRegion] = useState("");
  const release = windowType === "original"
    ? { original: true }
    : windowType && region ? { window: { type: windowType, region } } : undefined;
  const changesWindow = (m: Monitor) =>
    !!release && (release.window?.type !== m.media.movie_window?.type ||
      release.window?.region !== m.media.movie_window?.region);
  const [tag, setTag] = useState("");
  const [frequency,setFrequency] = useState<Schema["MonitorBatch"]["frequency"]>();
  const tagging = action === "add_tag" || action === "remove_tag";
  const validTag = /^[a-z0-9][a-z0-9_-]{0,31}$/.test(tag);
  const tagChanges = (m: Monitor) =>
    validTag && !!m.tags?.includes(tag) !== (action === "add_tag");
  const full = action === "add_tag" && selected.some(m => tagChanges(m) && m.tags?.length === 8);
  const changed = action === "schedule_metadata" ?
    (frequency ? selected.filter(m => (m.metadata_schedule?.frequency ?? "manual") !== frequency).length : 0) :
    tagging ? selected.filter(tagChanges).length :
    action === "release" ? selected.filter(changesWindow).length : selected.length;
  function reset(next?: BatchAction) {
    setFrequency(undefined);
    setTag("");
    setWindowType("");
    setRegion("");
    setAction(next);
    setSelected([]);
    setReview(false);
    setError("");
    setSuccess("");
  }
  const RuleEditor = action === "connections" ? ConnectionReview : ProfileReview;
  const cap = action === "adopt" || action === "refresh_movies" ? 12 : 100;
  const ids = new Set(selected.map((m) => m.id));
  const anchor = selected[0];
  const matchesSeason = (m: Monitor) =>
    !!m.can_try_pack &&
    (!anchor ||
      (anchor.media.tmdbId === m.media.tmdbId &&
        anchor.media.season_number === m.media.season_number &&
        anchor.media.search_title === m.media.search_title &&
        !!anchor.upgrade === !!m.upgrade &&
        (anchor.upgrade_score ?? 0) === (m.upgrade_score ?? 0) &&
        !!anchor.auto_extension === !!m.auto_extension &&
        !!anchor.auto_replace === !!m.auto_replace &&
        JSON.stringify(anchor.rule) === JSON.stringify(m.rule)));
  const allowed = (m: Monitor) =>
    action === "add_tag" ? true :
    action === "remove_tag" ? !!m.tags?.length :
    action === "release" || action === "schedule_metadata" || action === "refresh_movies" ? !!m.can_reschedule :
    action === "try_pack" ? matchesSeason(m) :
    action === "connections" || action === "route_tags" ? !!m.can_rebind : action === "retry_imports"
      ? m.fulfillment.status === "import_failed" && !m.switching
      : action === "adopt"
      ? !!m.can_adopt
      : action === "profile"
        ? !!m.rule &&
          !m.season_pack &&
          !m.upgrade &&
          ["monitoring", "cancelled", "blocked"].includes(m.fulfillment.status)
        : !!action && eligible(m).includes(action);
  const page = items.filter(allowed);
  const all =
    page.length > 0 &&
    (page.every((m) => ids.has(m.id)) ||
      (cap < 100 &&
        selected.length === cap &&
        page.some((m) => ids.has(m.id))));
  const additions = page.filter((m) => !ids.has(m.id));
  async function apply() {
    if (!action || action === "adopt" || !changed || full) return;
    setSaving(true);
    setError("");
    try {
      const c = await authenticatedApiClient();
      const { data, error } = await c.POST("/api/v1/monitors/batch", {
        body: {
          action,
          frequency: action === "schedule_metadata" ? frequency : undefined,
          release: action === "release" ? release : undefined,
          tag: tagging ? tag : undefined,
          targets: selected.map((m) => ({
            id: m.id,
            tag_revision: tagging ? m.tag_revision ?? 0 : undefined,
            revision: m.fulfillment.revision,
          })),
        },
      });
      if (!data) {
        setError(
          error?.detail ??
            "Could not update monitors. Review the current list.",
        );
        return;
      }
      reset();
      setSuccess(
        action === "refresh_movies"
          ? data.count + " updated · " + (selected.length - data.count) + " unchanged"
          : operations[action][0] +
          " · " +
          data.count +
          " " +
          (data.count === 1 ? "monitor" : "monitors") +
          " updated",
      );
    } catch {
      setError(
        "Connection interrupted. Refresh and verify monitor status before retrying.",
      );
    } finally {
      setSaving(false);
      refresh();
    }
  }
  return {
    active: !!action,
    reset,
    trigger: !action && (
      <Button
        variant="secondary"
        disabled={busy || !items.length}
        onClick={() => reset("pause")}
      >
        <ListChecks size={16} />
        Bulk actions
      </Button>
    ),
    toolbar: action ? (
      <section className="batch-tools surface" aria-label="Bulk actions">
        <SelectField
          aria-label="Bulk action"
          value={action}
          onValueChange={(v) => reset(v as BatchAction)}
          disabled={!!selected.length}
        >
          {Object.entries(operations).map(([id, [label]]) => (
            <SelectItem value={id} key={id}>
              {label}
            </SelectItem>
          ))}
        </SelectField>
        <Button
          variant="secondary"
          disabled={
            busy ||
            !page.length ||
            (action === "try_pack" && !anchor) ||
            (!all &&
              (selected.length >= cap ||
                (cap === 100 && selected.length + additions.length > cap)))
          }
          onClick={() =>
            setSelected(
              all
                ? selected.filter((m) => !page.some((x) => x.id === m.id))
                : [...selected, ...additions.slice(0, cap - selected.length)],
            )
          }
        >
          {all
            ? "Clear page"
            : cap < 100 && selected.length + additions.length > cap
              ? "Select next " + (cap - selected.length)
              : action === "try_pack" ? "Select matching" : "Select page"}
        </Button>
        {(action === "release" || action === "schedule_metadata" || action === "refresh_movies") && (
          <small>Select active or paused movie searches. Transfers and upgrade monitors keep their schedules.</small>
        )}
        {action === "try_pack" && (
          <small>
            {anchor
              ? "Choose at least two episodes with matching quality, search title, connections, upgrades and retries." +
                (anchor.upgrade ? " Upgrades continue per episode after import." : "") +
                (anchor.auto_replace ? " If every selected transfer fails, Cask can try up to two more packs." : "")
              : "Start with an aired episode with library imports enabled. Episodes with existing imports or skipped releases are excluded."}
          </small>
        )}
        {action === "connections" && !page.length && (
          <small>Choose individual active, paused or blocked searches. Transfers, packs and upgrade monitors keep their connections.</small>
        )}
        <span aria-live="polite">
          {selected.length}
          {cap < 100 ? " of " + cap : ""} selected · {page.length} eligible
          here
        </span>
        {selected.length > 0 && (
          <Button variant="secondary" onClick={() => reset(action)}>
            Clear selection
          </Button>
        )}
        <Button
          disabled={busy || !selected.length || (action === "try_pack" && selected.length < 2)}
          onClick={() => setReview(true)}
        >
          Review ({selected.length})
        </Button>
        <Button
          variant="ghost"
          size="icon"
          aria-label="Exit bulk actions"
          onClick={() => reset()}
        >
          <X size={17} />
        </Button>
        {review && action === "adopt" ? (
          <BatchUpgrades
            rows={selected}
            close={() => {
              reset("adopt");
              refresh();
            }}
            saved={(n) => {
              reset();
              setSuccess(
                "Watching " +
                  n +
                  " " +
                  (n === 1 ? "file" : "files") +
                  " for upgrades.",
              );
              refresh();
            }}
          />
        ) : review && (action === "profile" || action === "connections" || action === "route_tags") ? (
          <RuleEditor
            routing={action === "route_tags"}
            rows={selected}
            close={() => {
              setReview(false);
              refresh();
            }}
            saved={(n) => {
              reset();
              setSuccess(
                n
                  ? n + " updated · " + (selected.length - n) + " unchanged"
                  : "All selected monitors already use these settings.",
              );
              refresh();
            }}
          />
        ) : (
          review && (
            <Review
              title={operations[action][0] + " (" + selected.length + ")"}
              error={error}
              busy={saving}
              apply={apply}
              close={() => {
                if (error) reset(action);
                else setReview(false);
              }}
              disabled={!changed || full}
              commit={action === "schedule_metadata" ? "Save schedule (" + changed + ")" : tagging ? operations[action][0] + " (" + changed + ")" : action === "release" ? "Update movies (" + changed + ")" : operations[action][0]}
            >
              <p>{operations[action][1]}</p>
              {action === "schedule_metadata" && (
                <Label>Metadata refresh
                  <SelectField aria-label="Metadata refresh" value={frequency ?? ""}
                    onValueChange={v=>setFrequency(v as typeof frequency)}>
                    {!frequency && <SelectItem value="">Choose a schedule</SelectItem>}
                    <SelectItem value="daily">Daily</SelectItem>
                    <SelectItem value="weekly">Weekly</SelectItem>
                    <SelectItem value="manual">Manual</SelectItem>
                  </SelectField>
                </Label>
              )}
              {action === "add_tag" && (
                <Label>Tag name
                  <Input value={tag} maxLength={32} placeholder="family-night" list="wanted-tags"
                    aria-label="Tag name" autoCapitalize="none" autoComplete="off"
                    onChange={e => setTag(e.target.value.toLowerCase())}/>
                  <datalist id="wanted-tags">
                    {tags.map(name => <option key={name} value={name}/>)}
                  </datalist>
                  <small className={tag && !validTag ? "error" : "muted"}>
                    Start with a letter or digit. Use a–z, 0–9, hyphens or underscores.
                  </small>
                </Label>
              )}
              {full && <p role="alert">Remove a tag from monitors with eight tags first.</p>}
              {action === "remove_tag" && (
                <SelectField aria-label="Tag to remove" value={tag} onValueChange={setTag}>
                  <SelectItem value="">Choose a tag</SelectItem>
                  {Array.from(new Set(selected.flatMap(m => m.tags ?? []))).sort().map(name =>
                    <SelectItem key={name} value={name}>{name}</SelectItem>)}
                </SelectField>
              )}
              {action === "release" && (
                <div className="form-grid">
                  <Label>Start searching
                    <SelectField aria-label="Start searching" value={windowType}
                      onValueChange={v => setWindowType(v as typeof windowType)}>
                      {!windowType && <SelectItem value="">Choose a release</SelectItem>}
                      <SelectItem value="original">Original release</SelectItem>
                      {Object.entries(windowLabels).map(([id,label]) =>
                        <SelectItem key={id} value={id}>{label}</SelectItem>)}
                    </SelectField>
                  </Label>
                  {windowType && windowType !== "original" &&
                    <ReleaseRegion value={region} onChange={setRegion}/>}
                </div>
              )}
              <ul>
                {selected.map((m) => (
                  <li key={m.id}>
                    {describe(m)}
                    {tagging && (
                      <p className="muted">
                        {m.tags?.join(" · ") || "Untagged"}
                        {validTag && !tagChanges(m) && " · Unchanged"}
                      </p>
                    )}
                    {(action === "release" || action === "schedule_metadata" || action === "refresh_movies") && (
                      <p className="muted">
                        {m.media.movie_window
                          ? windowLabels[m.media.movie_window.type] + " · " + m.media.movie_window.region
                          : "Original release"}
                        {m.media.release_date && " · " + m.media.release_date}
                        {m.fulfillment.status === "cancelled" && " · Paused"}
                        {action === "schedule_metadata" && " · Currently " + (m.metadata_schedule?.frequency ?? "manual")}
                        {action === "schedule_metadata" && frequency === (m.metadata_schedule?.frequency ?? "manual") && " · Unchanged"}
                        {release && !changesWindow(m) && " · Unchanged"}
                      </p>
                    )}
                    {action === "retry_imports" && (
                      <p className="muted">{m.fulfillment.message}</p>
                    )}
                  </li>
                ))}
              </ul>
            </Review>
          )
        )}
      </section>
    ) : success ? (
      <div className="batch-result" role="status">
        {success}
        <Button
          size="icon"
          variant="ghost"
          aria-label="Dismiss update"
          onClick={() => setSuccess("")}
        >
          <X size={15} />
        </Button>
      </div>
    ) : null,
    checkbox: (m: Monitor) => {
      const checked = ids.has(m.id);
      return (
        <label className="monitor-pick">
          <input
            type="checkbox"
            aria-label={"Select " + describe(m)}
            checked={checked}
            disabled={
              busy ||
              !action ||
              (!checked && (!allowed(m) || selected.length >= cap))
            }
            onChange={() =>
              setSelected(
                checked
                  ? selected.filter((x) => x.id !== m.id)
                  : [...selected, m],
              )
            }
          />
        </label>
      );
    },
  };
}

export function videoSize(bytes: number) {
  return bytes < 1024 ** 2
      ? Math.ceil(bytes / 1024) + " KiB"
      : bytes < 1024 ** 3
        ? Math.round(bytes / 1024 ** 2) + " MiB"
        : (bytes / 1024 ** 3).toFixed(2) + " GiB";
}

export function UpgradeFilename({ file, recovery }: { file: Schema["FileVersion"]; recovery?: boolean }) {
  if (!file.filename) return null;
  return (
    <small style={{ overflowWrap: "anywhere" }}>
      {file.replacement_stem ? <>
        Current file <strong>{file.filename}</strong>. {recovery ? "If lost, the replacement will use" : "The upgrade will use"} <strong>{file.replacement_stem}</strong> plus the video extension.{" "}
        {!recovery && "The original stays in Versions. Switching back keeps the new name. "}Separate subtitle files keep their old names.
      </> : <>Keep filename <strong>{file.filename}</strong></>}
      {file.loose_movie && <> · Keep directly in the movies root.</>}
      {file.linked_movie && <> · {recovery ? "Recovery requires" : "Upgrades require"} this movie to stay linked in Library.</>}
      {file.linked_series && <> · {recovery ? "Recovery requires" : "Upgrades require"} this series to stay linked in Library.</>}
      {file.detected_template && <> · This monitor will use <code>{file.detected_template}</code></>}
    </small>
  );
}

export function versionDetails(v: Schema["FileVersion"]) {
  return [
    v.quality + (v.quality_tier ? " (group " + v.quality_tier + ")" : ""),
    [v.format.toUpperCase(), v.video_codec?.toUpperCase()]
      .filter(Boolean)
      .join(" · "),
    v.width && v.height ? v.width + " × " + v.height : v.score + " pts",
    videoSize(v.bytes),
  ].join(" · ");
}

function BatchUpgrades({
  rows,
  close,
  saved,
}: {
  rows: Monitor[];
  close: () => void;
  saved: (count: number) => void;
}) {
  const [report, setReport] = useState<Schema["UpgradeReport"]>();
  const [targets, setTargets] = useState<Record<string, string>>({});
  const [scores, setScores] = useState<Record<string, string>>({});
  const baselines = useScoreBaselines(() => setConsent(false));
  const [consent, setConsent] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  useEffect(() => {
    const c = new AbortController();
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        const { data, error } = await api.POST(
          "/api/v1/monitors/upgrades/review",
          {
            signal: c.signal,
            body: {
              targets: rows.map((m) => ({
                id: m.id,
                revision: m.fulfillment.revision,
              })),
            },
          },
        );
        if (c.signal.aborted) return;
        if (
          !data ||
          data.items.length !== rows.length ||
          data.items.some(
            (v, i) =>
              v.id !== rows[i].id ||
              v.revision !== rows[i].fulfillment.revision,
          )
        ) {
          setProblem(
            error?.detail ||
              "Selection changed. Close and review the files again.",
          );
          return;
        }
        setReport(data);
      } catch {
        if (!c.signal.aborted)
          setProblem(
            "Could not inspect the files. Check storage and try again.",
          );
      }
    })();
    return () => c.abort();
  }, [rows]);
  const oneTime = rows.filter(row => row.import_only);
  const imports = useImportUpgrades(oneTime.length > 0, oneTime.every(row => row.media.kind === "series"));
  const limits = (row?: Schema["Monitor"]) => row?.import_only ? imports.limits : row?.rule;
  const choices: Schema["UpgradeChoice"][] = [];
  for (const { id, revision, file, problem } of report?.items ?? []) {
    if (!file || problem) continue;
    const rule = limits(rows.find(row => row.id === id));
    const target = targets[id];
    const base = { id, revision, version_id: file.id, replacement_stem: file.replacement_stem, upgrade_score: Number(scores[id] ?? "") };
    if (rule?.quality_tiers?.length) {
      const origin = sourceOptions(file, rule).find(o => o.origin === target)?.origin;
      if (origin) choices.push({ ...base, target: "source_order", installed_source: origin });
    } else if (target === "score") {
      choices.push({ ...base, target, baseline: baselines.baseline(file, rule, base.upgrade_score) });
    } else if (file.quality !== "2160p" && (target === "1080p" || target === "2160p" || target === "2160p_via_1080p")) {
      choices.push({ ...base, target });
    }
  }
  const needsRule = choices.some(c => oneTime.some(row => row.id === c.id));
  const validScores = (!needsRule || imports.ready) && choices.every(c =>
    (c.target !== "score" || !!c.baseline) && validUpgradeScore(limits(rows.find(row => row.id === c.id)), c.upgrade_score ?? 0));
  const ready = report?.items.filter((v) => v.file && !v.problem) ?? [];
  const resolutions = ready.filter(v => v.file?.quality !== "2160p" &&
    !limits(rows.find(row => row.id === v.id))?.quality_tiers?.length);
  function select(id: string, value: string) {
    setConsent(false);
    setTargets({ ...targets, [id]: value });
  }
  function setAll(value: string) {
    const next: Record<string, string> = {};
    for (const v of ready) {
      if (!resolutions.includes(v)) {
        if (value && targets[v.id]) next[v.id] = targets[v.id];
        continue;
      }
      if (
        value === "2160p" ||
        (value === "1080p" && v.file?.quality === "720p")
      )
        next[v.id] = value;
    }
    setTargets(next);
    setConsent(false);
  }
  async function start() {
    if (!consent || !choices.length || !validScores || busy) return;
    setBusy(true);
    try {
      const c = await authenticatedApiClient();
      const { data, error } = await c.PUT("/api/v1/monitors/upgrades", {
        body: { targets: choices, import_rule: needsRule ? imports.rule : undefined },
      });
      if (!data) {
        setProblem(
          error?.detail || "Review the files again before enabling upgrades.",
        );
        return;
      }
      saved(data.count);
    } catch {
      setProblem(
        "Save could not be confirmed. Close and refresh Wanted before retrying.",
      );
    } finally {
      setBusy(false);
    }
  }
  return (
    <Review
      title="Review local upgrades"
      commit={"Start upgrades (" + choices.length + ")"}
      disabled={!consent || !validScores || !choices.length || !!problem}
      busy={busy}
      error={problem}
      close={close}
      apply={start}
    >
      {!report && !problem && (
        <div role="status">
          <p>Checking video resolution and connected managers…</p>
          {rows.slice(0, 4).map((r) => (
            <Skeleton key={r.id} className="upgrade-loading" />
          ))}
        </div>
      )}
      {report && (
        <>
          <p>
            Choose a higher resolution, improve the score at the same resolution or confirm the current source for files with a preferred source order. Cask keeps existing search rules.
            One-time imports need a source and download client. Extension changes need separate approval.
            Upgrades must include audio if the original has it. Languages may change.
          </p>
          {rows.some((row) => row.season_pack) && (
            <p>Each selected pack episode gets its own search. Other episodes stay on the pack. Cask leaves the original download in your client.</p>
          )}
          {ready.length > 1 && (
            <div className="upgrade-actions">
              {resolutions.some((v) => v.file?.quality === "720p") && (
                <Button
                  variant="secondary"
                  disabled={busy}
                  onClick={() => setAll("1080p")}
                >
                  720p to 1080p
                </Button>
              )}
              {resolutions.length > 0 && <Button
                variant="secondary"
                disabled={busy}
                onClick={() => setAll("2160p")}
              >
                All to 2160p
              </Button>}
              <Button
                variant="secondary"
                disabled={busy || !choices.length}
                onClick={() => setAll("")}
              >
                Reset
              </Button>
            </div>
          )}
          <ul className="upgrade-list">
            {report.items.map(({ id, file, problem }, i) => (
              <li key={id}>
                <div>
                  <strong>{describe(rows[i])}{rows[i].import_only && " (one-time import)"}</strong>
                  {file && <small>{versionDetails(file)}</small>}
                  {file && !problem && <UpgradeFilename file={file} />}
                  {file && <EmbeddedTracks file={file} />}
                  {problem && <small>Skipped · {problem}</small>}
                </div>
                {file && !problem && (limits(rows[i])?.quality_tiers?.length ? (
                  <InstalledSource name={describe(rows[i])} file={file} limits={limits(rows[i])!}
                    busy={busy} value={targets[id]} change={v => select(id, v ?? "")} />
                ) :
                  <SelectField
                    aria-label={"Upgrade " + describe(rows[i]) + " to"}
                    value={targets[id] || ""}
                    disabled={busy}
                    onValueChange={(v) => select(id, v)}
                  >
                    <SelectItem value="">Skip</SelectItem>
                    {file.quality === "720p" && (
                      <SelectItem value="1080p">1080p</SelectItem>
                    )}
                    {file.quality !== "2160p" && <SelectItem value="2160p">2160p</SelectItem>}
                    <SelectItem value="score">Better score at {file.quality}</SelectItem>
                    {file.quality === "720p" && (
                      <SelectItem value="2160p_via_1080p">2160p, accept 1080p while waiting</SelectItem>
                    )}
                  </SelectField>
                )}
                {file && choices.some(c => c.id === id && c.target === "score") &&
                  baselines.fields(file, limits(rows[i]), Number(scores[id] ?? ""), busy)}
                {choices.some(c => c.id === id) && (
                  <UpgradeScore required={targets[id] === "score"} limits={limits(rows[i])} value={scores[id] ?? ""} disabled={busy}
                    change={(value) => { setConsent(false); setScores({ ...scores, [id]: value }); }} />
                )}
              </li>
            ))}
          </ul>
          {oneTime.length > 0 && <ImportUpgradeFields state={imports} busy={busy} changed={orderChanged => {
            setConsent(false);
            if (orderChanged) setTargets(previous => {
              const next = { ...previous };
              for (const row of oneTime) delete next[row.id];
              return next;
            });
          }} />}
          {!!ready.length && (
            <label className="monitor-check version-confirm">
              <input
                type="checkbox"
                checked={consent}
                disabled={!choices.length || busy}
                onChange={(e) => setConsent(e.target.checked)}
              />
              Let Cask replace the selected files and keep each original as a
              backup.
            </label>
          )}
        </>
      )}
    </Review>
  );
}

type Subscription = Schema["SeasonFollow"] | Schema["MovieFollow"];

export function FollowRoute({follow, busy, refresh}: {
  follow: Subscription;
  busy: boolean;
  refresh: () => void;
}) {
  const [snapshot, setSnapshot] = useState<Subscription>();
  return <>
    <Button variant="secondary" disabled={busy} onClick={() => setSnapshot(follow)}>
      {follow.future_route ? "Change route" : "Route by tag"}
    </Button>
    {snapshot && <RouteReview follow={snapshot} close={() => {
      setSnapshot(undefined);
      refresh();
    }} />}
  </>;
}

function RouteReview({follow, close}: {follow: Subscription; close: () => void}) {
  const [profiles, setProfiles] = useState<Schema["QualityProfiles"]>();
  const [choice, setChoice] = useState<Schema["FutureRoute"]>();
  const [changed, setChanged] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const current = follow.future_route?.tag ?? "";
  const value = changed ? choice?.tag ?? "" : current;
  useEffect(() => {
    const ctrl = new AbortController();
    void authenticatedApiClient().then(c => c.GET("/api/v1/quality-profiles", {
      signal: ctrl.signal, cache: "no-store",
    })).then(({data}) => {
      if (!data) throw Error();
      if (!ctrl.signal.aborted) setProfiles(data);
    }).catch(() => {
      if (!ctrl.signal.aborted) setError("Could not load tag routes. Close and retry.");
    });
    return () => ctrl.abort();
  }, []);
  async function save() {
    setBusy(true);
    try {
      const api = await authenticatedApiClient();
      const {data, error} = await api.PUT("/api/v1/monitors/{id}", {
        params: {path: {id: follow.id}, header: {"If-Match": `"rev-${follow.revision}"`}},
        body: choice ? {action: "route_future", future_route: choice} : {action: "clear_route"},
      });
      if (data) close();
      else setError(error?.detail ?? "Could not change routing. Close and review again.");
    } catch {
      setError("Connection interrupted. Check the subscription before retrying.");
    } finally {
      setBusy(false);
    }
  }
  return <Review title="Subscription routing" commit={value ? "Save route" : "Use fixed settings"}
    busy={busy} error={error} close={close} apply={save} disabled={!profiles || value === current}>
    <strong>{"title" in follow ? follow.title + " · " + followScope(follow) : follow.name}</strong>
    <p>Fixed quality · {follow.quality}. Existing monitors, transfers and import permissions stay unchanged.</p>
    {profiles && <fieldset disabled={busy} className="quality-fields">
      <FuturePicker profiles={profiles} value={value}
        change={v => { setChoice(v); setChanged(true); }} scope="New monitors" />
    </fieldset>}
  </Review>;
}

export function MonitorFolder({monitor, busy, refresh}: {
  monitor: Monitor;
  busy: boolean;
  refresh: () => void;
}) {
  const [open, setOpen] = useState(false);
  const [loading, setLoading] = useState(false);
  const [review, setReview] = useState<Schema["MonitorFolder"]>();
  const [error, setError] = useState("");
  const path = {id: monitor.id};
  async function inspect() {
    setOpen(true);
    setLoading(true);
    setError("");
    setReview(undefined);
    try {
      const api = await authenticatedApiClient();
      const {data, error} = await api.GET("/api/v1/monitors/{id}/folder", {
        params: {path}, cache: "no-store",
      });
      if (!data) setError(error?.detail ?? "Could not check the folder.");
      else if (data.revision !== monitor.fulfillment.revision) setError("Monitor changed. Refresh and review again.");
      else setReview(data);
    } catch {
      setError("Could not reach the library.");
    } finally {
      setLoading(false);
    }
  }
  async function apply() {
    if (!review || busy || loading) return;
    setLoading(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const {data, error} = await api.PUT("/api/v1/monitors/{id}/folder", {
        params: {path, header: {"If-Match": '"rev-' + review.revision + '"'}},
        body: {token: review.token},
      });
      if (data) {
        setOpen(false);
        refresh();
      } else {
        setReview(undefined);
        setError(error?.detail ?? "Check the folder again.");
      }
    } catch {
      setReview(undefined);
      setError("Refresh Monitored to check the folder.");
    } finally {
      setLoading(false);
    }
  }
  const series = monitor.media.kind === "series";
  return <>
    <Button variant="secondary" disabled={busy || loading} onClick={inspect}>Review folder</Button>
    {open && <Review title="Repair library folder" busy={loading || busy} close={() => setOpen(false)}
      commit={!review ? "Check again" : review.action === "use_empty" ? "Use empty folder" : "Recreate folder"}
      apply={review ? apply : inspect} error={error}>
      <strong>{monitor.media.title} {series && "· Season " + monitor.media.season_number}</strong>
      {review ? <>
        <p>{review.action === "create_series" ? "The series folder is missing. Recreate the series and season folders?" :
          review.action === "use_empty" ? "Use the empty replacement at the recorded location?" :
          series ? "Recreate the missing season folder?" : "Recreate the missing movie folder?"}</p>
        <p>This updates {review.count} {review.count === 1 ? "monitor" : "monitors"}. Check the library mount before continuing. Restore videos separately after the folder is ready.</p>
        {review.backups > 0 && <p className="notice">Recorded backups will remain in Versions. Folder repair cannot recover those files.</p>}
      </> : loading && <p role="status">Checking the library folder…</p>}
    </Review>}
  </>;
}
