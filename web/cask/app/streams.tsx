"use client";

import {useContext, useEffect, useState} from "react";
import {Play} from "lucide-react";
import {Button} from "@/components/ui/button";
import {SelectField,SelectItem} from "@/components/ui/select";
import {authenticatedApiClient} from "@/lib/api-client";
import type {components} from "@/lib/generated/api";
import {WatchSession} from "./watch-session";
import {DirectPlay, episodeCode} from "./playback";
import {Players} from "./player-choices";

type Schema=components["schemas"];
type Ticket=Schema["StreamTicket"];

export function StreamPicker({media,mode,season,close,keep}:{
  media:Schema["Media"];mode:string;season?:number;close:()=>void;
  keep?:(episode:{season:number;episode:number;title:string})=>void;
}){
  const watch=useContext(WatchSession);
  const [open,setOpen]=useState(false);
  const [choice,choose]=useState<number>();
  const [local,setLocal]=useState<{number:number;attempt:number}>();
  const [episodes,load]=useState<Schema["Episode"][]>();
  const [failed,warn]=useState(false);
  const seasons=[...(media.season_numbers??[]),...(media.has_specials?[0]:[])];
  const selected=choice??season??seasons[0];
  useEffect(()=>{
    if(!open || selected===undefined)return;
    const controller=new AbortController();
    load(undefined);
    warn(false);
    void (async()=>{
      try {
        const api=await authenticatedApiClient();
        const {data}=await api.GET("/api/v1/discovery/series/{id}/seasons/{season}",{
          params:{path:{id:media.tmdbId,season:selected},query:{coverage:true}},cache:"no-store",signal:controller.signal
        });
        if(!data)throw Error();
        if(!controller.signal.aborted)load(data.episodes);
      }catch{if(!controller.signal.aborted)warn(true);}
    })();
    return ()=>controller.abort();
  },[open,selected,media.tmdbId]);
  function start(episode?:number){
    const title=episode ? media.title+" · "+episodeCode({season:selected,episode}) : media.title;
    watch?.({title,stream:{kind:media.kind,tmdb_id:media.tmdbId,season:episode?selected:undefined,episode}});
    close();
  }
  const label=mode==="auto_approve"?"Stream now":"Request stream";
  return <div className="stream-launch">
    {media.kind==="movie" ? <Button onClick={()=>start()}><Play size={16}/>{label}</Button> :
      <Button onClick={()=>setOpen(!open)} aria-expanded={open}><Play size={16}/>Stream an episode</Button>}
    <small>{keep&&media.kind==="series"?"Stream now for temporary playback or request the season to keep it.":"Temporary playback · No library copy"}{mode==="approval_required"?" · Approval required":""}</small>
    {open && <div className="stream-episodes">
      <SelectField aria-label="Streaming season" value={selected} onValueChange={v=>{setLocal(undefined);load(undefined);choose(Number(v));}}>
        {seasons.map(n=><SelectItem key={n} value={n}>{n?"Season "+n:"Specials"}</SelectItem>)}
      </SelectField>
      {failed?<small role="alert">Could not load episodes. Reopen to retry.</small>:!episodes?<small>Loading episodes…</small>:episodes.map(ep=>
        <div key={ep.number} className="watch-buffer">
          <span>{ep.number} · {ep.name}</span>
          {ep.availability==="on_server"?<>
            {ep.local_playback&&<Button size="sm" onClick={()=>setLocal(prev=>({number:ep.number,attempt:(prev?.attempt??0)+1}))}>Play in Cask</Button>}
            <Players links={ep.players}/>
            {!ep.local_playback&&!ep.players?.length&&<small>Already in your library</small>}
            {ep.local_playback&&local?.number===ep.number&&<DirectPlay key={local.attempt} title={media.title} lookup={"series-"+media.tmdbId} season={selected} startEpisode={ep.number} autoStart/>}
          </>:<>
          {keep && selected!==undefined && !media.requested_seasons?.includes(selected) && ep.air_date && ep.air_date<=new Date().toISOString().slice(0,10) &&
            <Button size="sm" variant="secondary" onClick={()=>keep({season:selected,episode:ep.number,title:media.title+" · "+episodeCode({season:selected,episode:ep.number})})}>
              {selected?"Request season and watch":"Request specials and watch"}
            </Button>}
          <Button variant="secondary" size="sm" disabled={!ep.air_date||ep.air_date>new Date().toISOString().slice(0,10)}
            onClick={()=>start(ep.number)}>{!ep.air_date?"Unannounced":ep.air_date>new Date().toISOString().slice(0,10)?ep.air_date:label}</Button>
          </>}
        </div>)}
    </div>}
  </div>;
}

export function StreamRequests({admin,subject}:{admin:boolean;subject:string}){
  const watch=useContext(WatchSession);
  const [items,set]=useState<Ticket[]>([]);
  const [rev,refresh]=useState(0);
  const [error,warn]=useState("");
  useEffect(()=>{
    const controller=new AbortController();
    const load=async()=>{
      try{
        const api=await authenticatedApiClient();
        const {data}=await api.GET("/api/v1/streams",{cache:"no-store",signal:controller.signal});
        if(!data)throw Error();
        if(!controller.signal.aborted)set(data.items);
      }catch{if(!controller.signal.aborted)warn("Cannot check temporary stream requests.");}
    };
    void load();
    const timer=setInterval(()=>{if(!document.hidden)void load();},10000);
    return ()=>{controller.abort();clearInterval(timer);};
  },[rev]);
  async function decide(id:string,status:Schema["Decision"]["status"]){
    warn("");
    try{
      const api=await authenticatedApiClient();
      const {data}=await api.PUT("/api/v1/streams/{id}",{params:{path:{id}},body:{status}});
      if(!data)throw Error();
      refresh(n=>n+1);
    }catch{warn("Could not update the stream request.");}
  }
  if(!error && !items.length)return null;
  return <section className="surface editor" aria-label="Temporary streams">
    <h2>Temporary streams</h2>
    <small>Access expires after 24 hours. Approval does not add a library copy.</small>
    {error&&<p role="alert">{error}</p>}
    {items.map(t=>{
      const title=t.title+(t.episode?" · "+episodeCode(t):"");
      return <div className="watch-buffer" key={t.id}>
        <strong>{title}</strong>
        <small>{t.viewer===subject?"You":t.viewer} · {t.state}</small>
        {t.state==="pending" && admin && <>
          <Button onClick={()=>void decide(t.id,"approved")}>Approve stream</Button>
          <Button variant="secondary" onClick={()=>void decide(t.id,"declined")}>Decline stream</Button>
        </>}
        {t.viewer===subject && <>
          {t.state==="approved" && <Button onClick={()=>watch?.({title,stream:{kind:t.kind,tmdb_id:t.tmdb_id,season:t.season,episode:t.episode},ticket:t.id})}>Stream now</Button>}
          <Button variant="ghost" onClick={()=>void decide(t.id,"cancelled")}>{t.state==="pending"?"Cancel stream":"Remove from list"}</Button>
        </>}
      </div>;
    })}
  </section>;
}
