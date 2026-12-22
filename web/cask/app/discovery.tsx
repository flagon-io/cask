"use client";

import { useEffect, useRef, useState } from "react";
import { authenticatedApiClient } from "@/lib/api-client";
import type { RequestMode } from "./permissions";
import { TMDBHelp } from "./setup";
import type { components } from "@/lib/generated/api";

type Media = components["schemas"]["Media"];
type Result = components["schemas"]["SearchResult"];
type RequestList = components["schemas"]["RequestList"];
type Request = components["schemas"]["Request"];
type Kind = Media["kind"];
type WatchProvider = components["schemas"]["WatchProvider"];
type Decision = components["schemas"]["Decision"]["status"];

function Credits() {
  const [failed,setFailed]=useState(false);
  return <footer className="credits" aria-label="Credits">
    <a href="https://www.themoviedb.org" target="_blank" rel="noreferrer">
      {failed ? "TMDB" : <img src="https://www.themoviedb.org/assets/2/v4/logos/v2/blue_square_2-d537fb228cf3ded904ef09b136fe3fec72548ebc1fea3fbbd1ad9e36364db38b.svg" alt="TMDB" width="55" height="40" referrerPolicy="no-referrer" onError={()=>setFailed(true)} />}
    </a>
    <small>This product uses the TMDB API but is not endorsed or certified by TMDB.</small>
  </footer>;
}

function Poster({ media }: { media: Media }) {
  const [failed, setFailed] = useState(false);
  return <div className="poster">
    <span aria-hidden="true">{media.kind === "movie" ? "MOVIE" : "SERIES"}</span>
    {media.posterUrl && !failed && <img src={media.posterUrl} alt="" loading="lazy" referrerPolicy="no-referrer" onError={() => setFailed(true)} />}
  </div>;
}

