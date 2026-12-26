import type { components } from "@/lib/generated/api";

type Track = components["schemas"]["PlaybackTrack"];

export function episodeCode(t: Pick<Track, "edition" | "episode" | "season" | "episode_end">) {
  return t.episode
    ? `S${String(t.season ?? 0).padStart(2, "0")}E${String(t.episode).padStart(2, "0")}${t.episode_end ? "-E"+String(t.episode_end).padStart(2, "0") : ""}`
    : t.edition || "Movie";
}
