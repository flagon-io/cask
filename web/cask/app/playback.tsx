"use client";
import {
  SelectField,
  SelectItem,
} from "@/components/ui/select";
import { PlayerChoices, Players } from "./player-choices";
import { PlaybackOptions } from "./playback-options";
import { conversionFor, playablePosition, streamConverted, type Conversion, type OutputOptions } from "./compatibility";
import { Button } from "@/components/ui/button";
import { Panel } from "@/components/ui/panel";

import {
  createContext,
  useContext,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { matches, SubtitleCoverage } from "./subtitle-coverage";
import { containsEpisode, episodeCode as code } from "./episode-code";
import { RequestedSubtitleSearch } from "./subtitle-queue";
import { ruleName, type Rule } from "./subtitle-profiles";
import { SubtitleManager } from "./subtitle-manager";
import { CaptionControls, subtitleLabel } from "./captions";
import { Captions, Play, RotateCcw, SkipForward, X } from "lucide-react";
import type { components } from "@/lib/generated/api";
import { authenticatedApiClient } from "@/lib/api-client";

export const PlaybackAccess = createContext({ allowed:false, admin:false });
type Track = components["schemas"]["PlaybackTrack"];
type Progress = components["schemas"]["PlaybackProgress"];
type Format = components["schemas"]["PlaybackFormat"];

function time(n: number) {
  const seconds = Math.floor(n);
  return [
    Math.floor(seconds / 3600) || null,
    Math.floor(seconds / 60) % 60,
    seconds % 60,
  ]
    .filter((n) => n !== null)
    .map((n, i) => String(n).padStart(i ? 2 : 1, "0"))
    .join(":");
}
export { time as playbackTime, code as episodeCode };
function nextIndex(list: Track[], current: number) {
  const t = list[current];
  if (t?.next_part_id) {
    return list.findIndex(candidate => candidate.id === t.next_part_id &&
      candidate.movie_part === (t.movie_part ?? 0) + 1 && candidate.movie_parts === t.movie_parts);
  }
  if (!t?.episode) return -1;
  const next = list.findIndex(
    (v, i) => i > current && ((v.episode??0) > (t.episode_end??t.episode??0) || v.season !== t.season),
  );
  const candidate = list[next];
  if (!candidate) return -1;
  return (candidate.season === t.season &&
    candidate.episode === (t.episode_end??t.episode) + 1) ||
    (!!t.season && candidate.season === t.season + 1 && candidate.episode === 1)
    ? next
    : -1;
}
function startIndex(list: Track[]) {
  let latest = -1;
  list.forEach((t, i) => {
    if (
      t.progress &&
      t.progress.seconds > 0 &&
      (latest < 0 ||
        Date.parse(t.progress.updated_at) >
          Date.parse(list[latest].progress!.updated_at))
    )
      latest = i;
  });
  if (latest < 0) return 0;
  if (!list[latest].progress?.completed) return latest;
  const next = nextIndex(list, latest);
  if (list[latest].movie_part && (next < 0 || list[next].progress?.completed)) return 0;
  return next < 0 ? latest : next;
}
function compatible(t: Track, f: Format) {
  const codec = (
    {
      h264: "avc1.42E01E",
      hevc: "hvc1.1.6.L93.B0",
      vp9: "vp9",
      vp8: "vp8",
      av1: "av01.0.04M.08",
    } as Record<string, string>
  )[f.video];
  const audio = (
    {
      aac: "mp4a.40.2",
      opus: "opus",
      vorbis: "vorbis",
      mp3: "mp3",
      ac3: "ac-3",
      eac3: "ec-3",
    } as Record<string, string>
  )[f.audio ?? ""];
  if (!codec || (f.audio && !audio)) return false;
  const video = document.createElement("video");
  const kind =
    t.container === "mkv"
      ? ["vp9", "vp8", "av1"].includes(f.video)
        ? "video/webm"
        : "video/mp4"
      : f.mime;
  if (t.container === "mkv" && !video.canPlayType("video/x-matroska"))
    return false;
  return !!video.canPlayType(
    `${kind}; codecs="${[codec, audio].filter(Boolean).join(", ")}"`,
  );
}

export function DirectPlay({
  autoStart,
  links,
  title,
  lookup,
  resumeTrack,
  season,
  startEpisode,
}: {
  autoStart?: boolean;
  links?: components["schemas"]["Item"]["players"];
  season?: number;
  startEpisode?: number;
  resumeTrack?: string;
  title: string;
  lookup?: string;
}) {
  const {allowed} = useContext(PlaybackAccess);
  return allowed && lookup ? (
    <LocalTitle
      autoStart={autoStart}
      links={links}
      resumeTrack={resumeTrack}
      season={season}
      startEpisode={startEpisode}
      key={lookup}
      title={title}
      lookup={lookup}
    />
  ) : <Players links={links}/>;
}

// Resolve local files only for the request the viewer opens. A full page
// of requests should never trigger a batch of file and codec probes.
export function RequestPlayback({item, episode}: {
  item: components["schemas"]["Request"];
  episode?: components["schemas"]["RequestEpisode"];
}) {
  const {allowed} = useContext(PlaybackAccess);
  const dialog = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);
  useEffect(() => {
    if (open) dialog.current?.showModal();
  }, [open]);
  if (!allowed || item.status !== "approved") return null;
  const status = item.fulfillment?.status;
  if (episode) {
    if (item.media.kind !== "series" || episode.status !== "available" ||
        (item.season === undefined ? episode.season === 0 : episode.season !== item.season)) return null;
  } else if (status !== "imported" && status !== "available" && !item.episode_progress?.available) return null;
  const {title, kind, tmdbId} = item.media;
  const season = episode?.season ?? item.season;
  const label = season === undefined ? title :
    title + (season === 0 ? " · Specials" : " · Season " + season);
  return <>
    <Button variant="secondary" onClick={() => setOpen(true)}>
      <Play size={15}/> {episode ? "Playback for " + code(episode) : "Playback"}
    </Button>
    {open && <Panel ref={dialog} className="title-dialog" aria-label="Request playback"
      onCancel={() => setOpen(false)}>
      <div className="dialog-top">
        <h2>{label}</h2>
        <Button className="icon-button" aria-label="Close playback options" onClick={() => setOpen(false)}><X size={18}/></Button>
      </div>
      <div className="panel-body">
        <LocalTitle title={title} lookup={kind+"-"+tmdbId} season={season}
          startEpisode={episode?.episode} requirements={item.subtitle_requirements}
          emptyMessage="No matching local video is available yet. Check again after the library refreshes."/>
      </div>
    </Panel>}
  </>;
}

