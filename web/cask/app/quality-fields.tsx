"use client";
import { SourceOrder, groupName, upgradeTarget } from "./source-order";
import { ManagerQuality } from "./manager-quality";
import { FormatTest } from "./format-test";
import { languageName, releaseLanguages } from "./format-languages";
import { describeCondition } from "./format-conditions";
import { CustomFormats, maxScore, maxWeight, validFormats } from "./custom-formats";
import { SelectField, SelectItem } from "@/components/ui/select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

import { useEffect, useRef, useState } from "react";
import { BookmarkPlus, Trash2 } from "lucide-react";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Schema = components["schemas"];
type Profiles = Schema["QualityProfiles"];
export type Limits = Omit<Schema["ReleaseProfile"], "name">;
const labels = [
 ["language_labels","Language","English, ENG"],
 ["audio_labels","Audio","Atmos, TrueHD, DTS-HD MA"],
 ["edition_labels","Edition","Extended, Director's Cut"],
 ["exclude_labels","Exclude","Dubbed, 3D"],
 ["prefer_labels","Custom score matches","IMAX, Hybrid"],
] as const;
const releaseLimits = [
  ["min_mib_per_minute", "Min MiB/min", 1024],
  ["max_mib_per_minute", "Max MiB/min", 1024],
  ["torrent_delay_minutes", "Torrent delay (min)", 10080],
  ["usenet_delay_minutes", "Usenet delay (min)", 10080],
] as const;
const weights = {
  score_custom: "Custom labels",
  score_web: "WEB",
  score_bluray: "Blu-ray",
  score_remux: "Remux",
  score_hdr: "HDR",
  score_dv: "Dolby Vision",
  score_atmos: "Atmos",
  score_lossless: "Lossless audio",
  score_repack: "Proper / repack",
  score_hevc: "HEVC",
  score_av1: "AV1",
  score_minimum: "Minimum score",
} as const;
const weightKeys = Object.keys(weights) as (keyof typeof weights)[];
const resolutions = ["720p", "1080p", "2160p"] as const;

function scoreRange(limits?: Limits) {
  const min = Math.max(0, limits?.score_minimum ?? 0) + 1;
  const labels = weightKeys.reduce((sum, key) =>
    key === "score_minimum" ? sum : sum + Math.max(0, limits?.[key] ?? 0), 0);
  const formats = (limits?.formats ?? []).reduce((sum, f) => sum + Math.max(0, f.points), 0);
  return { min, max: Math.min(maxScore, labels + formats) };
}

export function validUpgradeScore(limits: Limits | undefined, score: number) {
  if (score === 0) return true;
  const { min, max } = scoreRange(limits);
  return Number.isInteger(score) && score >= min && score <= max;
}

export function UpgradeScore({ limits, value, change, disabled, required }: {
  required?: boolean;
  limits?: Limits;
  value: string;
  change: (value: string) => void;
  disabled: boolean;
}) {
  const { min, max } = scoreRange(limits);
  if (!value && max < min) return required ? <small>Add positive points under Release scoring to set a target.</small> : null;
  const valid = (!required || Number(value) > 0) && validUpgradeScore(limits, Number(value));
  return (
    <div>
      <Label>
        Target score
        <Input type="number" min={0} max={max} step={1} value={value}
          placeholder={required ? "Required" : "Quality only"} disabled={disabled} aria-invalid={!valid}
          onChange={(e) => change(e.target.value)} />
      </Label>
      {max >= min ? (
        <small role={valid ? undefined : "alert"}>
          {!required && "Leave blank to stop at the quality target. "}Enter {min} to {max} points
          to keep searching there for better releases. Minimum gain per upgrade is {limits?.upgrade_delta || 1} points.
        </small>
      ) : <small role="alert">Clear this target or add points under Release scoring.</small>}
    </div>
  );
}

export function defaultLimits(series = false): Limits {
  return {
    quality: "1080p",
    min_seeders: 5,
    min_mib: series ? 100 : 500,
    max_gib: series ? 8 : 20,
    require_tmdb: true,
  };
}

// Explicitly pick only quality fields. A movie rule also contains connection and copy permissions.
export function snapshot(v: Limits): Limits {
  return {
    ...Object.fromEntries(weightKeys.map((k) => [k, v[k] || undefined])),
    ...Object.fromEntries(labels.map(([k])=>[k,v[k]||undefined])),
    ...Object.fromEntries(releaseLimits.map(([key]) => [key, v[key] || undefined])),
    formats: v.formats?.length ? v.formats : undefined,
    release_language: v.release_language || undefined,
    required_audio_languages: v.required_audio_languages || undefined,
    upgrade_delta: v.upgrade_delta || undefined,
    quality_cutoff: v.quality_cutoff,
    quality_tiers: v.quality_tiers?.length ? v.quality_tiers : undefined,
    quality: v.quality,
    fallback: v.fallback,
    last_choice: v.last_choice,
    codec: v.codec,
    min_seeders: v.min_seeders,
    min_mib: v.min_mib,
    max_gib: v.max_gib,
    require_tmdb: v.require_tmdb,
  };
}

