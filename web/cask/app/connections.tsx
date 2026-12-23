"use client";
import {PlexButton} from "./plex-button";
import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import type { components } from "@/lib/generated/api";
import { authenticatedApiClient } from "@/lib/api-client";

type Connection = components["schemas"]["Connection"];
type ConnectionInput = components["schemas"]["ConnectionInput"];
type ConnectionTest = components["schemas"]["ConnectionTest"];
const empty: ConnectionInput = { name: "", kind: "plex", url: "", apiKey: "" };

export default function Connections({ onChanged, embedded=false }: { onChanged: () => void; embedded?:boolean }) {
  const [connections, setConnections] = useState<Connection[]>([]);
  const [loading, setLoading] = useState(true);
  const [listError, setListError] = useState("");
  const [revision, setRevision] = useState(0);
  const [form, setForm] = useState<ConnectionInput>(empty);
  const [editing, setEditing] = useState<Connection | null>(null);
  const [formOpen, setFormOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<ConnectionTest>();
  const [removeId, setRemoveId] = useState<string>();
  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    setListError("");
    void (async () => {
      try {
        const client = await authenticatedApiClient();
        const res = await client.GET("/api/v1/catalog/connections", { signal: controller.signal, cache: "no-store" });
        if (controller.signal.aborted) return;
        if (res.response.ok && res.data) setConnections(res.data.connections ?? []);
        else setListError(res.error?.detail ?? "Connections could not be loaded.");
      } catch {
        if (!controller.signal.aborted) setListError("Connections could not be loaded.");
      } finally {
        if (!controller.signal.aborted) setLoading(false);
      }
    })();
    return () => controller.abort();
  }, [revision]);

  function openEditor(connection?: Connection, kind:ConnectionInput["kind"]="jellyfin") {
    setEditing(connection ?? null);
    setForm(connection ? { name: connection.name, kind: connection.kind, url: connection.url, player_url:connection.player_url??"", apiKey: "" } : {...empty,kind});
    setError("");
    setResult(undefined);
    setFormOpen(true);
  }
  function change<K extends keyof ConnectionInput>(key: K, value: ConnectionInput[K]) {
    setForm(previous => ({ ...previous, [key]: value, ...(key==="kind"?{apiKey:"",url:"",player_url:""}:{}) }));
    setResult(undefined);
  }
  function closeEditor() {
    setFormOpen(false); setForm(empty); setEditing(null); setError(""); setResult(undefined);
  }
  function refresh() { setRevision(v => v + 1); onChanged(); }
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true); setError("");
    try {
      const client = await authenticatedApiClient();
      const body = { ...form, apiKey: form.apiKey || undefined };
      const res = editing
        ? await client.PUT("/api/v1/catalog/connections/{id}", { params: { path: { id: editing.id } }, body })
        : await client.POST("/api/v1/catalog/connections", { body });
      if (!res.response.ok) setError(res.error?.detail ?? "Could not save connection.");
      else { closeEditor(); refresh(); }
    } catch { setError("Could not save connection."); }
    finally { setBusy(false); }
  }
  async function test() {
    setBusy(true); setError(""); setResult(undefined);
    try {
      const client = await authenticatedApiClient();
      const res = await client.POST("/api/v1/catalog/connections/test", { body: form });
      if (res.response.ok && res.data) setResult(res.data);
      else setError(res.error?.detail ?? "Could not test connection.");
    } catch { setError("Could not test connection."); }
    finally { setBusy(false); }
  }
  async function remove(id: string) {
    setBusy(true); setListError("");
    try {
      const client = await authenticatedApiClient();
      const res = await client.DELETE("/api/v1/catalog/connections/{id}", { params: { path: { id } } });
      if (!res.response.ok) setListError(res.error?.detail ?? "Could not remove connection.");
      else { if (editing?.id === id) closeEditor(); setRemoveId(undefined); refresh(); }
    } catch { setListError("Could not remove connection."); }
    finally { setBusy(false); }
  }
  const keyRequired = !editing || form.kind !== editing.kind || form.url.trim() !== editing.url;
  const Root=embedded?"section":"main";
  return (
    <Root className={embedded?"setup-module":"library"}>
      <div className="heading-row">
        <div><h1>{embedded?"Library":"Media connections"}</h1><p className="muted">{embedded?"Cask reads your Movies and TV folders under /library. Connect a playback server here or continue with your local library.":"Add a playback server or opt into an existing media manager."}</p></div>
        <button onClick={() => openEditor()} disabled={busy || connections.length >= 8}>Add connection</button>
      </div>
      {!formOpen&&connections.length<8&&<div className="server-choices"><PlexButton purpose="servers" onDone={refresh}/><button className="secondary" onClick={()=>openEditor(undefined,"jellyfin")}>Connect Jellyfin</button><button className="secondary" onClick={()=>openEditor(undefined,"emby")}>Connect Emby</button><small>Connect any combination of servers or use only your local files.</small></div>}
      {formOpen && <section className="surface editor">
        <div className="section-title"><h2>{editing ? "Edit connection" : "Add connection"}</h2><button className="secondary" onClick={closeEditor} disabled={busy}>Cancel</button></div>
        <form onSubmit={submit}>
          <div className="form-grid">
            <label>Service<select aria-label="Service" value={form.kind} onChange={e => change("kind", e.target.value as ConnectionInput["kind"])}><optgroup label="Media servers"><option value="plex">Plex</option><option value="jellyfin">Jellyfin</option><option value="emby">Emby</option></optgroup>{(!embedded||!!editing)&&<optgroup label="Optional media managers"><option value="radarr">Radarr</option><option value="sonarr">Sonarr</option></optgroup>}</select></label>
            <label>Name<input value={form.name} maxLength={100} onChange={e => change("name", e.target.value)} placeholder={{plex:"Plex",jellyfin:"Jellyfin",emby:"Emby",radarr:"Movies",sonarr:"Series"}[form.kind]} required /></label>
            <label className="span-two">Base URL<input type="url" value={form.url} onChange={e => change("url", e.target.value)} placeholder={`http://192.168.1.10:${{radarr:7878,sonarr:8989,plex:32400,jellyfin:8096,emby:8096}[form.kind]}`} required maxLength={2048} /></label>
            {(form.kind==="emby"||form.kind==="jellyfin")&&<div className="span-two">
              <label>Player URL (optional)<input type="url" value={form.player_url??""} onChange={e=>change("player_url",e.target.value)} maxLength={2048} placeholder="https://media.example.com"/></label>
              <small className="muted">Use the server address your viewers can open in a browser. Leave blank to hide Watch links. </small>
              <button className="title-link" type="button" disabled={!form.url} onClick={()=>change("player_url",form.url)}>Use base URL</button>
            </div>}
            <label className="span-two">{form.kind === "plex" ? "Plex token" : "API key"}<input type="password" autoComplete="off" value={form.apiKey ?? ""} onChange={e => change("apiKey", e.target.value)} required={keyRequired} placeholder={keyRequired ? "Enter API key" : "Leave blank to keep saved key"} maxLength={1024} /></label>
          </div>
          <p className="muted">Use an address reachable from the Cask container. {form.kind === "plex" ? "For automatic setup, cancel and choose Connect Plex. Manual connections require a Plex token." : form.kind === "jellyfin" ? "Create an API key in the Jellyfin dashboard." : form.kind==="emby"?"Use an Emby server API key. Cask adds /emby to the server address if needed." : "Find the API key in your source’s settings."} Credentials are stored locally and never shown again.</p>
          {error && <p className="error notice" role="alert">{error}</p>}
          {result && <p className={`notice ${result.connected ? "success" : "error"}`} role="status">{result.connected ? `Connected successfully · ${result.records} records` : result.message ?? "Connection unsuccessful"}</p>}
          <div className="actions"><button type="button" className="secondary" disabled={busy || !form.apiKey || !form.name.trim() || !form.url.trim()} onClick={() => void test()}>{busy ? "Working…" : "Test connection"}</button><button disabled={busy}>{editing ? "Save changes" : "Save connection"}</button></div>
        </form>
      </section>}
      {listError && <section className="surface access" role="alert"><p className="error">{listError}</p><button className="secondary" onClick={() => setRevision(v => v + 1)}>Retry</button></section>}
      {loading ? <p role="status" className="muted">Loading connections…</p> : !listError && connections.length === 0 ? <section className="surface access"><h2>{embedded?"Local library":"No connections yet"}</h2><p className="muted">{embedded?"Use a folder per movie or show. Add {tmdb-123} after the year to match a title in Discover.":"Playback servers and existing media managers are optional."}</p></section> : (
        <div className="connection-grid">
          {connections.map(connection => <article className="surface source connection-card" key={connection.id}>
            <div className="source-heading"><div className="source-icon" aria-hidden="true">{connection.kind[0].toUpperCase()}</div><div><h3>{connection.name}</h3><small>{{radarr:"Radarr · Movies",sonarr:"Sonarr · Series",plex:"Plex · Media server",jellyfin:"Jellyfin · Media server",emby:"Emby · Media server"}[connection.kind]}</small></div></div>
            <p className="connection-url">{connection.url}</p>
            <span className="pill good">{connection.hasApiKey ? "API key saved" : "No API key"}</span>
            {removeId === connection.id ? <div className="notice"><p>Remove this connection from Cask? The external library and media files will not change.</p><div className="actions"><button className="secondary" onClick={() => setRemoveId(undefined)} disabled={busy}>Cancel</button><button className="danger" disabled={busy} onClick={() => void remove(connection.id)}>Remove</button></div></div>
            : <div className="actions"><button className="secondary" onClick={() => openEditor(connection)} disabled={busy}>Edit</button><button className="secondary" onClick={() => setRemoveId(connection.id)} disabled={busy}>Remove</button></div>}
          </article>)}
        </div>
      )}
    </Root>
  );
}
