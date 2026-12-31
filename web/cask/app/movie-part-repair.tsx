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
  const [selected, select] = useState<number[]>([]);
  const eligible = review?.parts?.filter(part => part.can_restore).map(part => part.number) ?? [];
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const params = { path: { id: job.id }, header: { "If-Match": '"rev-' + job.revision + '"' } };

  async function inspect() {
    setOpen(true);
    setReview(undefined);
    select([]);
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
    const [number, ...additional_numbers] = selected;
    if (!number) return;
    setBusy(true);
    setError("");
    try {
      const client = await authenticatedApiClient();
      const result = await client.PUT(endpoint, { params, body: { number, additional_numbers } });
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
      close={() => setOpen(false)} apply={restore} commit={selected.length > 1 ? `Restore selected discs (${selected.length})` : "Restore selected disc"}
      disabled={disabled || !selected.length}>
      <p><strong>{title}</strong></p>
      {busy && !review && <p role="status">Checking the library and original torrent...</p>}
      {review && <p>{review.message || "Choose missing discs to restore from the original torrent. Existing files stay in place."}</p>}
      {eligible.length > 1 && <>
        <p>Discs are restored in order. If a check fails, completed repairs stay in place and the rest stop for review.</p>
        <label className="monitor-check">
          <input type="checkbox" disabled={busy} checked={selected.length === eligible.length}
            onChange={e => select(e.target.checked ? eligible : [])} />
          Select all missing discs
        </label>
      </>}
      {review?.parts?.map(part => <label key={part.number} className="monitor-check">
        <input type="checkbox" disabled={busy || !part.can_restore}
          checked={selected.includes(part.number)} onChange={e => select(e.target.checked
            ? [...selected, part.number] : selected.filter(n => n !== part.number))} />
        <span>Disc {part.number} of {job.movie_parts} &middot; Library {part.library} &middot; Download {part.download}</span>
      </label>)}
    </Review>}
  </>;
}
