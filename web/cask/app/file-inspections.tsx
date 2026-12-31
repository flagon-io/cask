import type { components } from "@/lib/generated/api";

type Result = components["schemas"]["VideoInspection"];

function status(file: Result) {
  if (file.health === "missing") return "File missing";
  if (file.health === "changed") return "File changed";
  if (file.health !== "verified") return "Check storage";
  if (file.stream_state === "no_audio") return "No recognized main audio track";
  if (file.stream_state === "unknown") return "Could not verify format";
  if (file.stream_state === "ok") return "Video and audio recognized";
  return "File verified, streams unchecked";
}

export function FileInspections({results}: {results: components["schemas"]["FileInspections"]}) {
  const issues = results.files.filter(f=>f.health !== "verified" || f.stream_state === "no_audio" || f.stream_state === "unknown");
  return <details>
    <summary className="cursor-pointer">
      Import checks{issues.length ? " ("+issues.length+" need review)" : ""}
    </summary>
    {results.files.map(file=>{
      const review = file.review;
      return <div key={file.disc ?? 0}>
        <strong>{file.disc ? "Disc "+file.disc+" / " : ""}{status(file)}</strong>
        {file.checked && <small>Streams checked <time dateTime={file.checked}>{new Date(file.checked).toLocaleString()}</time></small>}
        {review.video_codec && <small>
          {review.video_codec.toUpperCase()} / {review.copy_audio+review.encode_audio} audio tracks / {review.drop_subtitles} embedded subtitles
        </small>}
      </div>;
    })}
  </details>;
}
