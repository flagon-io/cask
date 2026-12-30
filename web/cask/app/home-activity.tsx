"use client";
import { revealShelfCard } from "./shelf-focus";

import { useEffect, useRef, useState, type ReactNode } from "react";
import { ArrowUpRight, ChevronLeft, ChevronRight, UserRound } from "lucide-react";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { ActivitySkeleton } from "./skeletons";
import { LibraryArt } from "./library-art";
import { plexRequest } from "./plex-button";
import { RequestConversation } from "./request-conversation";

type Item = components["schemas"]["Item"];
type Entry = components["schemas"]["Request"];
export type ActivityProps = {
  viewer: { name: string; subject: string; admin: boolean; catalog: boolean };
  onLibrary: (item?: Item) => void;
};

function Row({ title, all, children }: { title: string; all: () => void; children: ReactNode }) {
  const rail = useRef<HTMLDivElement>(null);
  const [edges,setEdges] = useState({left:false,right:false});
  useEffect(() => {
    const el = rail.current!;
    const update = () => setEdges({left:el.scrollLeft>2,right:el.scrollLeft+el.clientWidth<el.scrollWidth-2});
    const resize = new ResizeObserver(update);
    resize.observe(el);
    el.addEventListener("scroll",update);
    return () => { resize.disconnect(); el.removeEventListener("scroll",update); };
  },[children]);
  function move(sign:number) {
    const el=rail.current!;
    el.scrollBy({left:sign*el.clientWidth*.9,behavior:matchMedia("(prefers-reduced-motion: reduce)").matches?"instant":"smooth"});
  }
  return <section className="shelf activity-row" aria-label={title}>
    <div className="shelf-head">
      <h2>{title}</h2>
      <button className="browse-all" aria-label={"View all "+title} onClick={all}><ArrowUpRight size={17}/></button>
      {(edges.left||edges.right)&&<div className="rail-arrows">
        <button aria-label={"Previous "+title} disabled={!edges.left} onClick={()=>move(-1)}><ChevronLeft size={17}/></button>
        <button aria-label={"Next "+title} disabled={!edges.right} onClick={()=>move(1)}><ChevronRight size={17}/></button>
      </div>}
    </div>
    <div className="activity-track" onFocus={revealShelfCard} ref={rail}>{children}</div>
  </section>;
}

function summary(r:Entry) {
  if(r.status!=="approved") return {label:({pending:"Requested",cancelled:"Cancelled",declined:"Declined"})[r.status]};
  const p=r.episode_progress;
  if(p?.tracked) return {
    label:p.attention?"Needs review":p.available===p.tracked?"Tracked episodes ready":p.available?"Partially available":p.active?"In progress":p.searching?"Searching":p.upcoming?"Scheduled":p.paused?"Paused":"Submitted",
    percent:Math.round(100*p.available/p.tracked),caption:p.available+" of "+p.tracked+" tracked episodes",
  };
  const f=r.fulfillment;
  if(r.media.kind==="movie"&&r.media.availability==="on_server")return {label:"Available"};
  if(!f)return {label:p?.following?"Following":"Approved"};
  if(f.release_hold)return {label:"Awaiting release",caption:f.message};
  const label=f.space_hold?"Low space":({
    available:"Available", imported:"Imported", waiting:"Downloading", queued:"Queued",
    dispatching:"Starting", importing:"Importing", submitted:"Submitted", monitoring:"Searching",
    retrying:"Retrying", reconciling:"Checking", delegated:"Delegated", already_managed:"Managed",
    blocked:"Blocked", needs_review:"Needs review", import_failed:"Import failed", cancelled:"Stopped",
  })[f.status];
  const percent=f.progress===undefined?undefined:Math.round(f.progress*100);
  return {label,percent,caption:percent===undefined?undefined:percent+"% downloaded"};
}

