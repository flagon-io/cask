"use client";

import { useEffect, useRef, useState } from "react";
import { FileUp } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Panel } from "@/components/ui/panel";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { language } from "./captions";

type Video = components["schemas"]["PlaybackTrack"];
type Track = components["schemas"]["PlaybackSubtitle"];
type Upload = components["schemas"]["SubtitleUpload"];
type Props = {
  title: string;
  videos: Video[];
  missing: Video[];
  tag: string;
  kind: NonNullable<Upload["missing_kind"]>;
  label: (video: Video) => string;
  added: (id: string, track: Track) => void;
};
type Row = {
  file: File;
  message?: string;
  target?: Video;
  tag?: string;
  variant?: Upload["variant"];
  selected?: boolean;
  done?: boolean;
};

function plan(file: File, { videos, missing, tag, kind }: Props): Row {
  const skip = (message: string) => ({ file, message });
  if (!file.size || file.size > 512 * 1024)
    return skip("Choose a nonempty file up to 512 KiB.");
  const name = file.name.toLowerCase();
  const match =
    /(?:^|[ ._-])(?:s(\d{1,3})e(\d{1,4})|(\d{1,2})x(\d{2}))\.([a-z]{2,3}(?:-[a-z0-9]{2,8}){0,2})(?:\.(forced|sdh|cc))?\.(?:srt|vtt)$/.exec(
      name,
    );
  if (!match || (name.match(/s\d+e\d+|(?:^|[ ._-])\d{1,2}x\d{2}/g) ?? []).length !== 1)
    return skip("Use one episode and language, like S01E02.en.srt or 1x02.en.srt.");
  const [, s, e, xs, xe, raw, variant] = match;
  const season = s ?? xs;
  const episode = e ?? xe;
  const canonical = language(raw).toLowerCase();
  if (
    canonical !== tag ||
    (kind === "forced"
      ? variant !== "forced"
      : kind === "accessible"
        ? variant !== "sdh" && variant !== "cc"
        : variant === "forced")
  )
    return skip("Language or track type doesn’t match the filter.");
  const candidates = videos.filter(
    (v) =>
      v.episode &&
      (v.season ?? 0) === Number(season) &&
      v.episode <= Number(episode) &&
      (v.episode_end || v.episode) >= Number(episode),
  );
  const target = candidates[0];
  if (
    candidates.length !== 1 ||
    (target.episode_end && target.episode_end !== target.episode)
  )
    return skip("No unique single-episode video. Review manually.");
  if (!missing.some((v) => v.id === target.id))
    return skip("Not missing on this page.");
  return {
    file,
    target,
    tag: canonical,
    variant: variant as Upload["variant"],
    selected: true,
  };
}

export function SubtitleBatch(props: Props) {
  const [rows, setRows] = useState<Row[]>([]);
  const [error, fail] = useState("");
  function choose(input: HTMLInputElement) {
    const files = Array.from(input.files ?? []);
    input.value = "";
    fail("");
    if (files.length > 24) {
      fail("Choose up to 24 files at a time.");
      return;
    }
    const planned = files.map((f) => plan(f, props));
    setRows(
      planned.map((row) =>
        row.target &&
        planned.some((other) => other !== row && other.target === row.target)
          ? {
              file: row.file,
              message: "Multiple files for this episode. Choose one.",
            }
          : row,
      ),
    );
  }
  return (
    <>
      {props.missing.length > 0 && <label className="subtitle-upload">
        <FileUp size={18} />
        Import episode files
        <small>
          Up to 24 · S01E02.{props.tag}
          {props.kind === "forced"
            ? ".forced"
            : props.kind === "accessible"
              ? ".sdh"
              : ""}
          .srt
        </small>
        <input
          type="file"
          aria-label="Choose episode subtitles"
          multiple
          accept=".srt,.vtt"
          onChange={(e) => choose(e.currentTarget)}
        />
      </label>}
      {error && <p role="alert">{error}</p>}
      {rows.length > 0 && (
        <Review {...props} initial={rows} close={() => setRows([])} />
      )}
    </>
  );
}

function Review({
  initial,
  title,
  label,
  kind,
  added,
  close,
}: Props & { initial: Row[]; close: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const [rows, set] = useState(initial);
  const [busy, lock] = useState(false);
  useEffect(() => {
    ref.current?.showModal();
  }, []);
  const selected = rows.filter((r) => r.selected);
  function update(row: Row, patch: Partial<Row>) {
    set((prev) =>
      prev.map((r) => (r.file === row.file ? { ...r, ...patch } : r)),
    );
  }
  async function submit() {
    if (busy) return;
    lock(true);
    try {
      for (const row of selected) {
        if (!row.target || !row.tag) continue;
        const id = row.target.id;
        let text: string;
        try {
          text = new TextDecoder("utf-8", { fatal: true }).decode(
            await row.file.arrayBuffer(),
          );
        } catch {
          update(row, { message: "Cannot read UTF-8 text.", selected: false });
          continue;
        }
        try {
          const client = await authenticatedApiClient();
          const { data, error } = await client.POST(
            "/api/v1/playback/files/{id}/subtitles",
            {
              params: { path: { id } },
              body: { language: row.tag, variant: row.variant, text, missing_kind: kind },
              signal: AbortSignal.timeout(20000),
            },
          );
          if (!data) {
            update(row, {
              message: error?.detail ?? "Import failed. Check this file.",
            });
            continue;
          }
          added(id, data);
          update(row, { done: true, selected: false, message: "Imported" });
        } catch {
          update(row, { message: "Could not confirm import. Retry safely." });
        }
      }
    } finally {
      lock(false);
    }
  }
  return (
    <Panel
      ref={ref}
      className="title-dialog monitor-dialog maintenance-dialog subtitle-manager"
      aria-label="Review episode subtitles"
      onCancel={(e) => {
        e.preventDefault();
        e.stopPropagation();
        if (!busy) close();
      }}
    >
      <div className="dialog-top">
        <h2>Review episode subtitles</h2>
      </div>
      <div className="panel-body">
        <p>
          Check that every selected file belongs to {title}. Matching uses
          episode numbers only. Imports are shared with everyone who can play
          the video.
        </p>
        <ul>
          {rows.map((r, i) => (
            <li key={i}>
              <div>
                {r.file.name}
                {r.target && (
                  <div>
                    {label(r.target)} · {r.tag} · {r.variant ?? "standard"}
                  </div>
                )}
                {r.message && <small>{r.message}</small>}
              </div>
              {r.target && !r.done && (
                <input
                  type="checkbox"
                  aria-label={"Import " + r.file.name}
                  checked={!!r.selected}
                  disabled={busy}
                  onChange={(e) =>
                    update(r, { selected: e.currentTarget.checked })
                  }
                />
              )}
            </li>
          ))}
        </ul>
      </div>
      <div className="panel-foot">
        <p role="status">
          {rows.filter((r) => r.done).length} imported ·{" "}
          {rows.filter((r) => !r.target).length} skipped
        </p>
        <div className="actions">
          <Button
            type="button"
            variant="secondary"
            disabled={busy}
            onClick={close}
          >
            Done
          </Button>
          <Button
            type="button"
            disabled={busy || !selected.length}
            onClick={() => void submit()}
          >
            {busy ? "Importing…" : "Import selected (" + selected.length + ")"}
          </Button>
        </div>
      </div>
    </Panel>
  );
}
