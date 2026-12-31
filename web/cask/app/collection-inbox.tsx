"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Inbox = components["schemas"]["CollectionInbox"];
type Kind = components["schemas"]["CollectionPage"]["kind"];

export function CollectionInbox({kind, disabled, rescan}: {
  kind: Kind;
  disabled: boolean;
  rescan: () => void;
}) {
  const [review, setReview] = useState<Inbox>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function submit(selection?: string) {
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const result = await api.POST("/api/v1/catalog/collections/inbox", {
        params: {query: {kind}},
        body: selection ? {selection} : {},
      });
      if (!result.data) {
        setReview(undefined);
        setError(result.response.status === 409
          ? "The selection changed or a scan is running. Review the inbox again."
          : "Check the inbox folder, permissions and free space. Finish any pending tag scans before retrying.");
        return;
      }
      setReview(result.data);
      if (result.data.imported) rescan();
    } catch {
      setReview(undefined);
      setError("Could not verify the result. Scan the folder before retrying.");
    } finally {
      setBusy(false);
    }
  }

  return <details>
    <summary>Import watched releases</summary>
    <p>Put each complete release in a separate folder under <code>{kind}/.incoming/</code>. Review matches before copying. Cask keeps the original and skips existing editions.</p>
    <Button variant="secondary" disabled={busy || disabled} onClick={() => submit()}>
      {busy ? "Checking files…" : "Review inbox"}
    </Button>
    {error && <p role="alert">{error}</p>}
    {review?.imported && <p role="status">Copied to {kind}. The original is still in the inbox.</p>}
    {review && !review.imported && <>
      <p role="status">{review.offers.length} ready to copy / {review.skipped} skipped</p>
      {review.skipped > 0 && <small>Check watches, release IDs, duplicate editions, file formats and missing tracks or issues.</small>}
      <ul>{review.offers.map(offer => <li key={offer.selection}>
        <div>
          <strong>{offer.item.title}</strong>
          <small>{offer.item.provider_id} · {offer.item.formats?.join(", ").toUpperCase()}</small>
          <small>{offer.item.files} {offer.item.files === 1 ? "file" : "files"} · {Math.ceil(offer.bytes/1048576)} MiB</small>
          <small>Copy into {kind}/{offer.folder}/</small>
        </div>
        <Button disabled={busy || disabled} onClick={() => submit(offer.selection)}>Copy release</Button>
      </li>)}</ul>
    </>}
  </details>;
}
