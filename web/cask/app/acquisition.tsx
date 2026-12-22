"use client";

import { useEffect, useState } from "react";
import { authenticatedApiClient } from "@/lib/api-client";
import { uuidV7 } from "@/lib/uuid";
import type { components } from "@/lib/generated/api";

type S = components["schemas"];
type Connection = S["AcquisitionConnection"];
type Config = S["AcquisitionConnectionConfig"];
type Probe = S["AcquisitionProbe"];
type SearchResult = S["AcquisitionSearchResult"];
type Overview = S["AcquisitionTransferOverview"];
const names: Record<Connection["kind"], string> = {torznab:"Torznab",newznab:"Newznab",qbittorrent:"qBittorrent",transmission:"Transmission",sabnzbd:"SABnzbd"};
const isIndexer = (kind: string) => kind === "torznab" || kind === "newznab";
const size = (bytes?: number) => bytes == null ? "—" : bytes >= 1e9 ? (bytes/1e9).toFixed(2)+" GB" : bytes >= 1e6 ? (bytes/1e6).toFixed(1)+" MB" : (bytes/1e3).toFixed(1)+" KB";
const eta = (seconds?: number) => seconds == null ? "—" : seconds < 60 ? seconds+" s" : seconds < 3600 ? Math.ceil(seconds/60)+" min" : Math.ceil(seconds/3600)+" hr";
const empty: Config = {name:"",kind:"torznab",url:"",is_enabled:true};
function SourceStatus({sources}: {sources:S["AcquisitionSourceStatus"][]}) {
  return <div className="connection-grid acquisition-status">{sources.map(s=><article className="surface" key={s.connection_id}><div className="heading-row"><strong>{s.name}</strong><span className={`pill ${s.status==="connected"?"good":"warn"}`}>{s.status==="connected"?"Connected":"Unavailable"}</span></div><small>{s.message ?? `${s.count} results${s.is_truncated?" · More available":""}`}</small></article>)}</div>;
}
function Editor({existing,onSaved,onCancel}: {existing?:Connection;onSaved:(connection:Connection)=>void;onCancel:()=>void}) {
  const [body,setBody]=useState<Config>(existing?{name:existing.name,kind:existing.kind,url:existing.url,is_enabled:existing.is_enabled,username:existing.username}:empty);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const [id]=useState(()=>existing?.id??uuidV7());
  const credentialsChanged=existing&&(existing.url!==body.url||existing.kind!==body.kind||(existing.username??"")!==(body.username??""));
  async function save() {
    setBusy(true);setError("");
    try {
      const c=await authenticatedApiClient();
      const {data,error}=await c.PUT("/api/v1/acquisition/connections/{id}",{params:{path:{id},header:existing?{"If-Match":`"rev-${existing.revision}"`}:{"If-None-Match":"*"}},body:{...body,secret:body.secret||undefined,clear_secret:body.clear_secret||undefined}});
      if(data)onSaved(data); else setError(error?.detail??"Could not save connection.");
    }catch{setError("Could not reach acquisition.");}finally{setBusy(false);}
  }
  return <section className="surface editor"><h2>{existing?"Edit connection":"Add acquisition connection"}</h2><form onSubmit={e=>{e.preventDefault();void save();}}>
    <div className="form-grid">
      <label>Name<input value={body.name} required maxLength={100} onChange={e=>setBody({...body,name:e.target.value})}/></label>
      <label>Type<select value={body.kind} onChange={e=>setBody({...body,kind:e.target.value as Config["kind"],secret:"",username:"",clear_secret:false})}>{Object.entries(names).map(([k,v])=><option key={k} value={k}>{v}</option>)}</select></label>
      <label className="span-two">Endpoint URL<input type="url" value={body.url} required maxLength={2048} placeholder={isIndexer(body.kind)?"http://indexer:9696/1/api":body.kind==="transmission"?"http://transmission:9091/transmission/rpc":"http://client:8080"} onChange={e=>setBody({...body,url:e.target.value})}/><small>Use the full API endpoint for indexers and Transmission; use the web base URL for qBittorrent and SABnzbd.</small></label>
      {(body.kind==="qbittorrent"||body.kind==="transmission")&&<label>Username<input value={body.username??""} autoComplete="off" onChange={e=>setBody({...body,username:e.target.value})}/></label>}
      <label className="span-two">{body.username?"Password":"API key"}<input type="password" autoComplete="new-password" value={body.secret??""} maxLength={4096} disabled={body.clear_secret} placeholder={existing?.has_secret?"Stored · leave blank to retain":""} onChange={e=>setBody({...body,secret:e.target.value})}/></label>
      {existing&&(existing.has_secret||credentialsChanged)&&<label className="check-label span-two"><input type="checkbox" checked={body.clear_secret??false} onChange={e=>setBody({...body,clear_secret:e.target.checked,secret:""})}/> Explicitly clear saved credential</label>}
      <label className="check-label span-two"><input type="checkbox" checked={body.is_enabled} onChange={e=>setBody({...body,is_enabled:e.target.checked})}/> Include in searches or transfer observation</label>
    </div>
    {credentialsChanged&&<p className="notice">Changing an endpoint or authentication identity requires a replacement credential or explicit clearing.</p>}
    {error&&<p className="notice error" role="alert">{error}</p>}
    <div className="actions"><button disabled={busy}>{busy?"Saving…":"Save connection"}</button><button className="secondary" type="button" disabled={busy} onClick={onCancel}>Cancel</button></div>
  </form></section>;
}
function ConnectionCard({connection,onEdit,onRemove}: {connection:Connection;onEdit:()=>void;onRemove:()=>void}) {
  const [probe,setProbe]=useState<Probe>();const [busy,setBusy]=useState(false);const [error,setError]=useState("");
  async function test() {
    setBusy(true);setError("");setProbe(undefined);
    try {const c=await authenticatedApiClient();const {data,error}=await c.GET("/api/v1/acquisition/connections/{id}/probe",{params:{path:{id:connection.id}},cache:"no-store"});if(data)setProbe(data);else setError(error?.detail??"Could not test connection.");}
    catch{setError("Could not reach acquisition.");}finally{setBusy(false);}
  }
  return <article className="surface acquisition-card"><div className="heading-row"><h3>{connection.name}</h3><span className={`pill ${connection.is_enabled?"good":""}`}>{connection.is_enabled?"Enabled":"Disabled"}</span></div><p className="muted">{names[connection.kind]} · {connection.has_secret?"Credential stored":"No credential"}</p><p className="connection-url">{connection.url}</p>
    {probe&&<><p className={`notice ${probe.reachable?"success":"error"}`} role="status">{probe.message}</p>{probe.capabilities&&<details><summary>Capabilities and categories</summary><p>{[probe.capabilities.search?"Search":"",probe.capabilities.movie_search?"Movies":"",probe.capabilities.tv_search?"TV":""].filter(Boolean).join(" · ") || "No advertised search types"}</p><ul>{probe.capabilities.categories?.map(v=><li key={v.id}>{v.id} · {v.name}</li>)}</ul></details>}{probe.observed_transfers!==undefined&&<p>{probe.observed_transfers} observed transfers</p>}</>}
    {error&&<p role="alert" className="notice error">{error}</p>}
    <div className="actions"><button className="secondary" disabled={busy} onClick={()=>void test()}>{busy?"Testing…":"Test connection"}</button><button className="secondary" onClick={onEdit}>Edit</button><button className="secondary" onClick={onRemove}>Remove</button></div>
  </article>;
}
function ReleaseSearch({connections}:{connections:Connection[]}) {
  const [query,setQuery]=useState("");const [source,setSource]=useState("");const [category,setCategory]=useState("");const [result,setResult]=useState<SearchResult>();const [offset,setOffset]=useState(0);const [busy,setBusy]=useState(false);const [error,setError]=useState("");
  const [submitted,setSubmitted]=useState({query:"",source:"",category:""});
  async function search(next:number, filters={query,source,category}) {
    setBusy(true);setError("");setResult(undefined);setSubmitted(filters);setOffset(next);
    try{const c=await authenticatedApiClient();const {data,error}=await c.GET("/api/v1/acquisition/releases",{params:{query:{query:filters.query,source_id:filters.source||undefined,category:filters.category?Number(filters.category):undefined,limit:25,offset:next}},cache:"no-store"});if(data)setResult(data);else setError(error?.detail??"Could not search sources.");}catch{setError("Could not reach acquisition.");}finally{setBusy(false);}
  }
  const sources=connections.filter(c=>c.is_enabled&&isIndexer(c.kind));
  return <><form className="surface editor" onSubmit={e=>{e.preventDefault();void search(0);}}><div className="form-grid"><label className="span-two">Search releases<input required value={query} maxLength={200} onChange={e=>setQuery(e.target.value)} placeholder="Search configured indexers" /></label><label>Indexer<select value={source} onChange={e=>setSource(e.target.value)}><option value="">All enabled indexers</option>{sources.map(c=><option key={c.id} value={c.id}>{c.name}</option>)}</select></label><label>Category ID (optional)<input type="number" min={1} max={9999999} value={category} onChange={e=>setCategory(e.target.value)}/></label></div><button disabled={busy||!sources.length}>{busy?"Searching…":"Search releases"}</button>{!sources.length&&<p className="notice">Add and enable an indexer first.</p>}</form>
    {error&&<p role="alert" className="notice error">{error}</p>}{result&&<><SourceStatus sources={result.sources??[]}/><section className="surface"><div className="acquisition-summary"><h2>{result.items?.length??0} results</h2><small className="muted">Metadata only · 25 per source</small></div>{result.items?.length?<table><thead><tr><th>Release</th><th>Source</th><th>Size</th><th>Seeders</th><th>Published</th></tr></thead><tbody>{result.items.map(r=><tr key={r.id}><td>{r.title}</td><td data-label="Source">{r.source_name}<br/><small>{r.protocol}</small></td><td data-label="Size">{size(r.size_bytes)}</td><td data-label="Seeders">{r.seeders??"—"}</td><td data-label="Published">{r.published_at?new Date(r.published_at).toLocaleDateString():"—"}</td></tr>)}</tbody></table>:<p className="empty">No matching releases returned.</p>}</section><div className="pagination"><span>Offset {offset} per source</span><div><button className="secondary" disabled={busy||offset===0} onClick={()=>void search(Math.max(0,offset-25),submitted)}>Previous</button><button className="secondary" disabled={busy||offset>=5000||!result.sources?.some(s=>s.is_truncated)} onClick={()=>void search(offset+25,submitted)}>Next</button></div></div></>}
  </>;
}
function Transfers() {
  const [result,setResult]=useState<Overview>();const [busy,setBusy]=useState(false);const [error,setError]=useState("");const [revision,setRevision]=useState(0);
  useEffect(()=>{const controller=new AbortController();setBusy(true);setError("");void(async()=>{try{const c=await authenticatedApiClient();const {data,error}=await c.GET("/api/v1/acquisition/transfers",{cache:"no-store",signal:controller.signal});if(controller.signal.aborted)return;if(data)setResult(data);else setError(error?.detail??"Could not load transfers.");}catch{if(!controller.signal.aborted)setError("Could not reach acquisition.");}finally{if(!controller.signal.aborted)setBusy(false);}})();return()=>controller.abort();},[revision]);
  return <><div className="heading-row"><div><h2>Transfer queue</h2><small className="muted">{result?`Observed ${new Date(result.observed_at).toLocaleTimeString()}`:"Read-only observation"}</small></div><button className="secondary" disabled={busy} onClick={()=>setRevision(v=>v+1)}>{busy?"Refreshing…":"Refresh"}</button></div>{error&&<p role="alert" className="notice error">{error}</p>}{result&&<><SourceStatus sources={result.sources??[]}/><section className="surface">{result.items?.length?<table><thead><tr><th>Transfer</th><th>Status</th><th>Progress</th><th>Speed</th><th>ETA</th></tr></thead><tbody>{result.items.map(r=><tr key={r.id}><td>{r.title}<br/><small className="muted">{r.source_name} · {size(r.size_bytes)}</small></td><td data-label="Status"><span className={`pill ${r.status==="failed"?"warn":r.status==="completed"||r.status==="seeding"?"good":""}`}>{r.status}</span></td><td data-label="Progress">{r.progress==null?"—":<><progress max={1} value={r.progress} aria-label={`Progress for ${r.title}`}/><small>{Math.round(r.progress*100)}%</small></>}</td><td data-label="Speed">{r.download_bytes_per_second==null?"—":size(r.download_bytes_per_second)+"/s"}</td><td data-label="ETA">{eta(r.eta_seconds)}</td></tr>)}</tbody></table>:<p className="empty">{result.sources?.length?"No observed transfers.":"Add and enable a transfer client first."}</p>}</section></>}</>;
}
export default function Acquisition({embedded=false}:{embedded?:boolean}) {
  const [tab,setTab]=useState<"connections"|"search"|"transfers">("connections");const [connections,setConnections]=useState<Connection[]>();const [error,setError]=useState("");const [revision,setRevision]=useState(0);const [editing,setEditing]=useState<Connection|"new">();
  useEffect(()=>{const controller=new AbortController();void(async()=>{try{const c=await authenticatedApiClient();const {data,error}=await c.GET("/api/v1/acquisition/connections",{cache:"no-store",signal:controller.signal});if(controller.signal.aborted)return;if(data)setConnections(data.items??[]);else setError(error?.detail??"Could not load connections.");}catch{if(!controller.signal.aborted)setError("Could not reach acquisition.");}})();return()=>controller.abort();},[revision]);
  async function remove(cn:Connection){if(!window.confirm(`Remove Cask's connection to ${cn.name}? The upstream client and its data will not change.`))return;setError("");try{const c=await authenticatedApiClient();const {error,response}=await c.DELETE("/api/v1/acquisition/connections/{id}",{params:{path:{id:cn.id},header:{"If-Match":`"rev-${cn.revision}"`}}});if(response.ok)setRevision(v=>v+1);else setError(error?.detail??"Could not remove connection.");}catch{setError("Could not reach acquisition.");}}
  const Root=embedded?"section":"main";
  return <Root className={embedded?"setup-module":"library"}><div className="heading-row"><div><h1>Acquisition</h1><p className="muted">Search your sources and observe your existing downloads.</p></div>{tab==="connections"&&<button onClick={()=>setEditing("new")}>Add connection</button>}</div><div className="tabs acquisition-tabs">{(["connections","search","transfers"] as const).map(t=><button key={t} className={tab===t?"selected":""} aria-pressed={tab===t} onClick={()=>{setTab(t);setEditing(undefined);}}>{{connections:"Sources & clients",search:"Release search",transfers:"Transfers"}[t]}</button>)}</div>{error&&<p role="alert" className="notice error">{error} <button className="secondary" onClick={()=>{setError("");setRevision(v=>v+1);}}>Reload</button></p>}{tab==="connections"&&<>{editing&&<Editor key={typeof editing==="string"?editing:editing.id} existing={editing==="new"?undefined:editing} onCancel={()=>setEditing(undefined)} onSaved={()=>{setEditing(undefined);setRevision(v=>v+1);}}/>}{!connections&&!error&&<p role="status">Loading connections…</p>}{connections?.length?<div className="connection-grid">{connections.map(c=><ConnectionCard key={c.id+":"+c.revision} connection={c} onEdit={()=>setEditing(c)} onRemove={()=>void remove(c)}/>)}</div>:connections&&<div className="surface empty">Connect an indexer or transfer client to get started.</div>}</>}{tab==="search"&&<ReleaseSearch connections={connections??[]}/>}{tab==="transfers"&&<Transfers/>}</Root>;
}
