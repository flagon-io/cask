import type { components } from "@/lib/generated/api";

type Track = components["schemas"]["PlaybackTrack"];

export function containsEpisode(track: Track, episode: number) {
  return !!track.episode && track.episode <= episode && episode <= (track.episode_end ?? track.episode);
}

export function episodeCode(t: Pick<Track, "edition" | "episode" | "season" | "episode_end" | "movie_part" | "movie_parts">) {
  if (t.movie_part) {
    const label = "Part " + t.movie_part + (t.movie_parts ? " of " + t.movie_parts : "");
    return t.edition ? t.edition + " / " + label : label;
  }
  return t.episode
    ? `S${String(t.season ?? 0).padStart(2, "0")}E${String(t.episode).padStart(2, "0")}${t.episode_end ? "-E"+String(t.episode_end).padStart(2, "0") : ""}`
    : t.edition || "Movie";
}
