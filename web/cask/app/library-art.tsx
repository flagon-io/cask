"use client";
import { revealShelfCard } from "./shelf-focus";

import { useEffect, useRef, useState } from "react";
import { Clapperboard, Tv, ArrowUpRight, ChevronRight } from "lucide-react";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { Skeleton } from "@/components/ui/skeleton";
import { Button } from "@/components/ui/button";

type Item = components["schemas"]["Item"];

// Limit an entire tab, including the detail dialog and continue-watching rail.
// Offscreen posters wait for their turn without starting a network request.
const waiting = new Set<() => Promise<void>>();
let active = 0;
function drain() {
  while (active < 4 && waiting.size) {
    const job = waiting.values().next().value!;
    waiting.delete(job);
    active++;
    void job().finally(() => {
      active--;
      drain();
    });
  }
}

export function LibraryArt({
  item,
  fallback,
  detail = false,
}: {
  item: Item;
  fallback?: string;
  detail?: boolean;
}) {
  const ref = useRef<HTMLSpanElement>(null);
  const [image, setImage] = useState("");
  const [pending, setPending] = useState(true);
  const [skipServer, setSkipServer] = useState(false);
  const [ready, setReady] = useState(false);
  const id = item.poster_id;
  const stored = item.metadata?.poster_url;
  const tmdb = item.tmdbId;
  const kind = item.kind;
  useEffect(() => {
    const controller = new AbortController();
    const signal = controller.signal;
    let objectURL = "";
    setPending(true);
    setImage("");
    setReady(false);
    async function load() {
      try {
        if (id && !skipServer) {
          const client = await authenticatedApiClient();
          const res = await client.GET("/api/v1/catalog/posters/{id}", {
            params: { path: { id } },
            parseAs: "blob",
            signal,
          });
          if (signal.aborted) return;
          if (res.data?.size) {
            objectURL = URL.createObjectURL(res.data);
            setImage(objectURL);
            return;
          }
        }
        if (!detail && tmdb && !stored && !signal.aborted) {
          const client = await authenticatedApiClient();
          const { data } = await client.GET(
            "/api/v1/discovery/media/{kind}/{id}",
            {
              params: { path: { kind, id: tmdb } },
              signal,
            },
          );
          if (!signal.aborted && data?.posterUrl) setImage(data.posterUrl);
        }
      } catch {
        // A library stays usable when artwork or metadata is offline.
      } finally {
        if (!signal.aborted) setPending(false);
      }
    }
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (!entry.isIntersecting || signal.aborted) return;
        observer.disconnect();
        if ((detail || !tmdb) && !id) {
          setPending(false);
          return;
        }
        waiting.add(load);
        drain();
      },
      { rootMargin: "240px" },
    );
    observer.observe(ref.current!);
    return () => {
      observer.disconnect();
      waiting.delete(load);
      controller.abort();
      if (objectURL) URL.revokeObjectURL(objectURL);
    };
  }, [id, tmdb, kind, skipServer, detail, stored]);

  const [broken, setBroken] = useState("");
  const src = image || fallback || stored;
  const show = src && src !== broken;
  const Icon = item.kind === "series" ? Tv : Clapperboard;
  const tone = [...item.title].reduce((sum, c) => sum + c.charCodeAt(0), 0) % 6;
  return (
    <span className="library-art" data-tone={tone} ref={ref} aria-hidden>
      {!ready && (
        <span className="art-type">
          <Icon size={24} />
          <strong>{item.title}</strong>
        </span>
      )}
      {!ready && (pending || show) && <span className="bone art-loading" />}
      {show && (
        <img
          src={src}
          alt=""
          referrerPolicy="no-referrer"
          decoding="async"
          onLoad={() => setReady(true)}
          onError={() => {
            setBroken(src);
            setReady(false);
            if (src.startsWith("blob:")) setSkipServer(true);
          }}
        />
      )}
    </span>
  );
}

export function PosterGrid({
  items,
  open,
}: {
  items: Item[];
  open: (item: Item) => void;
}) {
  return (
    <div className="library-grid" onFocus={revealShelfCard}>
      {items.map((item) => (
        <Button
          className="library-tile"
          key={item.id}
          variant="ghost"
          aria-label={item.title}
          onClick={() => open(item)}
          title={item.title}
        >
          <span className="art-frame">
            <LibraryArt item={item} />
            {item.fileState === "no_files" && !item.players?.length && (
              <span className="art-missing">Missing</span>
            )}
            <span className="art-action" aria-hidden>
              View details <ArrowUpRight size={15} />
            </span>
          </span>
          <strong>{item.title}</strong>
          <small>
            {[item.year, item.kind === "movie" ? "Movie" : "Series"]
              .filter(Boolean)
              .join(" · ")}
          </small>
        </Button>
      ))}
    </div>
  );
}

export function LibrarySkeleton({ tools = true }: { tools?: boolean }) {
  return (
    <div role="status" aria-label="Loading inventory">
      {tools && (
        <div className="library-bone-tools">
          <Skeleton />
          <Skeleton />
        </div>
      )}
      <div className="library-grid" aria-hidden>
        {Array.from({ length: 12 }, (_, i) => (
          <div className="library-tile" key={i}>
            <Skeleton className="art-frame" />
            <Skeleton style={{ width: "79%", height: 14, marginTop: 10 }} />
            <Skeleton style={{ width: "48%", height: 11, marginTop: 7 }} />
          </div>
        ))}
      </div>
    </div>
  );
}

export function RelatedLibrary({
  item,
  open,
  browse,
}: {
  item: Item;
  open: (item: Item) => void;
  browse: (genre: string) => void;
}) {
  const [other, setOther] = useState<Item[]>([]);
  const genre = item.genres?.[0];
  useEffect(() => {
    if (!genre) return;
    const controller = new AbortController();
    void (async () => {
      try {
        const client = await authenticatedApiClient();
        const { data } = await client.GET("/api/v1/catalog/titles", {
          params: {
            query: { genre, sort: "year_desc", group_titles: true, limit: 9 },
          },
          signal: controller.signal,
        });
        if (!controller.signal.aborted)
          setOther(
            (data ?? [])
              .filter(
                (entry) =>
                  entry.id !== item.id &&
                  !(
                    entry.kind === item.kind &&
                    item.tmdbId &&
                    item.tmdbId === entry.tmdbId
                  ),
              )
              .slice(0, 8),
          );
      } catch {
        /* The main title and playback remain independent. */
      }
    })();
    return () => controller.abort();
  }, [genre, item]);
  if (!genre || !other.length) return null;
  return (
    <section className="related-library">
      <Button variant="ghost" onClick={() => browse(genre)}>
        More in {genre} <ChevronRight size={16} />
      </Button>
      <PosterGrid items={other} open={open} />
    </section>
  );
}
