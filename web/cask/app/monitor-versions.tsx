"use client";
import { useScoreBaselines } from "./score-baseline";
import { InstalledSource, sourceOptions } from "./installed-source";
import { ImportUpgradeFields, useImportUpgrades } from "./import-upgrades";
import { useEffect, useState } from "react";
import { UpgradeScore, validUpgradeScore } from "./quality-fields";
import { EmbeddedTracks } from "./embedded-tracks";
import { Button } from "@/components/ui/button";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { Review, UpgradeFilename, versionDetails, videoSize } from "./monitor-maintenance";

type Schema = components["schemas"];
type Monitor = Schema["Monitor"];

export function MonitorVersions({
  monitor,
  busy,
  refresh,
}: {
  monitor: Monitor;
  busy: boolean;
  refresh: () => void;
}) {
  const [snapshot, setSnapshot] = useState<Monitor>();
  if (!snapshot && !monitor.can_switch && !monitor.can_adopt) return null;
  return (
    <>
      <Button
        variant="secondary"
        disabled={busy}
        onClick={() => setSnapshot(monitor)}
      >
        {monitor.can_switch ? "Versions" : "Upgrade file"}
      </Button>
      {snapshot && (
        <VersionsDialog
          monitor={snapshot}
          close={() => {
            setSnapshot(undefined);
            refresh();
          }}
        />
      )}
    </>
  );
}

