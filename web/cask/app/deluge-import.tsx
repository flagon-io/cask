"use client";

import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { Review, videoSize } from "./monitor-maintenance";

type S = components["schemas"];
type Transfer = S["AcquisitionTransfer"];
type Option = S["DelugeImportOption"] | S["WantedDelugeOption"];

function coveredIDs(option: Option) {
  return [option.id, ...(option.additional_episodes ?? [])];
}

export function FindInDeluge({ disabled, refresh }: { disabled: boolean; refresh: () => void }) {
  const [open, setOpen] = useState(false);
  return <>
    <Button variant="secondary" disabled={disabled} onClick={() => setOpen(true)}>Find in Deluge</Button>
    {open && <ImportReview close={() => setOpen(false)} refresh={refresh} />}
  </>;
}

export function DelugeImport({ transfer }: { transfer: Transfer }) {
  const [open, setOpen] = useState(false);
  return <>
    <Button size="sm" variant="secondary" onClick={() => setOpen(true)}>Import to Wanted</Button>
    {open && <ImportReview transfer={transfer} close={() => setOpen(false)} />}
  </>;
}

function ImportReview({ transfer, close, refresh }: { transfer?: Transfer; close: () => void; refresh?: () => void }) {
  const [page, setPage] = useState<S["WantedDelugePage"]>();
  const [after, setAfter] = useState<string>();
  const [reading, setReading] = useState(true);
  const [attempt, setAttempt] = useState(0);
  const [options, setOptions] = useState<Option[]>();
  const [chosen, setChosen] = useState<Option[]>([]);
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [count, setCount] = useState(0);
  const client_id = transfer?.connection_id;
  const transfer_id = transfer?.id;

  useEffect(() => {
    const controller = new AbortController();
    const signal = controller.signal;
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        if (!client_id || !transfer_id) {
          const { data, error } = await api.POST("/api/v1/monitors/deluge-imports/scan", {
            body: { after }, signal,
          });
          if (signal.aborted) return;
          if (!data) return setError(error?.detail ?? "Could not scan Deluge.");
          setPage(data);
          setOptions(old => [...(old ?? []), ...data.options.filter(v => !old?.some(o => o.key === v.key))]);
          return;
        }
        const { data, error } = await api.POST("/api/v1/monitors/deluge-imports/review", {
          body: { client_id, transfer_id }, signal,
        });
        if (signal.aborted) return;
        if (data) setOptions(data.options);
        else setError(error?.detail ?? "Check the completed files and download mapping.");
      } catch {
        if (!signal.aborted) setError("Could not inspect Deluge.");
      } finally {
        if (!signal.aborted) setReading(false);
      }
    })();
    return () => controller.abort();
  }, [client_id, transfer_id, after, attempt]);

  async function queue() {
    if (count) return close();
    if (!chosen.length || !confirmed || busy || reading) return;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = client_id && transfer_id
        ? await api.PUT("/api/v1/monitors/deluge-imports", {
            body: {
              client_id, transfer_id, confirm: true,
              choices: chosen.map(({ id, key, revision }) => ({ id, key, revision })),
            },
          })
        : await api.PUT("/api/v1/monitors/deluge-imports/scan", {
            body: {
              confirm: true,
              choices: chosen.map(v => {
                if (!("transfer_id" in v)) throw new Error("Missing transfer");
                const { id, key, revision, client_id, transfer_id } = v;
                return { id, key, revision, client_id, transfer_id };
              }),
            },
          });
      if (!data) setError(error?.detail ?? "Review the transfer again before importing.");
      else {
        setCount(data.count);
        refresh?.();
      }
    } catch {
      setError("Could not confirm the import. Check Wanted before retrying.");
    } finally {
      setBusy(false);
    }
  }

  return <Review title="Import from Deluge" close={close} busy={busy} error={error}
    disabled={!count && (!chosen.length || !confirmed || reading)} apply={queue}
    commit={count ? "Done" : "Queue imports (" + chosen.length + ")"}>
    {transfer && <strong>{transfer.title}</strong>}
    {count ? (
      <p role="status">Queued {count} for import. {chosen.some(v=>v.approved_request) && <a href="#requests" onClick={close}>Open Requests</a>}{" "}{transfer && chosen.some(v=>!v.approved_request) && <a href="#wanted" onClick={close}>Open Wanted</a>}</p>
    ) : <>
      {!transfer && <p>Scanning approved movies, seasons and series without a download job and eligible Wanted monitors, including paused ones. Requests can match any enabled Deluge queue. Monitors use their configured client.</p>}
      {page && <>
        <p role="status">{page.complete} completed transfers observed. {options?.length} possible matches so far.</p>
        {page.skipped > 0 && <p>{page.skipped} similar titles on this page had no verifiable match.</p>}
        {page.unavailable > 0 && <p role="alert">Could not reach {page.unavailable} Deluge clients. Check connections.</p>}
        {page.truncated && <p role="alert">A client exceeded the queue limit. Some transfers could not be checked.</p>}
      </>}
      {options?.length === 0 && !page?.next && <p>No matching monitors or approved requests. Approve a movie, season or series without starting a download, or select a movie or episode in Wanted
        with library imports enabled and this Deluge client. Check the title, year or episode number,
        resolution, download mapping and release date. Files already in the library are ineligible.</p>}
      {!!options?.length && <>
        <p>Choose up to 12 videos, one per movie or episode. A combined video covers every episode in its range. Selected episodes from approved requests will appear in Wanted. Cask will verify library ownership, then
          hardlink or copy the selected files. Deluge keeps the original files and seeding settings.</p>
        {!transfer && <div className="actions">
          <Button variant="secondary" size="sm" disabled={busy || reading}
            onClick={() => {
              const counts = new Map<string, number>();
              for (const v of options) for (const id of coveredIDs(v)) counts.set(id, (counts.get(id) ?? 0) + 1);
              setChosen(options.filter(v => coveredIDs(v).every(id => counts.get(id) === 1)).slice(0,12));
              setConfirmed(false);
            }}>Select unique matches</Button>
          <Button variant="secondary" size="sm" disabled={busy || !chosen.length}
            onClick={() => { setChosen([]); setConfirmed(false); }}>Clear selection</Button>
        </div>}
        {options.map((option) => {
          const checked = chosen.includes(option);
          return <label key={option.key} className="monitor-check">
            <input type="checkbox" checked={checked}
              disabled={busy || (!checked && (chosen.length >= 12 || chosen.some(v => coveredIDs(v).some(id => coveredIDs(option).includes(id)))))}
              onChange={() => {
                setConfirmed(false);
                setChosen(checked ? chosen.filter((v) => v !== option) : [...chosen, option]);
              }}/>
            <span><strong>{option.title}</strong>{option.requested_episode ? " (requested episode)" : option.approved_request && " (approved movie request)"}<br/>{option.name}<br/>
              {"transfer_title" in option && <small>{option.client} / {option.transfer_title}<br/></small>}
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
      {reading && <p role="status">Matching completed files to requests and Wanted...</p>}
      {page?.next && !reading && <Button variant="secondary" disabled={busy}
        onClick={() => { setConfirmed(false); setError(""); setReading(true); setAfter(page.next); setAttempt(n => n + 1); }}>
        Check more transfers
      </Button>}
    </>}
  </Review>;
}
