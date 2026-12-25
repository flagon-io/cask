"use client";
import { useEffect, useState } from "react";
import { EmbeddedTracks } from "./embedded-tracks";
import { Button } from "@/components/ui/button";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { Review, versionDetails } from "./monitor-maintenance";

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
        else setInfo(data);
      } catch {
        if (!abort.signal.aborted)
          setError("Could not reach the library. Try again.");
      }
    }
    void load();
    return () => abort.abort();
  }, [id, monitor]);
  async function save() {
    if (!info || !choice || !consent) return;
    setBusy(true);
    setError("");
    const body: Schema["VersionAction"] = info.adoption
      ? {
          action: "adopt",
          target: choice as "1080p" | "2160p",
          version_id: info.active.id,
        }
      : { action: "switch", version_id: choice };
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
      ? info.active.quality !== "2160p"
      : info.backups.some((v) => v.verified));
  return (
    <Review
      title={monitor.can_adopt ? "Upgrade local file" : "Previous versions"}
      commit={monitor.can_adopt ? "Start upgrades" : "Switch version"}
      disabled={!consent || !choice}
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
          <p>Current · {versionDetails(info.active)}</p>
          <EmbeddedTracks file={info.active} />
          {info.adoption ? (
            available ? (
              <>
                <p>
                  Cask will search for the selected resolution using this
                  monitor’s source, client and quality limits. It will verify
                  the resolution and require the same extension. If this file
                  has audio, the replacement must have an audio track.
                  Languages may change.
                </p>
                <SelectField
                  aria-label="Upgrade to"
                  value={choice}
                  disabled={busy}
                  onValueChange={(next) => {
                    select(next);
                    setConsent(false);
                  }}
                >
                  <SelectItem value="">Choose a resolution</SelectItem>
                  {info.active.quality === "720p" && (
                    <SelectItem value="1080p">1080p</SelectItem>
                  )}
                  <SelectItem value="2160p">2160p</SelectItem>
                </SelectField>
              </>
            ) : (
              <p>This file is already at the highest supported resolution.</p>
            )
          ) : (
            <>
              <p>
                Choose a backup. Switching pauses monitoring and saves the
                current file in the selected backup’s place.
              </p>
              <div className="version-list">
                {info.backups.map((v) => (
                  <label key={v.id}>
                    <input
                      type="radio"
                      name="version"
                      disabled={!v.verified || busy}
                      checked={v.id === choice}
                      onChange={() => {
                        select(v.id);
                        setConsent(false);
                      }}
                    />
                    <span>
                      {versionDetails(v)}
                      <small>
                        {v.verified
                          ? new Date(v.archived!).toLocaleString()
                          : "Missing or changed"}
                      </small>
                    </span>
                  </label>
                ))}
              </div>
            </>
          )}
          {available && (
            <label className="monitor-check version-confirm">
              <input
                type="checkbox"
                checked={consent}
                disabled={!choice || busy}
                onChange={(e) => setConsent(e.target.checked)}
              />
              {info.adoption
                ? "Let Cask manage and replace this file. Keep the original as a backup."
                : "Switch to this version and pause monitoring."}
            </label>
          )}
        </>
      )}
    </Review>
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
              {!result.recognized_audio && <small>No audio with a known codec and channel count.</small>}
              <EmbeddedTracks file={result.file} />
            </>
          ) : <small>{error || "Reading streams…"}</small>}
        </div>
      )}
    </div>
  );
}