function Availability({media}: {media:Media}) {
  if(!media.availability)return null;
  return <span className={`pill ${media.availability==="on_server"?"good":media.availability==="unknown"?"warn":""}`}>{{on_server:"On media server",managed:"Managed by existing stack",no_match:"No matching record",unknown:"Availability unknown"}[media.availability]}</span>;
}
const mediaKey=(media:Media)=>`${media.kind}:${media.tmdbId}`;
export default function Discovery({ admin, onRequests }: { admin: boolean; onRequests: () => void }) {
  const [configured, setConfigured] = useState<boolean>();
  const [managed,setManaged]=useState(false);
  const [settingsError, setSettingsError] = useState("");
  const [editing, setEditing] = useState(false);
  const [token, setToken] = useState("");
  const [saving, setSaving] = useState(false);
  const [kind, setKind] = useState<Kind>("movie");
  const [draft, setDraft] = useState("");
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(1);
  const [region,setRegion]=useState("US");
  const [regionDraft,setRegionDraft]=useState("US");
  const [provider,setProvider]=useState(0);
  const [providers,setProviders]=useState<WatchProvider[]>([]);
  const [providerError,setProviderError]=useState("");
  const [result, setResult] = useState<Result>();
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [pending, setPending] = useState<number>();
  const [requested, setRequested] = useState<Record<string,string>>({});
  const [policy,setPolicy]=useState<RequestMode>();
  const [selected,setSelected]=useState<Media>();
  const [detail,setDetail]=useState<Media>();
  const [detailError,setDetailError]=useState("");
  const [detailLoading,setDetailLoading]=useState(false);
  const dialog=useRef<HTMLDialogElement>(null);
  useEffect(()=>{
    if(!selected)return;
    const node=dialog.current;
    if(node&&!node.open)node.showModal();
    const controller=new AbortController();
    setDetail(selected);setDetailLoading(true);setDetailError("");
    void (async()=>{
      try {
        const c=await authenticatedApiClient();
        const {data,error}=await c.GET("/api/v1/discovery/media/{kind}/{id}",{params:{path:{kind:selected.kind,id:selected.tmdbId}},signal:controller.signal,cache:"no-store"});
        if(controller.signal.aborted)return;
        if(data)setDetail(data);else setDetailError(error?.detail??"Could not load title details.");
      } catch {if(!controller.signal.aborted)setDetailError("Could not load title details.");}
      finally {if(!controller.signal.aborted)setDetailLoading(false);}
    })();
    return ()=>{controller.abort();if(node?.open)node.close();};
  },[selected]);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    let active = true;
    authenticatedApiClient().then(c => c.GET("/api/v1/discovery/settings",{cache:"no-store"}))
      .then(({data}) => { if(active) {if(data) {setConfigured(data.configured);setManaged(data.managed_by_environment===true);setPolicy(data.requestPolicy);} else setSettingsError("Could not load metadata settings.");} })
      .catch(()=>{if(active)setSettingsError("Could not reach discovery.");});
    return ()=>{active=false;};
  },[]);
  useEffect(()=>{
    if(!configured)return;
    const controller=new AbortController();setProviders([]);setProviderError("");
    void(async()=>{try{const c=await authenticatedApiClient();const {data,error}=await c.GET("/api/v1/discovery/watch-providers",{params:{query:{kind,region}},cache:"no-store",signal:controller.signal});if(controller.signal.aborted)return;if(data)setProviders(data.items??[]);else setProviderError(error?.detail??"Could not load streaming providers.");}catch{if(!controller.signal.aborted)setProviderError("Could not load streaming providers.");}})();
    return()=>controller.abort();
  },[configured,kind,region]);
  useEffect(()=>{
    if(!configured)return;
    const controller=new AbortController();
    setLoading(true);setError("");setResult(undefined);
    void (async()=>{
      try {
        const c=await authenticatedApiClient();
        const {data,error}=await c.GET("/api/v1/discovery/search",{params:{query:{kind,query,page,region:provider?region:undefined,provider_id:provider||undefined}},cache:"no-store",signal:controller.signal});
        if(controller.signal.aborted)return;
        if(data)setResult(data);else setError(error?.detail ?? "Could not load titles.");
      } catch {if(!controller.signal.aborted)setError("Could not reach the metadata provider.");}
      finally {if(!controller.signal.aborted)setLoading(false);}
    })();
    return ()=>controller.abort();
  },[configured,kind,query,page,revision,provider,region]);

  async function save(value:string) {
    setSaving(true);setSettingsError("");
    try {
      const c=await authenticatedApiClient();
      const {data,error}=await c.PUT("/api/v1/discovery/settings",{body:{token:value}});
      if(!data){setSettingsError(error?.detail??"Could not save metadata settings.");return;}
      setConfigured(data.configured);setManaged(data.managed_by_environment===true);setPolicy(data.requestPolicy);setEditing(false);setToken("");setRevision(v=>v+1);
    } catch {setSettingsError("Could not reach discovery.");}
    finally {setSaving(false);}
  }
  async function request(media:Media) {
    if(!policy||policy==="disabled"||pending!==undefined)return;
    setPending(media.tmdbId);setNotice("");setDetailError("");
    try {
      const c=await authenticatedApiClient();
      const {data,error,response}=await c.POST("/api/v1/requests",{body:{kind:media.kind,tmdbId:media.tmdbId}});
      if(data){
        setRequested(prev=>({...prev,[mediaKey(media)]:data.status}));
        setNotice(data.status==="approved"?`${media.title} was automatically approved.`:`Requested ${media.title}.`);
        setSelected(undefined);
      } else setDetailError(error?.detail??(response.status===409?"This title is already requested or available.":"Could not create request."));
    } catch {setDetailError("Could not reach the request service.");}
    finally {setPending(undefined);}
  }

  return <main className="library">
    <div className="heading-row"><div><h1>Discover</h1><p className="muted">Find movies and series, then request them for your library.</p></div>{admin && configured && !managed && <button className="secondary" onClick={()=>setEditing(v=>!v)}>{editing?"Close settings":"Metadata settings"}</button>}</div>
    {settingsError && <p className="notice error" role="alert">{settingsError}</p>}
    {configured===undefined && !settingsError && <p role="status">Checking metadata provider…</p>}
    {(configured===false || editing) && <section className="surface editor">
      <h2>TMDB metadata provider</h2>
      {admin ? <form onSubmit={e=>{e.preventDefault();void save(token);}}>
        <p className="muted">Get your API Read Access Token from <a href="https://www.themoviedb.org/settings/api" target="_blank" rel="noreferrer">TMDB API settings</a>. Cask verifies the token before storing it. It is never returned to your browser.</p>
        <label>TMDB read access token<input type="password" value={token} onChange={e=>setToken(e.target.value)} autoComplete="off" maxLength={4096} required /></label>
        <div className="actions"><button disabled={saving}>{saving?"Checking…":"Test and save"}</button>{configured && <button type="button" className="secondary" disabled={saving} onClick={()=>{if(window.confirm("Disconnect TMDB? Existing requests will be retained."))void save("");}}>Disconnect TMDB</button>}</div>
      </form> : <p className="muted">Ask your Cask administrator to configure TMDB.</p>}
    </section>}
    {managed&&<p className="notice">TMDB credentials are managed by your deployment.</p>}
    {configured && <>
      <div className="surface discovery-toolbar">
        <div className="tabs" aria-label="Media type">{(["movie","series"] as const).map(k=><button key={k} className={kind===k?"selected":""} aria-pressed={kind===k} disabled={pending!==undefined} onClick={()=>{setKind(k);setProvider(0);setPage(1);setNotice("");}}>{k==="movie"?"Movies":"Series"}</button>)}</div>
        <form className="search" onSubmit={e=>{e.preventDefault();setQuery(draft.trim());setProvider(0);setPage(1);setRevision(v=>v+1);setNotice("");}}>
          <input aria-label="Find movies and series" placeholder="Find a title" value={draft} onChange={e=>setDraft(e.target.value)} maxLength={200}/><button className="secondary">Search</button>
          {query && <button type="button" className="secondary" onClick={()=>{setDraft("");setQuery("");setPage(1);}}>Clear</button>}
        </form>
      </div>
      <div className="surface streaming-filters">
        <form onSubmit={e=>{e.preventDefault();setProvider(0);setPage(1);setRegion(regionDraft.toUpperCase());}}>
          <label>Streaming region<input aria-label="Streaming region" value={regionDraft} maxLength={2} pattern="[A-Za-z]{2}" required onChange={e=>setRegionDraft(e.target.value.toUpperCase())} /></label>
          <button className="secondary">Apply region</button>
        </form>
        <label>Streaming service<select value={provider} onChange={e=>{setProvider(Number(e.target.value));setQuery("");setDraft("");setPage(1);}}><option value={0}>All services</option>{providers.map(p=><option key={p.id} value={p.id}>{p.name}</option>)}</select></label>
        <small className="muted">Subscription catalog for {region}. Availability supplied by <a href="https://www.justwatch.com" target="_blank" rel="noreferrer">JustWatch</a> via TMDB.</small>
        {providerError&&<p className="notice error" role="status">{providerError}</p>}
      </div>
      {policy==="disabled"&&<p className="notice">Your account can browse titles but cannot submit requests.</p>}
      <div className="section-title discovery-title"><h2>{query?`Results for “${query}”`:provider?`Popular on ${providers.find(p=>p.id===provider)?.name??"selected service"}`:`Popular ${kind==="movie"?"movies":"series"}`}</h2><button className="secondary" onClick={onRequests}>View requests</button></div>
      {notice && <p role="status" className="notice">{notice}</p>}
      {error && <section className="surface access" role="alert"><p>{error}</p><button onClick={()=>setRevision(v=>v+1)}>Try again</button></section>}
      {loading && <p role="status">Loading titles…</p>}
      {result && !result.items?.length && <div className="surface empty">No titles found.</div>}
      {result && <><div className="media-grid">{(result.items ?? []).map(media=><article className="surface media-card" key={`${media.kind}:${media.tmdbId}`}>
        <button className="poster-button" aria-label={`Details for ${media.title}`} onClick={()=>setSelected(media)}><Poster media={media}/></button><div className="media-body"><h3>{media.title}</h3><small>{media.year ?? "Release date unknown"}</small><Availability media={media}/>
          {media.overview && <p className="synopsis" title={media.overview}>{media.overview}</p>}
          <button className="secondary" onClick={()=>setSelected(media)}>{(requested[mediaKey(media)]??media.requestStatus)==="approved"?"Approved":(requested[mediaKey(media)]??media.requestStatus)==="pending"?"Requested":media.kind==="movie"&&media.availability==="on_server"?"Available":policy==="disabled"?"Details":"Request"}</button>
        </div></article>)}</div>
        <div className="pagination"><span className="muted">Page {result.page} of {Math.max(result.totalPages,1)}</span><div><button className="secondary" disabled={page===1||pending!==undefined} onClick={()=>setPage(v=>v-1)}>Previous</button><button className="secondary" disabled={page>=result.totalPages||pending!==undefined} onClick={()=>setPage(v=>v+1)}>Next</button></div></div>
      </>}
    </>}
    {selected&&<dialog ref={dialog} className="title-dialog" aria-labelledby="detail-title" onCancel={e=>{e.preventDefault();if(pending===undefined)setSelected(undefined);}}>
      <div className="dialog-top"><small>{selected.kind==="movie"?"Movie":"Series"}</small><button className="secondary" disabled={pending!==undefined} onClick={()=>setSelected(undefined)} aria-label="Close details">Close</button></div>
      <div className="detail-grid"><Poster media={detail??selected}/><div className="detail-info">
        <h2 id="detail-title">{selected.title}</h2>
        <p className="muted">{[detail?.year??selected.year,detail?.runtimeMinutes?`${detail.runtimeMinutes} min`:undefined,detail?.seasonCount?`${detail.seasonCount} seasons`:undefined,detail?.rating?`TMDB ${detail.rating.toFixed(1)}/10`:undefined].filter(Boolean).join(" · ")}</p>
        <Availability media={detail??selected}/>
        {detail?.genres?.length?<p className="muted">{detail.genres.join(" · ")}</p>:null}
        {detailLoading&&<p role="status" className="muted">Loading title details…</p>}
        <p>{detail?.overview??selected.overview??"No synopsis available."}</p>
        {detailError&&<p role="alert" className="notice error">{detailError}</p>}
        {selected.kind==="series"&&<p className="muted">Requests are for the series as a whole. A server match does not confirm that every season is available.</p>}
        <p className="muted">{policy==="auto_approve"?"Your requests are automatically approved.":policy==="approval_required"?"An administrator will review your request.":"Requests are not enabled for this account."}</p>
        <button disabled={detailLoading||pending!==undefined||!policy||policy==="disabled"||!!(requested[mediaKey(selected)]??detail?.requestStatus??selected.requestStatus)||(selected.kind==="movie"&&(detail??selected).availability==="on_server")} onClick={()=>void request(detail??selected)}>{pending!==undefined?"Requesting…":(requested[mediaKey(selected)]??detail?.requestStatus??selected.requestStatus)==="approved"?"Approved":(requested[mediaKey(selected)]??detail?.requestStatus??selected.requestStatus)==="pending"?"Requested":selected.kind==="movie"&&(detail??selected).availability==="on_server"?"Already available":selected.kind==="movie"?"Request movie":"Request series"}</button>
      </div></div>
    </dialog>}
    <Credits/>
  </main>;
}

