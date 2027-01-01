"use client";

import { Minus, Plus, RotateCcw } from "lucide-react";
import { type RefObject, useEffect, useState, useRef } from "react";
import { Button } from "@/components/ui/button";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authClient } from "@/lib/auth-client";
import type { components } from "@/lib/generated/api";

type Subtitle = components["schemas"]["PlaybackSubtitle"];

export function language(code: string) {
  try {
    return Intl.getCanonicalLocales(code)[0] ?? code;
  } catch {
    return code;
  }
}

export function subtitleLabel(s: Subtitle) {
  let label = "Untagged";
  if (s.language !== "und") {
    try {
      label =
        new Intl.DisplayNames(navigator.languages, { type: "language" }).of(
          s.language,
        ) ?? s.language;
    } catch {
      label = s.language;
    }
  }
  const variant = s.variant === "forced" ? "Forced" : s.variant?.toUpperCase();
  const source = s.imported ? "Cask" : s.embedded ? "Embedded" : s.format.toUpperCase();
  return [label, variant, source, s.release_tagged && "Release tag"].filter(Boolean).join(" · ");
}

function preference(s: Subtitle) {
  return language(s.language) + "/" + (s.variant ?? "");
}

// Start from the original timestamps even after a cue has crossed zero.
// Enumerate a copy because changing startTime can reorder a live cue list.
const original = new WeakMap<TextTrackCue, [number, number]>();
function retime(track: TextTrack, delta: number) {
  for (const cue of Array.from(track.cues ?? [])) {
    const times = original.get(cue) ?? [cue.startTime, cue.endTime];
    original.set(cue, times);
    cue.startTime = Math.max(0, times[0] + delta);
    cue.endTime = Math.max(0, times[1] + delta);
  }
}

function save(key: string, value: string) {
  try {
    if (value) localStorage.setItem(key, value);
    else localStorage.removeItem(key);
  } catch {
    /* Playback still works with storage disabled. */
  }
}
function read(key: string) {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

export function CaptionControls({
  video,
  tracks,
  open,
}: {
  video: RefObject<HTMLVideoElement | null>;
  tracks: Subtitle[];
  open: boolean;
}) {
  const { data: session } = authClient.useSession();
  const key = session && "cask:captions:" + session.user.id;
  const [selected, select] = useState("");
  const preferred = useRef<string | null>(null);
  const latest = useRef(0);
  const [offset, setOffset] = useState(0);
  const [error, setError] = useState(false);

  function apply(id: string) {
    preferred.current = id;
    for (const el of video.current?.querySelectorAll("track") ?? []) {
      el.track.mode = el.dataset.id === id ? "showing" : "disabled";
    }
    select(id);
  }

  useEffect(() => {
    const node = video.current;
    if (!node || !key) return;
    const pref = read(key);
    if (pref) {
      const exact = tracks.find((s) => s.id === read(key + ":last"));
      const match =
        exact ??
        tracks.find((s) => !s.release_tagged && s.language !== "und" && preference(s) === pref) ??
        tracks.find((s) => s.language !== "und" && preference(s) === pref);
      apply(match?.id ?? "");
    }
    // Chromium can enable its default track while attaching the saved
    // track on resume. Resolve that overlap before reading the offset.
    function sync() {
      const shown = Array.from(node!.querySelectorAll("track")).filter(
        (el) => el.track.mode === "showing",
      );
      const saved = shown.find(el => el.dataset.id === preferred.current);
      if (saved) {
        for (const el of shown) {
          if (el !== saved) el.track.mode = "disabled";
        }
      }
      select((saved ?? shown[0])?.dataset.id ?? "");
    }
    function restore() {
      if (preferred.current !== null) apply(preferred.current);
      sync();
    }
    sync();
    node.addEventListener("loadedmetadata", restore);
    node.textTracks.addEventListener("change", sync);
    return () => {
      node.removeEventListener("loadedmetadata", restore);
      node.textTracks.removeEventListener("change", sync);
    };
  }, [key, video, tracks]);

  useEffect(() => {
    setError(false);
    const el = Array.from(video.current?.querySelectorAll("track") ?? []).find(
      (e) => e.dataset.id === selected,
    );
    if (!el || !key) return;
    const n = Number(read(key + ":offset:" + selected));
    const delta = Number.isFinite(n) && Math.abs(n) <= 15 ? n : 0;
    latest.current = delta;
    setOffset(delta);
    const loaded = () => retime(el.track, latest.current);
    const failed = () => setError(true);
    if (el.readyState === 2) loaded();
    if (el.readyState === 3) failed();
    el.addEventListener("load", loaded);
    el.addEventListener("error", failed);
    return () => {
      el.removeEventListener("load", loaded);
      el.removeEventListener("error", failed);
    };
  }, [selected, key, video]);

  function adjust(n: number) {
    const el = Array.from(video.current?.querySelectorAll("track") ?? []).find(
      (e) => e.dataset.id === selected,
    );
    if (!key || !el) return;
    save(key + ":offset:" + selected, n ? String(n) : "");
    retime(el.track, n);
    latest.current = n;
    setOffset(n);
  }
  if (!open)
    return error ? (
      <small role="alert" className="caption-notice">
        Captions unavailable. Choose another track.
      </small>
    ) : null;
  return (
    <div className="caption-controls">
      <SelectField
        aria-label="Subtitle track"
        value={selected}
        onValueChange={(id) => {
          apply(id);
          const track = tracks.find((t) => t.id === id);
          if (key) {
            save(key, track ? preference(track) : "off");
            save(key + ":last", id);
          }
        }}
      >
        <SelectItem value="">Off</SelectItem>
        {tracks.map((t, i) => (
          <SelectItem key={t.id} value={t.id}>
            {subtitleLabel(t)}
            {tracks.some(
              (other, j) =>
                j !== i && subtitleLabel(other) === subtitleLabel(t),
            )
              ? " · " + (i + 1)
              : ""}
          </SelectItem>
        ))}
      </SelectField>
      {tracks.some(t => t.id === selected && t.release_tagged) && (
        <small>Matched by release tag. Check timing for this version.</small>
      )}
      {selected &&
        (error ? (
          <small role="alert">
            Captions unavailable. Choose another track.
          </small>
        ) : (
          <div
            className="caption-sync"
            role="group"
            aria-label="Subtitle timing"
          >
            <Button
              variant="ghost"
              size="icon"
              aria-label="Show subtitles 0.25 seconds earlier"
              disabled={offset <= -15}
              onClick={() => adjust(offset - 0.25)}
            >
              <Minus size={15} />
            </Button>
            <output aria-label="Subtitle offset">
              {offset > 0 ? "+" : ""}
              {offset.toFixed(2)} s
            </output>
            <Button
              variant="ghost"
              size="icon"
              aria-label="Show subtitles 0.25 seconds later"
              disabled={offset >= 15}
              onClick={() => adjust(offset + 0.25)}
            >
              <Plus size={15} />
            </Button>
            <Button
              variant="ghost"
              size="icon"
              aria-label="Reset subtitle timing"
              disabled={!offset}
              onClick={() => adjust(0)}
            >
              <RotateCcw size={14} />
            </Button>
          </div>
        ))}
    </div>
  );
}
