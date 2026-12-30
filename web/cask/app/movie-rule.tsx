"use client";

import { useApprovalUpgrades } from "./approval-upgrades";
import { IndexerPreferences, validSources } from "./indexer-preferences";
import { SelectField, SelectItem } from "@/components/ui/select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

import { ReleaseRegion, windowLabels, type WindowType } from "./movie-dates";
import { useEffect, useMemo, useState } from "react";
import { ArrowRight, Film, Search, X } from "lucide-react";
import { defaultLimits, order, QualityFields, validLimits } from "./quality-fields";
import { FilenameField, LibraryPreview, validFilename } from "./library-preview";
import { ReleasePreview } from "./release-preview";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Settings = components["schemas"]["MovieAutomationSettings"];
type Rule = components["schemas"]["MovieRule"];
type Preview = components["schemas"]["MoviePreview"];
type Movie = components["schemas"]["Media"];

function TestMovie({ rule, movieWindow, converting, template }: { template: string; converting: boolean; rule?: Rule; movieWindow?:Settings["movie_window"] }) {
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
            body: { tmdb_id: selected.tmdbId, rule, movie_window:movieWindow }, signal, cache: "no-store",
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
  }, [rule, selected, query, attempt, movieWindow]);

  return <aside className="rule-test" aria-labelledby="test-heading">
    <h3 id="test-heading">Preview a match</h3>
    <p className="muted">Try the current settings with a movie. Nothing will download.</p>
    {!selected ? <>
      <Label className="rule-query"><Search size={16} aria-hidden="true"/>
        <Input type="search" aria-label="Test movie title" placeholder="Search movies" value={query}
          onChange={e => setQuery(e.target.value)} disabled={!rule}/>
      </Label>
      {movies.map(movie => <Button key={movie.tmdbId} className="rule-result secondary" disabled={!movie.year} onClick={() => setSelected(movie)}>
        <span>{movie.title} <small>{movie.year ?? "Year unknown"}</small></span><ArrowRight size={15}/>
      </Button>)}
      {!busy && rule && !error && movies.length === 0 && query.trim().length > 1 && <p>No movies found.</p>}
    </> : <div className="rule-selected">
      <Film size={18}/><strong>{selected.title} <small>{selected.year}</small></strong>
      <Button variant="secondary" aria-label="Change movie" onClick={() => setSelected(undefined)}><X size={15}/></Button>
    </div>}
    <div aria-live="polite">
      {!rule && <p className="muted">Complete the rule to run a preview.</p>}
      {busy && <p className="muted">{selected ? "Checking releases…" : "Searching movies…"}</p>}
      {error && <><p className="notice error">{error}</p><Button variant="secondary" onClick={() => setAttempt(v => v + 1)}>Try again</Button></>}
      {rule?.copy_to_library && selected && <LibraryPreview template={template} media={selected} converting={converting}/>}
      {rule && preview && <ReleasePreview preview={preview} preferred={rule.quality}/>}
    </div>
    <p className="rule-note">Cask ranks by resolution preference, then format score, then seeders, then smaller size. It checks your libraries and download client for duplicates before sending a download.</p>
  </aside>;
}

