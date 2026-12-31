"use client";
import { revealShelfCard } from "./shelf-focus";

import { ChevronLeft, ChevronRight, Play } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { LibraryArt } from "./library-art";
import { Button } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import type { components } from "@/lib/generated/api";
import { episodeCode, playbackTime } from "./playback";

type Entry = components["schemas"]["ContinueItem"];

export function ViewingHistory({ entries }: { entries: Entry[] }) {
  return (
    <details className="viewing-history">
      <summary>My viewing history ({entries.length})</summary>
      <p>Last saved position per title, up to 50 titles on this account.</p>
      <ol>
        {entries.map(({ item, track }) => {
          const progress = track.progress;
          if (!progress) return null;
          return (
            <li key={item.id}>
              <strong>{item.title} {episodeCode(track)}</strong>
              <span>{progress.completed ? "Finished" : "Paused at " + playbackTime(progress.seconds)}</span>
              <time dateTime={progress.updated_at}>{new Date(progress.updated_at).toLocaleString()}</time>
            </li>
          );
        })}
      </ol>
    </details>
  );
}

export function ContinueWatching({
  entries,
  onPlay,
}: {
  entries: Entry[];
  onPlay: (entry: Entry) => void;
}) {
  const rail = useRef<HTMLDivElement>(null);
  const [left, setLeft] = useState(false);
  const [right, setRight] = useState(false);
  useEffect(() => {
    const el = rail.current!;
    function update() {
      setLeft(el.scrollLeft > 1);
      setRight(el.scrollLeft + el.clientWidth < el.scrollWidth - 1);
    }
    const observer = new ResizeObserver(update);
    observer.observe(el);
    el.addEventListener("scroll", update);
    update();
    return () => {
      observer.disconnect();
      el.removeEventListener("scroll", update);
    };
  }, [entries]);
  function move(direction: number) {
    const el = rail.current!;
    el.scrollBy({
      left: direction * el.clientWidth * 0.85,
      behavior: matchMedia("(prefers-reduced-motion: reduce)").matches
        ? "instant"
        : "smooth",
    });
  }
  return (
    <section className="continue" aria-labelledby="continue-heading">
      <div className="continue-head">
        <h2 id="continue-heading">Continue watching</h2>
        {(left || right) && (
          <>
            <Button
              variant="ghost"
              size="icon"
              aria-label="Previous titles"
              disabled={!left}
              onClick={() => move(-1)}
            >
              <ChevronLeft size={17} />
            </Button>
            <Button
              variant="ghost"
              size="icon"
              aria-label="More titles"
              disabled={!right}
              onClick={() => move(1)}
            >
              <ChevronRight size={17} />
            </Button>
          </>
        )}
      </div>
      <div ref={rail} className="continue-rail" onFocus={revealShelfCard}>
        {entries.map((entry) => {
          const { item, track } = entry;
          const p = track.progress;
          const label = episodeCode(track);
          const title = `${item.title} ${label}`;
          return (
            <Button
              key={item.id}
              variant="secondary"
              className="continue-card"
              aria-label={
                p
                  ? `Resume ${title} at ${playbackTime(p.seconds)}`
                  : `Play next ${track.movie_part ? "part" : "episode"} of ${title}`
              }
              onClick={() => onPlay(entry)}
            >
              <span className="continue-icon">
                <LibraryArt item={item}/>
                <Play fill="currentColor" size={16} />
              </span>
              <span className="continue-info">
                <strong>{item.title}</strong>
                <small>
                  {label}
                  {!track.episode && item.year ? ` · ${item.year}` : ""} ·{" "}
                  {p
                    ? `${playbackTime(Math.ceil(Math.max(0, p.duration - p.seconds)))} left`
                    : "Up next"}
                </small>
                {p && (
                  <Progress
                    aria-hidden="true"
                    value={Math.min(
                      100,
                      (100 * p.seconds) / Math.max(1, p.duration),
                    )}
                  />
                )}
              </span>
            </Button>
          );
        })}
      </div>
    </section>
  );
}
