"use client";

import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { authClient } from "@/lib/auth-client";
import { MIN_PASSWORD_LENGTH } from "@/lib/password-policy";
import { apiClient, authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import Connections from "./connections";
import Permissions from "./permissions";
import Notifications from "./notifications";
import Automation from "./automation";
import Acquisition from "./acquisition";
import Setup from "./setup";
import Discovery, { Requests } from "./discovery";

type Inventory = components["schemas"]["Inventory"];
type MediaKind = "movie" | "series" | "";
const pageSize = 25;

function Library({ subject, email, firstRun }: { subject: string; email: string;firstRun:boolean }) {
  const [inventory, setInventory] = useState<Inventory>();
  const [error, setError] = useState("");
  const [forbidden, setForbidden] = useState(false);
  const [loading, setLoading] = useState(true);
  const [draft, setDraft] = useState("");
  const [query, setQuery] = useState("");
  const [kind, setKind] = useState<MediaKind>("");
  const [offset, setOffset] = useState(0);
  const [revision, setRevision] = useState(0);
  const [copied, setCopied] = useState(false);
  const [admin, setAdmin] = useState(false);
  const [view, setView] = useState<"library" | "connections" | "discover" | "requests" | "permissions" | "notifications" | "automation" | "acquisition" | "setup">(firstRun?"setup":"library");
  const [permissionSubject,setPermissionSubject]=useState("");
  useEffect(() => {
    let active = true;
    authenticatedApiClient().then(client => client.GET("/api/v1/me", {cache:"no-store"}))
      .then(({data}) => { if (active) setAdmin(data?.admin === true); })
      .catch(() => { if (active) setAdmin(false); });
    return () => { active = false; };
  }, []);


  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    setError("");
    setForbidden(false);
    void (async () => {
      try {
        const client = await authenticatedApiClient();
        const { data, response } = await client.GET("/api/v1/catalog/inventory", {
          params: { query: { query: query || undefined, kind: kind || undefined, limit: pageSize, offset } },
          cache: "no-store", signal: controller.signal,
        });
        if (controller.signal.aborted) return;
        if (response.status === 403) setForbidden(true);
        else if (!response.ok || !data) setError("Could not load the inventory. Check the catalog service and try again.");
        else { setInventory(data); if (offset > 0 && offset >= data.total) setOffset(Math.max(0, Math.floor((data.total - 1) / pageSize) * pageSize)); }
      } catch {
        if (!controller.signal.aborted) setError("The catalog could not be reached. Try again.");
      } finally {
        if (!controller.signal.aborted) setLoading(false);
      }
    })();
    return () => controller.abort();
  }, [query, kind, offset, revision]);

  const sources = inventory?.sources ?? [];
  const items = inventory?.items ?? [];
  const connected = sources.filter(s => s.status === "connected");
  const totalRecords = connected.reduce((total, source) => total + source.records, 0);
  const sourceNames = new Map(sources.map(s => [s.id, s.name]));
  const updateKind = (next: MediaKind) => { setKind(next); setOffset(0); };
  const reload = () => setRevision(value => value + 1);

  return (
    <div className="workspace">
      <aside className="sidebar">
        <div className="brand"><span className="brand-symbol" aria-hidden="true">C</span>Cask</div>
        <button className={`nav-item ${view === "library" ? "current" : ""}`} aria-current={view === "library" ? "page" : undefined} onClick={() => setView("library")}>Library</button>
        <button className={`nav-item ${view === "discover" ? "current" : ""}`} aria-current={view === "discover" ? "page" : undefined} onClick={() => setView("discover")}>Discover</button>
        <button className={`nav-item ${view === "requests" ? "current" : ""}`} aria-current={view === "requests" ? "page" : undefined} onClick={() => setView("requests")}>Requests</button>
        {admin && <button className={`nav-item ${view === "connections" ? "current" : ""}`} aria-current={view === "connections" ? "page" : undefined} onClick={() => setView("connections")}>Connections</button>}
        {admin && <button className={`nav-item ${view === "permissions" ? "current" : ""}`} aria-current={view === "permissions" ? "page" : undefined} onClick={()=>{setPermissionSubject("");setView("permissions");}}>Permissions</button>}
        {admin && <button className={`nav-item ${view === "automation" ? "current" : ""}`} aria-current={view === "automation" ? "page" : undefined} onClick={()=>setView("automation")}>Automation</button>}
        {admin && <button className={`nav-item ${view === "acquisition" ? "current" : ""}`} aria-current={view === "acquisition" ? "page" : undefined} onClick={()=>setView("acquisition")}>Acquisition</button>}
        {admin && <button className={`nav-item ${view === "notifications" ? "current" : ""}`} aria-current={view === "notifications" ? "page" : undefined} onClick={()=>setView("notifications")}>Notifications</button>}
        {admin && <button className={`nav-item ${view==="setup"?"current":""}`} aria-current={view==="setup"?"page":undefined} onClick={()=>setView("setup")}>Setup</button>}
        <a className="nav-item" href="/api/v1/docs" target="_blank" rel="noreferrer">API reference</a>
        <div className="sidebar-account">
          <p className="muted">Signed in as</p><p className="account-email" title={email}>{email}</p>
          <button className="secondary" onClick={() => void authClient.signOut()}>Sign out</button>
        </div>
      </aside>
      {view === "setup" && admin ? <Setup onFinish={()=>setView("library")} onChanged={reload}/> : view === "discover" ? <Discovery admin={admin} onRequests={()=>setView("requests")} /> : view === "requests" ? <Requests admin={admin} subject={subject} onManagePermissions={id=>{setPermissionSubject(id);setView("permissions");}} /> : view === "permissions" && admin ? <Permissions initialSubject={permissionSubject}/> : view === "automation" && admin ? <Automation onConnections={()=>setView("connections")} onRequests={()=>setView("requests")}/> : view === "acquisition" && admin ? <Acquisition/> : view === "notifications" && admin ? <Notifications/> : view === "connections" && admin ? <Connections onChanged={reload} /> : <main className="library">
        <div className="heading-row">
          <div><h1>Library</h1><p className="muted">Observe your existing media stack. Cask does not modify connected libraries.</p></div>
          <button className="secondary" onClick={reload} disabled={loading}>{loading ? "Checking…" : "Check inventory"}</button>
        </div>
        {forbidden ? (
          <section className="surface access">
            <h2>Catalog access required</h2>
            <p className="muted">Ask your Cask administrator to add your account ID to <code>CASK_CATALOG_VIEWERS</code> and recreate the API container.</p>
            <div className="copy-row"><code>{subject}</code><button className="secondary" onClick={async () => { try { await navigator.clipboard.writeText(subject); setCopied(true); } catch { setCopied(false); } }}>{copied ? "Copied" : "Copy ID"}</button></div>
            <button onClick={reload}>Check access</button>
          </section>
        ) : error ? (
          <section className="surface access" role="alert"><h2>Inventory unavailable</h2><p>{error}</p><button onClick={reload}>Try again</button></section>
        ) : loading && !inventory ? (
          <section className="surface access" role="status"><p>Loading inventory…</p></section>
        ) : inventory ? (
          <>
            <div className="metrics">
              <div className="surface metric"><span>Source records</span><strong>{totalRecords.toLocaleString()}</strong><small>Across connected libraries</small></div>
              <div className="surface metric"><span>Connected sources</span><strong>{connected.length}<em> / {sources.length}</em></strong><small>{sources.length - connected.length} unavailable</small></div>
              <div className="surface metric"><span>Last checked</span><strong className="metric-time">{new Date(inventory.refreshedAt).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" })}</strong><small>Snapshots cached for 30 seconds</small></div>
            </div>
            <section className="source-section">
              <div className="section-title"><h2>Connections</h2><span className="muted">Inventory observation</span></div>
              {sources.length === 0 ? (
                <div className="surface access"><h3>No sources configured</h3><p className="muted">{admin ? "Add your first media server or automation connection to start observing your library." : "Ask a Cask administrator to configure a media source."}</p>{admin && <button onClick={() => setView("connections")}>Manage connections</button>}</div>
              ) : <div className="sources">{sources.map(source => (
                <article className="surface source" key={source.id}>
                  <div className="source-heading"><div className="source-icon" aria-hidden="true">{source.kind[0].toUpperCase()}</div><div><h3>{source.name}</h3><small>{{radarr:"Radarr · Movies",sonarr:"Sonarr · Series",plex:"Plex · Media server",jellyfin:"Jellyfin · Media server"}[source.kind]}</small></div></div>
                  <div className="source-details"><span className={`pill ${source.status === "connected" ? "good" : "warn"}`}>{source.status === "connected" ? "Connected" : "Unavailable"}</span><span>{source.status === "connected" ? `${source.records.toLocaleString()} ${source.records === 1 ? "record" : "records"}` : source.message}</span></div>
                </article>
              ))}</div>}
            </section>
            <section className="table-section surface" aria-busy={loading}>
              <div className="table-toolbar">
                <div className="section-title"><h2>Inventory</h2><span className="muted">{loading ? "Updating…" : `${inventory.total.toLocaleString()} matching`}</span></div>
                <div className="filters">
                  <div className="tabs" aria-label="Media type">{([["", "All"], ["movie", "Movies"], ["series", "Series"]] as const).map(([value, name]) => <button key={name} className={kind === value ? "selected" : ""} aria-pressed={kind === value} onClick={() => updateKind(value)}>{name}</button>)}</div>
                  <form className="search" onSubmit={event => { event.preventDefault(); setQuery(draft.trim()); setOffset(0); }}>
                    <input aria-label="Search titles" placeholder="Search titles" value={draft} maxLength={200} onChange={e => setDraft(e.target.value)} />
                    <button className="secondary">Search</button>
                  </form>
                </div>
              </div>
              {items.length ? <div className="table-scroll"><table>
                <thead><tr><th>Title</th><th>Source</th><th>Monitoring</th><th>Files</th></tr></thead>
                <tbody>{items.map(item => (
                  <tr key={item.id}>
                    <td><strong>{item.title}</strong><small>{item.kind === "movie" ? "Movie" : "Series"}{item.year ? ` · ${item.year}` : ""}{item.tmdbId ? ` · TMDB ${item.tmdbId}` : item.tvdbId ? ` · TVDB ${item.tvdbId}` : ""}</small></td>
                    <td data-label="Source">{sourceNames.get(item.sourceId) ?? item.sourceId}</td>
                    <td data-label="Monitoring"><span className={`pill ${item.monitored ? "good" : ""}`}>{sources.some(s=>s.id===item.sourceId&&(s.kind==="plex"||s.kind==="jellyfin")) ? "Not applicable" : item.monitored ? "Monitored" : "Unmonitored"}</span></td>
                    <td data-label="Files"><span className={`pill ${item.fileState === "has_files" ? "good" : item.fileState === "no_files" ? "warn" : ""}`}>{item.fileState === "has_files" ? (item.kind === "series" ? `${item.fileCount ?? 0} episodes` : "Has file") : item.fileState === "no_files" ? "No files" : "Unknown"}</span></td>
                  </tr>
                ))}</tbody>
              </table></div> : <div className="empty"><strong>{sources.length === 0 ? "No connected inventory" : connected.length === 0 ? "Sources are unavailable" : "No matching records"}</strong><p className="muted">{sources.length === 0 ? "Configure a source to start observing your library." : connected.length === 0 ? "Resolve connection errors and check inventory again." : "Try a different title or media type."}</p></div>}
              <div className="pagination"><span className="muted">{items.length ? `${inventory.offset + 1}–${Math.min(inventory.offset + items.length, inventory.total)} of ${inventory.total}` : "0 records"}</span><div><button className="secondary" disabled={loading || offset === 0} onClick={() => setOffset(Math.max(0, offset - pageSize))}>Previous</button><button className="secondary" disabled={loading || offset + pageSize >= inventory.total} onClick={() => setOffset(offset + pageSize)}>Next</button></div></div>
            </section>
            <p className="footnote">Records retain source identity; the same title across sources may appear more than once. File counts are reported by the source, not verified on disk.</p>
          </>
        ) : null}
      </main>}
    </div>
  );
}

