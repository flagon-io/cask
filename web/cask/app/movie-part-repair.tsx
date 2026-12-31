"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { Review } from "./monitor-maintenance";

type Schema = components["schemas"];
const endpoint = "/api/v1/fulfillments/{id}/movie-parts";

export function MoviePartRepair({ job, title, refresh, disabled }: {
  job: Schema["Fulfillment"];
  title: string;
  refresh: () => void;
  disabled?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [review, setReview] = useState<Schema["MoviePartReview"]>();
  const [number, select] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const params = { path: { id: job.id }, header: { "If-Match": '"rev-' + job.revision + '"' } };

  async function inspect() {
    setOpen(true);
    setReview(undefined);
    select(0);
    setBusy(true);
    setError("");
    try {
      const client = await authenticatedApiClient();
      const result = await client.GET(endpoint, { params, cache: "no-store" });
      if (result.data) setReview(result.data);
      else setError(result.error?.detail || "Could not check the movie parts.");
    } catch {
      setError("Could not reach Cask. Close and try again.");
    } finally {
      setBusy(false);
    }
  }

  async function restore() {
    if (!number) return;
    setBusy(true);
    setError("");
    try {
      const client = await authenticatedApiClient();
      const result = await client.PUT(endpoint, { params, body: { number } });
      if (!result.data) {
        setError(result.error?.detail || "Refresh and check the files again.");
        return;
      }
      setOpen(false);
      refresh();
    } catch {
      setError("Could not confirm the repair. Refresh to check its status.");
    } finally {
      setBusy(false);
    }
  }

  return <>
    <Button variant="secondary" disabled={disabled} onClick={() => void inspect()}>Check movie parts</Button>
    {open && <Review title="Check movie parts" busy={busy} error={error}
      close={() => setOpen(false)} apply={restore} commit="Restore selected disc" disabled={disabled || !number}>
      <p><strong>{title}</strong></p>
      {busy && !review && <p role="status">Checking the library and original torrent...</p>}
      {review && <p>{review.message || "Choose a missing disc to restore from the original torrent. Existing files stay in place."}</p>}
      {review?.parts?.map(part => <label key={part.number} className="monitor-check">
        <input type="radio" name="restore-disc" disabled={busy || !part.can_restore}
          checked={number === part.number} onChange={() => select(part.number)} />
        <span>Disc {part.number} of {job.movie_parts} &middot; Library {part.library} &middot; Download {part.download}</span>
      </label>)}
    </Review>}
  </>;
}
