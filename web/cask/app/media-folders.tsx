"use client";

import { useEffect, useRef, useState } from "react";
import { FolderOpen } from "lucide-react";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Scan = components["schemas"]["VideoScan"];

function description(scan: Scan) {
  if (scan.state === "unavailable") return "Scan incomplete. Check folder names, mounts and read permissions.";
  if (scan.state === "disabled") return "Local media storage is unavailable.";
  if (scan.state === "scanning") return "Scanning media folders…";
  if (scan.interval === "manual") return "Manual scans";
  if (scan.interval === "daily") return "Daily scans";
  if (scan.interval === "hourly") return "Hourly scans";
  if (scan.watch_status === "fallback") return "Checking every 15 minutes · Folder notifications unavailable";
  if (scan.watch_status === "starting") return "Starting folder watch…";
  return scan.state === "waiting" ? "Waiting for movie or TV folders" : "Watching media folders";
}

export function MediaFolders({ setup, admin, onScan, lastScan }: {
  setup?: boolean;
  admin: boolean;
  onScan?: () => void;
  lastScan?: string;
}) {
  const [status, setStatus] = useState<Scan>();
  const [offline, setOffline] = useState(false);
  const refreshed = useRef<string | undefined>(undefined);
  useEffect(() => {
    const controller = new AbortController();
    const {signal} = controller;
    let timer: ReturnType<typeof setTimeout>;
    async function poll() {
      try {
        if (document.hidden) return;
        const client = await authenticatedApiClient();
        const {data} = await client.GET("/api/v1/catalog/video-scan", { signal, cache: "no-store" });
        if (!data) throw Error();
        if (!signal.aborted) {
          setStatus(data);
          setOffline(false);
        }
      } catch {
        if (!signal.aborted) setOffline(true);
      } finally {
        if (!signal.aborted) timer = setTimeout(poll, 5000);
      }
    }
    void poll();
    return () => { controller.abort(); clearTimeout(timer); };
  }, []);
  useEffect(() => {
    const at = status?.last_scan;
    if (!onScan || status?.state !== "ready" || !at || at === lastScan ||
        (lastScan && Date.parse(at) < Date.parse(lastScan)) || refreshed.current === at) return;
    refreshed.current = at;
    onScan();
  }, [status, onScan, lastScan]);

  if (!admin) return null;
  const summary = offline ? "Unable to check media folders. Retrying…" : status ? description(status) : "Checking media folders…";
  const counted = status?.state === "ready";
  return <section className={setup ? "surface editor" : "media-folder-summary"} aria-label="Media folders">
    {setup && <h2>Media folders</h2>}
    <div className="media-folder-state">
      <FolderOpen size={17} aria-hidden />
      <strong role="status">{summary}</strong>
      {counted && <small>{status.movies} movie {status.movies === 1 ? "file" : "files"} · {status.episodes} TV {status.episodes === 1 ? "file" : "files"}</small>}
      {counted && status.issues > 0 && <small>{status.issues} to review in File history</small>}
      {counted && status.last_scan && <small>Last scan {new Date(status.last_scan).toLocaleTimeString()}</small>}
    </div>
    {(setup || status?.state === "waiting") && <p className="muted">
      Mount your media under Movies, TV, TV Shows or Series inside the configured library.
      For other names, set CASK_MOVIE_FOLDERS or CASK_TV_FOLDERS in the deployment.
      Scanning leaves your originals in place. Change the schedule in Library → File history.
    </p>}
  </section>;
}
