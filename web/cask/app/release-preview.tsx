"use client";
import { Button } from "@/components/ui/button";

import { Check, Search } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Schema = components["schemas"];
type Preview = Schema["MoviePreview"];
const reasons: Record<Schema["ReleaseRejection"]["reason"], string> = {
  language:"Required language label missing",
  audio:"Required audio label missing",
  edition:"Required edition label missing",
  format_required: "Required custom format missing",
  format_blocked: "Blocked custom format",
  excluded:"Excluded release label",
  score: "Below minimum score",
  protocol: "No supported download link",
  identity: "TMDB ID conflicts with the title",
  missing_id: "TMDB ID missing",
  size: "Unknown size or outside limits",
  seeders: "Too few or unknown seeders",
  title: "Title, year or episode mismatch",
  format: "Sample, wrong scope or unsupported format",
  resolution: "Missing, conflicting or excluded resolution",
  codec: "Missing or incompatible codec label",
  settings: "Invalid search settings",
};

function Points({ item }: { item: Schema["MovieCandidate"] }) {
  return (
    <div className="points">
      <b>{item.score ?? 0} pts</b>
      {item.breakdown?.map(({ label, points }, index) => (
        <span key={index+label}>
          {label} {points > 0 ? "+" : ""}
          {points}
        </span>
      ))}
    </div>
  );
}

export function ReleasePreview({
  preview,
  preferred,
}: {
  preview: Preview;
  preferred: string;
}) {
  const skipped = preview.skipped ?? [];
  const total = skipped.reduce((sum, r) => sum + r.count, 0);
  const best = preview.best;
  return (
    <div className="release-preview">
      {best ? (
        <div className="best-release">
          <h3>
            <Check size={16} /> Top match
          </h3>
          <strong>{best.title}</strong>
          <Points item={best} />
          {best.quality && (
            <small>
              {best.quality}{" "}
              {best.quality === preferred ? "preferred" : "fallback"}
            </small>
          )}
          <small>
            {(best.size_bytes / 2 ** 30).toFixed(2)} GiB · {best.protocol==="usenet"?"Usenet":`${best.seeders} seeders`} · {preview.count} eligible
          </small>
        </div>
      ) : (
        <p>
          {total
            ? "No matching release."
            : "This source returned no releases for the search."}
        </p>
      )}
      {preview.alternatives?.length ? (
        <details className="runners">
          <summary>Compare next matches</summary>
          {preview.alternatives.map((r, i) => (
            <div key={r.id + i}>
              <strong>{r.title}</strong>
              <Points item={r} />
              <small>
                {r.quality} · {(r.size_bytes / 2 ** 30).toFixed(2)} GiB ·{" "}
                {r.protocol==="usenet"?"Usenet":`${r.seeders} seeders`}
              </small>
            </div>
          ))}
        </details>
      ) : null}
      {total > 0 && (
        <div className="skipped">
          <h4>
            {total} of {total + preview.count} skipped
          </h4>
          <dl>
            {skipped.map(({ reason, count }) => (
              <div key={reason}>
                <dt>{reasons[reason]}</dt>
                <dd>{count}</dd>
              </div>
            ))}
          </dl>
          <small>Each release counts once, under its first failed check.</small>
        </div>
      )}
    </div>
  );
}

export function MonitorPreview({
  input,
  label,
  valid,
}: {
  input: (form: HTMLFormElement) => Schema["MonitorInput"];
  label: string;
  valid: boolean;
}) {
  const [result, setResult] = useState<Preview>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [preferred, setPreferred] = useState("");
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);
  async function run(form: HTMLFormElement) {
    const body = input(form);
    const controller = new AbortController();
    request.current = controller;
    setPreferred(body.rule.quality);
    setBusy(true);
    setError("");
    setResult(undefined);
    try {
      const c = await authenticatedApiClient();
      const { data, error } = await c.POST("/api/v1/monitors/preview", {
        body,
        signal: controller.signal,
      });
      if (controller.signal.aborted) return;
      if (data) setResult(data);
      else setError(error?.detail ?? "Could not check releases.");
    } catch {
      if (!controller.signal.aborted)
        setError("Could not reach the monitoring service.");
    } finally {
      if (!controller.signal.aborted) setBusy(false);
    }
  }
  return (
    <section className="monitor-preview">
      <Button
        variant="secondary"
        type="button"
        disabled={!valid || busy}
        onClick={(e) => {
          if (e.currentTarget.form) void run(e.currentTarget.form);
        }}
      >
        <Search size={15} />
        {busy ? "Checking releases…" : label}
      </Button>
      <small>No downloads or changes to your library.</small>
      <div aria-live="polite">
        {error && <p role="alert">{error}</p>}
        {result && <ReleasePreview preview={result} preferred={preferred} />}
      </div>
    </section>
  );
}
