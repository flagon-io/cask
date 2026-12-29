"use client";

import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { Review, videoSize } from "./monitor-maintenance";

type S = components["schemas"];
type Transfer = S["AcquisitionTransfer"];
type Option = S["DelugeImportOption"];

export function DelugeImport({ transfer }: { transfer: Transfer }) {
  const [open, setOpen] = useState(false);
  return <>
    <Button size="sm" variant="secondary" onClick={() => setOpen(true)}>Import to Wanted</Button>
    {open && <ImportReview transfer={transfer} close={() => setOpen(false)} />}
  </>;
}

function ImportReview({ transfer, close }: { transfer: Transfer; close: () => void }) {
  const [options, setOptions] = useState<Option[]>();
  const [chosen, setChosen] = useState<Option[]>([]);
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [count, setCount] = useState(0);
  const { connection_id: client_id, id: transfer_id } = transfer;

  useEffect(() => {
    const controller = new AbortController();
    const signal = controller.signal;
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        const { data, error } = await api.POST("/api/v1/monitors/deluge-imports/review", {
          body: { client_id, transfer_id }, signal,
        });
        if (signal.aborted) return;
        if (data) setOptions(data.options);
        else setError(error?.detail ?? "Check the completed files and download mapping.");
      } catch {
        if (!signal.aborted) setError("Could not inspect this transfer.");
      }
    })();
    return () => controller.abort();
  }, [client_id, transfer_id]);

  async function queue() {
    if (count) return close();
    if (!chosen.length || !confirmed || busy) return;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = await api.PUT("/api/v1/monitors/deluge-imports", {
        body: {
          client_id, transfer_id, confirm: true,
          choices: chosen.map(({ id, key, revision }) => ({ id, key, revision })),
        },
      });
      if (!data) setError(error?.detail ?? "Review the transfer again before importing.");
      else setCount(data.count);
    } catch {
      setError("Could not confirm the import. Check Wanted before retrying.");
    } finally {
      setBusy(false);
    }
  }

  return <Review title="Import from Deluge" close={close} busy={busy} error={error}
    disabled={!count && (!chosen.length || !confirmed)} apply={queue}
    commit={count ? "Done" : "Queue imports (" + chosen.length + ")"}>
    <strong>{transfer.title}</strong>
    {count ? (
      <p role="status">Queued {count} for import. <a href="#wanted" onClick={close}>Open Wanted</a></p>
    ) : <>
      {!options && !error && <p role="status">Matching completed files to Wanted...</p>}
      {options?.length === 0 && <p>No matching monitors. Select a movie or episode in Wanted
        with library imports enabled and this Deluge client. Check the title, year or episode number,
        resolution, download mapping and release date. Files already in the library are ineligible.</p>}
      {!!options?.length && <>
        <p>Choose up to 12 videos, one per monitor. Cask will verify library ownership, then
          hardlink or copy the selected files. Deluge keeps the original files and seeding settings.</p>
        {options.map((option) => {
          const checked = chosen.includes(option);
          return <label key={option.key} className="monitor-check">
            <input type="checkbox" checked={checked}
              disabled={busy || (!checked && (chosen.length >= 12 || chosen.some((v) => v.id === option.id)))}
              onChange={() => {
                setConfirmed(false);
                setChosen(checked ? chosen.filter((v) => v !== option) : [...chosen, option]);
              }}/>
            <span><strong>{option.title}</strong><br/>{option.name}<br/>
              <small>{option.quality} / {videoSize(option.size)}</small></span>
          </label>;
        })}
        <label className="monitor-check version-confirm">
          <input type="checkbox" checked={confirmed} disabled={!chosen.length || busy}
            onChange={(e) => setConfirmed(e.target.checked)} />
          I verified these matches. Import these files without an indexer search.
          Existing upgrade rules may continue searching after import.
        </label>
      </>}
    </>}
  </Review>;
}
