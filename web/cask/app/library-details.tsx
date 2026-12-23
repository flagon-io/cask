"use client";
import { Panel } from "@/components/ui/panel";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Lines } from "./skeletons";

import { DirectPlay } from "./playback";
import { useEffect, useRef, useState } from "react";
import { LibraryArt, RelatedLibrary } from "./library-art";
import { X, Play, ArrowUpRight } from "lucide-react";
import type { components } from "@/lib/generated/api";
import { authenticatedApiClient } from "@/lib/api-client";

type Item = components["schemas"]["Item"];
type Media = components["schemas"]["Media"];
type Source = components["schemas"]["Source"];

export function Players({
  links,
  choose,
}: {
  links: Item["players"];
  choose?: () => void;
}) {
  if (!links?.length) return null;
  if (choose && links.length > 1)
    return (
      <Button className="player-choice" onClick={choose}>
        <Play size={13} fill="currentColor" />
        Choose player
      </Button>
    );
  const names = { plex: "Plex", emby: "Emby", jellyfin: "Jellyfin" };
  return (
    <div className={choose ? "player-list compact" : "player-list"}>
      {links.map((link) => {
        const label = names[link.kind];
        const multiple = links.some(
          (other) =>
            other.kind === link.kind && other.source_id !== link.source_id,
        );
        if (!/^https?:\/\//i.test(link.url)) return null;
        return (
          <a
            key={link.source_id}
            href={link.url}
            target="_blank"
            rel="noopener noreferrer"
            title={link.name}
          >
            <Play size={13} fill="currentColor" aria-hidden />
            <span>
              Watch on {label}
              {multiple && ` · ${link.name}`}
            </span>
            <ArrowUpRight size={15} aria-hidden />
          </a>
        );
      })}
    </div>
  );
}

export function LibraryDetails({
  item,
  source,
  sourceNames,
  resumeTrack,
  onGenre,
  onSelect,
  onClose,
}: {
  item: Item;
  source?: Source;
  sourceNames?: Map<string, string>;
  resumeTrack?: string;
  onGenre: (genre: string) => void;
  onSelect: (item: Item) => void;
  onClose: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [media, setMedia] = useState<Media>();
  const [loading, setLoading] = useState(!!item.tmdbId);
  const [artFailed, setArtFailed] = useState(false);
  useEffect(() => {
    const node = dialog.current;
    node?.showModal();
    const controller = new AbortController();
    if (item.tmdbId)
      void (async () => {
        try {
          const client = await authenticatedApiClient();
          const { data } = await client.GET(
            "/api/v1/discovery/media/{kind}/{id}",
            {
              params: { path: { kind: item.kind, id: item.tmdbId! } },
              signal: controller.signal,
              cache: "no-store",
            },
          );
          if (!controller.signal.aborted && data) setMedia(data);
        } catch {
          /* Local library facts are still available without metadata. */
        } finally {
          if (!controller.signal.aborted) setLoading(false);
        }
      })();
    return () => {
      controller.abort();
      if (node?.open) node.close();
    };
  }, [item]);
  const onServer =
    source?.kind === "plex" ||
    source?.kind === "jellyfin" ||
    source?.kind === "emby";
  const availability = onServer
    ? "On media server"
    : item.fileState === "has_files"
      ? "Available"
      : item.fileState === "no_files"
        ? "Missing"
        : "Unknown";
  return (
    <Panel
      ref={dialog}
      className="title-dialog library-detail"
      aria-labelledby="library-detail-title"
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
    >
      {media?.backdropUrl && !artFailed && (
        <img
          className="detail-art"
          src={media.backdropUrl}
          alt=""
          referrerPolicy="no-referrer"
          onError={() => setArtFailed(true)}
        />
      )}
      <div className="dialog-top">
        <small>{item.kind === "movie" ? "Movie" : "Series"}</small>
        <Button
          className="icon-button"
          aria-label="Close details"
          onClick={onClose}
        >
          <X size={20} />
        </Button>
      </div>
      <div className="panel-body">
        <div className="detail-grid">
          <div className="poster">
            <LibraryArt item={item} fallback={media?.posterUrl} detail />
          </div>
          <div className="detail-info">
            <h2 id="library-detail-title">{item.title}</h2>
            <p className="muted">
              {[
                item.year ?? media?.year,
                media?.runtimeMinutes
                  ? `${media.runtimeMinutes} min`
                  : undefined,
                media?.seasonCount ? `${media.seasonCount} seasons` : undefined,
              ]
                .filter(Boolean)
                .join(" · ")}
            </p>
            <Badge
              className={`${onServer || item.fileState === "has_files" ? "good" : item.fileState === "no_files" ? "warn" : ""}`}
            >
              {availability}
            </Badge>
            {item.players && item.players.length > 1 && (
              <small className="player-heading">Choose a player</small>
            )}
            <DirectPlay
              resumeTrack={resumeTrack}
              title={item.title}
              lookup={
                item.sourceId === "cask:library"
                  ? item.id.slice("cask:library:".length)
                  : item.tmdbId
                    ? `${item.kind}-${item.tmdbId}`
                    : undefined
              }
            />
            <Players links={item.players} />
            {loading ? (
              <Lines label="Loading title details" />
            ) : media?.overview ? (
              <p>{media.overview}</p>
            ) : null}
            {item.genres?.length ? (
              <div className="library-genres">
                {item.genres.map((g) => (
                  <Button
                    key={g}
                    variant="secondary"
                    onClick={() => onGenre(g)}
                  >
                    {g}
                  </Button>
                ))}
              </div>
            ) : media?.genres?.length ? (
              <p className="muted">{media.genres.join(" · ")}</p>
            ) : null}
            <details
              className="library-source"
              open={!!item.other_sources?.length}
            >
              <summary>Library details</summary>
              <dl className="library-facts">
                <dt>Library source</dt>
                <dd>{source?.name ?? item.sourceId}</dd>
                {!!item.other_sources?.length && (
                  <>
                    <dt>Also listed by</dt>
                    <dd>
                      {item.other_sources
                        .map((id) => sourceNames?.get(id) ?? id)
                        .join(", ")}
                    </dd>
                  </>
                )}
                {item.kind === "series" && item.fileCount !== undefined && (
                  <>
                    <dt>
                      {source?.kind === "local"
                        ? "Video files"
                        : "Episodes reported"}
                    </dt>
                    <dd>{item.fileCount}</dd>
                  </>
                )}
                {item.tmdbId && (
                  <>
                    <dt>TMDB</dt>
                    <dd>
                      <a
                        href={`https://www.themoviedb.org/${item.kind === "movie" ? "movie" : "tv"}/${item.tmdbId}`}
                        target="_blank"
                        rel="noreferrer"
                      >
                        {item.tmdbId}
                      </a>
                    </dd>
                  </>
                )}
                {item.tvdbId && (
                  <>
                    <dt>TVDB</dt>
                    <dd>{item.tvdbId}</dd>
                  </>
                )}
              </dl>
            </details>
          </div>
        </div>
        <RelatedLibrary item={item} open={onSelect} browse={onGenre} />
      </div>
    </Panel>
  );
}