export function HomeActivity({viewer:{subject,admin,catalog,name},onLibrary,onRequests,notice,onTitle,onFind}:ActivityProps & {onRequests:()=>void;notice:string;onTitle?:(media:Entry["media"])=>void;onFind?:(item:Item)=>void}) {
  const [loadingLibrary,loadLibrary]=useState(catalog);
  const [loadingRequests,loadRequests]=useState(true);
  const [items,setItems]=useState<Item[]>([]);
  const [requests,setRequests]=useState<Entry[]>([]);
  const [names,setNames]=useState<Map<string,string>>(new Map());
  const [thread,setThread]=useState<Entry>();
  const [revision,reload]=useState(0);
  useEffect(()=>{
    if(!catalog)return;
    const controller=new AbortController();
    const signal=controller.signal;
    async function load(){

      const api=await authenticatedApiClient();
      const {data}=await api.GET("/api/v1/catalog/inventory",{params:{query:{sort:"added",group_titles:true,limit:16}},cache:"no-store",signal});
      if(!signal.aborted)setItems(data?.items??[]);
    }
    const refresh=()=>void load().catch(()=>{ /* Optional inventory can be offline. */ })
      .finally(()=>{if(!signal.aborted)loadLibrary(false);});
    refresh();
    const timer=setInterval(()=>{if(!document.hidden)refresh();},120000);
    return ()=>{controller.abort();clearInterval(timer);};
  },[catalog,revision]);
  useEffect(()=>{
    const controller=new AbortController();
    const signal=controller.signal;
    let timer:ReturnType<typeof setTimeout>;
    async function refresh(){
      try {
        if(document.hidden)return;
        const api=await authenticatedApiClient();
        const {data,response}=await api.GET("/api/v1/requests",{params:{query:{limit:12}},signal,cache:"no-store"});
        if(signal.aborted)return;
        if(data)setRequests(data.items??[]);
        else if(response.status===403||response.status===401)setRequests([]);
      } catch { /* Keep the last successful page during transient failures. */ }
      finally {
        if(!signal.aborted){
          loadRequests(false);
          timer=setTimeout(refresh,30000);
        }
      }
    }
    void refresh();
    return ()=>{controller.abort();clearTimeout(timer);};
  },[notice,revision]);
  const ids=JSON.stringify([...new Set(requests.map(r=>r.requestedBy).filter(id=>id!==subject))]);
  useEffect(()=>{
    if(!admin||ids==="[]")return;
    const controller=new AbortController();
    void plexRequest({action:"requesterNames",ids:JSON.parse(ids)},controller.signal)
      .then((people:{id:string;name:string}[])=>{
        if(!controller.signal.aborted)setNames(new Map(people.map(p=>[p.id,p.name])));
      }).catch(()=>{ /* Keep a generic label when the directory is unavailable. */ });
    return ()=>controller.abort();
  },[ids,admin]);
  return <>
    {loadingLibrary?<ActivitySkeleton added/>:items.length>0&&<Row title="Recently Added" all={()=>onLibrary()}>
      {items.map(item=><div className="added-tile" key={item.id}><button className="added-main" onClick={()=>onLibrary(item)} aria-label={"Open in library: "+item.title}>
        <span className="art-frame"><LibraryArt item={item}/><span className="added-kind">{item.kind}</span></span>
        <strong>{item.title}</strong>
      </button>
        {onTitle&&item.tmdbId?<button className="added-details" aria-label={"Title details for "+item.title} onClick={()=>onTitle({title:item.title,tmdbId:item.tmdbId!,kind:item.kind})}>View details</button>:
          onFind&&<button className="added-details" onClick={()=>onFind(item)}>Find in Discover</button>}
      </div>)}
    </Row>}
    {loadingRequests?<ActivitySkeleton/>:requests.length>0&&<Row title="Recent Requests" all={onRequests}>
      {requests.map(r=>{
        const {label,percent,caption}=summary(r);
        const {media:m}=r;
        const displayName=r.requestedBy===subject?name:names.get(r.requestedBy);
        const who=displayName&&!displayName.includes("@")?displayName:r.requestedBy===subject?"You":"Household member";
        return <button className="recent-card" key={r.id} onClick={()=>setThread(r)}>
          {m.backdropUrl&&<img className="recent-scene" onError={e=>{e.currentTarget.hidden=true;}} src={m.backdropUrl} loading="lazy" referrerPolicy="no-referrer" alt=""/>}
          <span className="recent-text">
            <small>{[m.year,r.season===0?"Specials":r.season?"Season "+r.season:m.kind==="movie"?"Movie":"Series"].filter(Boolean).join(" · ")}</small>
            <strong>{m.title}</strong>
            <small className="recent-who"><UserRound size={13}/>{who}</small>
            <span className="recent-state" data-state={label}>{label}</span>
            {percent!==undefined&&<progress value={percent} max={100} aria-label={caption}/>}
            {caption&&<small>{caption}</small>}
          </span>
          {m.posterUrl&&<img className="recent-poster" onError={e=>{e.currentTarget.hidden=true;}} src={m.posterUrl} loading="lazy" referrerPolicy="no-referrer" alt=""/>}
        </button>;
      })}
    </Row>}
    {thread&&<RequestConversation item={thread} onTitle={onTitle?()=>{setThread(undefined);onTitle(thread.media)}:undefined} close={()=>{setThread(undefined);reload(n=>n+1);}}/>}
  </>;
}
