"use client";
import { ReleaseRejections } from "./release-rejections";
import { Button } from "@/components/ui/button";

import { Check, Search } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Schema = components["schemas"];
type Preview = Schema["MoviePreview"];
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
      {(preview.pages_read ?? 0) > 1 && <small>Checked {preview.pages_read} indexer pages</small>}
      {!!preview.unavailable_sources && <p className="notice">Unavailable indexers · {preview.unavailable_sources}. Results include only sources that responded.</p>}
      {preview.search_limited && <p className="notice">Some results could not be checked. The source stopped advancing or reached the search limit.</p>}
      {!!preview.pending_wait_minutes && (
        <p>A matching fallback has a {preview.pending_wait_minutes} minute wait. Only automatic searches start the timer.</p>
      )}
      {preview.retry_at && (
        <p>First release clears its delay <time dateTime={preview.retry_at}>{new Date(preview.retry_at).toLocaleString()}</time></p>
      )}
      {best ? (
        <div className="best-release">
          <h3>
            <Check size={16} /> Top match
          </h3>
          <strong>{best.title}</strong>
          <small>{best.source}</small>
          {best.verified_box_set && <small>Verified every episode in the box set</small>}
          <Points item={best} />
          {best.quality && (
            <small>
              {best.quality}{" "}
              {best.quality === preferred ? "preferred" : "fallback"}
            </small>
          )}
          <small>
            {(best.size_bytes / 2 ** 30).toFixed(2)} GiB · {best.protocol==="usenet"?"Usenet":`${best.seeders} seeders`} · {preview.count} eligible
            {best.rss_last_seen && <> / RSS history. Last seen {new Date(best.rss_last_seen).toLocaleString()}</>}
          </small>
        </div>
      ) : (
        <p>
          {preview.search_limited ? "No match in the pages checked." : total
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
              {r.verified_box_set && <small>Verified every episode in the box set</small>}
              <small>{r.source}{r.rss_last_seen && <> / RSS history. Last seen {new Date(r.rss_last_seen).toLocaleString()}</>}</small>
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
          <ReleaseRejections skipped={skipped} />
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