// A restart can interrupt either read. Recreate the authenticated client on
// retry and never retry a denied request, missing file or a progress write.
async function playbackRead<T extends { response: Response }>(
  signal: AbortSignal,
  read: () => Promise<T>,
): Promise<T> {
  try {
    const result = await read();
    if (![408, 500, 502, 503, 504].includes(result.response.status)) return result;
  } catch (error) {
    if (signal.aborted || !(error instanceof TypeError)) throw error;
  }
  signal.throwIfAborted();
  await new Promise(resolve => setTimeout(resolve, 300 + Math.random() * 300));
  signal.throwIfAborted();
  return read();
}

function LocalTitle({
  autoStart,
  links,
  title,
  lookup,
  resumeTrack,
  season,
  startEpisode,
  requirements,
  emptyMessage,
}: {
  resumeTrack?: string;
  title: string;
  lookup: string;
  season?: number;
  startEpisode?: number;
  requirements?: Rule[];
  autoStart?: boolean;
  links?: components["schemas"]["Item"]["players"];
  emptyMessage?: string;
}) {
  const {admin} = useContext(PlaybackAccess);
  const [tracks, setTracks] = useState<Track[]>();
  const [index, select] = useState(0);
  const [playing, setPlaying] = useState(!!autoStart);
  const [format, setFormat] = useState<{
    id: string;
    available: boolean;
    conversion?: Conversion;
    direct?: boolean;
    subtitles?: Format["subtitles"];
    incomplete?: boolean;
    search?: boolean;
    message?: string;
  }>();
  const [error, setError] = useState("");
  const [restart, setRestart] = useState(false);
  const [privateSession, setPrivateSession] = useState(false);
  const [playlistAttempt, retryPlaylist] = useState(0);
  const [formatAttempt, retryFormat] = useState(0);
  const t = tracks?.[index];
  const next = tracks ? nextIndex(tracks, index) : -1;
  const resume = t?.progress && !t.progress.completed ? t.progress.seconds : 0;
  const ready = format?.id === t?.id && format?.available;

  useEffect(() => {
    const ctrl = new AbortController();
    void (async () => {
      try {
        const { data } = await playbackRead(ctrl.signal, async () =>
          (await authenticatedApiClient()).GET("/api/v1/playback/titles/{key}", {
            params: { path: { key: lookup } },
            cache: "no-store",
            signal: ctrl.signal,
          }));
        if (ctrl.signal.aborted) return;
        if (!data) throw Error();
        const matches = season === undefined ? data.tracks :
          data.tracks.filter(track => track.episode && (track.season ?? 0) === season);
        setTracks(matches);
        // An explicit episode must never fall back to the last watched file.
        const idx = startEpisode === undefined ? startIndex(matches) :
          matches.findIndex(t => containsEpisode(t, startEpisode));
        select(idx);
        const current = matches[idx];
        if (
          resumeTrack &&
          current?.id === resumeTrack &&
          !current.progress?.completed
        )
          setPlaying(true);
      } catch {
        if (!ctrl.signal.aborted) setError("Could not check local playback.");
      }
    })();
    return () => ctrl.abort();
  }, [lookup, resumeTrack, season, startEpisode, playlistAttempt]);

  const id = t?.id;
  const container = t?.container;
  useEffect(() => {
    if (!id || !container) return;
    const ctrl = new AbortController();
    void (async () => {
      try {
        const { data } = await playbackRead(ctrl.signal, async () =>
          (await authenticatedApiClient()).GET("/api/v1/playback/files/{id}/format", {
            params: { path: { id } },
            cache: "no-store",
            signal: ctrl.signal,
          }));
        if (ctrl.signal.aborted) return;
        if (!data) throw Error();
        const direct = compatible({ id, container, bytes: 0 }, data);
        const conversion = conversionFor(data);
        const available = direct || !!conversion;
        setFormat({
          id,
          available,
          direct,
          conversion,
          subtitles: data.subtitles ?? [],
          incomplete: data.subtitle_scan_incomplete,
          search: data.subtitle_search,
          message: available
            ? undefined
            : `This browser can’t play ${[container, data.video, data.audio].filter(Boolean).join(" · ").toUpperCase()} directly.`,
        });
      } catch {
        if (!ctrl.signal.aborted)
          setFormat({
            id,
            available: false,
            message: "Could not read this video. Check the library file.",
          });
      }
    })();
    return () => ctrl.abort();
  }, [id, container, formatAttempt]);

  const checkAgain = <Button variant="secondary" onClick={() => {
    setError("");
    setTracks(undefined);
    retryPlaylist(n => n + 1);
  }}>Check playback again</Button>;
  if (error) return <><small role="status">{error}</small>{checkAgain}<Players links={links}/></>;
  if (!tracks)
    return (
      <div
        className="watch-skeleton"
        aria-label="Checking local files"
        role="status"
      />
    );
  if (!t) return emptyMessage ? <><p role="status">{emptyMessage}</p>{checkAgain}</> : <Players links={links}/>;
  function saved(id: string, progress: Progress) {
    setTracks((prev) =>
      prev?.map((v) => (v.id === id ? { ...v, progress } : v)),
    );
  }
  const manage = admin && format?.id === t.id && (
    <>
      <SubtitleManager
        key={t.id}
        id={t.id}
        name={title + " · " + code(t) + " · " + t.container.toUpperCase()}
        tracks={format.subtitles ?? []}
        changed={(subtitles) => setFormat((current) =>
          current?.id === t.id ? { ...current, subtitles } : current
        )}
      />
      {tracks.length > 1 && (
        <SubtitleCoverage
          title={title}
          videos={tracks}
          code={code}
          changed={(id, subtitles) => setFormat((current) =>
            current?.id === id ? { ...current, subtitles } : current
          )}
        />
      )}
    </>
  );
  const play = (fromStart: boolean) => {
    setRestart(fromStart);
    setPlaying(true);
  };
  return (
    <div className="local-play">
      {!!t.movie_part && !t.movie_parts && <p role="status">Check the part numbers and file formats. Automatic playback is off when parts are missing, conflicting or unsupported.</p>}
      {tracks.length > 1 && (
        <SelectField
          aria-label={t.episode ? "Episode to play" : t.movie_part ? "Movie part to play" : "Version to play"}
          value={index}
          onValueChange={(next) => select(Number(next))}
        >
          {tracks.map((v, i) => (
            <SelectItem key={v.id} value={i}>
              {code(v)} · {v.container.toUpperCase()} ·{" "}
              {Math.max(1, Math.round(v.bytes / 1048576))} MB
              {v.progress?.completed
                ? " · Watched"
                : v.progress?.seconds
                  ? " · " + time(v.progress.seconds)
                  : ""}
            </SelectItem>
          ))}
        </SelectField>
      )}
      {!!requirements?.length && format?.id === t.id && (
        <section className="requested-tracks" aria-label="Requested subtitles" aria-live="polite">
          <strong>Requested subtitles</strong>
          {format.subtitles === undefined ? <p>Could not check subtitles on this file.</p> :
            requirements.map(rule => {
              const found = format.subtitles?.some(track => matches(track, rule.language, rule.kind));
              return <div key={t.id + ":" + rule.language + ":" + rule.kind}>
                <span className={found ? "muted" : "error"}>{found ? "Available" : format.incomplete ? "Could not verify" : "Missing"}</span>
                {" · "}{ruleName(rule)}
                {!found && !format.incomplete && admin && format.search && (
                  <RequestedSubtitleSearch title={title} track={t} rule={rule}
                    imported={track => setFormat(current => {
                      if (current?.id !== t.id || current.subtitles?.some(s => s.id === track.id)) return current;
                      return { ...current, subtitles: [...(current.subtitles ?? []), track] };
                    })}
                  />
                )}
              </div>;
            })}
        </section>
      )}
      <PlayerChoices key={t.id} file={t.id} local={!!ready}>
      {format?.id !== t.id ? (
        <div
          className="watch-skeleton"
          role="status"
          aria-label="Checking video format"
        />
      ) : ready ? (
        <>
        {!format.direct && format.conversion && <small>Server conversion · up to 720p</small>}
        <label className="monitor-check">
          <input type="checkbox" checked={privateSession} disabled={playing}
            onChange={event => setPrivateSession(event.target.checked)} />
          Watch without saving progress
        </label>
        <div className="watch-buttons">
          <Button type="button" onClick={() => play(false)}>
            <Play size={15} fill="currentColor" />
            {resume > 0
              ? "Resume at " + time(resume)
              : t.progress?.completed
                ? "Watch again"
                : "Watch in Cask"}
          </Button>
          {resume > 0 && (
            <Button
              type="button"
              variant="secondary"
              onClick={() => play(true)}
            >
              <RotateCcw size={14} />
              Restart
            </Button>
          )}
          {manage}
        </div>
        </>
      ) : (
        <><small role="status">{format.message}</small>
          {format.subtitles === undefined && <Button variant="secondary" onClick={() => {
            setFormat(undefined);
            retryFormat(n => n + 1);
          }}>Retry video check</Button>}
          {manage}</>
      )}
      </PlayerChoices>
      {playing && (
        <Player
          title={title}
          key={t.id}
          track={t}
          start={restart ? 0 : resume}
          privateSession={privateSession}
          ready={!!ready}
          conversion={ready ? format?.conversion : undefined}
          direct={!!format?.direct}
          subtitles={ready ? format?.subtitles : undefined}
          problem={format?.id === t.id ? format?.message : undefined}
          next={tracks[next]}
          advance={() => {
            setRestart(false);
            select(next);
          }}
          close={() => setPlaying(false)}
          saved={saved}
        />
      )}
    </div>
  );
}

