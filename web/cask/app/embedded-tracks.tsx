"use client";

import { ChevronDown } from "lucide-react";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import type { components } from "@/lib/generated/api";

export function languageName(code?: string) {
  if (!code) return "Untagged";
  try {
    return (
      new Intl.DisplayNames(navigator.languages, { type: "language" }).of(
        code,
      ) ?? code
    );
  } catch {
    return code.toUpperCase();
  }
}

export function EmbeddedTracks({
  file,
}: {
  file: components["schemas"]["FileVersion"];
}) {
  if (!file.video_codec) return null;
  const tracks = file.tracks ?? [];
  const audio = tracks.filter((t) => t.kind === "audio").length;
  const subtitles = tracks.length - audio;
  if (!tracks.length)
    return (
      <small className="track-empty">No embedded audio or subtitles</small>
    );
  return (
    <Collapsible className="embedded-tracks">
      <CollapsibleTrigger type="button">
        {audio ? audio + " audio" : "No audio"} · {subtitles} subtitle
        {subtitles === 1 ? "" : "s"}
        <ChevronDown aria-hidden size={14} />
      </CollapsibleTrigger>
      <CollapsibleContent>
        {tracks.map((track, i) => (
          <div key={i}>
            <span>{track.kind === "audio" ? "Audio" : "Subtitle"}</span>
            <span>
              {[
                languageName(track.language),
                track.codec?.toUpperCase(),
                track.channels && track.channels + " ch",
                track.commentary && "Commentary",
                track.default && "Default",
                track.forced && "Forced",
              ]
                .filter(Boolean)
                .join(" · ")}
            </span>
          </div>
        ))}
      </CollapsibleContent>
    </Collapsible>
  );
}