function VersionsDialog({
  monitor,
  close,
}: {
  monitor: Monitor;
  close: () => void;
}) {
  const [info, setInfo] = useState<Schema["FileVersions"]>();
  const [choice, select] = useState("");
  const [action, setAction] = useState<"switch" | "pin" | "unpin" | "trash" | "restore" | "purge" | "recover">("switch");
  const selected = info?.backups.find(v => v.id === choice);
  const [score, setScore] = useState("");
  const baselines = useScoreBaselines(() => setConsent(false));
  const oneTime = !!monitor.import_only && !!info?.adoption;
  const imports = useImportUpgrades(oneTime, monitor.media.kind === "series");
  const limits = oneTime ? imports.limits : monitor.rule;
  const ordered = !!info?.adoption && !!limits?.quality_tiers?.length;
  const origin = ordered && info && limits ? sourceOptions(info.active, limits).find(v => v.origin === choice)?.origin : undefined;
  const baseline = info?.adoption && !ordered && choice === "score" ? baselines.baseline(info.active, limits, Number(score)) : undefined;
  const validScore = imports.ready && validUpgradeScore(limits, Number(score)) &&
    (!info?.adoption || (ordered ? !!origin : choice === "score" ? !!baseline :
      info.active.quality !== "2160p" && ["1080p", "2160p", "2160p_via_1080p"].includes(choice)));
  const [keep, setKeep] = useState("0");
  const [percent, setPercent] = useState("0");
  const [consent, setConsent] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const id = monitor.id;
  useEffect(() => {
    const abort = new AbortController();
    async function load() {
      try {
        const c = await authenticatedApiClient();
        const { data, error } = await c.GET("/api/v1/monitors/{id}/versions", {
          params: { path: { id } },
          signal: abort.signal,
          cache: "no-store",
        });
        if (abort.signal.aborted) return;
        if (!data) setError(error?.detail ?? "Could not inspect the video.");
        else if (
          data.revision !== monitor.fulfillment.revision ||
          data.adoption !== !!monitor.can_adopt
        )
          setError("Monitor changed. Reopen to review the current file.");
        else { setInfo(data); setKeep(String(data.keep_backups ?? 0)); }
      } catch {
        if (!abort.signal.aborted)
          setError("Could not reach the library. Try again.");
      }
    }
    void load();
    return () => abort.abort();
  }, [id, monitor]);
  async function save() {
    if (!info || !choice || !consent || !validScore) return;
    setBusy(true);
    setError("");
    const body: Schema["VersionAction"] = info.adoption
      ? {
          action: "adopt",
          import_rule: imports.rule,
          upgrade_score: Number(score) || undefined,
          target: ordered ? "source_order" : choice as Schema["VersionAction"]["target"],
          baseline,
          installed_source: origin,
          version_id: info.active.id,
          replacement_stem: info.active.replacement_stem,
        }
      : choice === "retention"
        ? { action:"retention", version_id:"active", keep_backups:Number(keep), confirm_rotation:Number(keep)>0 }
      : choice === "stage"
        ? { action: "stage", version_id: info.active.id, max_source_percent: Number(percent) }
        : { action, version_id: choice, confirm_removal: action === "purge" || undefined };
    try {
      const c = await authenticatedApiClient();
      const { data, error } = await c.PUT("/api/v1/monitors/{id}/versions", {
        params: {
          path: { id },
          header: { "If-Match": '"rev-' + info.revision + '"' },
        },
        body,
      });
      if (data) close();
      else setError(error?.detail ?? "Could not update versions.");
    } catch {
      setError(
        "Connection interrupted. Review the monitor before trying again.",
      );
    } finally {
      setBusy(false);
    }
  }
  const available =
    info &&
    (info.adoption
      ? oneTime || ordered || !!limits
      : info.can_stage || info.backups.some((v) => v.verified || v.can_purge));
  return (
    <Review
      title={monitor.can_adopt ? "Upgrade local file" : "Previous versions"}
      commit={monitor.can_adopt ? "Start upgrades" : choice === "retention" ? "Save retention" : choice === "stage" ? "Prepare copy" :
        ({ recover: "Recover video", switch: "Switch version", pin: "Pin backup", unpin: "Unpin backup", trash: "Move to Trash", restore: "Restore backup", purge: "Delete permanently" })[action]}
      disabled={!validScore || !consent || !choice || (choice === "retention" && Number(keep) === (info?.keep_backups ?? 0))}
      error={error}
      busy={busy}
      close={close}
      apply={save}
    >
      <strong>
        {monitor.media.title} ·{" "}
        {monitor.media.episode_number
          ? monitor.episode_name
          : monitor.media.year}
      </strong>
      {!info && !error && (
        <p role="status">Checking the local file and connected managers…</p>
      )}
      {info && (
        <>
          <p>{info.active.protected_original && "Protected from automatic cleanup / "}{info.missing ? "Missing" : "Current"} · {info.active.compatible_copy && "Compatible copy · "}{versionDetails(info.active)}</p>
          {info.adoption && available && monitor.season_pack && (
            <p>Starting upgrades moves this episode to its own search. Other episodes stay on the pack. Cask leaves the original download in your client.</p>
          )}
          {info.adoption && available && <UpgradeFilename file={info.active} />}
          <EmbeddedTracks file={info.active} />
          {info.adoption ? (
            available ? (
              <>
                <p>
                  Cask will verify the selected resolution and ask before changing the extension. If this file
                  has audio, the replacement must have a recognized audio track other than commentary.
                  Languages may change.
                </p>
                {ordered && limits ? <InstalledSource file={info.active} limits={limits} name={monitor.media.title}
                  value={choice} busy={busy} change={v => { select(v ?? ""); setConsent(false); }} />
                  : <SelectField
                  aria-label="Upgrade to"
                  value={choice}
                  disabled={busy}
                  onValueChange={(next) => {
                    select(next);
                    setConsent(false);
                  }}
                >
                  <SelectItem value="">Choose an upgrade</SelectItem>
                  {info.active.quality === "720p" && (
                    <SelectItem value="1080p">1080p</SelectItem>
                  )}
                  {info.active.quality !== "2160p" && <SelectItem value="2160p">2160p</SelectItem>}
                  <SelectItem value="score">Better score at {info.active.quality}</SelectItem>
                    {info.active.quality === "720p" && (
                      <SelectItem value="2160p_via_1080p">2160p, accept 1080p while waiting</SelectItem>
                    )}
                </SelectField>}
                {oneTime && <ImportUpgradeFields state={imports} busy={busy} changed={orderChanged => {
                  setConsent(false);
                  if (orderChanged) select("");
                }} />}
                {!ordered && choice === "score" && baselines.fields(info.active, limits, Number(score), busy)}
                <UpgradeScore required={!ordered && choice === "score"} limits={limits} value={score} disabled={busy}
                  change={(value) => { setConsent(false); setScore(value); }} />
              </>
            ) : (
              <p>This file is already at the highest supported resolution.</p>
            )
          ) : (
            <>
              {(info.can_rotate || !!info.keep_backups) && (
                <div className="version-list">
                  <label>
                    <input type="radio" name="version" disabled={busy} checked={choice === "retention"}
                      onChange={() => { select("retention"); setConsent(false); }} />
                    Backup retention
                  </label>
                  <small>{info.keep_backups ? "Keep " + info.keep_backups + (info.keep_backups === 1 ? " previous version" : " previous versions") : "Manual cleanup"}</small>
                  {choice === "retention" && <>
                    <SelectField aria-label="Previous versions to keep" value={keep} disabled={busy}
                      onValueChange={value => { setKeep(value); setConsent(false); }}>
                      <SelectItem value="0">Manual cleanup</SelectItem>
                      {Array.from({length:19},(_,i)=>i+1).filter(n=>n===info.keep_backups || (info.can_rotate && n>=info.backups.length)).map(n=>(
                        <SelectItem key={n} value={String(n)}>Keep {n}</SelectItem>
                      ))}
                    </SelectField>
                    <small>After a successful upgrade exceeds this limit, Cask permanently removes the oldest eligible backup. Existing backups count. Adopted originals and earlier unclassified files are protected. Nothing is deleted when you save. Trash, compatible copies or changed files stop automatic cleanup.</small>
                  </>}
                </div>
              )}
              {info.can_stage && (
                <div className="version-list">
                  <label>
                    <input type="radio" name="version" checked={choice === "stage"} disabled={busy}
                      onChange={() => { select("stage"); setConsent(false); }} />
                    <span>Prepare a compatible MKV
                      <small>Reuse H.264 and AAC tracks. Convert other codecs and copy embedded subtitles. Extra video and attachments are excluded. HDR can change.</small>
                    </span>
                  </label>
                  {choice === "stage" && <>
                    <strong>Maximum copy size</strong>
                    <SelectField aria-label="Maximum copy size" value={percent} disabled={busy}
                      onValueChange={value => { setPercent(value); setConsent(false); }}>
                      <SelectItem value="0">No size cap</SelectItem>
                      {[50, 75, 100, 125, 150, 200].map(p => (
                        <SelectItem key={p} value={String(p)}>{p}% of original · {videoSize(Math.max(1, Math.floor(info.active.bytes * p / 100)))}</SelectItem>
                      ))}
                    </SelectField>
                    <small>Encoding stops if the copy exceeds the cap. Your free space reserve still applies.</small>
                  </>}
                  <p>This uses extra disk space and pauses monitoring. The original stays active. Review the copy here before switching.</p>
                </div>
              )}
              {info.missing ? <p>The active video is missing. Recovering moves a backup into the library under its recorded format and pauses monitoring. No new download is needed. Return any backup in Trash to Versions first.</p> : !!info.backups.length && <p>Switching pauses monitoring and keeps the current file as a backup.</p>}
              <div className="version-list">
                {info.backups.map((v) => (
                  <label key={v.id}>
                    <input
                      type="radio"
                      name="version"
                      disabled={busy || (info.missing ? !(v.can_recover || (v.trashed && v.verified)) : !v.verified && !v.can_purge)}
                      checked={v.id === choice}
                      onChange={() => {
                        select(v.id);
                        setAction(v.trashed ? v.verified ? "restore" : "purge" : info.missing ? "recover" : "switch");
                        setConsent(false);
                      }}
                    />
                    <span>
                      {v.pinned && "Pinned / "}{v.protected_original && "Protected from automatic cleanup / "}{v.trashed && "Trash · "}{v.compatible_copy && "Compatible copy · "}{versionDetails(v)}
                      <small>
                        {info.missing && v.verified && !v.trashed && !v.can_recover ? "Check the destination and backup fingerprint" : v.purging ? "Removal interrupted" : v.verified
                          ? new Date(v.archived!).toLocaleString()
                          : "Missing or changed"}
                      </small>
                    </span>
                  </label>
                ))}
              </div>
              {info.backups.length > 0 && (
                <p>{info.backups.length} of 20 backups · {videoSize(info.backups.reduce((n, v) => n + v.bytes, 0))} recorded. Upgrades pause at 20. Trash still counts until permanently deleted.</p>
              )}
              {selected && !info.missing && <>
                <strong>Backup action</strong>
                <SelectField aria-label="Backup action" value={action} disabled={busy}
                  onValueChange={value => { setAction(value as typeof action); setConsent(false); }}>
                  {!selected.trashed && <SelectItem value="switch">Switch version</SelectItem>}
                  {!selected.trashed && <SelectItem value={selected.pinned ? "unpin" : "pin"}>{selected.pinned ? "Unpin backup" : "Pin backup"}</SelectItem>}
                  {!selected.trashed && !selected.pinned && <SelectItem value="trash">Move to Trash</SelectItem>}
                  {selected.trashed && selected.verified && <SelectItem value="restore">Restore backup</SelectItem>}
                  {selected.can_purge && <SelectItem value="purge">Delete permanently</SelectItem>}
                </SelectField>
                {selected.trashed && !selected.can_purge && <p>Deletion requires a fingerprinted backup and a separate verified backup outside Trash.</p>}
                {action === "purge" && <p>This cannot be undone. Hardlinked downloads may still use this space.</p>}
              </>}
            </>
          )}
          {(available || choice === "retention") && (
            <label className="monitor-check version-confirm">
              <input
                type="checkbox"
                checked={consent}
                disabled={!choice || busy}
                onChange={(e) => setConsent(e.target.checked)}
              />
              {info.adoption
                ? "Let Cask manage and replace this file. Keep the original as a backup."
                : choice === "retention" ? Number(keep)>0 ? "Allow permanent deletion of the oldest eligible backup after future upgrades." : "Disable automatic backup deletion."
                : choice === "stage" ? "Prepare a separate copy and pause monitoring." : ({
                    recover: "Move this backup into the missing video’s place and pause monitoring.",
                    switch: "Switch to this version and pause monitoring.",
                    pin: "Protect this backup from Trash and automatic cleanup. Other eligible versions may still be removed.",
                    unpin: "Remove this pin. Existing retention settings and original protections still apply.",
                    trash: "Set aside this backup. Keep its file on disk.",
                    restore: "Return this backup to Versions. Keep the current video active.",
                    purge: "Permanently delete this backup. Keep the active video and other backups.",
                  })[action]}
            </label>
          )}
        </>
      )}
    </Review>
  );
}