type Props = {
  title: string;
  track: Track;
  start: number;
  privateSession: boolean;
  ready: boolean;
  direct: boolean;
  conversion?: Conversion;
  subtitles?: Format["subtitles"];
  problem?: string;
  next?: Track;
  advance: () => void;
  close: () => void;
  saved: (id: string, p: Progress) => void;
};

function Player({
  title,
  track,
  start,
  privateSession,
  ready,
  direct,
  conversion,
  subtitles,
  problem,
  next,
  advance,
  close,
  saved,
}: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const video = useRef<HTMLVideoElement>(null);
  const [captions, showCaptions] = useState(false);
  const [message, setMessage] = useState("");
  const [failure, setFailure] = useState(false);
  const [forceConversion, setForceConversion] = useState(false);
  const [options,setOptions] = useState<OutputOptions>({});
  const outputKey = (options.quality??"auto")+"-"+(options.audio??0);
  const resumePlayback=useRef(true);
  const convert = (!direct || forceConversion || !!options.audio || !!options.quality) && conversion;
  function switchOutput(next:OutputOptions) {
    const node=video.current;
    if(node && !failure){
      resumePlayback.current=!node.paused;
      position.current=playablePosition(node,position.current);
      node.pause();
      void save(node);
    }
    started.current=false;
    setFailure(false);
    setOptions(next);
  }
  useEffect(() => {
    if (!ready || !convert || failure || !video.current) return;
    return streamConverted(video.current, track.id, convert, position.current, () => setFailure(true),"files",options);
  }, [ready, convert, failure, track.id, options]);
  const [ended, finish] = useState(false);
  const [count, setCount] = useState<number>();
  const position = useRef(start);
  const revision = useRef(track.progress?.revision ?? 0);
  const stopped = useRef(false);
  const writes = useRef(Promise.resolve());
  const last = useRef(0);
  const started = useRef(false);
  const [busy, setBusy] = useState(false);
  const consecutive = next && (track.next_part_id === next.id ||
    (track.episode && ((track.season === next.season && next.episode === (track.episode_end??track.episode) + 1) ||
      (!!track.season && next.season === track.season + 1 && next.episode === 1))));

  function save(node: HTMLVideoElement, done = node.ended) {
    const duration = node.duration;
    if (
      privateSession ||
      stopped.current ||
      !started.current ||
      !Number.isFinite(duration) ||
      duration <= 0
    )
      return writes.current;
    const seconds = done ? duration : Math.min(playablePosition(node, position.current), duration);
    if (seconds <= 0) return writes.current;
    position.current = seconds;
    last.current = Date.now();
    writes.current = writes.current
      .then(async () => {
        if (stopped.current) return;
        const client = await authenticatedApiClient();
        const { data, response } = await client.PUT(
          "/api/v1/playback/files/{id}/progress",
          {
            params: { path: { id: track.id } },
            keepalive: true,
            body: {
              seconds,
              duration,
              completed: done,
              revision: revision.current,
            },
          },
        );
        if (response.status === 409) {
          stopped.current = true;
          setMessage(
            "Progress changed on another device. Reopen this title to sync.",
          );
          return;
        }
        if (!data) throw Error();
        revision.current = data.revision;
        saved(track.id, data);
        setMessage("");
      })
      .catch(() =>
        setMessage("Could not save progress. Check your connection."),
      );
    return writes.current;
  }
  useLayoutEffect(() => {
    const node = dialog.current!;
    node.showModal();
    return () => {
      node.close();
    };
  }, []);
  useEffect(() => {
    const node = video.current;
    if (!node || !ready) return;
    const persist = () => {
      void save(node);
    };
    const visibility = () => {
      if (document.hidden) persist();
    };
    window.addEventListener("pagehide", persist);
    document.addEventListener("visibilitychange", visibility);
    return () => {
      window.removeEventListener("pagehide", persist);
      document.removeEventListener("visibilitychange", visibility);
      node.pause();
      persist();
    };
  }, [ready, failure, convert, options]);
  useEffect(() => {
    if (count === undefined) return;
    if (count <= 0) {
      advance();
      return;
    }
    const timer = setTimeout(() => setCount(count - 1), 1000);
    return () => clearTimeout(timer);
  }, [count, advance]);

  async function leave(fn: () => void) {
    if (busy) return;
    setBusy(true);
    setCount(undefined);
    const node = video.current;
    if (node) {
      node.pause();
      await Promise.race([
        save(node),
        new Promise((resolve) => setTimeout(resolve, 1200)),
      ]);
    }
    fn();
  }
  return (
    <dialog
      className="cask-cinema"
      aria-label={"Playing " + title}
      ref={dialog}
      onCancel={(e) => {
        e.preventDefault();
        e.stopPropagation();
        void leave(close);
      }}
    >
      <section className="cinema-heading">
      <header>
        <div>
          <small>{code(track)}</small>
          {privateSession && <small>Progress off</small>}
          {convert && <small>Server conversion</small>}
          <h2>{title}</h2>
        </div>
        {!!subtitles?.length && !failure && (
          <Button variant="ghost" className="icon-button caption-toggle" aria-label="Captions" aria-expanded={captions} onClick={() => showCaptions(!captions)}>
            <Captions size={20} />
          </Button>
        )}
        <Button
          type="button"
          className="icon-button"
          aria-label="Close player"
          disabled={busy}
          onClick={() => void leave(close)}
        >
          <X />
        </Button>
      </header>
      {ready && conversion && !ended &&
        <PlaybackOptions conversion={conversion} value={options} original={direct&&!forceConversion} change={switchOutput}/>}
      {!!subtitles?.length && !failure && <CaptionControls key={outputKey} video={video} tracks={subtitles} open={captions} />}
      </section>
      <div className="screen">
        {problem || failure ? (
          <div role="alert">
            <p>
              {problem || (convert
                ? "Server conversion stopped. Check the file and server load, then try again."
                : "This browser couldn’t play the file.")}
            </p>
            {failure && conversion && <Button type="button" onClick={() => {
              started.current = false;
              setForceConversion(true);
              setFailure(false);
            }}>{convert ? "Retry conversion" : "Try server conversion"}</Button>}
            <Button type="button" onClick={() => void leave(close)}>
              Back to title
            </Button>
          </div>
        ) : !ready ? (
          <div role="status">Opening video…</div>
        ) : (
          <video
            key={outputKey}
            ref={video}
            aria-label={title}
            src={convert ? undefined : `/api/v1/playback/files/${track.id}/stream`}
            playsInline
            controls
            autoPlay={resumePlayback.current}
            preload="metadata"
            onLoadedMetadata={(e) => {
              const v = e.currentTarget;
              if (position.current > 0 && position.current < v.duration)
                v.currentTime = position.current;
            }}
            onPlaying={(e) => {
              const node = e.currentTarget;
              if (!node.videoWidth) {
                setFailure(true);
                node.pause();
                return;
              }
              started.current = true;
              last.current = Date.now();
              finish(false);
              setCount(undefined);
            }}
            onTimeUpdate={(e) => {
              if (started.current) position.current = playablePosition(e.currentTarget, position.current);
              if (!e.currentTarget.paused && Date.now() - last.current >= 10000)
                void save(e.currentTarget);
            }}
            onPause={(e) => {
              void save(e.currentTarget);
            }}
            onSeeked={(e) => {
              if (e.currentTarget.paused) void save(e.currentTarget);
            }}
            onError={() => setFailure(true)}
            onEnded={(e) => {
              void save(e.currentTarget, true);
              finish(true);
              if (consecutive) setCount(8);
            }}
          >
            {subtitles?.map((s) => (
              <track
                key={s.id}
                data-id={s.id}
                kind={s.variant === "sdh" || s.variant === "cc" ? "captions" : "subtitles"}
                label={subtitleLabel(s)}
                srcLang={s.language}
                src={`/api/v1/playback/files/${track.id}/subtitles/${s.id}`}
              />
            ))}
          </video>
        )}
      </div>
      <footer>
        <span role="status">
          {message ||
            (ended && !next
              ? "Finished"
              : count !== undefined
                ? `Next ${track.movie_part ? "part" : "episode"} in ${count}s`
                : "")}
        </span>
        {count !== undefined && (
          <Button
            type="button"
            variant="secondary"
            onClick={() => setCount(undefined)}
          >
            Cancel
          </Button>
        )}
        {next && (
          <Button
            type="button"
            className={ended ? "" : "secondary"}
            disabled={busy}
            onClick={() => void leave(advance)}
          >
            <SkipForward size={16} />
            Next {code(next)}
          </Button>
        )}
      </footer>
    </dialog>
  );
}
