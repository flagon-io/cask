"use client";

import { useEffect, useState, type ReactNode } from "react";
import { ArrowUpRight, Play } from "lucide-react";
import { Button } from "@/components/ui/button";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { editionLabels } from "./movie-editions";

type Item = components["schemas"]["Item"];
type Preferences = components["schemas"]["PlayerPreferences"];
type FilePlayers = components["schemas"]["FilePlayers"];

export function Players({
  links,
  choose,
}: {
  links: Item["players"];
  choose?: () => void;
}) {
  if (!links?.length) return null;
  if (choose && links.length > 1)
    return (
      <Button className="player-choice" onClick={choose}>
        <Play size={13} fill="currentColor" />
        Choose player
      </Button>
    );
  const names = { plex: "Plex", emby: "Emby", jellyfin: "Jellyfin" };
  return (
    <div className={choose ? "player-list compact" : "player-list"}>
      {links.map((link) => {
        const label = names[link.kind];
        const cuts = editionLabels(link.movie_editions);
        const multiple = links.some(
          (other) =>
            other.kind === link.kind && other.source_id !== link.source_id,
        );
        if (!/^https?:\/\//i.test(link.url)) return null;
        return (
          <a
            key={link.source_id + ":" + link.url}
            href={link.url}
            target="_blank"
            rel="noopener noreferrer"
            title={link.name}
          >
            <Play size={13} fill="currentColor" aria-hidden />
            <span>
              Watch on {label}
              {multiple && ` · ${link.name}`}
              {cuts && ` · ${cuts}`}
            </span>
            <ArrowUpRight size={15} aria-hidden />
          </a>
        );
      })}
    </div>
  );
}

const names = {cask:"Cask",plex:"Plex",jellyfin:"Jellyfin",emby:"Emby"};
type Kind = keyof typeof names;

export function PlayerChoices({file,local,children}:{
  file:string;
  local:boolean;
  children:ReactNode;
}){
  const [info,setInfo]=useState<FilePlayers>();
  const [problem,fail]=useState(false);
  const [pref,setPref]=useState<Preferences>();
  const [draft,edit]=useState<Preferences>();
  const [saving,busy]=useState(false);
  const [error,warn]=useState("");
  const [attempt,retry]=useState(0);
  useEffect(()=>{
    const controller=new AbortController();
    const signal=controller.signal;
    let timer:ReturnType<typeof setTimeout>;
    let retryAfterOutage=false;
    async function load(){
      if(signal.aborted)return;
      try{
        const api=await authenticatedApiClient();
        const {data}=await api.GET("/api/v1/playback/files/{id}/players",{
          params:{path:{id:file}},cache:"no-store",signal:AbortSignal.any([signal,AbortSignal.timeout(8000)])
        });
        if(signal.aborted)return;
        if(!data)throw Error();
        setInfo(data);
        fail(false);
        if(data.unavailable.length)retryAfterOutage=true;
        if(!data.players.length&&!retryAfterOutage)return;
      }catch{
        if(signal.aborted)return;
        setInfo(undefined);
        fail(true);
      }
      timer=setTimeout(load,60000);
    }
    void load();
    return ()=>{controller.abort();clearTimeout(timer);};
  },[file,attempt]);
  const visible=!!(info?.players.length||info?.unavailable.length);
  useEffect(()=>{
    if(!visible)return;
    const controller=new AbortController();
    void (async()=>{
      try{
        const api=await authenticatedApiClient();
        const {data}=await api.GET("/api/v1/playback/player-preferences",{cache:"no-store",signal:controller.signal});
        if(!data)throw Error();
        if(!controller.signal.aborted){setPref(data);edit(data);}
      }catch{if(!controller.signal.aborted)warn("Could not load your player preferences.");}
    })();
    return ()=>controller.abort();
  },[visible,attempt]);
  async function save(){
    if(!draft||saving)return;
    busy(true);warn("");
    try{
      const api=await authenticatedApiClient();
      const {data}=await api.PUT("/api/v1/playback/player-preferences",{body:draft});
      if(!data)throw Error();
      setPref(data);edit(data);
    }catch{warn("Could not save your player preferences.");}
    finally{busy(false);}
  }
  const links=info?.players??[];
  const order:Kind[]=pref?[pref.preferred,pref.fallback]:["cask","plex"];
  const pick=order.find(k=>k==="cask"?local:links.some(l=>l.kind===k));
  const first=pick&&pick!=="cask"?links.filter(l=>l.kind===pick):[];
  return <>
    {problem&&<small role="status">Could not check other players. <button type="button" onClick={()=>retry(n=>n+1)}>Retry</button></small>}
    {info?.unavailable.map((name,i)=><small key={i} role="status">Plex unavailable · {name}</small>)}
    {visible&&pref&&pick&&<small>{pick===pref.preferred?"Preferred player":"Fallback player"} · {names[pick]}</small>}
    <Players links={first}/>
    {children}
    <Players links={links.filter(l=>l.kind!==pick)}/>
    {visible&&draft&&<details className="stage-wanted">
      <summary>Player preferences</summary>
      <small>Your first available choice appears first. Watch progress stays in each player.</small>
      {(["preferred","fallback"] as const).map(field=>{
        const other=field==="preferred"?"fallback":"preferred";
        const label=field==="preferred"?"Preferred player":"Fallback player";
        return <div key={field}>{label}
          <SelectField aria-label={label} value={draft[field]} disabled={saving}
            onValueChange={value=>edit({...draft,[field]:value,[other]:draft[other]===value?draft[field]:draft[other]})}>
            {Object.entries(names).map(([kind,name])=><SelectItem key={kind} value={kind}>{name}</SelectItem>)}
          </SelectField>
        </div>;
      })}
      <Button disabled={saving||draft===pref} onClick={()=>void save()}>Save player preferences</Button>
    </details>}
    {error&&<small role="alert">{error}</small>}
  </>;
}