export function CodecReview({ review }: { review: Schema["CodecReview"] }) {
  const video = !review.video_codec || review.video_codec === "unknown"
    ? "require video review"
    : review.encode_video ? `encode ${review.video_codec.toUpperCase()} to H.264` : "copy H.264";
  const audio = [
    review.copy_audio && `copy ${review.copy_audio} AAC ${review.copy_audio === 1 ? "track" : "tracks"}`,
    review.encode_audio && `encode ${review.encode_audio} audio ${review.encode_audio === 1 ? "track" : "tracks"} to AAC`,
  ].filter(Boolean).join(", ");
  return (
    <div>
      <small>Selective MKV would {video}{audio && `, ${audio}`}.</small>
      {review.drop_subtitles > 0 && (
        <p>{review.drop_subtitles} embedded subtitle {review.drop_subtitles === 1 ? "track" : "tracks"} · dropped by default. Choose Keep embedded subtitles when converting.</p>
      )}
    </div>
  );
}

export function ImportStreams({ monitor }: { monitor: Monitor }) {
  const [open, setOpen] = useState(false);
  const [result, setResult] = useState<Schema["ImportStreams"]>();
  const [error, setError] = useState("");
  const id = monitor.id;
  const revision = monitor.fulfillment.revision;
  useEffect(() => {
    if (!open) return;
    const controller = new AbortController();
    async function inspect() {
      try {
        const client = await authenticatedApiClient();
        const { data, error } = await client.GET("/api/v1/monitors/{id}/streams", {
          params: { path: { id } },
          cache: "no-store",
          signal: controller.signal,
        });
        if (controller.signal.aborted) return;
        if (!data) setError(error?.detail ?? "Could not read streams.");
        else if (data.revision !== revision) setError("Monitor changed. Refresh and try again.");
        else setResult(data);
      } catch {
        if (!controller.signal.aborted) setError("Could not reach the library.");
      }
    }
    void inspect();
    return () => controller.abort();
  }, [id, revision, open]);
  return (
    <div>
      {!open && monitor.review && <CodecReview review={monitor.review} />}
      <Button variant="secondary" aria-expanded={open} onClick={() => {
        setResult(undefined);
        setError("");
        setOpen(!open);
      }}>
        {open ? "Hide streams" : "Inspect streams"}
      </Button>
      {open && (
        <div aria-live="polite">
          {result ? (
            <>
              <p>{versionDetails(result.file)}</p>
              {!result.recognized_audio && <small>No non-commentary audio with a known codec and channel count.</small>}
              {result.review && <CodecReview review={result.review} />}
              <EmbeddedTracks file={result.file} />
            </>
          ) : <small>{error || "Reading streams…"}</small>}
        </div>
      )}
    </div>
  );
}