export function MovieRuleEditor({ settings, delegated, configure, reload, onChange }: {
  settings: Settings; delegated: boolean; configure: () => void; reload: () => void; onChange: (s: Settings) => void;
}) {
  const { sources, clients } = settings.endpoints;
  const [windowType,setWindowType]=useState<WindowType|"">(settings.movie_window?.type??"");
  const [region,setRegion]=useState(settings.movie_window?.region??"US");
  const movieWindow=useMemo(()=>windowType?{type:windowType,region}:undefined,[windowType,region]);
  const [rule, setRule] = useState<Rule>(() => settings.rule ?? {
    source_binding: sources[0]?.binding ?? "", client_binding: clients.find(c=>c.protocol===sources[0]?.protocol)?.binding ?? "",
    ...defaultLimits(), copy_to_library: false,
  });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [filename,setFilename] = useState(settings.processing?.filename_template ?? "");
  const template = rule.copy_to_library ? filename : "";
  const [mode, setMode] = useState<"copy" | "selective" | "transcode">(settings.processing?.mode ?? "copy");
  const [keep, setKeep] = useState(!!settings.processing?.keep_subtitles);
  const [cap, setCap] = useState(settings.processing?.max_output_gib?.toString() ?? "");
  const converting = rule.copy_to_library && mode !== "copy";
  const invalidCap = converting && cap !== "" && (!/^\d+$/.test(cap) || Number(cap) < 1 || Number(cap) > 1048576);
  const processing: Settings["processing"] = converting || template
    ? {mode, filename_template:template || undefined, keep_subtitles:converting && keep, max_output_gib:converting && cap ? Number(cap) : undefined}
    : undefined;
  const [confirm, setConfirm] = useState<"enable" | "disable">();
  const [keepWaiting, setKeepWaiting] = useState(false);
  const source = sources.find(s => s.binding === rule.source_binding);
  const client = clients.find(c => c.binding === rule.client_binding);
  const missing = !sources.length || !clients.length;
  const upgrades = useApprovalUpgrades(settings, rule, converting, () => change({}));
  const valid = upgrades.valid && validFilename(template,false) && !invalidCap && source && client && source.protocol===client.protocol && validSources(sources,source,rule.additional_sources??[],clients,rule.alternate_client) && validLimits(rule) && (!rule.required_audio_languages || rule.copy_to_library) && (!rule.copy_to_library || settings.can_import);
  const dirty = upgrades.dirty || template !== (settings.processing?.filename_template ?? "") || movieWindow?.type!==settings.movie_window?.type || movieWindow?.region!==settings.movie_window?.region || !!processing?.keep_subtitles !== !!settings.processing?.keep_subtitles || processing?.mode !== settings.processing?.mode ||
    processing?.max_output_gib !== settings.processing?.max_output_gib || !settings.rule || (Object.keys(rule) as (keyof Rule)[]).some(k => settings.rule?.[k] !== rule[k]);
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
        body: enable ? { is_enabled: true, ...upgrades.body, rule, processing, movie_window:movieWindow, keep_waiting_imports:keepWaiting || undefined } : { is_enabled: false },
      });
      if (!data) return setError(error?.detail ?? "Could not save movie automation.");
      onChange({ ...settings, upgrade: data.upgrade, upgrade_score: data.upgrade_score, auto_extension: data.auto_extension, revision: data.revision, rule: data.rule, movie_window:data.movie_window, processing: data.processing });
      setNotice(enable ? "Automatic downloads enabled for new movie approvals." : "Automatic downloads disabled.");
    } catch { setError("Could not save the rule. Refresh to check its status."); }
    finally { setBusy(false); setConfirm(undefined); }
  }

  return <section className="surface movie-rule">
    <header><div><h2>Movie downloads</h2><p className="muted">Choose what happens when a movie request is approved.</p></div>
      <span className={settings.rule ? "pill rule-live" : "pill"}>{settings.rule ? "Automatic" : delegated ? "Delegated" : "Manual"}</span>
    </header>
    {delegated ? <p className="rule-setup">Radarr handles approved movies. Disable movie delegation below to use Cask’s download rule.</p>
      : !settings.endpoints_available ? <div className="rule-setup">Could not load sources and clients. <Button variant="secondary" onClick={reload}>Try again</Button></div>
      : missing ? <div className="rule-setup"><p>Pair Torznab or Torrent RSS with Deluge, qBittorrent or Transmission, or Newznab with SABnzbd or NZBGet. Allow new downloads in the client settings.</p><Button variant="secondary" onClick={configure}>Set up sources &amp; clients <ArrowRight size={15}/></Button></div>
      : <div className="rule-columns">
        <fieldset className="rule-fields" disabled={busy}>
          <div className="form-grid">
            <Label>Search source<SelectField value={source?.binding ?? ""} onValueChange={next => change({source_binding:next,client_binding:"",additional_sources:undefined,alternate_client:undefined})}>
              {!source && <SelectItem value="">Select a source</SelectItem>}{sources.map(s => <SelectItem key={s.binding} value={s.binding}>{s.name}</SelectItem>)}
            </SelectField></Label>
            <Label>Download client<SelectField value={client?.binding ?? ""} onValueChange={next => change({client_binding:next})}>
              {!client && <SelectItem value="">Select a client</SelectItem>}{clients.filter(c=>c.protocol===source?.protocol).map(c => <SelectItem key={c.binding} value={c.binding}>{c.name}</SelectItem>)}
            </SelectField></Label>
          </div>
          <IndexerPreferences clients={clients} alternate={rule.alternate_client} sources={sources} primary={source} values={rule.additional_sources??[]} change={(values,alternate_client)=>change({alternate_client,additional_sources:values.length?values:undefined})}/>
          {(!source || !client) && <p className="notice">A saved connection changed. Select it again to resume new approvals.</p>}
          {source&&!clients.some(c=>c.protocol===source.protocol)&&<p>Enable a {source.protocol} client in Sources &amp; clients.</p>}
          <div className="form-grid">
            <Label>First search<SelectField aria-label="First search" value={windowType} onValueChange={v=>{setWindowType(v as WindowType|"");change({});}}>
              <SelectItem value="">On approval</SelectItem>
              {Object.entries(windowLabels).map(([id,label])=><SelectItem key={id} value={id}>{label} release</SelectItem>)}
            </SelectField></Label>
            {windowType&&<ReleaseRegion value={region} onChange={v=>{setRegion(v);change({});}}/>}
          </div>
          {movieWindow&&<p className="rule-note">Cask checks daily for missing dates and verifies the selected release before each automatic search and download submission. Applies to new approvals and manually reapplied rules.</p>}
          <QualityFields usenet={source?.protocol==="usenet" && !rule.alternate_client} value={rule} change={change}/>
          {!!rule.required_audio_languages && !rule.copy_to_library && <small role="alert">Enable library imports to verify audio languages.</small>}
          {(settings.can_import || rule.copy_to_library) && <Label className="automation-check"><input type="checkbox" checked={rule.copy_to_library} onChange={e=>change({copy_to_library:e.target.checked})}/>Import completed movies to the library</Label>}
          {rule.copy_to_library && <>
            {upgrades.fields}
            <FilenameField series={false} value={filename} change={value=>{setFilename(value);setConfirm(undefined);}}/>
            <Label>Automatic import format
              <SelectField aria-label="Automatic import format" value={mode} disabled={busy}
                onValueChange={value => { setMode(value as typeof mode); change({}); }}>
                <SelectItem value="copy">{settings.hardlink_imports ? "Hardlink original" : "Copy original"}</SelectItem>
                <SelectItem value="selective">Reuse H.264 and AAC (MKV)</SelectItem>
                <SelectItem value="transcode">Convert to H.264 and AAC (MKV)</SelectItem>
              </SelectField>
            </Label>
            {converting && <>
              <Label className="automation-check"><input type="checkbox" checked={keep} onChange={e => { setKeep(e.target.checked); change({}); }} />Keep embedded subtitles</Label>
              <Label>Maximum output size (GiB)
                <Input value={cap} inputMode="numeric" placeholder="No limit" aria-invalid={invalidCap}
                  onChange={e => { setCap(e.target.value); change({}); }} />
              </Label>
              {invalidCap && <p role="alert">Enter a whole number from 1 to 1,048,576 or leave blank.</p>}
              <p className="rule-note">Creates a separate MKV with one video and all audio tracks. Extra video is dropped. {keep ? "Incompatible subtitles stop conversion. Attached fonts are excluded." : "Embedded subtitles will be dropped."} HDR can change. The original stays in the download folder.</p>
            </>}
          </>}
          <p className="rule-note">Cask keeps looking until a release matches or you stop the search. Older searches run less often. {source?.protocol!=="usenet"&&"Enable DHT in your client for trackerless torrents."}</p>
        </fieldset>
        <TestMovie template={template} converting={converting} movieWindow={movieWindow} rule={valid ? rule : undefined}/>
      </div>}
    {error && <div role="alert" className="notice error">{error} <Button variant="secondary" onClick={reload}>Reload</Button></div>}
    {notice && <div role="status" className="notice">{notice}</div>}
    {!delegated && (settings.rule || !missing) && <footer>
      {confirm ? <>
        <p>{confirm === "enable" && template && <>Filenames will use <code>{template}</code>. </>}{confirm === "enable" ? `Send future approved ${order(rule)} movies to ${client?.name}, including automatic approvals?` : "Disable automatic downloads?"} {confirm==="enable" && movieWindow && ` Wait for the ${movieWindow.region} ${windowLabels[movieWindow.type]} release. `}{confirm === "enable" && converting && `Queue ${mode === "selective" ? "selective" : "full"} conversion to MKV${cap ? " up to " + cap + " GiB" : " without a size limit"} for each movie. ${keep ? "Keep embedded subtitles." : "Drop embedded subtitles."} `}{confirm==="enable" && upgrades.summary} {settings.rule && (confirm==="enable" && keepWaiting ? "Pending searches will stop. Waiting imports will keep their original settings." : "Pending searches and waiting automatic imports will stop. Active transfers and conversions continue.")}</p>
        {confirm==="enable" && settings.rule?.copy_to_library && rule.copy_to_library &&
          <Label className="automation-check">
            <input type="checkbox" checked={keepWaiting} disabled={busy} onChange={e=>setKeepWaiting(e.target.checked)}/>
            Finish waiting imports with their original client, filenames and processing settings
          </Label>}
        <div className="actions"><Button variant="secondary" disabled={busy} onClick={()=>setConfirm(undefined)}>Cancel</Button>
          <Button disabled={busy} onClick={()=>void save(confirm==="enable")}>{busy ? "Saving…" : "Confirm"}</Button></div>
      </> : <>
        {settings.rule && <Button variant="secondary" onClick={()=>setConfirm("disable")}>Disable rule</Button>}
        {!missing && <Button disabled={!valid || !dirty} onClick={()=>{setKeepWaiting(false);setConfirm("enable");}}>{settings.rule ? "Save changes" : "Enable automatic downloads"}</Button>}
      </>}
    </footer>}
  </section>;
}
