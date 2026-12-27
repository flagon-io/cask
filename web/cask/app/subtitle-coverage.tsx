"use client";

import { useEffect, useRef, useState } from "react";
import { ListChecks, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Panel } from "@/components/ui/panel";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { SubtitleBatch } from "./subtitle-batch";
import { language } from "./captions";
import { languages, SubtitlePanel } from "./subtitle-manager";

type Video = components["schemas"]["PlaybackTrack"];
type Track = components["schemas"]["PlaybackSubtitle"];
type Props = {
  title: string;
  videos: Video[];
  code: (video: Video) => string;
  changed: (id: string, tracks: Track[]) => void;
};

const pageSize = 24;
type Inventory = {tracks: Track[]; incomplete?: boolean};

export async function readSubtitleInventory(id: string, signal: AbortSignal): Promise<Inventory | null> {
  try {
    const client = await authenticatedApiClient();
    if (signal.aborted) return null;
    const { data } = await client.GET("/api/v1/playback/files/{id}/format", {
      params: { path: { id } },
      cache: "no-store",
      signal: AbortSignal.any([signal, AbortSignal.timeout(15000)]),
    });
    if (data) return {tracks: data.subtitles ?? [], incomplete: data.subtitle_scan_incomplete};
  } catch {
    // An unreadable video cannot establish that a subtitle is missing.
  }
  return null;
}

export function matches(track: Track, tag: string, kind: string) {
  // Match ISO 639 aliases (fra/fr) and accept regional tracks for a broad request.
  const actual = language(track.language).toLowerCase();
  if (actual !== tag && !actual.startsWith(tag + "-")) return false;
  if (kind === "full") return track.variant !== "forced";
  if (kind === "accessible")
    return track.variant === "sdh" || track.variant === "cc";
  return track.variant === "forced";
}

export function SubtitleCoverage(props: Props) {
  const [open, show] = useState(false);
  return (
    <>
      <Button type="button" variant="secondary" onClick={() => show(true)}>
        <ListChecks size={16} /> Check subtitles
      </Button>
      {open && <CoveragePanel {...props} close={() => show(false)} />}
    </>
  );
}