export function Requests({ admin,subject,onManagePermissions }: { admin:boolean;subject:string;onManagePermissions:(id:string)=>void }) {
  const [list,setList]=useState<RequestList>();
  const [offset,setOffset]=useState(0);
  const [status,setStatus]=useState<Request["status"]|"">("");
  const [revision,setRevision]=useState(0);
  const [loading,setLoading]=useState(true);
  const [error,setError]=useState("");
  const [pending,setPending]=useState<string>();
  useEffect(()=>{
    const controller=new AbortController();
    setLoading(true);setError("");
    void (async()=>{
      try {
        const c=await authenticatedApiClient();
        const {data,error}=await c.GET("/api/v1/requests",{params:{query:{offset,limit:25,status:status||undefined}},cache:"no-store",signal:controller.signal});
        if(controller.signal.aborted)return;
        if(data)setList(data);else setError(error?.detail??"Could not load requests.");
      } catch {if(!controller.signal.aborted)setError("Could not reach the request service.");}
      finally{if(!controller.signal.aborted)setLoading(false);}
    })();
    return()=>controller.abort();
  },[offset,revision,status]);
  const hasActive = list?.items?.some(item=>item.fulfillment && ["queued","dispatching","retrying","reconciling"].includes(item.fulfillment.status)) ?? false;
  useEffect(()=>{
    if(!hasActive)return;
    const timer=window.setInterval(()=>setRevision(v=>v+1),3000);
    return ()=>window.clearInterval(timer);
  },[hasActive]);
  async function queue(item:Request){
    if(!window.confirm(item.fulfillment?.status==="needs_review"?"Check the manager for the previous operation without adding a title?":"Queue this approved request through the configured manager route?"))return;
    setPending(item.id);setError("");
    try{
      const c=await authenticatedApiClient();
      const {data,error}=await c.PUT("/api/v1/requests/{id}/fulfillment",{params:{path:{id:item.id},header:{"If-Match":`"rev-${item.fulfillment?.revision??0}"`}}});
      if(data)setRevision(v=>v+1);else setError(error?.detail??"Could not queue fulfillment.");
    }catch{setError("Could not reach fulfillment.");}
    finally{setPending(undefined);}
  }
  async function decide(item:Request,status:Decision){
    setPending(item.id);setError("");
    try {
      const c=await authenticatedApiClient();
      const {data,error}=await c.PATCH("/api/v1/requests/{id}",{params:{path:{id:item.id}},body:{status}});
      if(data)setRevision(v=>v+1);else setError(error?.detail??"Could not update request.");
    } catch {setError("Could not reach the request service.");}
    finally {setPending(undefined);}
  }
  return <main className="library">
    <div className="heading-row"><div><h1>Requests</h1><p className="muted">{admin?"Review requests for your library.":"Track your media requests."} Approved titles are delegated when an administrator has enabled an automation route.</p></div><button className="secondary" disabled={loading} onClick={()=>setRevision(v=>v+1)}>Refresh</button></div>
    <details className="account-id"><summary>Your account ID</summary><code>{subject}</code></details>
    {error && <p role="alert" className="notice error">{error}</p>}
    {loading && !list && <p role="status">Loading requests…</p>}
    {list && <section className="surface table-section"><div className="table-toolbar"><h2>{admin?"All requests":"Your requests"}</h2><label className="status-filter">Status<select value={status} onChange={e=>{setStatus(e.target.value as Request["status"]|"");setOffset(0);}}><option value="">All</option><option value="pending">Pending review</option><option value="approved">Approved</option><option value="declined">Declined</option><option value="cancelled">Cancelled</option></select></label></div>
      {list.items?.length?<div className="request-list">{(list.items ?? []).map(item=><article key={item.id} className="request-row">
        <div className="request-info"><Poster media={item.media}/><div><h3>{item.media.title}</h3><small>{item.media.kind==="movie"?"Movie":"Series"} · {item.media.year ?? "Unknown year"} · {new Date(item.createdAt).toLocaleDateString()}</small>{admin&&<small className="requester">Requested by {item.requestedBy}</small>}<Availability media={item.media}/>{item.approvalMode==="automatic"&&<small className="requester">Automatically approved</small>}
          {item.fulfillment&&<div className="fulfillment-state"><span className={`pill ${["delegated","already_managed"].includes(item.fulfillment.status)?"good":["blocked","needs_review"].includes(item.fulfillment.status)?"warn":""}`}>{({queued:"Queued",dispatching:"Checking managers",retrying:"Retry scheduled",reconciling:"Reconciling",delegated:"Delegated",already_managed:"Already managed",blocked:"Blocked",needs_review:"Needs review",cancelled:"Delegation cancelled"})[item.fulfillment.status]}</span><small>{item.fulfillment.message}</small></div>}
          {item.status==="approved"&&!item.fulfillment&&<small className="muted">Not yet delegated</small>}</div></div>
        <div className="request-controls">{admin&&<button className="secondary" onClick={()=>onManagePermissions(item.requestedBy)}>Set permission</button>}<span className={`pill ${item.status==="approved"?"good":item.status==="pending"?"warn":""}`}>{item.status}</span>
        {admin&&item.status==="approved"&&(!item.fulfillment||["blocked","needs_review"].includes(item.fulfillment.status))&&<button className="secondary" disabled={pending!==undefined} onClick={()=>void queue(item)}>{item.fulfillment?.status==="needs_review"?"Check manager":item.fulfillment?"Retry delegation":"Queue delegation"}</button>}
        {(item.status==="pending" || (admin && item.status==="approved")) && <div className="actions">{admin&&item.status==="pending"&&<><button disabled={pending!==undefined} onClick={()=>void decide(item,"approved")}>Approve</button><button className="secondary" disabled={pending!==undefined} onClick={()=>void decide(item,"declined")}>Decline</button></>}<button className="secondary" disabled={pending!==undefined||item.fulfillment?.status==="dispatching"} onClick={()=>void decide(item,"cancelled")}>Cancel request</button></div>}</div>
      </article>)}</div>:<div className="empty"><strong>{status?"No matching requests":"No requests yet"}</strong><p className="muted">Find something to watch in Discover.</p></div>}
      <div className="pagination"><span className="muted">{list.total} requests</span><div><button className="secondary" disabled={loading||offset===0} onClick={()=>setOffset(v=>Math.max(0,v-25))}>Previous</button><button className="secondary" disabled={loading||offset+25>=list.total} onClick={()=>setOffset(v=>v+25)}>Next</button></div></div>
    </section>}
    <Credits/>
  </main>;
}
