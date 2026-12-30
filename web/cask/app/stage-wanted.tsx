"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { sonarrScope } from "./sonarr-scope";
import { defaultLimits, QualityFields, validLimits } from "./quality-fields";

type S = components["schemas"];
type Group = S["ComparisonGroup"];

export function StageWanted({groups, names}: {groups: Group[]; names: Map<string,string>}) {
  const eligible = groups.filter(g => {
    const r = g.records?.[0];
    return g.status==="manager_only" && g.record_count===1 && r?.monitored && r.file_count===0 &&
      (r.tmdb_id || g.kind==="series" && r.tvdb_id);
  });
  const choices=eligible.map(g=>{
    const r=g.records![0];
    return {
      id:g.id,kind:g.kind,
      label:r.title+(r.year?" ("+r.year+")":"")+" / "+names.get(r.source_id)+" / "+(r.tmdb_id?"TMDB "+r.tmdb_id:"TVDB "+r.tvdb_id),
      item:{id:g.id,kind:g.kind,source_id:r.source_id,tmdb_id:r.tmdb_id,tvdb_id:r.tvdb_id},
    };
  });
  return <StageBatch eligible={choices}/>;
}

type Choice = {id:string;kind:Group["kind"];label:string;item?:S["WantedIdentity"];episode?:S["WantedEpisode"]};
function SeasonChoices({label,count,total,initiallyOpen,children}:{
  label:string;count:number;total:number;initiallyOpen:boolean;children:()=>React.ReactNode;
}){
  const [open,setOpen]=useState(initiallyOpen);
  return <details className="stage-season" open={open} onToggle={e=>setOpen(e.currentTarget.open)}>
    <summary>{label} ({count} of {total} selected)</summary>
    {open&&children()}
  </details>;
}

type EpisodeScope = Pick<S["SonarrSelection"],"series"|"subscription">;

export function StageEpisodes({group,gaps,subscription}: {group:Group;gaps:S["EpisodeObservation"][];subscription?:S["SonarrSubscription"]}) {
  const show=group.records?.find(r=>r.monitored!==undefined);
  if(!group.sonarr_id || !show?.tvdb_id || !show.monitored || (group.status!=="manager_only" && group.status!=="shared"))return null;
  const eligible:Choice[]=gaps.flatMap(ep=>{
    if(!ep.sonarr_id || !ep.air_date_utc || ep.library_file || (group.status==="shared" && ep.library_file!==false))return [];
    return [{id:String(ep.sonarr_id),kind:"series" as const,
      label:"S"+String(ep.season).padStart(2,"0")+"E"+String(ep.episode).padStart(2,"0")+" / "+ep.air_date_utc.slice(0,10),
      episode:{season:ep.season,sonarr_id:ep.sonarr_id,episode:ep.episode,air_date_utc:ep.air_date_utc}}];
  });
  if(!eligible.length&&!subscription)return null;
  const series={id:group.sonarr_id,kind:group.kind,source_id:show.source_id,tmdb_id:show.tmdb_id,tvdb_id:show.tvdb_id};
  return <StageBatch eligible={eligible} scope={{series,subscription}}/>;
}

