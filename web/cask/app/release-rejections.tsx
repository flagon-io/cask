import type { components } from "@/lib/generated/api";

type Schema = components["schemas"];
export const reasons: Record<Schema["ReleaseRejection"]["reason"], string> = {
  language:"Required language label missing",
  audio:"Required audio label missing",
  edition:"Required edition label missing",
  format_required: "Required custom format missing",
  format_blocked: "Blocked custom format",
  excluded:"Excluded release label",
  box_set:"Could not verify every episode in the torrent",
  previously_skipped:"Previously skipped release",
  score: "Below minimum score",
  protocol: "No supported download link",
  identity: "TMDB ID conflicts with the title",
  missing_id: "TMDB ID missing",
  runtime: "TMDB runtime unavailable",
  runtime_size: "Outside size per minute limits",
  delayed: "Waiting for release delay",
  unknown_age: "Missing or future publication date",
  size: "Unknown size or outside limits",
  seeders: "Too few or unknown seeders",
  title: "Title, year or episode mismatch",
  format: "Sample, wrong scope or unsupported format",
  quality_source: "Missing, conflicting or excluded release source for this resolution",
  resolution: "Missing, conflicting or excluded resolution",
  codec: "Missing or incompatible codec label",
  settings: "Invalid search settings",
};

export function ReleaseRejections({ skipped }: { skipped: Schema["ReleaseRejection"][] }) {
  return (
    <>
      <dl>
        {skipped.map(({ reason, count }) => (
          <div key={reason}>
            <dt>{reasons[reason]}</dt>
            <dd>{count}</dd>
          </div>
        ))}
      </dl>
      <small>Each release counts once, under its first failed check.</small>
    </>
  );
}