export function order(v: Limits) {
  if (v.quality_tiers?.length) return v.quality_tiers.map(groupName).join(" \u2192 ") + " (cutoff " + upgradeTarget(v) + ")";
  return [v.quality, v.fallback, v.last_choice].filter(Boolean).join(" → ");
}
function validAudioLanguages(value?: string) {
  if (!value) return true;
  const tags = value.split(",");
  return value.length <= 100 && tags.length <= 8 && tags.every(tag =>
    /^ *original *$/i.test(tag) || /^ *(?!(?:und|mul|mis|zxx)\b)[a-z]{2,3}(?:-[a-z0-9]{2,8}){0,2} *$/i.test(tag));
}

export function validLimits(v: Limits) {
  return (
    (!v.release_language || releaseLanguages.includes(v.release_language)) &&
    validAudioLanguages(v.required_audio_languages) &&
    releaseLimits.every(([key, , max]) => {
      const n = v[key] ?? 0;
      return Number.isInteger(n) && n >= 0 && n <= max;
    }) &&
    (!v.max_mib_per_minute || (v.min_mib_per_minute ?? 0) <= v.max_mib_per_minute) &&
    validFormats(v.formats??[]) && Number.isInteger(v.upgrade_delta??0) &&
    (v.upgrade_delta??0)>=0 && (v.upgrade_delta??0)<=2*maxScore &&
    (!v.score_custom || !!v.prefer_labels) &&
    labels.every(([k])=>!v[k] || (v[k].length<=100 && v[k].split(",").every(x=>/[\p{L}\p{N}]/u.test(x)))) &&
    weightKeys.every(
      (k) => Number.isInteger(v[k] ?? 0) && Math.abs(v[k] ?? 0) <= (k === "score_minimum" ? maxScore : maxWeight),
    ) &&
    [v.min_seeders, v.min_mib, v.max_gib].every(Number.isInteger) &&
    v.min_seeders >= 1 &&
    v.min_seeders <= 10000 &&
    v.min_mib >= 1 &&
    v.max_gib >= 1 &&
    v.max_gib <= 512 &&
    v.min_mib <= v.max_gib * 1024
  );
}

export function profileChanges(saved: Limits, draft: Limits) {
  const changes: { key: keyof Limits; field: string; before: string; after: string }[] = [];
  function compare(key: keyof Limits, field: string, render: (limits: Limits) => string) {
    const before = render(saved);
    const after = render(draft);
    if (before !== after) changes.push({ key, field, before, after });
  }
  compare("quality", "Resolution order", order);
  compare("release_language", "Release language", v => v.release_language ? languageName(v.release_language) : "Any");
  compare("required_audio_languages", "Required audio languages", v => v.required_audio_languages || "Any");
  compare("codec", "Codec", (v) => v.codec ?? "Any");
  compare("min_seeders", "Min seeders", (v) => String(v.min_seeders));
  compare("min_mib", "Min size", (v) => v.min_mib + " MiB");
  compare("max_gib", "Max size", (v) => v.max_gib + " GiB");
  compare("require_tmdb", "Require TMDB ID", (v) => v.require_tmdb ? "Yes" : "No");
  compare("upgrade_delta", "Minimum upgrade gain", (v) => v.upgrade_delta ? String(v.upgrade_delta) : "Default (1)");
  for (const [key, title] of releaseLimits) {
    compare(key, title, (v) => v[key] ? String(v[key]) : "Off");
  }
  for (const [key, title] of labels) {
    if ((saved[key] || "") !== (draft[key] || "")) {
      changes.push({key, field: title, before: saved[key] || "—", after: draft[key] || "—"});
    }
  }
  for (const key of weightKeys) {
    compare(key, weights[key], (v) => String(v[key] ?? 0));
  }
  const count = Math.max(saved.formats?.length ?? 0, draft.formats?.length ?? 0);
  for (let i = 0; i < count; i++) {
    compare("formats", "Format " + (i + 1), (v) => {
      const f = v.formats?.[i];
      if (!f) return "—";
      const action = f.mode === "score" ? f.points + " points" :
        f.mode === "require" ? "Require" : "Block";
      return [
        f.name,
        action,
        ...(f.conditions?.length ? f.conditions.map(describeCondition) :
          [(f.regex ? "Pattern " : f.all ? "All of " : "Any of ") + f.labels]),
        ...(f.groups ?? []).map((g) => "And any of " + g),
        ...(f.primary_except ? ["Skip primary for " + f.primary_except] : []),
        ...(f.alternatives ?? []).map(({ groups, except }) =>
          "Or " + groups.map(g => "any of (" + g + ")").join(" and ") + (except ? " unless " + except : "")),
        ...(f.except ? ["Exclude format for " + f.except] : []),
      ].join(" · ");
    });
  }
  return changes;
}

