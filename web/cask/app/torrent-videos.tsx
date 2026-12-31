"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { Review } from "./monitor-maintenance";

type S = components["schemas"];

export function TorrentVideos({ job, title, refresh, disabled }: {
  job: S["Fulfillment"];
  title: string;
  refresh: () => void;
  disabled?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [conversion, setConversion] = useState<S["TorrentVideoReview"]["conversion"]>();
  const [videos, setVideos] = useState<S["TorrentVideoOption"][]>([]);
  const [key, choose] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const params = { path: { id: job.id }, header: { "If-Match": '"rev-' + job.revision + '"' } };
  const endpoint = "/api/v1/fulfillments/{id}/videos";

  async function inspect() {
    setOpen(true);
    setVideos([]);
    setConversion(undefined);
    choose("");
    setBusy(true);
    setError("");
    try {
      const client = await authenticatedApiClient();
      const result = await client.GET(endpoint, { params, cache: "no-store" });
      if (result.data?.videos) {
        setVideos(result.data.videos);
        setConversion(result.data.conversion);
      }
      else setError(result.error?.detail || "Could not verify the torrent files.");
    } catch {
      setError("Could not reach the download client. Close and try again.");
    } finally {
      setBusy(false);
    }
  }
  async function apply() {
    if (!key) return;
    setBusy(true);
    setError("");
    try {
      const client = await authenticatedApiClient();
      const result = await client.PUT(endpoint, { params, body: { key } });
      if (!result.data) {
        setError(result.error?.detail || "Refresh and review the files again.");
        return;
      }
      setOpen(false);
      refresh();
    } catch {
      setError("Could not confirm the selection. Refresh to check the import.");
    } finally {
      setBusy(false);
    }
  }

  const splitMovie = videos.some(v => v.parts?.length);
  return <>
    <Button variant="secondary" disabled={disabled} onClick={() => void inspect()}>Choose video</Button>
    {open && <Review title="Choose a torrent video" busy={busy} error={error}
      close={() => setOpen(false)} apply={apply} commit={splitMovie ? "Import all parts" : "Import selected video"} disabled={disabled || !key}>
      {splitMovie
        ? <p>Check the order and confirm every part of <strong>{title}</strong> is listed, including the final disc. Cask will add them together and leave the torrent intact.</p>
        : <p>Select the completed file for <strong>{title}</strong>. Cask will retry the original import with its existing settings. All files stay in the torrent.</p>}
      {splitMovie && conversion && <p>
        {conversion.mode === "selective" ? "Selective MKV" : "H.264 and AAC MKV"} for every disc.
        {conversion.keep_subtitles ? " Keep embedded subtitles." : " Drop embedded subtitles."}
        {conversion.max_output_gib ? ` Limit the whole movie to ${conversion.max_output_gib} GiB.` : " No output size limit."}
        {" "}All discs must pass verification before the folder appears in Library.
      </p>}
      {busy && !videos.length && <p role="status">Checking files on the original client...</p>}
      {videos.map((video, index) => <label className="monitor-check" key={video.key}>
        <input type="radio" name="torrent-video" disabled={busy} checked={key === video.key}
          onChange={() => choose(video.key)}/>
        <span style={{ overflowWrap: "anywhere", minWidth: 0 }}>
          {index+1}. <bdi>{video.name}</bdi> ({video.size.toLocaleString()} bytes)
          {video.parts?.map((name, part) => <span key={part} style={{display:"block"}}>Part {part+1} - <bdi>{name}</bdi></span>)}
        </span>
      </label>)}
    </Review>}
  </>;
}