function CoveragePanel({
  title,
  videos,
  code,
  changed,
  close,
}: Props & { close: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const [tag, setTag] = useState("en");
  const [kind, setKind] = useState<components["schemas"]["SubtitleRequirement"]["kind"]>("full");
  const [start, setStart] = useState(0);
  const [revision, refresh] = useState(0);
  const [editing, edit] = useState<Video>();
  const [results, setResults] = useState<Record<string, Inventory | null>>({});
  const page = videos.slice(start, start + pageSize);
  const ids = page.map((v) => v.id).join(",");
  useEffect(() => {
    ref.current?.showModal();
  }, []);
  useEffect(() => {
    const ctrl = new AbortController();
    setResults({});
    ref.current?.querySelector(".panel-body")?.scrollTo(0, 0);
    // One format probe at a time. Never fetch video bytes or subtitle text.
    void (async () => {
      for (const id of ids.split(",")) {
        const inventory = await readSubtitleInventory(id, ctrl.signal);
        if (ctrl.signal.aborted) return;
        setResults((prev) => ({ ...prev, [id]: inventory }));
      }
    })();
    return () => ctrl.abort();
  }, [ids, revision]);

  const unmatched = (v: Video) => results[v.id]?.tracks.some(t => matches(t, tag, kind)) === false;
  const missing = page.filter(v => unmatched(v) && !results[v.id]?.incomplete);
  const failed = page.filter(v => results[v.id] === null || (results[v.id]?.incomplete && unmatched(v)));
  const pending = page.filter((v) => results[v.id] === undefined).length;
  function label(v: Video) {
    return [
      code(v),
      v.container.toUpperCase(),
      Math.max(1, Math.round(v.bytes / 1048576)) + " MB",
    ].join(" · ");
  }
  const names = new Intl.DisplayNames(navigator.languages, {
    type: "language",
  });
  return (
    <Panel
      ref={ref}
      className="title-dialog monitor-dialog maintenance-dialog subtitle-manager"
      aria-label="Subtitle coverage"
      onCancel={(e) => {
        e.preventDefault();
        e.stopPropagation();
        close();
      }}
    >
      <div className="dialog-top">
        <h2>Subtitle coverage</h2>
        <Button
          type="button"
          size="icon"
          variant="ghost"
          aria-label="Close coverage"
          onClick={close}
        >
          <X size={18} />
        </Button>
      </div>
      <div className="panel-body">
        <p>
          {title} · Files {start + 1}–{start + page.length} of {videos.length}
        </p>
        <label>
          Language
          <SelectField
            aria-label="Required language"
            value={tag}
            onValueChange={setTag}
          >
            {languages.map((c) => (
              <SelectItem key={c} value={c}>
                {names.of(c) ?? c}
              </SelectItem>
            ))}
          </SelectField>
        </label>
        <label>
          Track type
          <SelectField
            aria-label="Required track type"
            value={kind}
            onValueChange={value => {
              if (value === "full" || value === "forced" || value === "accessible") setKind(value);
            }}
          >
            <SelectItem value="full">Full dialogue</SelectItem>
            <SelectItem value="accessible">SDH or closed captions</SelectItem>
            <SelectItem value="forced">Forced only</SelectItem>
          </SelectField>
        </label>
        <p role="status">
          {missing.length} missing ·{" "}
          {page.length - pending - missing.length - failed.length} covered
          {pending > 0 && " · " + pending + " checking"}
          {failed.length > 0 && " · " + failed.length + " unavailable"}
        </p>
        {!pending && page.some((v) => v.episode) && (
          <SubtitleBatch
            title={title}
            videos={videos}
            missing={missing}
            tag={tag}
            kind={kind}
            label={label}
            added={(id, track) => {
              const prior = results[id]?.tracks ?? [];
              const tracks = prior.some((t) => t.id === track.id)
                ? prior
                : [...prior, track];
              setResults((prev) => ({ ...prev, [id]: {tracks} }));
              changed(id, tracks);
            }}
          />
        )}
        {missing.length > 0 && (
          <ul>
            {missing.map((v) => (
              <li key={v.id}>
                <span>{label(v)}</span>
                <Button
                  type="button"
                  variant="secondary"
                  aria-label={"Manage " + label(v)}
                  onClick={() => edit(v)}
                >
                  Manage
                </Button>
              </li>
            ))}
          </ul>
        )}
        {failed.length > 0 && (
          <>
            <p>Couldn’t check these files. Refresh to retry.</p>
            <ul>
              {failed.map((v) => (
                <li key={v.id}>{label(v)}</li>
              ))}
            </ul>
          </>
        )}
      </div>
      <div className="panel-foot">
        <div className="actions">
          {start > 0 && (
            <Button
              type="button"
              variant="secondary"
              onClick={() => setStart(start - pageSize)}
            >
              Previous
            </Button>
          )}
          <Button
            type="button"
            variant="secondary"
            disabled={pending > 0}
            onClick={() => refresh((n) => n + 1)}
          >
            Refresh
          </Button>
          {start + pageSize < videos.length && (
            <Button type="button" onClick={() => setStart(start + pageSize)}>
              Next
            </Button>
          )}
        </div>
      </div>
      {editing && (
        <SubtitlePanel
          id={editing.id}
          name={title + " · " + label(editing)}
          tracks={results[editing.id]?.tracks ?? []}
          close={() => edit(undefined)}
          changed={(tracks) => {
            setResults((prev) => ({ ...prev, [editing.id]: {tracks} }));
            changed(editing.id, tracks);
          }}
        />
      )}
    </Panel>
  );
}
