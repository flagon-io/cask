"use client";

import { useEffect, useState } from "react";
import { MovieRuleEditor } from "./movie-rule";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Route = components["schemas"]["FulfillmentRoute"];
type Connection = components["schemas"]["Connection"];
type Options = components["schemas"]["DelegationOptions"];
type Kind = Route["kind"];

function RouteEditor({ route, connections, onSaved, automatic }: { automatic: boolean; route: Route; connections: Connection[]; onSaved: (route: Route) => void }) {
  const [source, setSource] = useState(route.target?.source_id ?? "");
  const [profile, setProfile] = useState(route.target?.quality_profile_id ?? 0);
  const [root, setRoot] = useState(route.target?.root_folder_id ?? 0);
  const [search, setSearch] = useState(route.target?.search_on_add ?? false);
  const [options, setOptions] = useState<Options>();
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [refresh,setRefresh] = useState(0);
  const managers = connections.filter(c => c.kind === (route.kind === "movie" ? "radarr" : "sonarr"));
  const title = route.kind === "movie" ? "Movies" : "Series";
  useEffect(() => {
    if (!source) { setOptions(undefined); setLoading(false); return; }
    const controller = new AbortController();
    setLoading(true); setOptions(undefined); setError("");
    void (async () => {
      try {
        const c = await authenticatedApiClient();
        const { data, error } = await c.GET("/api/v1/catalog/connections/{id}/delegation-options", { params: { path: { id: source } }, cache: "no-store", signal: controller.signal });
        if (controller.signal.aborted) return;
        if (data) setOptions(data); else setError(error?.detail ?? "Could not load manager settings.");
      } catch { if (!controller.signal.aborted) setError("Could not reach the selected manager."); }
      finally { if (!controller.signal.aborted) setLoading(false); }
    })();
    return () => controller.abort();
  }, [source,refresh]);

  const selectedRoot = options?.root_folders?.find(r => r.id === root);
  const selectedProfile = options?.quality_profiles?.find(p => p.id === profile);
  async function save(enabled: boolean) {
    setError(""); setNotice("");
    if (enabled && (!options || !selectedProfile || !selectedRoot)) return;
    setBusy(true);
    try {
      const body: components["schemas"]["FulfillmentRouteConfig"] = enabled && options && selectedProfile && selectedRoot
        ? { is_enabled: true, target: { source_id: source, binding: options.binding, quality_profile_id: selectedProfile.id, root_folder_id: selectedRoot.id, root_folder_path: selectedRoot.path, search_on_add: search } }
        : { is_enabled: false };
      const c = await authenticatedApiClient();
      const { data, error } = await c.PUT("/api/v1/fulfillment-routes/{kind}", { params: { path: { kind: route.kind }, header: { "If-Match": `"rev-${route.revision}"` } }, body });
      if (data) { onSaved(data); setNotice(enabled ? "Delegation route saved." : "Delegation disabled."); }
      else setError(error?.detail ?? "Could not save the route.");
    } catch { setError("Could not reach fulfillment."); }
    finally { setBusy(false); }
  }
  return <section className="surface editor automation-route">
    <div className="heading-row"><div><h2>{title}</h2><p className="muted">{route.kind === "movie" ? "Radarr" : "Sonarr"} · {route.kind === "series" ? "Whole series" : "Movies"}</p></div><span className={`pill ${route.is_enabled ? "good" : ""}`}>{route.is_enabled ? "Enabled" : "Read-only"}</span></div>
    <form onSubmit={e => { e.preventDefault(); if (window.confirm(`Enable delegation for approved ${title.toLowerCase()}? Cask will add missing titles to the selected manager. Existing manager records will not be changed.`)) void save(true); }}>
      <label>{title} manager<select value={source} disabled={busy} onChange={e => { setSource(e.target.value); setProfile(0); setRoot(0); setNotice(""); }}><option value="">Select a connection</option>{managers.map(c => <option key={c.id} value={c.id}>{c.name}</option>)}</select></label>
      {route.is_enabled && !managers.some(c => c.id === route.target?.source_id) && <p className="notice error">The saved connection is no longer present. Choose a replacement or disable the route.</p>}
      {!managers.length && <p className="muted">Add a compatible connection in Connections to enable this route.</p>}
      {loading && <p role="status">Loading quality profiles and root folders…</p>}
      <label>{title} quality profile<select disabled={!options || busy} value={profile} onChange={e => setProfile(Number(e.target.value))}><option value={0}>Select a quality profile</option>{options?.quality_profiles?.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}</select></label>
      <label>{title} root folder<select disabled={!options || busy} value={root} onChange={e => setRoot(Number(e.target.value))}><option value={0}>Select a root folder</option>{options?.root_folders?.map(r => <option key={r.id} value={r.id}>{r.path}</option>)}</select></label>
      {selectedRoot?.free_space != null && <small className="muted">{(selectedRoot.free_space / 1e9).toFixed(1)} GB free on selected root</small>}
      <label className="automation-check"><input type="checkbox" checked={search} onChange={e => setSearch(e.target.checked)} disabled={busy}/> Search immediately after adding</label>
      {error && <p role="alert" className="notice error">{error}</p>}
      {notice && <p role="status" className="notice">{notice}</p>}
      <div className="actions"><button disabled={(automatic && route.kind==="movie") || busy || loading || !selectedProfile || !selectedRoot}>{busy ? "Saving…" : route.is_enabled ? "Save route" : "Enable route"}</button>{source && <button type="button" className="secondary" disabled={loading || busy} onClick={() => setRefresh(v=>v+1)}>Refresh options</button>}{route.is_enabled && <button type="button" className="secondary" disabled={busy} onClick={() => { if (window.confirm("Disable this route? New approvals will stay unqueued, and outstanding jobs will not adopt another route automatically.")) void save(false); }}>Disable route</button>}</div>
    </form>
  </section>;
}