export function QualityFields({
  value: v,
  change,
  perFileResolution = false,
  allowSourceOrder = !perFileResolution,
  portable = false,
  series = false,
  usenet = false,
  future,
}: {
  future?: {choice?: Schema["FutureRoute"]; change: (v?: Schema["FutureRoute"]) => void; whole: boolean};
  value: Limits;
  change: (v: Limits) => void;
  perFileResolution?: boolean;
  allowSourceOrder?: boolean;
  portable?: boolean;
  series?: boolean;
  usenet?: boolean;
}) {
  const [readSeries, setReadSeries] = useState(series);
  const managerSeries = portable ? readSeries : series;
  const [profiles, setProfiles] = useState<Profiles>();
  const [selected, select] = useState("");
  const [action, setAction] = useState<"save" | "delete" | "update" | "restore">();
  const [restore, setRestore] = useState<Schema["ProfileVersion"]>();
  const [name, setName] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [attempt, reload] = useState(0);
  useEffect(() => {
    const ctrl = new AbortController();
    async function load() {
      try {
        const c = await authenticatedApiClient();
        const { data } = await c.GET("/api/v1/quality-profiles", {
          signal: ctrl.signal,
          cache: "no-store",
        });
        if (ctrl.signal.aborted) return;
        if (!data) throw Error();
        setProfiles(data);
      } catch {
        if (!ctrl.signal.aborted)
          setError("Could not load profiles. Custom settings still work.");
      }
    }
    void load();
    return () => ctrl.abort();
  }, [attempt]);
  const current = profiles?.items.find((p) => p.name === selected);
  const existing = restore && profiles?.items.find(
    (p) => p.name.toLowerCase() === restore.profile.name.toLowerCase(),
  );
  const restoreChanges = restore
    ? profileChanges(existing ?? defaultLimits(series), restore.profile)
    : [];
  const changes = current ? profileChanges(current, v) : [];
  const modified = changes.length > 0;
  function reset() {
    setAction(undefined);
    setRestore(undefined);
    setName("");
    setNotice("");
    if (profiles) setError("");
  }
  function edit(p: Partial<Limits>) {
    reset();
    change({ ...snapshot(v), ...p });
  }
  async function save() {
    if (!profiles || busy || !action) return;
    const adding = action === "save" || (!!restore && !existing);
    const target = restore ? existing?.name ?? restore.profile.name : adding ? name.trim() : selected;
    if (
      adding &&
      (!target ||
        profiles.items.some(
          (p) => p.name.toLowerCase() === target.toLowerCase(),
        ))
    )
      return setError("Choose a new profile name.");
    const profile = { ...snapshot(restore?.profile ?? v), name: target };
    const items = adding
      ? [...profiles.items, profile]
      : action === "delete"
        ? profiles.items.filter((p) => p.name !== selected)
        : profiles.items.map((p) => (p.name === target ? profile : p));
    setBusy(true);
    setError("");
    try {
      const c = await authenticatedApiClient();
      const { data, error } = await c.PUT("/api/v1/quality-profiles", {
        body: { items },
        params: { header: { "If-Match": `"rev-${profiles.revision}"` } },
      });
      if (!data) return setError(error?.detail ?? "Could not save profiles.");
      setProfiles(data);
      if (!restore) select(action === "delete" ? "" : target);
      reset();
      setNotice(
        restore
          ? "Profile restored. Editor and existing rules are unchanged."
          : action === "delete"
          ? "Profile deleted. Existing rules are unchanged."
          : "Profile saved. Existing rules are unchanged.",
      );
    } catch {
      setError("Could not save profiles. Reload to check your changes.");
    } finally {
      setBusy(false);
    }
  }
  const valid = validLimits(v);
  return (
    <fieldset className="quality-fields" disabled={busy}>
      {portable&&profiles&&!action&&<ProfileTransfer key={profiles.revision} profiles={profiles} lock={setBusy} saved={next=>{
        reset();
        setProfiles(next);
        setNotice("Profiles imported. Your current draft is unchanged.");
      }}/>}
      <div className="profile-bar">
        <Label>
          Quality profile
          <SelectField
            value={selected}
            onValueChange={(next) => {
              const choice = profiles?.items.find(
                (p) => p.name === next,
              );
              reset();
              select(next);
              change(snapshot(choice ?? defaultLimits(series)));
            }}
          >
            <SelectItem value="">Custom</SelectItem>
            {profiles?.items.filter(p => allowSourceOrder || !p.quality_tiers?.length).map((p) => (
              <SelectItem key={p.name} value={p.name}>
                {p.name}
                {p.name === selected && modified ? " (edited)" : ""}
              </SelectItem>
            ))}
          </SelectField>
        </Label>
        <div className="profile-actions">
          {modified && current && (
            <Button
              type="button"
              variant="ghost"
              onClick={() => {
                reset();
                change(snapshot(current));
              }}
            >
              Discard edits
            </Button>
          )}
          {modified && (
            <Button
              type="button"
              disabled={!valid}
              variant="secondary"
              onClick={() => {
                reset();
                setAction("update");
              }}
            >
              Update
            </Button>
          )}
          <Button
            type="button"
            variant="secondary"
            disabled={!profiles || !valid || profiles.items.length >= 16}
            onClick={() => {
              reset();
              setAction("save");
            }}
          >
            <BookmarkPlus size={16} />
            {selected ? "Save as" : "Save profile"}
          </Button>
          {current && (
            <Button
              type="button"
              variant="secondary"
              aria-label="Delete profile"
              onClick={() => {
                reset();
                setAction("delete");
              }}
            >
              <Trash2 size={16} />
            </Button>
          )}
        </div>
      </div>
      {profiles && profiles.items.length > 0 && !action && (
        <TagRoutes key={profiles.revision} profiles={profiles} lock={setBusy} saved={next => {
          reset();
          setProfiles(next);
          setNotice("Tag routes saved. Apply them in Wanted → Bulk actions.");
        }} />
      )}
      {profiles && future && (!!profiles.tag_routes?.length || future.choice) && (
        <FuturePicker profiles={profiles} value={future.choice?.tag ?? ""} change={future.change}
          stale={!!future.choice && future.choice.revision !== profiles.revision}
          scope={future.whole ? "All episodes added by this subscription" : "Only future additions, excluding the current selection"} />
      )}
      {!!profiles?.history?.length && !action && (
        <details className="score-editor">
          <summary>Profile history <small>{profiles.history.length} of 20</small></summary>
          <p>Restore a saved profile without changing the editor, active rules or monitors.</p>
          {profiles.history.map((version, i) => (
            <div className="profile-version" key={i}>
              <div>
                <strong>{version.profile.name} · v{version.revision}</strong>
                <small>{version.deleted ? "Deleted" : "Updated"} {new Date(version.archived_at).toLocaleString()}</small>
              </div>
              <Button
                type="button"
                variant="secondary"
                aria-label={`Review ${version.profile.name} version ${version.revision}`}
                onClick={() => {
                  reset();
                  setRestore(version);
                  setAction("restore");
                }}
              >
                Review
              </Button>
            </div>
          ))}
        </details>
      )}
      {action && (
        <div className="profile-prompt">
          {restore ? (
            <>
              <strong>Restore “{restore.profile.name}” from v{restore.revision}?</strong>
              {!existing && <p>This recreates the profile. Differences below compare it with the default settings for this editor.</p>}
              {!existing && profiles && profiles.items.length >= 16 && <p role="alert">Make room for another profile before restoring.</p>}
              {existing && !restoreChanges.length && <p>This version matches the saved profile.</p>}
            </>
          ) : action === "save" ? (
            <Label>
              Profile name
              <Input
                autoFocus
                maxLength={40}
                value={name}
                onChange={(e) => setName(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") {
                    e.preventDefault();
                    void save();
                  }
                }}
                placeholder="Living room"
              />
            </Label>
          ) : (
            <strong>
              {action === "update" ? "Update" : "Delete"} “{selected}”?
            </strong>
          )}
          {action === "delete" && profiles?.tag_routes?.some(r => r.profile === selected) &&
            <p>Deleting this profile also removes its Wanted tag routes.</p>}
          {(action === "update" || restore) && (
            <dl className="profile-diff" aria-label="Profile changes">
              {(restore ? restoreChanges : changes).map(({ field, before, after }) => (
                <div key={field}>
                  <dt>{field}</dt>
                  <dd><span>{restore && !existing ? "Default" : "Saved"}</span>{before}</dd>
                  <dd><span>New</span>{after}</dd>
                </div>
              ))}
            </dl>
          )}
          <p>
            Saved profiles only apply when you select them. Current monitors and
            download rules stay unchanged.
          </p>
          <div className="profile-actions">
            <Button type="button" variant="secondary" onClick={reset}>
              Cancel
            </Button>
            <Button
              type="button"
              disabled={restore
                ? existing ? !restoreChanges.length : (profiles?.items.length ?? 16) >= 16
                : action === "save" && !name.trim()}
              onClick={() => void save()}
            >
              {restore
                ? "Confirm restore"
                : action === "delete"
                ? "Confirm deletion"
                : action === "update"
                  ? "Confirm update"
                  : "Save"}
            </Button>
          </div>
        </div>
      )}
      {error && (
        <div role="alert" className="profile-error">
          {error}{" "}
          <Button
            type="button"
            variant="secondary"
            onClick={() => {
              reset();
              setError("");
              setProfiles(undefined);
              select("");
              reload((n) => n + 1);
            }}
          >
            Reload profiles
          </Button>
        </div>
      )}
      {notice && <p role="status">{notice}</p>}
      {portable && <Label>
        Read quality orders from
        <SelectField value={managerSeries ? "series" : "movie"} onValueChange={next => setReadSeries(next === "series")}>
          <SelectItem value="movie">Radarr</SelectItem>
          <SelectItem value="series">Sonarr</SelectItem>
        </SelectField>
      </Label>}
      {allowSourceOrder && <ManagerQuality key={managerSeries ? "series" : "movie"} series={managerSeries} limits={v} edit={edit}/>}
      {allowSourceOrder && <SourceOrder value={v} edit={edit}/>}
      {!!v.quality_tiers?.length && <div>
        <p><strong>Allowed releases, best first</strong></p>
        <p>{order(v)}</p>
        <p>Only listed sources and resolutions qualify. A plain WEB label requires WEB-DL and WEBRip in the same group.</p>
        <Button type="button" variant="secondary" onClick={() => edit({ quality_tiers: undefined, quality_cutoff: undefined })}>Use resolutions only</Button>
      </div>}
      {!perFileResolution && !v.quality_tiers?.length && <fieldset className="resolution">
        <legend>Preferred resolution</legend>
        {resolutions.map((q) => (
          <Label key={q}>
            <input
              type="radio"
              name="resolution"
              value={q}
              checked={v.quality === q}
              onChange={() => {
                const rest = [v.fallback, v.last_choice].filter(
                  (x) => x && x !== q,
                );
                edit({ quality: q, fallback: rest[0], last_choice: rest[1] });
              }}
            />
            {q}
          </Label>
        ))}
      </fieldset>}
      <div className="quality-grid">
        {!perFileResolution && !v.quality_tiers?.length && <Label>
          Fallback
          <SelectField
            value={v.fallback ?? ""}
            onValueChange={(next) =>
              edit({
                fallback: (next || undefined) as Limits["fallback"],
                last_choice: undefined,
              })
            }
          >
            <SelectItem value="">None</SelectItem>
            {resolutions
              .filter((q) => q !== v.quality)
              .map((q) => (
                <SelectItem key={q} value={q}>{q}</SelectItem>
              ))}
          </SelectField>
        </Label>}
        {!perFileResolution && !v.quality_tiers?.length && v.fallback && (
          <Label>
            Last choice
            <SelectField
              value={v.last_choice ?? ""}
              onValueChange={(next) =>
                edit({
                  last_choice: (next ||
                    undefined) as Limits["last_choice"],
                })
              }
            >
              <SelectItem value="">None</SelectItem>
              {resolutions
                .filter((q) => q !== v.quality && q !== v.fallback)
                .map((q) => (
                  <SelectItem key={q} value={q}>{q}</SelectItem>
                ))}
            </SelectField>
          </Label>
        )}
        <Label>
          Video codec
          <SelectField
            value={v.codec ?? ""}
            onValueChange={(next) =>
              edit({ codec: (next || undefined) as Limits["codec"] })
            }
          >
            <SelectItem value="">Any</SelectItem>
            <SelectItem value="h264">H.264</SelectItem>
            <SelectItem value="h265">HEVC</SelectItem>
            <SelectItem value="av1">AV1</SelectItem>
          </SelectField>
        </Label>
      </div>
      {((!v.quality_tiers?.length && v.fallback) || v.codec) && (
        <p>
          {!v.quality_tiers?.length && v.fallback && "The first eligible resolution wins immediately. "}
          {v.codec && "Releases need a clear codec label."}
        </p>
      )}
      <div className="quality-grid">
        {(
          [
            ["min_seeders", "Min seeders", 10000],
            ["min_mib", "Min MiB", 524288],
            ["max_gib", "Max GiB", 512],
          ] as const
        ).filter(([key])=>!usenet||key!=="min_seeders").map(([key, label, max]) => (
          <Label key={key}>
            {label}
            <Input
              type="number"
              min={1}
              max={max}
              required
              value={v[key] || ""}
              onChange={(e) => edit({ [key]: Number(e.target.value) })}
            />
          </Label>
        ))}
      </div>
      <details className="score-editor">
        <summary>Runtime and delays <small>{releaseLimits.some(([key]) => v[key]) ? "Custom" : "Off"}</small></summary>
        <p>Size per minute uses TMDB runtime for the entire release. Both the total and per-minute limits must pass. Missing runtime blocks a match when either rate is set.</p>
        <div className="quality-grid">
          {releaseLimits.map(([key, label, max]) => (
            <Label key={key}>
              {label}
              <Input type="number" min={0} max={max} placeholder="Off"
                value={v[key] ?? ""}
                onChange={(e) => edit({ [key]: e.target.value === "" ? undefined : e.target.valueAsNumber })}
              />
            </Label>
          ))}
        </div>
        <small>Delays require a publication date. Other eligible releases can still win. Leave blank or use zero to disable. Maximum 1,024 MiB/min and 7 days (10,080 minutes).</small>
        {!!v.max_mib_per_minute && (v.min_mib_per_minute ?? 0) > v.max_mib_per_minute &&
          <p role="alert">Maximum size per minute must be at least the minimum.</p>}
      </details>
      <details className="score-editor">
        <summary>Release labels <small>{v.release_language ? languageName(v.release_language) : labels.some(([key])=>v[key])?"Custom":"Any"}</small></summary>
        <Label>Release language
          <SelectField value={v.release_language ?? ""} onValueChange={value => edit({release_language: value || undefined})}>
            <SelectItem value="">Any language</SelectItem>
            {releaseLanguages.map(code => <SelectItem key={code} value={code}>{languageName(code)}</SelectItem>)}
          </SelectField>
        </Label>
        <small>Only releases listing this language qualify, regardless of score. Original language uses TMDB. A bare MULTI label cannot confirm a language. Use Audio verification to check track tags before import.</small>
        <p>Match phrases in the release name after the title. Commas separate alternatives within each field. Every filled language, audio and edition field must match.</p>
        <div className="quality-grid">
          {labels.map(([key,label,placeholder])=>
            <Label key={key}>{label}
              <Input maxLength={100} value={v[key]??""} placeholder={placeholder} onChange={e=>edit({[key]:e.target.value||undefined})}/>
            </Label>)}
        </div>
        <small>Exclusions always win. Set points for Custom labels under Release scoring. File contents can differ from release names.</small>
      </details>
      <details className="score-editor">
        <summary>Audio verification <small>{v.required_audio_languages || "Off"}</small></summary>
        <Label>Required audio languages
          <Input maxLength={100} value={v.required_audio_languages ?? ""} placeholder="en, ja"
            onChange={e=>edit({required_audio_languages:e.target.value || undefined})}/>
        </Label>
        <small>Enter <code>original</code> to require the language listed by TMDB. Enter up to eight comma-separated language codes. Each needs a tagged audio track. Tracks identified as commentary do not count. A regional tag like pt-BR satisfies pt. Cask checks tags after download, before importing. It cannot confirm the spoken language.</small>
        {!validAudioLanguages(v.required_audio_languages) && <p role="alert">Use language codes such as en, jpn or pt-BR, or enter original. Remove empty or unknown tags.</p>}
      </details>
      <CustomFormats formats={v.formats??[]} change={formats=>edit({formats:formats.length?formats:undefined})} />
      <details className="score-editor">
        <summary>
          Release scoring{" "}
          <small>{weightKeys.some((k) => v[k]) ? "Custom" : "Off"}</small>
        </summary>
        <p>
          Within each quality group or resolution, higher scores win. Each label counts once. A
          negative weight lowers the score. Set a minimum to reject lower
          totals.
        </p>
        <Label>Minimum upgrade gain
          <Input type="number" min={0} max={2 * maxScore} step={1} placeholder="1" value={v.upgrade_delta??""}
            onChange={e=>edit({upgrade_delta:e.target.value===""?undefined:e.target.valueAsNumber})}/>
        </Label>
        <p>Minimum extra points to replace an import in the same group or resolution. Zero uses one point. Applies only to monitors with a score target.</p>
        <div className="score-grid">
          {weightKeys.map((key) => (
            <Label key={key}>
              {weights[key]}
              <Input
                type="number"
                min={key === "score_minimum" ? -maxScore : -maxWeight}
                max={key === "score_minimum" ? maxScore : maxWeight}
                step={1}
                placeholder="0"
                value={v[key] ?? ""}
                onChange={(e) =>
                  edit({
                    [key]:
                      e.target.value === ""
                        ? undefined
                        : e.target.valueAsNumber,
                  })
                }
              />
            </Label>
          ))}
        </div>
        <Button
          type="button"
          variant="secondary"
          onClick={() =>
            edit({...Object.fromEntries(weightKeys.map((k) => [k, undefined])),upgrade_delta:undefined})
          }
        >
          Reset scoring
        </Button>
      </details>
      <FormatTest limits={snapshot(v)} valid={valid}/>
      {!valid && (
        <p className="profile-error">
          Check the size range, seeders and scores. Use whole numbers and at most 10,000 points per weight.
          Enter a phrase between commas and supply labels for any custom score.
        </p>
      )}
      <Label className="automation-check">
        <input
          type="checkbox"
          checked={v.require_tmdb}
          onChange={(e) => edit({ require_tmdb: e.target.checked })}
        />
        Require an exact TMDB ID
      </Label>
      {!v.require_tmdb && (
        <p>
          Allow missing IDs when the title and year match. Conflicting IDs are
          always skipped.
        </p>
      )}
    </fieldset>
  );
}

