"use client";

import { useEffect, useRef, useState } from "react";
import { authenticatedApiClient } from "@/lib/api-client";
import type { RequestMode } from "./permissions";
import { MovieImport } from "./movie-import";
import { ReleasePicker } from "./release-picker";
import { TMDBHelp } from "./setup";
import { Film, Tv, Search, Plus, Check, ArrowRight, X, Globe, Star } from "lucide-react";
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
    {media.kind === "movie" ? <Film size={36} aria-hidden="true"/> : <Tv size={36} aria-hidden="true"/>}
    {media.posterUrl && !failed && <img src={media.posterUrl} alt="" loading="lazy" referrerPolicy="no-referrer" onError={() => setFailed(true)} />}
  </div>;
}

function Featured({media,onOpen}:{media:Media;onOpen:()=>void}){
  const [failed,setFailed]=useState(false);
  if(!media.backdropUrl||failed)return null;
  return <article className="featured-title">
    <img className="featured-image" src={media.backdropUrl} alt="" referrerPolicy="no-referrer" onError={()=>setFailed(true)}/>
    <div className="featured-shade"/>
    <div className="featured-content">
      <p className="featured-meta">{media.year??(media.kind==="movie"?"Movie":"Series")}{media.rating?<> <Star size={15} aria-hidden="true"/> {media.rating.toFixed(1)}</>:null}</p>
      <h2>{media.title}</h2>
      {media.overview&&<p className="featured-overview">{media.overview}</p>}
      <button onClick={onOpen}>View details <ArrowRight size={17}/></button>
    </div>
  </article>;
}

