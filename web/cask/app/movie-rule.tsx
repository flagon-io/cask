"use client";

import { useEffect, useState } from "react";
import { ArrowRight, Check, Film, Search, X } from "lucide-react";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Settings = components["schemas"]["MovieAutomationSettings"];
type Rule = components["schemas"]["MovieRule"];
type Preview = components["schemas"]["MoviePreview"];
type Movie = components["schemas"]["Media"];

function TestMovie({ rule }: { rule?: Rule }) {
  const [query, setQuery] = useState("");
  const [movies, setMovies] = useState<Movie[]>([]);
  const [selected, setSelected] = useState<Movie>();
  const [preview, setPreview] = useState<Preview>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    setError("");
    setMovies([]);
    setPreview(undefined);
    setBusy(false);
    if (!rule || (!selected && query.trim().length < 2)) return;
    setBusy(true);
    const delay = window.setTimeout(async () => {
      try {
        const c = await authenticatedApiClient();
        if (selected) {
          const { data, error } = await c.POST("/api/v1/movie-automation/preview", {
            body: { tmdb_id: selected.tmdbId, rule }, signal, cache: "no-store",
          });
          if (signal.aborted) return;
          if (data) setPreview(data);
          else setError(error?.detail ?? "Could not check this release.");
        } else {
          const { data, error } = await c.GET("/api/v1/discovery/search", {
            params: { query: { query: query.trim(), kind: "movie", page: 1 } }, signal, cache: "no-store",
          });
          if (signal.aborted) return;
          if (data) setMovies((data.items ?? []).slice(0, 5));
          else setError(error?.detail ?? "Could not search TMDB.");
        }
      } catch {
        if (!signal.aborted) setError("Could not reach the search service.");
      } finally {
        if (!signal.aborted) setBusy(false);
      }
    }, 400);
    return () => { controller.abort(); window.clearTimeout(delay); };
  }, [rule, selected, query, attempt]);

  return <aside className="rule-test" aria-labelledby="test-heading">
    <h3 id="test-heading">Preview a match</h3>
    <p className="muted">Try the current settings with a movie. Nothing will download.</p>
    {!selected ? <>
      <label className="rule-query"><Search size={16} aria-hidden="true"/>
        <input type="search" aria-label="Test movie title" placeholder="Search movies" value={query}
          onChange={e => setQuery(e.target.value)} disabled={!rule}/>
      </label>
      {movies.map(movie => <button key={movie.tmdbId} className="rule-result secondary" disabled={!movie.year} onClick={() => setSelected(movie)}>
        <span>{movie.title} <small>{movie.year ?? "Year unknown"}</small></span><ArrowRight size={15}/>
      </button>)}
      {!busy && rule && !error && movies.length === 0 && query.trim().length > 1 && <p>No movies found.</p>}
    </> : <div className="rule-selected">
      <Film size={18}/><strong>{selected.title} <small>{selected.year}</small></strong>
      <button className="secondary" aria-label="Change movie" onClick={() => setSelected(undefined)}><X size={15}/></button>
    </div>}
    <div aria-live="polite">
      {!rule && <p className="muted">Complete the rule to run a preview.</p>}
      {busy && <p className="muted">{selected ? "Checking releases…" : "Searching movies…"}</p>}
      {error && <><p className="notice error">{error}</p><button className="secondary" onClick={() => setAttempt(v => v + 1)}>Try again</button></>}
      {preview && (preview.best ? <div className="best-release">
        <h3><Check size={16}/> Top match</h3>
        <strong>{preview.best.title}</strong>
        <small>{(preview.best.size_bytes / 2 ** 30).toFixed(2)} GiB · {preview.best.seeders} seeders · {preview.count} eligible</small>
      </div> : <p>No matching magnet. Try a different resolution or check whether the source reports TMDB IDs.</p>)}
    </div>
    <p className="rule-note">Cask ranks seeded magnets by seeders, then smaller size. It checks your libraries and Deluge for duplicates before sending a download.</p>
  </aside>;
}

