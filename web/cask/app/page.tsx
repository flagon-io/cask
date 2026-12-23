"use client";
import {PlaybackAccess} from "./playback";
import {PlexButton} from "./plex-button";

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
import {Wanted} from "./monitors";
import { LibraryDetails, Players } from "./library-details";
import { Brand, Sidebar, SettingsHome, isSettings, type View } from "./shell";
import { Film, RefreshCw, Search, AlertCircle } from "lucide-react";

type Inventory = components["schemas"]["Inventory"];
type MediaKind = "movie" | "series" | "";
const pageSize = 25;

function Library({ subject, email, firstRun }: { subject: string; email: string;firstRun:boolean }) {
  const [inventory, setInventory] = useState<Inventory>();
  const [selectedItem,setSelectedItem]=useState<components["schemas"]["Item"]>();
  const [error, setError] = useState("");
  const [forbidden, setForbidden] = useState(false);
  const [loading, setLoading] = useState(true);
  const [draft, setDraft] = useState("");
  const [query, setQuery] = useState("");
  const [player,setPlayer]=useState("");
  const [kind, setKind] = useState<MediaKind>("");
  const [offset, setOffset] = useState(0);
  const [revision, setRevision] = useState(0);
  const [copied, setCopied] = useState(false);
  const [playback,allowPlayback]=useState(false);
  const [admin, setAdmin] = useState(false);
  const [view, setView] = useState<View>("discover");
  const [onboarding,setOnboarding]=useState(firstRun);
  const [identityLoaded,setIdentityLoaded]=useState(false);
  const [permissionSubject,setPermissionSubject]=useState("");
  useEffect(() => {
    let active = true;
    authenticatedApiClient().then(client => client.GET("/api/v1/me", {cache:"no-store"}))
      .then(({data}) => { if (active) {setAdmin(data?.admin === true);allowPlayback(data?.playback_access===true);} })
      .catch(() => { if (active) setAdmin(false); }).finally(()=>{if(active)setIdentityLoaded(true);});
    return () => { active = false; };
  }, []);


  useEffect(() => {
    if(view!=="library")return;
    const controller = new AbortController();
    setLoading(true);
    setError("");
    setForbidden(false);
    void (async () => {
      try {
        const client = await authenticatedApiClient();
        const { data, response } = await client.GET("/api/v1/catalog/inventory", {
          params: { query: { player: player || undefined, query: query || undefined, kind: kind || undefined, limit: pageSize, offset } },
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
  }, [view, query, kind, player, offset, revision]);

  useEffect(()=>{
    if(!identityLoaded||onboarding)return;
    const views:View[]=["discover","library","requests","wanted","activity","settings","connections","acquisition","permissions","automation","notifications","setup"];
    function sync(){
      const candidate=window.location.hash.slice(1) as View;
      const next=views.includes(candidate)&&(admin||(!isSettings(candidate)&&candidate!=="activity"&&candidate!=="wanted"))?candidate:"discover";
      setView(next);
    }
    sync();
    window.addEventListener("hashchange",sync);
    window.addEventListener("popstate",sync);
    return ()=>{window.removeEventListener("hashchange",sync);window.removeEventListener("popstate",sync);};
  },[identityLoaded,admin,onboarding]);

  const sources = inventory?.sources ?? [];
  const players=sources.filter(s=>s.has_player);
  const items = inventory?.items ?? [];
  const connected = sources.filter(s => s.status === "connected");
  const sourceNames = new Map(sources.map(s => [s.id, s.name]));
  const mediaServer=(sourceId:string)=>sources.some(s=>s.id===sourceId&&(s.kind==="plex"||s.kind==="jellyfin"||s.kind==="emby"));
  const updateKind = (next: MediaKind) => { setKind(next); setOffset(0); };
  const reload = () => setRevision(value => value + 1);

  function navigate(next:View){
    if(next==="permissions")setPermissionSubject("");
    setView(next);
    if(window.location.hash!==`#${next}`)window.history.pushState(null,"",`#${next}`);
    window.scrollTo({top:0,behavior:"instant"});
  }
  if(onboarding&&!identityLoaded)return <main className="login"><div className="login-layout"><Brand/><p role="status" className="muted">Preparing your account…</p></div></main>;
  if(onboarding&&admin)return <div className="onboarding-shell"><div className="onboarding-brand"><Brand/></div><Setup onFinish={()=>{setOnboarding(false);navigate("discover");}} onChanged={reload}/></div>;
  return (
    <PlaybackAccess.Provider value={playback}><div className="workspace">
      <Sidebar view={view} admin={admin} email={email} onNavigate={navigate} onSignOut={()=>void authClient.signOut()}/>
      {view === "settings" && admin ? <SettingsHome onNavigate={navigate}/> : view === "setup" && admin ? <Setup onFinish={()=>navigate("settings")} onChanged={reload}/> : view==="wanted"&&admin?<Wanted onSources={()=>navigate("acquisition")} onDiscover={()=>navigate("discover")}/>:view === "discover" ? <Discovery onWanted={()=>navigate("wanted")} onSources={()=>navigate("acquisition")} admin={admin} onRequests={()=>navigate("requests")} /> : view === "requests" ? <Requests onWanted={()=>navigate("wanted")} onSources={()=>navigate("acquisition")} admin={admin} subject={subject} onManagePermissions={id=>{setPermissionSubject(id);setView("permissions");window.history.pushState(null,"","#permissions");}} /> : view === "permissions" && admin ? <Permissions initialSubject={permissionSubject}/> : view === "automation" && admin ? <Automation onSources={()=>navigate("acquisition")} onConnections={()=>navigate("connections")} onRequests={()=>navigate("requests")}/> : view === "activity" && admin ? <Acquisition mode="activity" onSettings={()=>navigate("acquisition")}/> : view === "acquisition" && admin ? <Acquisition mode="settings"/> : view === "notifications" && admin ? <Notifications/> : view === "connections" && admin ? <Connections onChanged={reload} /> : <main className="library">
        <div className="heading-row">
          <div><h1>Library</h1><p className="muted">Your movies and series.</p></div>
          <button className="secondary" onClick={reload} disabled={loading}><RefreshCw size={16}/>{loading ? "Refreshing…" : "Refresh"}</button>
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
            {sources.length>connected.length&&<div className="library-warning"><AlertCircle size={18}/><span>Some sources are unavailable. Titles may be missing from your library.</span>{admin&&<button className="secondary" onClick={()=>navigate("connections")}>Review connections</button>}</div>}
            <section className="table-section surface" aria-busy={loading}>
              <div className="table-toolbar">
                <div className="section-title library-title">
                  <div><h2>Titles</h2><span className="muted" aria-live="polite">{loading ? "Updating…" : `${inventory.total.toLocaleString()} matching`}</span></div>
                  {(players.length>0||player)&&<select aria-label="Filter by player" value={player} onChange={e=>{setPlayer(e.target.value);setOffset(0)}}>
                    <option value="">All sources</option>
                    {player&&!players.some(v=>v.id===player)&&<option value={player} disabled>Player unavailable</option>}
                    {players.map(v=><option key={v.id} value={v.id}>{v.name}</option>)}
                  </select>}
                </div>
                <div className="filters">
                  <div className="tabs" aria-label="Media type">{([["", "All"], ["movie", "Movies"], ["series", "Series"]] as const).map(([value, name]) => <button key={name} className={kind === value ? "selected" : ""} aria-pressed={kind === value} onClick={() => updateKind(value)}>{name}</button>)}</div>
                  <form className="search" onSubmit={event => { event.preventDefault(); setQuery(draft.trim()); setOffset(0); }}>
                    <div className="search-field"><Search size={18} aria-hidden="true"/><input aria-label="Search titles" placeholder="Search titles" value={draft} maxLength={200} onChange={e => setDraft(e.target.value)} /></div>
                    <button className="secondary">Search</button>
                  </form>
                </div>
              </div>
              {items.length ? <div className="table-scroll"><table>
                <thead><tr><th>Title</th><th>Availability</th><th>Source</th></tr></thead>
                <tbody>{items.map(item => (
                  <tr key={item.id}>
                    <td><button className="title-link" onClick={()=>setSelectedItem(item)}>{item.title}</button><small>{item.kind === "movie" ? "Movie" : "Series"}{item.year ? ` · ${item.year}` : ""}</small><Players links={player?item.players?.filter(v=>v.source_id===player):item.players} choose={()=>setSelectedItem(item)}/></td>
                    <td data-label="Availability"><span className={`pill ${mediaServer(item.sourceId)||item.fileState === "has_files" ? "good" : item.fileState === "no_files" ? "warn" : ""}`}>{mediaServer(item.sourceId)?"On server":item.fileState === "has_files" ? (item.kind === "series" ? `${item.fileCount ?? 0} ${item.sourceId==="cask:library"?"files":"episodes"}` : "Available") : item.fileState === "no_files" ? "Missing" : "Unknown"}</span></td>
                    <td data-label="Source">{sourceNames.get(item.sourceId) ?? item.sourceId}</td>
                  </tr>
                ))}</tbody>
              </table></div> : <div className="empty"><Film className="empty-icon" size={30}/><strong>{sources.length === 0 ? "Your library is empty" : connected.length === 0 ? "Library temporarily unavailable" : "No matching titles"}</strong><p className="muted">{sources.length === 0 ? "Add movies to /library/Movies or series to /library/TV, or request something in Discover." : connected.length === 0 ? "Check your media connections and refresh." : "Try a different title or media type."}</p><div className="actions empty-actions"><button onClick={()=>navigate("discover")}>Discover media</button>{admin&&<button className="secondary" onClick={()=>navigate("connections")}>Manage connections</button>}</div></div>}
              <div className="pagination"><span className="muted">{items.length ? `${inventory.offset + 1}–${Math.min(inventory.offset + items.length, inventory.total)} of ${inventory.total}` : "0 records"}</span><div><button className="secondary" disabled={loading || offset === 0} onClick={() => setOffset(Math.max(0, offset - pageSize))}>Previous</button><button className="secondary" disabled={loading || offset + pageSize >= inventory.total} onClick={() => setOffset(offset + pageSize)}>Next</button></div></div>
            </section>
            <p className="footnote">{player?"Watch opens the player in a new tab using your own server account.":"Each source lists its own titles. The same movie or series can appear more than once."}</p>
          </>
        ) : null}
      {selectedItem&&<LibraryDetails key={selectedItem.id} item={selectedItem} source={sources.find(s=>s.id===selectedItem.sourceId)} onClose={()=>setSelectedItem(undefined)}/>}
      </main>}
    </div></PlaybackAccess.Provider>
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
        <div className="login-brand"><Brand/></div>
        <section className="surface login-panel">
          {isPending || (!setup && !setupError) ? <p role="status">Checking setup…</p> : setupError ? <><p role="alert">Unable to check the setup status.</p><button onClick={() => setSetupRevision(v => v+1)}>Retry</button></> : (
            <form onSubmit={submit}>
              <h1>{initialSetup ? "Set up Cask" : signUp ? "Create an account" : "Sign in"}</h1>
              {initialSetup && <p className="login-description">Create your owner account to get started.</p>}
              {initialSetup && <>
                <label>Setup code<input name="setupCode" type="password" autoComplete="off" aria-describedby="setup-code-help" required /></label>
                <details className="setup-help" id="setup-code-help">
                  <summary>Where do I find my setup code?</summary>
                  <p>Run in your Docker host terminal:</p><code>docker exec cask sh -c &quot;cat /config/setup-token&quot;</code>
                  <p>Or in the Unraid container console:</p><code>cat /config/setup-token</code>
                </details>
              </>}
              {!signUp&&<><PlexButton purpose="login" setup={initialSetup} disabled={pending} onDone={()=>setFirstRun(initialSetup)}/><div className="login-divider">or use email</div></>}
              {creating && <label>Name<input name="name" autoComplete="name" required /></label>}
              <label>Email<input name="email" type="email" autoComplete="email" required /></label>
              <label>Password<input name="password" type="password" autoComplete={creating ? "new-password" : "current-password"} required minLength={creating ? MIN_PASSWORD_LENGTH : undefined} aria-describedby={creating ? "password-hint" : undefined} /></label>{creating && <small className="password-hint" id="password-hint">At least {MIN_PASSWORD_LENGTH} characters.</small>}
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
