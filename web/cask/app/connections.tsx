"use client";
import { Diamond, Triangle } from "lucide-react";
import { EditorSheet } from "@/components/ui/editor-sheet";
import { SelectField, SelectItem, SelectGroup } from "@/components/ui/select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Badge } from "@/components/ui/badge";
import { Cards } from "./skeletons";
import { SignInMethods } from "./sign-in-methods";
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
        <div><h1>{embedded?"Library":"Media connections"}</h1><p className="muted">{embedded?"Cask reads your Movies and TV folders under /library. Connect a playback server here or continue with your local library.":"Connect the servers you use for playback. Local files work without one."}</p></div>
        <Button onClick={() => openEditor()} disabled={busy || connections.length >= 8}>Add connection</Button>
      </div>
      {connections.length < 8 && (
        <div className="server-choices" role="group" aria-label="Connect a playback server">
          <PlexButton purpose="servers" onDone={refresh} onManual={() => openEditor(undefined, "plex")} />
          <Button variant="secondary" aria-label="Connect Jellyfin" onClick={() => openEditor(undefined, "jellyfin")}>
            <Triangle aria-hidden size={16} color="#a39bff" strokeWidth={3} /> Jellyfin
          </Button>
          <Button variant="secondary" aria-label="Connect Emby" onClick={() => openEditor(undefined, "emby")}>
            <Diamond aria-hidden size={16} color="#9dc976" strokeWidth={3} /> Emby
          </Button>
        </div>
      )}
      {connections.some(c=>c.kind==="plex") && <SignInMethods plexOnly />}
      {formOpen && <EditorSheet
        kind="server"
        title={editing ? "Edit connection" : "Add connection"}
        onDismiss={closeEditor}
        busy={busy}
        error={error}
        onSubmit={submit}
        actions={<><Button type="button" variant="secondary" disabled={busy || !form.apiKey || !form.name.trim() || !form.url.trim()} onClick={() => void test()}>{busy ? "Working…" : "Test connection"}</Button><Button disabled={busy}>{editing ? "Save changes" : "Save connection"}</Button></>}
      >
          <div className="form-grid">
            <Label>Service<SelectField aria-label="Service" value={form.kind} onValueChange={next => change("kind", next as ConnectionInput["kind"])}><SelectGroup label="Media servers"><SelectItem value="plex">Plex</SelectItem><SelectItem value="jellyfin">Jellyfin</SelectItem><SelectItem value="emby">Emby</SelectItem></SelectGroup>{(!embedded||!!editing)&&<SelectGroup label="Optional media managers"><SelectItem value="radarr">Radarr</SelectItem><SelectItem value="sonarr">Sonarr</SelectItem></SelectGroup>}</SelectField></Label>
            <Label>Name<Input value={form.name} maxLength={100} onChange={e => change("name", e.target.value)} placeholder={{plex:"Plex",jellyfin:"Jellyfin",emby:"Emby",radarr:"Movies",sonarr:"Series"}[form.kind]} required /></Label>
            <Label className="span-two">Base URL<Input type="url" value={form.url} onChange={e => change("url", e.target.value)} placeholder={`http://192.168.1.10:${{radarr:7878,sonarr:8989,plex:32400,jellyfin:8096,emby:8096}[form.kind]}`} required maxLength={2048} /></Label>
            {(form.kind==="emby"||form.kind==="jellyfin")&&<div className="span-two">
              <Label>Player URL (optional)<Input type="url" value={form.player_url??""} onChange={e=>change("player_url",e.target.value)} maxLength={2048} placeholder="https://media.example.com"/></Label>
              <small className="muted">Use the server address your viewers can open in a browser. Leave blank to hide Watch links. </small>
              <Button className="title-link" type="button" disabled={!form.url} onClick={()=>change("player_url",form.url)}>Use base URL</Button>
            </div>}
            <Label className="span-two">{form.kind === "plex" ? "Plex token" : "API key"}<Input type="password" autoComplete="off" value={form.apiKey ?? ""} onChange={e => change("apiKey", e.target.value)} required={keyRequired} placeholder={keyRequired ? form.kind === "plex" ? "Enter Plex token" : "Enter API key" : "Leave blank to keep saved key"} maxLength={1024} /></Label>
          </div>
          <p className="muted">Use an address reachable from the Cask container. {form.kind === "plex" ? "For automatic setup, cancel and choose Plex. Manual connections require a Plex token." : form.kind === "jellyfin" ? "Create an API key in the Jellyfin dashboard." : form.kind==="emby"?"Use an Emby server API key. Cask adds /emby to the server address if needed." : "Find the API key in your source’s settings."} Credentials are stored locally and never shown again.</p>
          {result && <p className={`notice ${result.connected ? "success" : "error"}`} role="status">{result.connected ? `Connected successfully · ${result.records} records` : result.message ?? "Connection unsuccessful"}</p>}
      </EditorSheet>}
      {listError && <section className="surface access" role="alert"><p className="error">{listError}</p><Button variant="secondary" onClick={() => setRevision(v => v + 1)}>Retry</Button></section>}
      {loading ? <Cards label="Loading connections"/> : !listError && connections.length === 0 ? embedded && <section className="surface access"><h2>Local library</h2><p className="muted">Use a folder per movie or show. Add {"{tmdb-123}"} after the year to match a title in Discover.</p></section> : (
        <div className="connection-grid">
          {connections.map(connection => <article className="surface source connection-card" key={connection.id}>
            <div className="source-heading"><div className="source-icon" aria-hidden="true">{connection.kind[0].toUpperCase()}</div><div><h3>{connection.name}</h3><small>{{radarr:"Radarr · Movies",sonarr:"Sonarr · Series",plex:"Plex · Media server",jellyfin:"Jellyfin · Media server",emby:"Emby · Media server"}[connection.kind]}</small></div></div>
            <p className="connection-url">{connection.url}</p>
            <Badge className="good">{connection.hasApiKey ? connection.kind === "plex" ? "Server token saved" : "API key saved" : "No API key"}</Badge>
            {removeId === connection.id ? <div className="notice"><p>Remove this connection from Cask? The external library and media files will not change.</p><div className="actions"><Button variant="secondary" onClick={() => setRemoveId(undefined)} disabled={busy}>Cancel</Button><Button className="danger" disabled={busy} onClick={() => void remove(connection.id)}>Remove</Button></div></div>
            : <div className="actions"><Button variant="secondary" onClick={() => openEditor(connection)} disabled={busy}>Edit</Button><Button variant="secondary" onClick={() => setRemoveId(connection.id)} disabled={busy}>Remove</Button></div>}
          </article>)}
        </div>
      )}
    </Root>
  );
}
