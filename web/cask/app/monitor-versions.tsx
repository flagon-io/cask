"use client";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { Review } from "./monitor-maintenance";

type Schema = components["schemas"];
type Monitor = Schema["Monitor"];

function details(v: Schema["FileVersion"]) {
  return [
    v.quality,
    v.format.toUpperCase(),
    v.width && v.height ? v.width + " × " + v.height : v.score + " pts",
    v.bytes < 1024 ** 2
      ? Math.ceil(v.bytes / 1024) + " KiB"
      : v.bytes < 1024 ** 3
        ? Math.round(v.bytes / 1024 ** 2) + " MiB"
        : (v.bytes / 1024 ** 3).toFixed(2) + " GiB",
  ].join(" · ");
}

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
          <p>Current · {details(info.active)}</p>
          {info.adoption ? (
            available ? (
              <>
                <p>
                  Cask will search for the selected resolution using this
                  monitor’s source, client and quality limits. It will verify
                  the new video before replacing this file. The extension must
                  match.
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
                      {details(v)}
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
