"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { Review } from "./monitor-maintenance";

export function FollowTorrent({ job, title, refresh, disabled }: {
  job: components["schemas"]["Fulfillment"];
  title: string;
  refresh: () => void;
  disabled?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function follow() {
    setBusy(true);
    setError("");
    try {
      const client = await authenticatedApiClient();
      const result = await client.PUT("/api/v1/fulfillments/{id}/follow-torrent", {
        params: { path: { id: job.id }, header: { "If-Match": '"rev-' + job.revision + '"' } },
      });
      if (!result.data) {
        setError(result.error?.detail || "Refresh and check the original client before trying again.");
        return;
      }
      setOpen(false);
      refresh();
    } catch {
      setError("Could not confirm the result. Refresh to check the transfer.");
    } finally {
      setBusy(false);
    }
  }
  return <>
    <Button variant="secondary" disabled={disabled} onClick={() => { setError(""); setOpen(true); }}>
      Review torrent
    </Button>
    {open && <Review title="Review unconfirmed torrent" busy={busy} error={error}
      close={() => setOpen(false)} apply={follow} commit="Follow torrent" disabled={disabled}>
      <p>Check your download client for <strong>{title}</strong>. Continue only if you recognize this transfer as the one Cask requested.</p>
      <p>Cask will check the exact torrent on the original client and verify library ownership. No new download will start.</p>
      <p>Existing import settings apply, including automatic imports if enabled. Other monitored episodes may join a verified season pack.</p>
    </Review>}
  </>;
}