export function ProfileSettings() {
  const [draft, setDraft] = useState<Limits>(() => defaultLimits());
  return (
    <main className="library preferences">
      <div className="heading-row">
        <div>
          <h1>Quality profiles</h1>
          <p className="muted">Build reusable defaults for movies and series. Saved changes leave active rules and monitors untouched.</p>
        </div>
      </div>
      <section className="surface profile-settings">
        <QualityFields value={draft} change={setDraft} portable/>
      </section>
    </main>
  );
}

const starters: Schema["ProfilePack"] = {
  format: "cask.quality.v1",
  items: [
    { ...defaultLimits(), name: "Movie · HD", fallback: "720p", score_bluray: 20, score_web: 10 },
    { ...defaultLimits(true), name: "Series · HD", fallback: "720p", score_web: 20, score_repack: 10 },
    { ...defaultLimits(), name: "Movie · UHD", quality: "2160p", fallback: "1080p", max_gib: 60, score_hdr: 15, score_lossless: 10 },
    { ...defaultLimits(true), name: "Series · Compact", quality: "720p", max_gib: 2, score_hevc: 10 },
  ],
};

function ProfileTransfer({profiles, saved, lock}:{
  profiles: Profiles;
  saved: (p: Profiles) => void;
  lock: (busy: boolean) => void;
}) {
  const [review, setReview] = useState<Schema["ProfileReview"]>();
  const [checked, setChecked] = useState<string[]>([]);
  const [error, setError] = useState("");

  const input = useRef<HTMLInputElement>(null);
  const [overrides, setOverrides] = useState(new Map<string, string[]>());

  async function shared() {
    lock(true);
    setReview(undefined);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = await api.GET("/api/v1/quality-profiles/presets", { cache: "no-store" });
      if (!data?.digest) return setError(error?.detail ?? "Could not read shared presets.");
      if (data.revision !== profiles.revision) return setError("Saved profiles changed. Reload before syncing.");
      setOverrides(new Map(profiles.overrides?.map(p => [p.name, p.keep ?? []])));
      setChecked([]);
      setReview(data);
    } catch {
      setError("Could not reach shared presets.");
    } finally {
      lock(false);
    }
  }

  function download() {
    const pack: Schema["ProfilePack"] = {
      format: "cask.quality.v1",
      items: profiles.items.map(p=>({ name:p.name, ...snapshot(p) })),
    };
    const url = URL.createObjectURL(new Blob([JSON.stringify(pack)], {type:"application/json"}));
    const link = document.createElement("a");
    link.href = url;
    link.download = "cask-quality.json";
    link.click();
    window.setTimeout(()=>URL.revokeObjectURL(url), 1000);
  }

  async function inspect(file?: File) {
    lock(true);
    setReview(undefined);

    setError("");
    try {
      if (file && file.size > 1024 * 1024) return setError("Choose a file up to 1 MiB.");
      const body = file ? JSON.parse(await file.text()) : starters;
      if (body?.format !== starters.format || !Array.isArray(body.items))
        return setError("Choose a Cask quality profile file.");
      const api = await authenticatedApiClient();
      const { data, error } = await api.POST("/api/v1/quality-profiles/review", {body});
      if (!data) return setError(error?.detail ?? "Could not validate profiles.");
      if (data.revision !== profiles.revision) return setError("Profiles changed. Reload before reviewing.");
      setReview(data);
      setChecked(data.items.filter(row=>!row.existing).map(row=>row.profile.name));
    } catch (e) {
      setError(e instanceof SyntaxError ? "Invalid JSON file." : "Could not review this file.");
    } finally {
      lock(false);
    }
  }

  const rows = review?.items.map(({profile,existing})=>{
    const previous = profiles.items.find(p=>p.name===existing);
    const diff = profileChanges(previous??defaultLimits(),profile);
    const keep = previous && review.digest ? overrides.get(previous.name) ?? [] : [];
    const fields = new Map<string,string>();
    for (const change of diff) fields.set(change.key, change.key === "formats" ? "Custom formats" : change.field);
    for (const key of keep) if (!fields.has(key)) fields.set(key, key.replaceAll("_"," "));
    return {profile,previous,diff,keep,fields};
  }) ?? [];
  const selected = rows.filter(row=>checked.includes(row.profile.name));
  const total = profiles.items.length + selected.filter(row=>!row.previous).length;

  async function apply() {
    if (!review || review.revision!==profiles.revision || !selected.length || total>16) return;
    const items = [...profiles.items];
    for (const {profile,previous} of selected) {
      if (previous) items[items.indexOf(previous)] = {...profile, name:previous.name};
      else items.push(profile);
    }
    setError("");
    lock(true);
    try {
      const api = await authenticatedApiClient();
      const params = {header:{"If-Match":`"rev-${review.revision}"`}};
      const { data, error } = review.digest
        ? await api.PUT("/api/v1/quality-profiles/presets", {
            body: {digest: review.digest, choices: selected.map(({profile,keep}) => ({name:profile.name,keep}))},
            params,
          })
        : await api.PUT("/api/v1/quality-profiles", {body:{items},params});
      if (!data) return setError(error?.detail ?? "Could not import profiles.");
      setReview(undefined);

      saved(data);
    } catch {
      setError("Could not confirm import. Reload to check saved profiles.");
    } finally {
      lock(false);
    }
  }

  return <div className="profile-prompt">
    <strong>Profile library · {profiles.items.length} of 16</strong>
    <p>Share saved quality settings without connections, credentials or history. Review the differences before saving.</p>
    <div className="profile-actions">
      <Button type="button" variant="secondary" onClick={()=>void inspect()}>Starter profiles</Button>
      <Button type="button" variant="secondary" onClick={()=>input.current?.click()}>Import JSON</Button>
      <Button type="button" variant="secondary" onClick={()=>void shared()}>Review shared presets</Button>
      <input hidden ref={input} type="file" accept=".json,application/json" aria-label="Quality profile file"
        onChange={e=>{const file=e.target.files?.[0];e.target.value="";if(file)void inspect(file);}}/>
      <Button type="button" variant="secondary" disabled={!profiles.items.length} onClick={download}>Export JSON</Button>
    </div>

    {error&&<p role="alert" className="profile-error">{error}</p>}
    {review&&<>
      <p>New profiles are compared with the movie defaults. Existing profiles stay unchanged unless you select their replacements.</p>
      {review.digest && <p>Sync selected profiles from quality-presets.json. Check fields to keep their saved values on this and future syncs. Active rules and monitors stay unchanged.</p>}
      {rows.map(({profile,previous,diff,fields,keep})=><div key={profile.name} className="profile-choice">
        <Label className="automation-check">
          <input type="checkbox" checked={checked.includes(profile.name)} disabled={!!previous&&!diff.length&&!review.digest}
            onChange={e=>setChecked(e.target.checked?[...checked,profile.name]:checked.filter(n=>n!==profile.name))}/>
          {previous?(review.digest?"Sync ":diff.length?"Replace ":"Unchanged ")+previous.name:"Add "+profile.name}
        </Label>
        <small>{order(profile)} · {profile.min_mib} MiB to {profile.max_gib} GiB · {profile.min_seeders} seeders</small>
        {review.digest && previous && fields.size>0 && <fieldset disabled={!checked.includes(profile.name)}>
          <legend>Keep local settings</legend>
          {Array.from(fields, ([key,title])=>(
            <Label key={key} className="automation-check">
              <input type="checkbox" checked={keep.includes(key)}
                onChange={e=>setOverrides(new Map(overrides).set(previous.name,
                  e.target.checked ? [...keep,key] : keep.filter(k=>k!==key)))}/>
              Keep {title}
            </Label>
          ))}
        </fieldset>}
        {!!diff.length&&<details>
          <summary>{diff.length} {diff.length===1?"difference":"differences"}</summary>
          <dl className="profile-diff">{diff.map(change=><div key={change.field}>
            <dt>{change.field}</dt>
            <dd><span>{previous?"Saved":"Default"}</span>{change.before}</dd>
            <dd><span>{keep.includes(change.key)?"Skipped":"New"}</span>{change.after}</dd>
          </div>)}</dl>
        </details>}
      </div>)}
      {total>16&&<p role="alert">Deselect {total-16} new profiles to fit the library.</p>}
      <div className="profile-actions">
        <Button type="button" variant="secondary" onClick={()=>{setReview(undefined);setError("");}}>Cancel import</Button>
        <Button type="button" disabled={!selected.length||total>16} onClick={()=>void apply()}>{review.digest?"Sync":"Import"} selected ({selected.length})</Button>
      </div>
    </>}
  </div>;
}