export function MovieRuleEditor({ settings, delegated, configure, reload, onChange }: {
  settings: Settings; delegated: boolean; configure: () => void; reload: () => void; onChange: (s: Settings) => void;
}) {
  const { sources, clients } = settings.endpoints;
  const [rule, setRule] = useState<Rule>(() => settings.rule ?? {
    source_binding: sources[0]?.binding ?? "", client_binding: clients[0]?.binding ?? "",
    quality: "1080p", min_seeders: 5, min_mib: 500, max_gib: 20, require_tmdb: true, copy_to_library: false,
  });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [confirm, setConfirm] = useState<"enable" | "disable">();
  const source = sources.find(s => s.binding === rule.source_binding);
  const client = clients.find(c => c.binding === rule.client_binding);
  const missing = !sources.length || !clients.length;
  const valid = source && client && rule.min_seeders >= 1 && rule.min_seeders <= 10000 &&
    rule.min_mib >= 1 && rule.max_gib >= 1 && rule.max_gib <= 512 && rule.min_mib <= rule.max_gib * 1024 &&
    [rule.min_seeders, rule.min_mib, rule.max_gib].every(Number.isInteger) && (!rule.copy_to_library || settings.can_import);
  const dirty = !settings.rule || (Object.keys(rule) as (keyof Rule)[]).some(k => settings.rule?.[k] !== rule[k]);
  function change(update: Partial<Rule>) {
    setConfirm(undefined); setNotice(""); setError(""); setRule(old => ({ ...old, ...update }));
  }
  async function save(enable: boolean) {
    if (busy || (enable && !valid)) return;
    setBusy(true); setError(""); setNotice("");
    try {
      const c = await authenticatedApiClient();
      const { data, error } = await c.PUT("/api/v1/movie-automation", {
        params: { header: { "If-Match": `"rev-${settings.revision}"` } },
        body: enable ? { is_enabled: true, rule } : { is_enabled: false },
      });
      if (!data) return setError(error?.detail ?? "Could not save movie automation.");
      onChange({ ...settings, revision: data.revision, rule: data.rule });
      setNotice(enable ? "Automatic downloads enabled for new movie approvals." : "Automatic downloads disabled.");
    } catch { setError("Could not save the rule. Refresh to check its status."); }
    finally { setBusy(false); setConfirm(undefined); }
  }

  return <section className="surface movie-rule">
    <header><div><h2>Movie downloads</h2><p className="muted">Choose what happens when a movie request is approved.</p></div>
      <span className={settings.rule ? "pill rule-live" : "pill"}>{settings.rule ? "Automatic" : delegated ? "Delegated" : "Manual"}</span>
    </header>
    {delegated ? <p className="rule-setup">Radarr handles approved movies. Disable movie delegation below to use Cask’s download rule.</p>
      : !settings.endpoints_available ? <div className="rule-setup">Could not load sources and clients. <button className="secondary" onClick={reload}>Try again</button></div>
      : missing ? <div className="rule-setup"><p>Enable a Torznab source and a Deluge client to start automatic movie downloads.</p><button className="secondary" onClick={configure}>Set up sources &amp; clients <ArrowRight size={15}/></button></div>
      : <div className="rule-columns">
        <fieldset className="rule-fields" disabled={busy}>
          <div className="form-grid">
            <label>Search source<select value={source?.binding ?? ""} onChange={e => change({source_binding:e.target.value})}>
              {!source && <option value="">Select a source</option>}{sources.map(s => <option key={s.binding} value={s.binding}>{s.name}</option>)}
            </select></label>
            <label>Download client<select value={client?.binding ?? ""} onChange={e => change({client_binding:e.target.value})}>
              {!client && <option value="">Select a client</option>}{clients.map(c => <option key={c.binding} value={c.binding}>{c.name}</option>)}
            </select></label>
          </div>
          {(!source || !client) && <p className="notice">A saved connection changed. Select it again to resume new approvals.</p>}
          <fieldset className="resolution"><legend>Resolution</legend>
            {(["720p","1080p","2160p"] as const).map(q => <label key={q}><input type="radio" name="resolution" value={q}
              checked={rule.quality === q} onChange={() => change({quality:q})}/>{q}</label>)}
          </fieldset>
          <div className="rule-bounds">
            <label>Min seeders<input type="number" min={1} max={10000} value={rule.min_seeders || ""} onChange={e=>change({min_seeders:Number(e.target.value)})}/></label>
            <label>Min MiB<input type="number" min={1} max={524288} value={rule.min_mib || ""} onChange={e=>change({min_mib:Number(e.target.value)})}/></label>
            <label>Max GiB<input type="number" min={1} max={512} value={rule.max_gib || ""} onChange={e=>change({max_gib:Number(e.target.value)})}/></label>
          </div>
          {!valid && source && client && <p className="notice">Use whole numbers within the limits. Minimum size must fit within the maximum. Automatic copies require library mounts.</p>}
          <label className="automation-check"><input type="checkbox" checked={rule.require_tmdb} onChange={e=>change({require_tmdb:e.target.checked})}/>Require an exact TMDB ID</label>
          <small>{rule.require_tmdb ? "Skip releases with missing or conflicting IDs." : "Allow title and year matches when the ID is missing. Conflicting IDs are always skipped."}</small>
          {(settings.can_import || rule.copy_to_library) && <label className="automation-check"><input type="checkbox" checked={rule.copy_to_library} onChange={e=>change({copy_to_library:e.target.checked})}/>Copy completed movies to the library</label>}
          <p className="rule-note">If nothing matches, Cask checks again about every 30 minutes for up to a week. Deluge needs DHT enabled.</p>
        </fieldset>
        <TestMovie rule={valid ? rule : undefined}/>
      </div>}
    {error && <div role="alert" className="notice error">{error} <button className="secondary" onClick={reload}>Reload</button></div>}
    {notice && <div role="status" className="notice">{notice}</div>}
    {!delegated && (settings.rule || !missing) && <footer>
      {confirm ? <>
        <p>{confirm === "enable" ? `Send future approved ${rule.quality} movies to ${client?.name}, including automatic approvals?` : "Disable automatic downloads?"} {settings.rule && "Pending searches and automatic copies will stop. Active transfers stay in Deluge."}</p>
        <div className="actions"><button className="secondary" disabled={busy} onClick={()=>setConfirm(undefined)}>Cancel</button>
          <button disabled={busy} onClick={()=>void save(confirm==="enable")}>{busy ? "Saving…" : "Confirm"}</button></div>
      </> : <>
        {settings.rule && <button className="secondary" onClick={()=>setConfirm("disable")}>Disable rule</button>}
        {!missing && <button disabled={!valid || !dirty} onClick={()=>setConfirm("enable")}>{settings.rule ? "Save changes" : "Enable automatic downloads"}</button>}
      </>}
    </footer>}
  </section>;
}