function StageBatch({eligible,scope}:{eligible:Choice[];scope?:EpisodeScope}) {
  const limit=scope?250:20;
  const take=Math.min(limit,eligible.length);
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
  const [follow,setFollow]=useState(false);
  if (!eligible.length&&!scope?.subscription) return null;
  const pickedIDs=new Set(picked);
  const selected = eligible.filter(g=>pickedIDs.has(g.id));
  const seasons = new Map<number,Choice[]>();
  if(scope)for(const choice of eligible){
    const n=choice.episode!.season!;
    if(!seasons.has(n))seasons.set(n,[]);
    seasons.get(n)!.push(choice);
  }
  const haveMovies = selected.some(g=>g.kind==="movie");
  const haveSeries = follow || selected.some(g=>g.kind==="series");
  const sources = settings?.endpoints.sources ?? [];
  const current = sources.find(s=>s.binding===source);
  const clients = (settings?.endpoints.clients??[]).filter(c=>current && c.protocol===current.protocol);
  const ready = current && clients.some(c=>c.binding===client) && (selected.length || follow) &&
    (!haveMovies || validLimits(movies) && (!movies.required_audio_languages || copy)) &&
    (!haveSeries || validLimits(series) && (!series.required_audio_languages || copy));

  function checkbox(g:Choice){
    const checked=pickedIDs.has(g.id);
    return <label className="monitor-check" key={g.id}>
      <input type="checkbox" checked={checked} disabled={!checked&&picked.length>=limit}
        onChange={()=>pick(checked?picked.filter(id=>id!==g.id):[...picked,g.id])}/>
      {g.label}
    </label>;
  }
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
      const {data,error}=scope?await api.POST("/api/v1/monitors/sonarr-episodes",{body:{
        selection:{series:scope.series,subscription:follow?scope.subscription:undefined,season:selected[0]?.episode?.season??0,episodes:selected.map(g=>g.episode!)},rule:{...series,...bindings},
      }}):await api.POST("/api/v1/monitors/manager-selection",{body:{
        items:selected.map(g=>g.item!),
        movie_rule:haveMovies?{...movies,...bindings}:undefined,
        series_rule:haveSeries?{...series,...bindings}:undefined,
        prefer_packs:haveSeries && copy && packs,
      }});
      if(!data){setError(error?.detail??"Could not stage these titles.");return;}
      const episodeNote=selected.length?data.count+" staged in Wanted. "+(selected.length-data.count)+" already monitored. ":"";
      const followNote=follow?(data.subscription_added?"Subscription staged paused. ":"Subscription already exists. "):"";
      setNotice(episodeNote+followNote+"Review before resuming.");
      setFollow(false);
      pick([]);
    } catch {setError("Could not confirm staging. Check Wanted before retrying.");}
    finally{setBusy(false);}
  }
  return <details className="surface stage-wanted" onToggle={e=>{
    if(e.currentTarget.open&&!settings&&!busy)void load();
  }}>
    <summary>{scope?"Stage episodes in Wanted":"Stage in Wanted"} ({eligible.length} {scope?"potential gaps":"eligible on this page"})</summary>
    {scope?<p>Choose up to 250 dated, monitored episodes. Cask rechecks Sonarr and all libraries before saving the batch. Each episode starts paused.</p>:
    <p>Select up to 20 monitored titles with no reported files. Movies and series start paused.
      Series subscriptions cover all regular seasons, including episodes disabled in Sonarr.
      Manager profiles, queues and files stay unchanged.</p>}
    <fieldset disabled={busy}>
      {scope?.subscription&&<>
        <label className="monitor-check">
          <input type="checkbox" checked={follow} onChange={e=>setFollow(e.target.checked)}/>
          Follow newly announced episodes
        </label>
        <p>{sonarrScope(scope.subscription)}. {scope.subscription.new_seasons?"":"New seasons stay off."}</p>
        <p>The subscription starts paused and skips episodes already listed by Sonarr or TMDB. Select any current gaps separately. Resume discovery in Wanted after handoff.</p>
      </>}
      {!!eligible.length&&<div className="episode-selectors">
        <Button type="button" variant="secondary" onClick={()=>pick(eligible.slice(0,take).map(g=>g.id))}>
          Select {take<eligible.length?"first ":""}{take} {scope?(take===1?"episode":"episodes"):"titles"}
        </Button>
        {picked.length>0&&<Button type="button" variant="secondary" onClick={()=>pick([])}>Clear selection</Button>}
        <span aria-live="polite">{selected.length} selected</span>
      </div>}
      {seasons.size>1 ? Array.from(seasons,([number,choices])=>{
        const label=number===0?"Specials":"Season "+number;
        const ids=new Set(choices.map(g=>g.id));
        const count=choices.filter(g=>pickedIDs.has(g.id)).length;
        const full=count===choices.length;
        return <SeasonChoices key={number} label={label} count={count} total={choices.length} initiallyOpen={eligible.length<=30}>{()=> <>
          <Button type="button" variant="secondary" disabled={!full&&picked.length-count+choices.length>limit}
            onClick={()=>{
              const rest=picked.filter(id=>!ids.has(id));
              pick(full?rest:rest.concat([...ids]));
            }}>{full?"Clear ":"Select "}{label}</Button>
          {choices.map(checkbox)}
        </>}</SeasonChoices>;
      }):eligible.map(checkbox)}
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
        {!scope&&haveSeries&&copy&&<label className="monitor-check">
          <input type="checkbox" checked={packs} onChange={e=>setPacks(e.target.checked)}/>Prefer season packs
        </label>}
        <p>Before resuming in Wanted, check existing transfers and retire the corresponding manager rules. Cask checks ownership again before download.</p>
        <Button type="button" disabled={busy||!ready} onClick={()=>void stage()}>{follow?(selected.length?"Stage "+selected.length+" and subscription paused":"Stage subscription paused"):"Stage "+selected.length+" paused"}</Button>
      </>}
    </fieldset>
    {error&&<p role="alert" className="notice error">{error}</p>}
    {notice&&<p role="status" className="notice">{notice} <a href="#wanted">Open Wanted</a></p>}
  </details>;
}
