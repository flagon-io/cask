"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { defaultLimits, QualityFields, validLimits } from "./quality-fields";

type S = components["schemas"];
type Group = S["ComparisonGroup"];

export function StageWanted({groups, names}: {groups: Group[]; names: Map<string,string>}) {
  const eligible = groups.filter(g => {
    const r = g.records?.[0];
    return g.status==="manager_only" && g.record_count===1 && r?.monitored && r.file_count===0 &&
      (r.tmdb_id || g.kind==="series" && r.tvdb_id);
  });
  const [picked, pick] = useState<string[]>([]);
  const [settings,setSettings] = useState<S["MovieAutomationSettings"]>();
  const [source,setSource] = useState("");
  const [client,setClient] = useState("");
  const [movies,setMovies] = useState(()=>defaultLimits());
  const [series,setSeries] = useState(()=>defaultLimits(true));
  const [copy,setCopy] = useState(false);
  const [packs,setPacks] = useState(false);
  const [busy,setBusy] = useState(false);
  const [error,setError] = useState("");
  const [notice,setNotice] = useState("");
  if (!eligible.length) return null;
  const selected = eligible.filter(g=>picked.includes(g.id));
  const haveMovies = selected.some(g=>g.kind==="movie");
  const haveSeries = selected.some(g=>g.kind==="series");
  const sources = settings?.endpoints.sources ?? [];
  const current = sources.find(s=>s.binding===source);
  const clients = (settings?.endpoints.clients??[]).filter(c=>current && c.protocol===current.protocol);
  const ready = current && clients.some(c=>c.binding===client) && selected.length &&
    (!haveMovies || validLimits(movies) && (!movies.required_audio_languages || copy)) &&
    (!haveSeries || validLimits(series) && (!series.required_audio_languages || copy));

  async function load(){
    setBusy(true);setError("");
    try {
      const api=await authenticatedApiClient();
      const {data}=await api.GET("/api/v1/movie-automation",{cache:"no-store"});
      if (!data?.endpoints_available) throw new Error();
      setSettings(data);
      const first=data.endpoints.sources?.[0];
      if (first) {
        setSource(first.binding);
        setClient(data.endpoints.clients?.find(c=>c.protocol===first.protocol)?.binding??"");
      }
    } catch {setError("Could not load download settings. Close and reopen to retry.")}
    finally {setBusy(false);}
  }
  async function stage(){
    if(!ready)return;
    setBusy(true);setError("");setNotice("");
    try{
      const api=await authenticatedApiClient();
      const bindings={source_binding:source,client_binding:client,copy_to_library:copy};
      const {data,error}=await api.POST("/api/v1/monitors/manager-selection",{body:{
        items:selected.map(g=>{
          const r=g.records![0];
          return {id:g.id,kind:g.kind,source_id:r.source_id,tmdb_id:r.tmdb_id,tvdb_id:r.tvdb_id};
        }),
        movie_rule:haveMovies?{...movies,...bindings}:undefined,
        series_rule:haveSeries?{...series,...bindings}:undefined,
        prefer_packs:haveSeries && copy && packs,
      }});
      if(!data){setError(error?.detail??"Could not stage these titles.");return;}
      setNotice(data.count+" staged in Wanted. "+(selected.length-data.count)+" already monitored. Review before resuming.");
      pick([]);
    } catch {setError("Could not confirm staging. Check Wanted before retrying.");}
    finally{setBusy(false);}
  }
  return <details className="surface stage-wanted" onToggle={e=>{
    if(e.currentTarget.open&&!settings&&!busy)void load();
  }}>
    <summary>Stage in Wanted ({eligible.length} eligible on this page)</summary>
    <p>Select up to 20 monitored titles with no reported files. Movies and series start paused.
      Series subscriptions cover all regular seasons, including episodes disabled in Sonarr.
      Manager profiles, queues and files stay unchanged.</p>
    <fieldset disabled={busy}>
      <Button type="button" variant="secondary" onClick={()=>pick(eligible.slice(0,20).map(g=>g.id))}>
        Select {Math.min(20,eligible.length)} titles
      </Button>
      {eligible.map(g=>{
        const r=g.records![0], checked=picked.includes(g.id);
        return <label className="monitor-check" key={g.id}>
          <input type="checkbox" checked={checked} disabled={!checked&&picked.length>=20}
            onChange={()=>pick(checked?picked.filter(id=>id!==g.id):[...picked,g.id])}/>
          {r.title} {r.year?"("+r.year+")":""} / {names.get(r.source_id)} / {r.tmdb_id?"TMDB "+r.tmdb_id:"TVDB "+r.tvdb_id}
        </label>;
      })}
      {settings && <>
        <div className="compare-tools">
          <SelectField aria-label="Staging source" value={source} onValueChange={v=>{
            setSource(v);
            const protocol=sources.find(s=>s.binding===v)?.protocol;
            setClient(settings.endpoints.clients?.find(c=>c.protocol===protocol)?.binding??"");
          }}>{sources.map(s=><SelectItem key={s.binding} value={s.binding}>{s.name}</SelectItem>)}</SelectField>
          <SelectField aria-label="Staging client" value={client} onValueChange={setClient}>
            {clients.map(c=><SelectItem key={c.binding} value={c.binding}>{c.name}</SelectItem>)}
          </SelectField>
        </div>
        {!clients.length&&<p>Configure a search source and compatible download client in Settings.</p>}
        {haveMovies&&<details><summary>Movie quality ({movies.quality})</summary>
          <QualityFields value={movies} change={setMovies} usenet={current?.protocol==="usenet"}/></details>}
        {haveSeries&&<details><summary>Series quality ({series.quality})</summary>
          <QualityFields value={series} change={setSeries} series usenet={current?.protocol==="usenet"}/></details>}
        {settings.can_import&&<label className="monitor-check">
          <input type="checkbox" checked={copy} onChange={e=>setCopy(e.target.checked)}/>Import completed videos after resuming
        </label>}
        {haveSeries&&copy&&<label className="monitor-check">
          <input type="checkbox" checked={packs} onChange={e=>setPacks(e.target.checked)}/>Prefer season packs
        </label>}
        <p>Before resuming in Wanted, check existing transfers and retire the corresponding manager rules. Cask checks ownership again before download.</p>
        <Button type="button" disabled={busy||!ready} onClick={()=>void stage()}>Stage {selected.length} paused</Button>
      </>}
    </fieldset>
    {error&&<p role="alert" className="notice error">{error}</p>}
    {notice&&<p role="status" className="notice">{notice} <a href="#wanted">Open Wanted</a></p>}
  </details>;
}
