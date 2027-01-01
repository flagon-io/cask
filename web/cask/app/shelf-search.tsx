"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Search = components["schemas"]["ShelfSearch"];
type Result = components["schemas"]["ShelfSearchResult"];
type Connection = components["schemas"]["AcquisitionConnection"];

export function ShelfSearch({kind, watch, revision, issues}: Pick<Search, "kind" | "watch" | "revision"> & {issues?: string[]}) {
  const [connections, setConnections] = useState<Connection[]>();
  const [locked, setLocked] = useState(false);
  const [source, setSource] = useState("");
  const [client, setClient] = useState("");
  const [issue, setIssue] = useState(issues?.[0] ?? "");
  const [result, setResult] = useState<Result>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const clients = connections?.filter(c => c.kind === "deluge" && !c.read_only_deluge) ?? [];
  const sources = connections?.filter(c => c.kind === "torznab" || c.kind === "torrent_rss") ?? [];
  async function load() {
    setError("");
    setBusy(true);
    try {
      const api = await authenticatedApiClient();
      const {data} = await api.GET("/api/v1/acquisition/connections", {cache:"no-store"});
      if (!data) throw Error();
      setLocked(!!data.clients_read_only);
      setConnections(data.items?.filter(c => c.is_enabled) ?? []);
    } catch {
      setError("Could not load connections.");
    } finally {
      setBusy(false);
    }
  }
  async function search(selection?: string, completed = false) {
    setError("");
    setBusy(true);
    try {
      const api = await authenticatedApiClient();
      const {data} = await api.POST("/api/v1/acquisition/collections/search", {body:{
        kind, watch, revision, source_id:source, client_id:client, selection, completed,
        issue: issue ? Number(issue.slice(1)) : undefined,
      }});
      if (!data) throw Error();
      setResult(data);
    } catch {
      setResult(undefined);
      setError(completed ? "Check the completed client folder, file list, watch and embedded or labelled ID. Rescan the shelf before retrying." : selection ? "Could not confirm the download. Check Activity and rescan the shelf before retrying." :
        "Search unavailable. Rescan the shelf and check the watch and connections.");
    } finally {
      setBusy(false);
    }
  }
  return <details onToggle={event => {if (event.currentTarget.open && !connections && !busy) void load()}}>
    <summary>Find a release</summary>
    {error && <p role="alert">{error}</p>}
    {connections && (locked ? <small>Download submissions are disabled by the operator.</small> : !clients.length || !sources.length ? <small>Enable a Torznab or torrent RSS source and writable Deluge in Connections.</small> : <>
      {issues && <SelectField aria-label="Missing issue" value={issue} disabled={busy}
        onValueChange={value => {setIssue(value); setResult(undefined)}}>
        {issues.map(number => <SelectItem key={number} value={number}>{number}</SelectItem>)}
      </SelectField>}
      <SelectField aria-label="Collection indexer" value={source} disabled={busy}
        onValueChange={value => {setSource(value); setResult(undefined)}}>
        <SelectItem value="">Choose indexer</SelectItem>
        {sources.map(c => <SelectItem key={c.id} value={c.id}>{c.name}</SelectItem>)}
      </SelectField>
      <SelectField aria-label="Collection download client" value={client} disabled={busy}
        onValueChange={value => {setClient(value); setResult(undefined)}}>
        <SelectItem value="">Choose Deluge</SelectItem>
        {clients.map(c => <SelectItem key={c.id} value={c.id}>{c.name}</SelectItem>)}
      </SelectField>
      <Button variant="secondary" disabled={busy || !source || !client} onClick={() => search()}>Search this indexer</Button>
      {result?.status === "preview" && (result.items.length ? <>
        <p>Check the title and edition. Each button sends one torrent to the selected client. A configured client root routes it into a separate cask-collections folder. Import is separate.</p>
        {result.items.map(item => <div key={item.selection}>
          <strong>{item.title}</strong>
          <small>{Math.ceil(item.bytes/1048576)} MiB</small>
          <Button disabled={busy} onClick={() => search(item.selection)}>Send to Deluge</Button>
        </div>)}
      </> : <small>No matching torrent files with a size and hash.</small>)}
      {result?.status === "submitted" && <p role="status">Submitted. Follow the transfer in Activity.</p>}
      {clients.some(c => c.id === client && c.remote_download_root) ?
        <Button variant="secondary" disabled={busy || !source} onClick={() => search(undefined, true)}>Check completed download</Button> :
        client && <small>Place completed releases under {kind}/.incoming/ for review.</small>}
      {result?.status === "ready" && result.items.map(item => <div key={item.selection}>
        <small>Copy {Math.ceil(item.bytes/1048576)} MiB into {kind}/{item.title}/. The download stays in place.</small>
        <Button disabled={busy} onClick={() => search(item.selection,true)}>Copy completed release</Button>
      </div>)}
      {result?.status === "imported" && <p role="status">Copied to the library. Scan the folder to refresh the watch.</p>}
      {result && (result.status === "blocked" || result.status === "needs_review") &&
        <p role="alert">Check Activity and Deluge before trying another release. The download could not be confirmed.</p>}
    </>)}
  </details>;
}
