import type { components } from "@/lib/generated/api";

export type OutputOptions = { audio?:number; quality?:"720p"|"480p"|"360p" };
export type Conversion = { duration: number; length: number; mime: string; tracks: NonNullable<components["schemas"]["PlaybackFormat"]["audio_tracks"]> };

// During a seek currentTime jumps to the destination before any frame is
// available there. Keep the last playable position through a stall or retry.
export function playablePosition(node: HTMLVideoElement, previous: number): number {
  if (node.seeking || node.readyState < node.HAVE_CURRENT_DATA || node.error || !Number.isFinite(node.currentTime))
    return previous;
  return node.currentTime;
}

export function conversionFor(format: components["schemas"]["PlaybackFormat"]): Conversion | undefined {
  const duration = format.duration_seconds;
  const length = format.segment_seconds;
  const mime = format.audio
    ? 'video/mp4; codecs="avc1.42C01F, mp4a.40.2"'
    : 'video/mp4; codecs="avc1.42C01F"';
  if (duration && length && typeof MediaSource !== "undefined" && MediaSource.isTypeSupported(mime))
    return { duration, length, mime, tracks:format.audio_tracks??[] };
}

// Keep a moving window around the playhead. Every segment is independently
// decodable, so a long seek or resume never requires encoding from the start.
export function streamConverted(
  node: HTMLVideoElement, id: string, format: Conversion, start: number, fail: () => void,
  sourceType: "files" | "transfers" = "files", options: OutputOptions = {},
) {
  const { duration, length, mime } = format;
  const source = new MediaSource();
  const url = URL.createObjectURL(source);
  const last = Math.ceil(duration / length) - 1;
  let target = start < duration ? start : 0;
  let buffer: SourceBuffer | undefined;
  let pending: AbortController | undefined;
  let closed = false;
  let initialized = false;
  const loaded = new Set<number>();

  function stop() {
    closed = true;
    pending?.abort();
    node.removeEventListener("timeupdate", pump);
    node.removeEventListener("seeking", seek);
    source.removeEventListener("sourceopen", open);
    buffer?.removeEventListener("updateend", pump);
    buffer?.removeEventListener("error", error);
    URL.revokeObjectURL(url);
  }
  function error() {
    if (closed) return;
    stop();
    fail();
  }
  function open() {
    if (initialized) return;
    try {
      buffer = source.addSourceBuffer(mime);
      source.duration = duration;
      buffer.addEventListener("updateend", pump);
      buffer.addEventListener("error", error);
      initialized = true;
      pump();
    } catch { error(); }
  }
  function seek() {
    target = node.currentTime;
    pending?.abort();
    pending = undefined;
    pump();
  }
  function pump() {
    if (closed || !buffer || buffer.updating || pending || source.readyState === "closed") return;
    try {
      const now = node.readyState ? node.currentTime : target;
      const index = Math.min(last, Math.floor(now / length));
      for (const n of loaded) {
        if (n < index - 2 || n > index + 3) {
          loaded.delete(n);
          buffer.remove(n * length, (n + 1) * length);
          return;
        }
      }
      for (let n = index; n <= Math.min(last, index + 2); n++) {
        if (loaded.has(n)) continue;
        const controller = new AbortController();
        pending = controller;
        void append(n, controller);
        return;
      }
      if (loaded.has(last) && source.readyState === "open") source.endOfStream();
    } catch { error(); }
  }
  async function append(index: number, controller: AbortController) {
    const { signal } = controller;
    try {
      const query=new URLSearchParams({segment:String(index)});
      if(options.audio)query.set("audio_track",String(options.audio));
      if(options.quality)query.set("quality",options.quality);
      const response = await fetch(`/api/v1/playback/${sourceType}/${id}/stream?${query}`, {
        cache: "no-store", credentials: "same-origin", redirect: "error",
        signal: AbortSignal.any([signal, AbortSignal.timeout(25000)]),
      });
      if (!response.ok || response.headers.get("Content-Type") !== "video/mp4") throw Error();
      const bytes = await response.arrayBuffer();
      if (signal.aborted || !buffer) return;
      pending = undefined;
      buffer.timestampOffset = index * length;
      buffer.appendBuffer(bytes);
      loaded.add(index);
    } catch {
      if (!signal.aborted) error();
    }
  }
  node.addEventListener("timeupdate", pump);
  node.addEventListener("seeking", seek);
  source.addEventListener("sourceopen", open);
  node.src = url;
  return stop;
}
