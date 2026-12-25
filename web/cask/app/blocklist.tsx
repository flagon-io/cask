"use client";

import { useEffect, useState } from "react";
import { Ban, Search, Undo2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { SkippedReleases } from "./skipped-releases";
import { Poster } from "./explore";

type Media = components["schemas"]["Media"];
type List = components["schemas"]["RequestBlocklist"];
const path = "/api/v1/requests/blocklist";
const key = (m: Media) => m.kind + ":" + m.tmdbId;

export function BlockAction({media,list,onChange}:{
  media:Media;
  list?:List;
  onChange:(updated:List)=>void;
}) {
  const [editing,setEditing]=useState(false);
  const [busy,setBusy]=useState(false);
  const [reason,setReason]=useState("");
  const [error,setError]=useState("");
  const blocked=!!media.request_blocked;
  async function save(){
    setBusy(true);
    setError("");
    try{
      const api=await authenticatedApiClient();
      const snapshot=list??(await api.GET(path,{cache:"no-store"})).data;
      if(!snapshot)throw Error();
      const {data,error}=await api.PUT(path,{body:{
        action:blocked?"unblock":"block",kind:media.kind,tmdb_id:media.tmdbId,
        reason:reason.trim()||undefined,revision:snapshot.revision,
      }});
      if(!data){setError(error?.detail??"Unable to update the blocklist.");return;}
      setEditing(false);
      setReason("");
      onChange(data);
    }catch{setError("Unable to confirm this change. Refresh the blocklist.");}
    finally{setBusy(false);}
  }
  if(!editing)return <Button variant="secondary" onClick={()=>setEditing(true)}>
    {blocked?<Undo2 size={15}/>:<Ban size={15}/>}{blocked?"Unblock":"Block requests"}
  </Button>;
  return <div className="block-confirm">
    <small>{blocked?"Allow household requests for this title again?":"Stops new requests and pending approvals for this title"+(media.kind==="series"?" and all its seasons":"")+". Existing downloads continue."}</small>
    {!blocked&&<Input aria-label="Admin note" placeholder="Admin note (optional)" maxLength={240} value={reason} onChange={e=>setReason(e.target.value)}/>}
    {error&&<p role="alert" className="notice error">{error}</p>}
    <div className="actions">
      <Button disabled={busy} onClick={()=>void save()}>{blocked?"Confirm unblock":"Confirm block"}</Button>
      <Button disabled={busy} variant="secondary" onClick={()=>{setEditing(false);setReason("");setError("");}}>Cancel</Button>
    </div>
  </div>;
}

export function Blocklist(){
  const [releases,setReleases]=useState(false);
  const [list,setList]=useState<List>();
  const [query,setQuery]=useState("");
  const [search,setSearch]=useState("");
  const [results,setResults]=useState<Media[]>([]);
  const [error,setError]=useState("");
  const [loading,setLoading]=useState(false);
  const [refresh,reload]=useState(0);
  useEffect(()=>{
    let active=true;
    setError("");
    void authenticatedApiClient().then(api=>api.GET(path,{cache:"no-store"})).then(({data})=>{
      if(!data)throw Error();
      if(active)setList(data);
    }).catch(()=>{if(active)setError("Could not load the blocklist. Try refreshing.");});
    return ()=>{active=false;};
  },[refresh]);
  async function find(){
    setLoading(true);setError("");setResults([]);
    try{
      const api=await authenticatedApiClient();
      const {data,error}=await api.GET("/api/v1/discovery/search",{params:{query:{kind:"all",query:search.trim(),page:1,release:"all"}}});
      if(!data){setError(error?.detail??"Unable to search TMDB.");return;}
      setResults(data.items??[]);
      if(!data.items?.length)setError("No matches. Try a different title.");
    }catch{setError("Could not reach discovery.");}
    finally{setLoading(false);}
  }
  const items=list?.items??[];
  const shown=items.filter(b=>[b.media.title,b.media.year,b.media.kind,b.reason].join(" ").toLowerCase().includes(query.toLowerCase().trim()));
  const hits=results.filter(m=>!items.some(b=>key(b.media)===key(m)));
  function row(m:Media,blocked:boolean,note?:string,date?:string){
    return <article className="request-row" key={key(m)}>
      <div className="request-info"><Poster media={m}/><div><h3>{m.title}</h3>
        <small>{m.kind==="movie"?"Movie":"Series"}{m.year&&" · "+m.year}{date&&" · Blocked "+new Date(date).toLocaleDateString()}</small>
        {note&&<p className="block-note">{note}</p>}
      </div></div>
      <BlockAction media={{...m,request_blocked:blocked}} list={list} onChange={updated=>{setList(updated);setError("");if(!blocked){setResults([]);setSearch("");setQuery("");}}}/>
    </article>;
  }
  return <main className="library preferences">
    <div className="heading-row"><div><h1>Blocklist</h1><p className="muted">Review household request restrictions and releases skipped by individual monitors.</p></div>
      {!releases&&<Button variant="secondary" onClick={()=>reload(n=>n+1)}>Refresh</Button>}
    </div>
    <div className="block-find" role="group" aria-label="Blocklist type">
      <Button variant={releases?"secondary":"default"} aria-pressed={!releases} onClick={()=>setReleases(false)}>Titles</Button>
      <Button variant={releases?"default":"secondary"} aria-pressed={releases} onClick={()=>setReleases(true)}>Skipped releases</Button>
    </div>
    {releases?<SkippedReleases/>:<>
    <form className="block-find" onSubmit={e=>{e.preventDefault();void find();}}>
      <Input aria-label="Find a title to block" placeholder="Find a movie or series to block" value={search} onChange={e=>{setSearch(e.target.value);setResults([]);}} disabled={loading}/>
      <Button disabled={!search.trim()||!list||loading}><Search size={16}/>{loading?"Searching…":"Search"}</Button>
    </form>
    {error&&<p role="alert" className="notice error">{error}</p>}
    {!!results.length&&<section className="surface table-section">
      <div className="section-title"><h2>Search results</h2><Button variant="secondary" onClick={()=>setResults([])}>Close</Button></div>
      {!hits.length?<p>All matches are already blocked.</p>:hits.map(m=>row(m,false))}
    </section>}
    {list&&<section className="surface table-section">
      <div className="table-toolbar"><h2>Blocked titles · {items.length}</h2>
        {!!items.length&&<Input aria-label="Filter blocked titles" placeholder="Filter titles or notes" value={query} onChange={e=>setQuery(e.target.value)}/>}
      </div>
      {shown.length?shown.map(b=>row(b.media,true,b.reason,b.created_at)):<div className="empty"><strong>{items.length?"No matching titles":"No titles blocked"}</strong><p className="muted">{items.length?"Try another filter.":"Search above or block requests from a title in Discover."}</p></div>}
    </section>}
    </>}
  </main>;
}