function TagRoutes({profiles, lock, saved}: {
  profiles: Profiles;
  lock: (busy: boolean) => void;
  saved: (next: Profiles) => void;
}) {
  const [tag, setTag] = useState("");
  const [profile, setProfile] = useState("");
  const [error, setError] = useState("");
  const routes = profiles.tag_routes ?? [];
  const current = routes.find(r => r.tag === tag);
  async function save(next: typeof routes) {
    lock(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const {data, error} = await api.PUT("/api/v1/quality-profiles", {
        body: {items: profiles.items, tag_routes: next},
        params: {header: {"If-Match": `"rev-${profiles.revision}"`}},
      });
      if (data) saved(data);
      else setError(error?.detail ?? "Could not save tag routes.");
    } catch {
      setError("Refresh to check whether the route was saved.");
    } finally {
      lock(false);
    }
  }
  return (
    <details className="score-editor">
      <summary>Wanted tag routes <small>{routes.length} of 128</small></summary>
      <p>Map an exact tag to a saved quality profile. In Wanted, use Bulk actions → Apply profiles by tag to review and apply these settings. Adding labels alone leaves searches unchanged.</p>
      {routes.map(r => (
        <div key={r.tag} className="profile-version">
          <div>{r.tag} → {r.profile}</div>
          <Button type="button" variant="ghost" aria-label={"Remove route for " + r.tag}
            onClick={() => void save(routes.filter(row => row.tag !== r.tag))}>Remove</Button>
        </div>
      ))}
      <Label>Wanted tag
        <Input value={tag} maxLength={32} placeholder="family-night"
          onChange={e => setTag(e.target.value.toLowerCase())}
          onKeyDown={e => { if (e.key === "Enter") e.preventDefault(); }}/>
      </Label>
      <Label>Route to profile
        <SelectField value={profile} onValueChange={setProfile} aria-label="Route to profile">
          <SelectItem value="">Choose a profile</SelectItem>
          {profiles.items.map(p => <SelectItem key={p.name} value={p.name}>{p.name}</SelectItem>)}
        </SelectField>
      </Label>
      {tag && !/^[a-z0-9][a-z0-9_-]{0,31}$/.test(tag) &&
        <p role="alert">Start with a letter or digit. Only letters, digits, hyphens and underscores are allowed.</p>}
      <Button type="button" variant="secondary"
        disabled={!/^[a-z0-9][a-z0-9_-]{0,31}$/.test(tag) || !profile || current?.profile === profile || (!current && routes.length >= 128)}
        onClick={() => void save([...routes.filter(r => r.tag !== tag), {tag, profile}])}>
        {current ? "Replace route for " + tag : "Save tag route"}
      </Button>
      {error && <p role="alert">{error}</p>}
    </details>
  );
}