export default function Home() {
  const { data: session, isPending } = authClient.useSession();
  const [apiStatus, setApiStatus] = useState("Checking");
  const [firstRun,setFirstRun]=useState(false);
  const [signUp, setSignUp] = useState(false);
  const [message, setMessage] = useState("");
  const [pending, setPending] = useState(false);
  const [setup, setSetup] = useState<{setupRequired:boolean; registrationAllowed:boolean}>();
  const [setupError,setSetupError] = useState(false);
  const [setupRevision,setSetupRevision] = useState(0);
  const initialSetup = setup?.setupRequired === true;
  const creating = initialSetup || signUp;
  useEffect(() => {
    if(session) return;
    const controller = new AbortController();
    setSetup(undefined);
    setSetupError(false);
    fetch("/api/auth/cask/setup", {cache:"no-store",signal:controller.signal})
      .then(async response => { if(!response.ok) throw new Error("Setup status unavailable"); return await response.json() as {setupRequired:boolean; registrationAllowed:boolean}; })
      .then(data => {if (!controller.signal.aborted) {setSetup(data);setSignUp(false);}})
      .catch(() => {if(!controller.signal.aborted) setSetupError(true);});
    return () => controller.abort();
  }, [session?.user.id,setupRevision]);


  useEffect(() => {
    apiClient.GET("/healthz", { cache: "no-store" })
      .then(({data}) => setApiStatus(data?.status === "ok" ? "Connected" : "Unavailable"))
      .catch(() => setApiStatus("Unavailable"));
  }, []);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setPending(true);
    setMessage("");
    const data = new FormData(event.currentTarget);
    try {
      const email = String(data.get("email"));
      const password = String(data.get("password"));
      setFirstRun(initialSetup);
      const result = creating
        ? await authClient.signUp.email({ email, password, name: String(data.get("name")) }, initialSetup ? { headers: {"x-cask-setup-token": String(data.get("setupCode")).trim()} } : undefined)
        : await authClient.signIn.email({ email, password });
      if (result.error) setMessage(result.error.message ?? "Authentication failed.");
    } catch {
      setMessage("Authentication is unavailable.");
    } finally { setPending(false); }
  }

  if (session) return <Library key={session.user.id} subject={session.user.id} email={session.user.email} firstRun={firstRun} />;

  return (
    <main className="login">
      <div className="login-layout">
        <div className="brand login-brand"><span className="brand-symbol" aria-hidden="true">C</span>Cask</div>
        <section className="surface login-panel">
          {isPending || (!setup && !setupError) ? <p role="status">Checking setup…</p> : setupError ? <><p role="alert">Unable to check the setup status.</p><button onClick={() => setSetupRevision(v => v+1)}>Retry</button></> : (
            <form onSubmit={submit}>
              <h1>{initialSetup ? "Set up Cask" : signUp ? "Create an account" : "Sign in"}</h1>
              {initialSetup && <p className="login-description">Create your owner account to get started.</p>}
              {creating && <label>Name<input name="name" autoComplete="name" required /></label>}
              <label>Email<input name="email" type="email" autoComplete="email" required /></label>
              <label>Password<input name="password" type="password" autoComplete={creating ? "new-password" : "current-password"} required minLength={creating ? MIN_PASSWORD_LENGTH : undefined} aria-describedby={creating ? "password-hint" : undefined} /></label>{creating && <small className="password-hint" id="password-hint">At least {MIN_PASSWORD_LENGTH} characters.</small>}
              {initialSetup && <>
                <label>Setup code<input name="setupCode" type="password" autoComplete="off" aria-describedby="setup-code-help" required /></label>
                <details className="setup-help" id="setup-code-help">
                  <summary>Where do I find my setup code?</summary>
                  <p>Run in your Docker host terminal:</p><code>docker exec cask sh -c &quot;cat /config/setup-token&quot;</code>
                  <p>Or in the Unraid container console:</p><code>cat /config/setup-token</code>
                </details>
              </>}
              {message && <p role="alert" className="error">{message}</p>}
              <button className="full" disabled={pending}>{pending ? "Please wait…" : initialSetup ? "Create owner account" : signUp ? "Create account" : "Sign in"}</button>
              {!initialSetup && setup?.registrationAllowed && <button type="button" className="secondary full" onClick={() => { setSignUp(!signUp); setMessage(""); }}>{signUp ? "Back to sign in" : "Create account"}</button>}
            </form>
          )}
        </section>
        <footer className="login-meta"><span><span className={`dot ${apiStatus === "Connected" ? "online" : ""}`} /> API · {apiStatus}</span><a href="https://github.com/flagon-io/cask" target="_blank" rel="noreferrer">GitHub</a></footer>
      </div>
    </main>
  );
}
