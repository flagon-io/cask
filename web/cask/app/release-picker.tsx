"use client";

import { resolutions } from "./resolutions";
import { Panel } from "@/components/ui/panel";
import { SelectField, SelectItem } from "@/components/ui/select";
import { ReleaseRejections } from "./release-rejections";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";

import { useEffect, useRef, useState } from "react";
import { ArrowDownToLine, X } from "lucide-react";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Request = components["schemas"]["Request"];
type Quality = components["schemas"]["MovieSelection"]["quality"];
type Options = components["schemas"]["MovieOptions"];

export function ReleasePicker({item, close, replacement}: {item: Request; replacement?: components["schemas"]["RequestFile"]; close: (refresh: boolean) => void}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [quality, setQuality] = useState<Quality>(item.request_quality==="4k"?"2160p":"1080p");
  const [options, setOptions] = useState<Options>();
  const [destination, setDestination] = useState("");
  const [release, setRelease] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const client = options?.clients.find(c => c.id === destination);
  const results=options?.items.filter(r=>!client||r.protocol===client.protocol)??[];
  const skipped = options?.skipped ?? [];
  const skippedCount = skipped.reduce((sum, row) => sum + row.count, 0);
  const alternative = options?.clients.find(c =>
    c.protocol !== client?.protocol && options.items.some(r => r.protocol === c.protocol)
  );
  const nzb=client?.protocol==="usenet";

  useEffect(() => {
    dialog.current?.showModal();
  }, []);
  useEffect(() => {
    const controller = new AbortController();
    setRelease("");
    setOptions(undefined);
    setError("");
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        const {data, error} = await api.GET("/api/v1/requests/{id}/releases", {
          params: {path: {id: item.id}, query: {quality}},
          cache: "no-store", signal: controller.signal
        });
        if (controller.signal.aborted) return;
        if (!data) return setError(error?.detail ?? "Could not search for releases.");
        setOptions(data);
        setDestination(previous => data.clients.some(c => c.id === previous) ? previous : data.clients[0]?.id ?? "");
      } catch {
        if (!controller.signal.aborted) setError("Could not reach the search service.");
      }
    })();
    return () => controller.abort();
  }, [item.id, quality, attempt]);

  async function submit() {
    if (!client || !results.some(r=>r.id===release) || busy) return;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const {data, error} = await api.PUT(replacement ? "/api/v1/requests/{id}/replacement" : "/api/v1/requests/{id}/download", {
        params: {path: {id: item.id}, header: {"If-Match": `"rev-${replacement?.revision ?? item.fulfillment?.revision ?? 0}"`}},
        body: {release_id: release, client_id: client.id, client_revision: client.revision, quality}
      });
      if (data) close(true);
      else setError(error?.detail ?? "Could not queue this release.");
    } catch {
      setError("Could not confirm the submission. Refresh Requests to check its status.");
    } finally {
      setBusy(false);
    }
  }

  return <Panel className="title-dialog release-picker" ref={dialog} aria-labelledby="picker-heading"
    onCancel={event => {event.preventDefault(); if (!busy) close(true);}}>
    <div className="dialog-top">
      <div><small className="muted">Select a release</small>
        <h2 id="picker-heading">{item.media.title} <span className="muted">{item.media.year}</span></h2>
      </div>
      <Button className="icon-button" aria-label="Close" disabled={busy} onClick={() => close(true)}><X size={16}/></Button>
    </div>
    <div className="panel-body">
    {replacement && <p className="notice">Queue a new transfer and automatically import it into the original folder using the saved settings. {replacement.processing.mode === "copy" ? `A change from .${replacement.library_extension} requires separate approval after download.` : "Cask will convert the result to MKV."} The video must match the selected resolution and have a main audio track.</p>}
    <div className="form-grid">
      <Label>Resolution<SelectField disabled={busy} value={quality} onValueChange={next => setQuality(next as Quality)}>
        {(item.request_quality==="4k"?["2160p"]:item.request_quality==="standard"?["720p","1080p"]:resolutions).map(q => <SelectItem key={q} value={q}>{q}</SelectItem>)}
      </SelectField></Label>
      <Label>Download client<SelectField disabled={busy || !client} value={destination} onValueChange={next => {setRelease("");setDestination(next)}}>
        {options?.clients.map(c => <SelectItem key={c.id} value={c.id}>{c.name}</SelectItem>)}
      </SelectField></Label>
    </div>
    {error && <p role="alert" className="notice error">{error}</p>}
    {!options && !error && <p role="status" className="muted">Searching for {quality} releases…</p>}
    {options && <>
      {(!options.sources || !client) && <p className="notice">Enable {!options.sources && !client ? "a source and a download client" : !client ? "downloads in a compatible client" : "a search source"} in Settings → Sources &amp; clients.</p>}
      {(options.pages_read ?? 0) > options.sources && <small>Checked {options.pages_read} indexer pages</small>}
      {(options.eligible_count ?? 0) > options.items.length && <small>Showing {options.items.length} of {options.eligible_count} matches, up to 50 per source.</small>}
      {options.search_limited && <p className="notice">Some results could not be checked. A source stopped advancing or reached the search limit.</p>}
      {options.unavailable > 0 && <p className="notice">{options.unavailable} of {options.sources} sources unavailable.</p>}
      {results.length > 0 ? <fieldset disabled={busy} className="release-list">
        <legend className="muted">{nzb?"Usenet releases":"Torrent releases · priority, then seeders"}</legend>
        {results.map(r => <Label key={r.id}>
          <input type="radio" name="release" checked={release === r.id} onChange={() => setRelease(r.id)}/>
          <span>{r.title}<small>{r.source}{r.rss_last_seen && <> / RSS history. Last seen {new Date(r.rss_last_seen).toLocaleString()}</>} · Priority {r.priority||25} · {(r.size_bytes / 2 ** 30).toFixed(2)} GiB · {nzb?"NZB":`${r.seeders} seeders`}</small></span>
        </Label>)}
      </fieldset> : client && options.sources > options.unavailable && (
        <div className="notice">
          <p>No {quality} matches for {client.name}.</p>
          {alternative ? (
            <Button variant="secondary" disabled={busy} onClick={() => {
              setRelease("");
              setDestination(alternative.id);
            }}>
              View {alternative.protocol === "usenet" ? "Usenet" : "torrent"} matches with {alternative.name}
            </Button>
          ) : <p>Try another resolution.</p>}
        </div>
      )}
      {skippedCount > 0 && (
        <details className="skipped" key={quality}>
          <summary>{skippedCount} {skippedCount === 1 ? "release" : "releases"} skipped across all sources</summary>
          <ReleaseRejections skipped={skipped} />
        </details>
      )}
      {client && results.length > 0 && <small className="muted">{nzb?"Your client handles repair and unpacking.":"Enable DHT for peer discovery. Cask strips trackers and web seeds."} Cancelling the request later leaves the transfer running.</small>}
    </>}
    </div>
    <div className="actions panel-foot">
      <Button variant="secondary" disabled={busy || (!options && !error)} onClick={() => setAttempt(v => v + 1)}>Search again</Button>
      <Button disabled={!release || !client || busy} onClick={submit}><ArrowDownToLine size={16}/>{busy ? "Queuing…" : replacement ? "Download replacement" : "Queue download"}</Button>
    </div>
  </Panel>;
}