export function FuturePicker({profiles, value, change, scope, stale}: {
  profiles: Profiles;
  value: string;
  change: (v?: Schema["FutureRoute"]) => void;
  scope: string;
  stale?: boolean;
}) {
  const routes = profiles.tag_routes ?? [];
  const route = routes.find(r => r.tag === value);
  const profile = profiles.items.find(p => p.name === route?.profile);
  return (
    <div className="air-options">
      <Label>Automatic tag route
        <SelectField aria-label="Automatic tag route" value={value}
          onValueChange={tag => change(tag ? {tag, revision: profiles.revision} : undefined)}>
          <SelectItem value="">Use fixed subscription settings</SelectItem>
          {value && !route && <SelectItem value={value}>{value} · Missing route</SelectItem>}
          {routes.map(r => <SelectItem key={r.tag} value={r.tag}>{r.tag} → {r.profile}</SelectItem>)}
        </SelectField>
      </Label>
      {stale && <small role="alert">Profiles changed. Select fixed settings and choose the route again.</small>}
      {value && <small>{scope} will receive the tag and its latest mapped profile. If the route is missing or incompatible, additions wait for review.</small>}
      {profile && <small>{profile.name} · {order(profile)} · {profile.min_mib} MiB to {profile.max_gib} GiB · {profile.codec || "Any codec"} · Minimum score {profile.score_minimum ?? 0}</small>}
      {!routes.length && <small>Set up Wanted tag routes in a quality profile editor.</small>}
    </div>
  );
}