function Availability({media}: {media:Media}) {
  if(!media.availability||media.availability==="no_match")return null;
  return <span className={`pill ${media.availability==="on_server"?"good":media.availability==="unknown"?"warn":""}`}>{{on_server:"Available",managed:"Tracked",no_match:"Not in library",unknown:"Availability unknown"}[media.availability]}</span>;
}
const mediaKey=(media:Media)=>`${media.kind}:${media.tmdbId}`;
export default function Discovery({ admin, onRequests }: { admin: boolean; onRequests: () => void }) {
  const [configured, setConfigured] = useState<boolean>();
  const [settingsError, setSettingsError] = useState("");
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
      .then(({data}) => { if(active) {if(data) {setConfigured(data.configured);setPolicy(data.requestPolicy);} else setSettingsError("Could not load metadata settings.");} })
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
      setConfigured(data.configured);setPolicy(data.requestPolicy);setToken("");setRevision(v=>v+1);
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

  const featured=!query&&page===1?result?.items?.find(item=>item.backdropUrl):undefined;
  function chooseProvider(id:number){setProvider(id);setQuery("");setDraft("");setPage(1);setNotice("");}
  return <main className="library discovery-page">
    <div className="heading-row"><div><h1>Discover</h1></div></div>
    {settingsError && <p className="notice error" role="alert">{settingsError}</p>}
    {configured===undefined && !settingsError && <p role="status">Checking metadata provider…</p>}
    {configured===false && <section className="surface editor">
      <h2>Set up media discovery</h2>
      {admin ? <form onSubmit={e=>{e.preventDefault();void save(token);}}>
        <p className="muted">Connect your free TMDB account to browse movies, series, and streaming availability.</p><TMDBHelp/>
        <label>TMDB read access token<input type="password" value={token} onChange={e=>setToken(e.target.value)} autoComplete="off" maxLength={4096} required /></label>
        <div className="actions"><button disabled={saving}>{saving?"Checking…":"Test and save"}</button></div>
      </form> : <p className="muted">Ask your Cask administrator to configure TMDB.</p>}
    </section>}

    {configured && <>
      <div className="discovery-controls">
        <div className="tabs" aria-label="Media type">{(["movie","series"] as const).map(k=><button key={k} className={kind===k?"selected":""} aria-pressed={kind===k} disabled={pending!==undefined} onClick={()=>{setKind(k);setProvider(0);setPage(1);setNotice("");}}>{k==="movie"?<Film size={17}/>:<Tv size={17}/>} {k==="movie"?"Movies":"Series"}</button>)}</div>
        <form className="search" onSubmit={e=>{e.preventDefault();setQuery(draft.trim());setProvider(0);setPage(1);setRevision(v=>v+1);setNotice("");}}>
          <div className="search-field"><Search size={18} aria-hidden="true"/><input aria-label="Find movies and series" placeholder="Search movies and series" value={draft} onChange={e=>setDraft(e.target.value)} maxLength={200}/></div><button className="secondary">Search</button>
          {query && <button type="button" className="secondary" onClick={()=>{setDraft("");setQuery("");setPage(1);}}>Clear</button>}
        </form>
      </div>
      <section className="discover-streaming" aria-label="Streaming catalogs">
        <div className="streaming-header"><h2>Streaming services</h2>
          <details className="region-details"><summary><Globe size={15} aria-hidden="true"/>{region}</summary>
            <form className="region-form" onSubmit={e=>{e.preventDefault();setProvider(0);setPage(1);setRegion(regionDraft.toUpperCase());e.currentTarget.closest("details")?.removeAttribute("open");}}>
              <label>Region <input aria-label="Streaming region" value={regionDraft} maxLength={2} pattern="[A-Za-z]{2}" required onChange={e=>setRegionDraft(e.target.value.toUpperCase())}/></label><button className="secondary">Apply region</button>
            </form>
          </details>
        </div>
        <div className="provider-strip">
          <button className="provider-option" aria-pressed={provider===0} onClick={()=>chooseProvider(0)}>All services</button>
          {providers.slice(0,10).map(p=><button className="provider-option" key={p.id} aria-pressed={provider===p.id} onClick={()=>chooseProvider(p.id)}>{p.logo_url&&<img src={p.logo_url} alt="" loading="lazy" referrerPolicy="no-referrer"/>}{p.name}</button>)}
          {providers.length>10&&<select className="more-providers" aria-label="More streaming services" value={providers.slice(10).some(p=>p.id===provider)?provider:0} onChange={e=>chooseProvider(Number(e.target.value))}><option value={0}>More services</option>{providers.slice(10).map(p=><option key={p.id} value={p.id}>{p.name}</option>)}</select>}
        </div>
        <small className="streaming-credit">Availability in {region} · <a href="https://www.justwatch.com" target="_blank" rel="noreferrer">JustWatch</a></small>
        {providerError&&<p className="notice error" role="status">{providerError}</p>}
      </section>
      {featured&&<Featured key={mediaKey(featured)} media={featured} onOpen={()=>setSelected(featured)}/>}
      {policy==="disabled"&&<p className="notice">Your account can browse titles but cannot submit requests.</p>}
      <div className="section-title discovery-title"><h2>{query?`Results for “${query}”`:provider?`Popular on ${providers.find(p=>p.id===provider)?.name??"selected service"}`:`Popular ${kind==="movie"?"movies":"series"}`}</h2><button className="secondary" onClick={onRequests}>View requests <ArrowRight size={16}/></button></div>
      {notice && <p role="status" className="notice">{notice}</p>}
      {error && <section className="surface access" role="alert"><p>{error}</p><button onClick={()=>setRevision(v=>v+1)}>Try again</button></section>}
      {loading && <div role="status" aria-label="Loading titles" className="media-skeleton">{Array.from({length:10},(_,i)=><div key={i} aria-hidden="true"/>)}</div>}
      {result && !result.items?.length && <div className="surface empty">No titles found.</div>}
      {result && <><div className="media-grid">{(result.items ?? []).map(media=><article className="surface media-card" key={`${media.kind}:${media.tmdbId}`}>
        <button className="poster-button" aria-label={`Details for ${media.title}`} onClick={()=>setSelected(media)}><Poster media={media}/></button><div className="media-body"><h3>{media.title}</h3><small>{media.year ?? "Release date unknown"}</small><Availability media={media}/>
          <button className="secondary" onClick={()=>setSelected(media)}>{(requested[mediaKey(media)]??media.requestStatus)||media.availability==="on_server"?<Check size={15}/>:<Plus size={15}/>}{(requested[mediaKey(media)]??media.requestStatus)==="approved"?"Approved":(requested[mediaKey(media)]??media.requestStatus)==="pending"?"Requested":media.kind==="movie"&&media.availability==="on_server"?"Available":policy==="disabled"?"Details":"Request"}</button>
        </div></article>)}</div>
        <div className="pagination"><span className="muted">Page {result.page} of {Math.max(result.totalPages,1)}</span><div><button className="secondary" disabled={page===1||pending!==undefined} onClick={()=>setPage(v=>v-1)}>Previous</button><button className="secondary" disabled={page>=result.totalPages||pending!==undefined} onClick={()=>setPage(v=>v+1)}>Next</button></div></div>
      </>}
    </>}
    {selected&&<dialog ref={dialog} className="title-dialog" aria-labelledby="detail-title" onCancel={e=>{e.preventDefault();if(pending===undefined)setSelected(undefined);}}>
      <div className="dialog-top"><small>{selected.kind==="movie"?"Movie":"Series"}</small><button className="secondary" disabled={pending!==undefined} onClick={()=>setSelected(undefined)} aria-label="Close details"><X size={18}/>Close</button></div>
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
  const [enabledRoutes,setEnabledRoutes]=useState<Kind[]>();
  const [movieRule,setMovieRule]=useState<number>();
  const [picker,setPicker]=useState<Request>();
  useEffect(()=>{
    if(!admin)return;
    const controller=new AbortController();
    void(async()=>{
      try{
        const client=await authenticatedApiClient();
        const {data}=await client.GET("/api/v1/fulfillment-routes",{cache:"no-store",signal:controller.signal});
        if(data&&!controller.signal.aborted){
          setEnabledRoutes((data.routes??[]).filter(route=>route.is_enabled).map(route=>route.kind));
          setMovieRule(data.movie_rule_revision);
        }
      }catch{/* Hide new delegation actions when route availability is unknown. */}
    })();
    return ()=>controller.abort();
  },[admin]);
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
  const hasImports = list?.items?.some(item=>item.fulfillment && ["waiting","importing"].includes(item.fulfillment.status)) ?? false;
  const hasSearches = list?.items?.some(item=>item.fulfillment?.status==="monitoring") ?? false;
  const hasActive = list?.items?.some(item=>item.fulfillment && (["queued","dispatching","retrying","reconciling"].includes(item.fulfillment.status)||(item.fulfillment.status==="monitoring"&&!item.fulfillment.next_search_at))) ?? false;
  useEffect(()=>{
    if(!hasActive&&!hasImports&&!hasSearches)return;
    const timer=window.setInterval(()=>setRevision(v=>v+1),hasActive?3000:hasImports?10000:60000);
    return ()=>window.clearInterval(timer);
  },[hasActive,hasImports,hasSearches]);
  async function changeSearch(item: Request, start: boolean) {
    if (start && !movieRule) return;
    setPending(item.id); setError("");
    try {
      const c = await authenticatedApiClient();
      const params = {path:{id:item.id},header:{"If-Match":`"rev-${item.fulfillment?.revision??0}"`}};
      const {data,error} = start && movieRule
        ? await c.PUT("/api/v1/requests/{id}/start-search", {params,body:{rule_revision:movieRule}})
        : await c.PUT("/api/v1/requests/{id}/stop-search", {params});
      if(!data) setError(error?.detail ?? "Could not change the search.");
      else setRevision(v=>v+1);
    } catch { setError("Could not reach automation."); }
    finally { setPending(undefined); }
  }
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
    <div className="heading-row"><div><h1>Requests</h1><p className="muted">{admin?"Review and track media requests.":"Track your media requests."}</p></div><button className="secondary" disabled={loading} onClick={()=>setRevision(v=>v+1)}>Refresh</button></div>
    {picker&&<ReleasePicker item={picker} close={refresh=>{setPicker(undefined);if(refresh)setRevision(v=>v+1);}}/>}
    <details className="account-id"><summary>Your account ID</summary><code>{subject}</code></details>
    {error && <p role="alert" className="notice error">{error}</p>}
    {loading && !list && <p role="status">Loading requests…</p>}
    {list && <section className="surface table-section"><div className="table-toolbar"><h2>{admin?"All requests":"Your requests"}</h2><label className="status-filter">Status<select value={status} onChange={e=>{setStatus(e.target.value as Request["status"]|"");setOffset(0);}}><option value="">All</option><option value="pending">Pending review</option><option value="approved">Approved</option><option value="declined">Declined</option><option value="cancelled">Cancelled</option></select></label></div>
      {list.items?.length?<div className="request-list">{(list.items ?? []).map(item=><article key={item.id} className="request-row">
        <div className="request-info"><Poster media={item.media}/><div><h3>{item.media.title}</h3><small>{item.media.kind==="movie"?"Movie":"Series"} · {item.media.year ?? "Unknown year"} · {new Date(item.createdAt).toLocaleDateString()}</small>{admin&&<small className="requester">Requested by {item.requestedBy}</small>}<Availability media={item.media}/>{item.approvalMode==="automatic"&&<small className="requester">Automatically approved</small>}
          {item.fulfillment&&<div className="fulfillment-state"><span className={`pill ${["delegated","already_managed","imported"].includes(item.fulfillment.status)?"good":["blocked","needs_review","import_failed"].includes(item.fulfillment.status)?"warn":""}`}>{({monitoring:"Searching",waiting:"Waiting for download",importing:"Importing",imported:"Imported",import_failed:"Import failed",queued:"Queued",submitted:"Submitted",dispatching:item.fulfillment.is_native?"Checking release":"Checking managers",retrying:"Retry scheduled",reconciling:"Reconciling",delegated:"Delegated",already_managed:"Already managed",blocked:"Blocked",needs_review:"Needs review",cancelled:"Cancelled"})[item.fulfillment.status]}</span><small>{item.fulfillment.message}</small>{item.fulfillment.next_search_at&&<small className="muted">Next check {new Date(item.fulfillment.next_search_at).toLocaleString()}</small>}</div>}
          {item.status==="approved"&&!item.fulfillment&&<small className="muted">Awaiting fulfillment</small>}</div></div>
        <div className="request-controls">{admin&&<button className="secondary" onClick={()=>onManagePermissions(item.requestedBy)}>Set permission</button>}<span className={`pill ${item.status==="approved"?"good":item.status==="pending"?"warn":""}`}>{item.status}</span>
        {admin&&item.fulfillment?.status==="monitoring"&&<button className="secondary" disabled={pending!==undefined} onClick={()=>void changeSearch(item,false)}>Stop search</button>}
        {admin&&item.status==="approved"&&item.fulfillment?.can_import&&<MovieImport item={item} onQueued={()=>setRevision(v=>v+1)}/>}
        {admin&&item.status==="approved"&&item.media.kind==="movie"&&item.media.year&&enabledRoutes&&!enabledRoutes.includes("movie")&&(!item.fulfillment||(item.fulfillment.is_native&&item.fulfillment.status==="blocked"))&&<>
          {movieRule && <button disabled={pending!==undefined} onClick={()=>void changeSearch(item,true)}>Apply movie rule</button>}
          <button className={movieRule?"secondary":undefined} disabled={pending!==undefined} onClick={()=>setPicker(item)}>Find releases</button>
        </>}
        {admin&&item.status==="approved"&&(!item.fulfillment?.is_native||(item.fulfillment.status==="blocked"&&enabledRoutes?.includes("movie")))&&((!item.fulfillment&&enabledRoutes?.includes(item.media.kind))||(item.fulfillment&&["blocked","needs_review"].includes(item.fulfillment.status)))&&<button className="secondary" disabled={pending!==undefined} onClick={()=>void queue(item)}>{item.fulfillment?.status==="needs_review"?"Check manager":item.fulfillment&&!item.fulfillment.is_native?"Retry delegation":"Queue delegation"}</button>}
        {(item.status==="pending" || (admin && item.status==="approved")) && <div className="actions">{admin&&item.status==="pending"&&<><button disabled={pending!==undefined} onClick={()=>void decide(item,"approved")}>Approve</button><button className="secondary" disabled={pending!==undefined} onClick={()=>void decide(item,"declined")}>Decline</button></>}<button className="secondary" disabled={pending!==undefined||item.fulfillment?.status==="dispatching"||item.fulfillment?.status==="importing"} onClick={()=>void decide(item,"cancelled")}>Cancel request</button></div>}</div>
      </article>)}</div>:<div className="empty"><strong>{status?"No matching requests":"No requests yet"}</strong><p className="muted">Find something to watch in Discover.</p></div>}
      <div className="pagination"><span className="muted">{list.total} requests</span><div><button className="secondary" disabled={loading||offset===0} onClick={()=>setOffset(v=>Math.max(0,v-25))}>Previous</button><button className="secondary" disabled={loading||offset+25>=list.total} onClick={()=>setOffset(v=>v+25)}>Next</button></div></div>
    </section>}
    <Credits/>
  </main>;
}