export default function Automation({ onConnections, onRequests, onSources }: { onSources: () => void; onConnections: () => void; onRequests: () => void }) {
  const [settings,setSettings] = useState<components["schemas"]["MovieAutomationSettings"]>();
  const [routes, setRoutes] = useState<Route[]>();
  const [connections,setConnections] = useState<Connection[]>([]);
  const [error,setError] = useState("");
  const [revision,setRevision] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    setError("");
    void (async () => {
      try {
        const c = await authenticatedApiClient();
        const [a,b,rule] = await Promise.all([c.GET("/api/v1/fulfillment-routes", { cache: "no-store",signal:controller.signal }), c.GET("/api/v1/catalog/connections", { cache:"no-store",signal:controller.signal }), c.GET("/api/v1/movie-automation", {cache:"no-store",signal:controller.signal})]);
        if (controller.signal.aborted) return;
        if (a.data && b.data && rule.data) {setSettings(rule.data);setRoutes(a.data.routes ?? []); setConnections(b.data.connections ?? []);}
        else setError(a.error?.detail ?? b.error?.detail ?? rule.error?.detail ?? "Could not load automation settings.");
      } catch { if(!controller.signal.aborted) setError("Could not reach automation settings."); }
    })();
    return () => controller.abort();
  }, [revision]);
  function onSaved(route: Route) { setRoutes(old => old?.map(r => r.kind===route.kind?route:r)); }
  const managers=routes?.filter(r=>r.is_enabled||connections.some(c=>c.kind===(r.kind==="movie"?"radarr":"sonarr")));
  function reload(){setSettings(undefined);setRoutes(undefined);setRevision(v=>v+1);}
  return <main className="library">
    <div className="heading-row">
      <div><h1>Automation</h1><p className="muted">Manage downloads for approved requests.</p></div>
      <div className="actions heading-actions"><button className="secondary" onClick={onSources}>Manage sources</button><button className="secondary" onClick={onRequests}>View requests</button></div>
    </div>
    {error && <div className="surface access" role="alert"><p>{error}</p><button onClick={reload}>Try again</button></div>}
    {!routes && !error && <p role="status">Loading settings…</p>}
    {settings && <MovieRuleEditor settings={settings} delegated={!!routes?.some(r=>r.kind==="movie"&&r.is_enabled)} configure={onSources} reload={reload} onChange={setSettings}/>}
    {managers && managers.length>0 && <>
      <div className="heading-row"><div><h2>Manager delegation</h2>
        <p className="muted">{settings?.rule ? "Disable automatic downloads to delegate movies." : "Optionally send new approvals to an existing manager."}</p>
      </div><button className="secondary" onClick={onConnections}>Manage connections</button></div>
      <div className="automation-grid">{managers.map(r=><RouteEditor key={r.kind} route={r} connections={connections} automatic={!!settings?.rule} onSaved={onSaved}/>)}</div>
    </>}
  </main>;
}
