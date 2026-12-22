"use client";

import { useEffect, useState } from "react";
import { authenticatedApiClient } from "@/lib/api-client";
import { uuidV7 } from "@/lib/uuid";
import type { components } from "@/lib/generated/api";

type Overview = components["schemas"]["NotificationOverview"];
type Destination = components["schemas"]["Destination"];
type DestinationInput = Omit<components["schemas"]["DestinationConfig"], "events"> & {events:string[];revision:number};
type Delivery = components["schemas"]["Delivery"];
const events = [
  ["request.submitted", "Pending review"],
  ["request.approved", "Approved (manual or automatic)"],
  ["request.declined", "Declined"],
  ["request.cancelled", "Cancelled"],
] as const;
const eventLabel=(event:string)=>event==="notification.test"?"Test message":events.find(([id])=>id===event)?.[1]??event;
const empty:DestinationInput={name:"",is_enabled:true,webhook_url:"",events:events.map(([id])=>id),revision:0};

export default function Notifications(){
  const [data,setData]=useState<Overview>();
  const [backlog,setBacklog]=useState(0);
  const [loading,setLoading]=useState(true);
  const [error,setError]=useState("");
  const [loadError,setLoadError]=useState("");
  const [notice,setNotice]=useState("");
  const [busy,setBusy]=useState(false);
  const [editor,setEditor]=useState<{id:string;input:DestinationInput}>();
  const [remove,setRemove]=useState<string>();
  const [filter,setFilter]=useState<Delivery["status"]|"">("");
  const [revision,setRevision]=useState(0);
  const [testID,setTestID]=useState<Record<string,string>>({});
  useEffect(()=>{
    let active=true;
    let running=false;
    async function refresh(){
      if(running)return;
      running=true;
      try{
        const c=await authenticatedApiClient();
        const [overview,settings]=await Promise.all([c.GET("/api/v1/notifications",{cache:"no-store"}),c.GET("/api/v1/discovery/settings",{cache:"no-store"})]);
        if(!active)return;
        if(overview.data){setData(overview.data);setLoadError("");}
        else setLoadError(overview.error?.detail??"Could not load notification settings.");
        if(settings.data)setBacklog(settings.data.notificationBacklog??0);
      }catch{if(active)setLoadError("Could not reach notifications.");}
      finally{running=false;if(active)setLoading(false);}
    }
    void refresh();
    const timer=window.setInterval(refresh,4000);
    return()=>{active=false;window.clearInterval(timer);};
  },[revision]);
  const reload=()=>setRevision(n=>n+1);
  function change(patch:Partial<DestinationInput>){setEditor(e=>e?{...e,input:{...e.input,...patch}}:e);}
  function open(destination?:Destination){
    setError("");setNotice("");setRemove(undefined);
    setEditor(destination?{id:destination.id,input:{name:destination.name,is_enabled:destination.is_enabled,events:destination.events??[],webhook_url:"",revision:destination.revision}}:{id:uuidV7(),input:{...empty,events:[...empty.events]}});
  }
  async function save(){
    if(!editor)return;setBusy(true);setError("");setNotice("");
    try{
      const c=await authenticatedApiClient();
      const {revision:expected,...body}=editor.input;
      const {data,error}=await c.PUT("/api/v1/notification-destinations/{id}",{params:{path:{id:editor.id},header:expected===0?{"If-None-Match":"*"}:{"If-Match":`"rev-${expected}"`}},body});
      if(data){setEditor(undefined);setNotice("Destination saved.");reload();}
      else setError(error?.detail??"Could not save destination.");
    }catch{setError("Could not reach notifications. Retry with the same destination.");}
    finally{setBusy(false);}
  }
  async function sendTest(destination:Destination){
    const id=testID[destination.id]??uuidV7();
    setTestID(old=>({...old,[destination.id]:id}));setBusy(true);setError("");setNotice("");
    try{
      const c=await authenticatedApiClient();
      const {response,error}=await c.PUT("/api/v1/notification-tests/{id}",{params:{path:{id}},body:{destination_id:destination.id}});
      if(response.ok){setNotice("Test queued. Check delivery history below.");setTestID(old=>{const next={...old};delete next[destination.id];return next;});reload();}
      else setError(error?.detail??"Could not queue test.");
    }catch{setError("Could not confirm test. Retry to use the same test ID.");}
    finally{setBusy(false);}
  }
  async function removeDestination(id:string){
    setBusy(true);setNotice("");setError("");
    try{
      const c=await authenticatedApiClient();
      const {response,error}=await c.DELETE("/api/v1/notification-destinations/{id}",{params:{path:{id}}});
      if(response.ok){setRemove(undefined);setNotice("Destination removed.");reload();}
      else setError(error?.detail??"Could not remove destination.");
    }catch{setError("Could not reach notifications.");}
    finally{setBusy(false);}
  }
  async function retry(delivery:Delivery){
    setBusy(true);setNotice("");setError("");
    try{
      const c=await authenticatedApiClient();
      const {response,error}=await c.PUT("/api/v1/notification-deliveries/{id}/retry",{params:{path:{id:delivery.id}},body:{revision:delivery.revision}});
      if(response.ok){setNotice("Delivery requeued.");reload();}
      else setError(error?.detail??"Could not retry delivery.");
    }catch{setError("Could not reach notifications.");}
    finally{setBusy(false);}
  }
  const destinations=data?.destinations??[];
  const deliveries=(data?.deliveries??[]).filter(d=>!filter||d.status===filter);
  return <main className="library">
    <div className="heading-row"><div><h1>Notifications</h1><p className="muted">Send request updates to your Discord channels.</p></div><button onClick={()=>open()} disabled={busy||!data||destinations.length>=8}>Add destination</button></div>
    {loadError&&<p className="notice error" role="alert">{loadError}</p>}
    {error&&<p className="notice error" role="alert">{error}</p>}
    {notice&&<p className="notice success" role="status">{notice}</p>}
    {loading&&!data&&<p role="status">Loading notifications…</p>}
    {data&&<div className="metrics">
      <div className="surface metric"><span>Active destinations</span><strong>{destinations.filter(d=>d.is_enabled).length}</strong><small>Of {destinations.length} configured</small></div>
      <div className="surface metric"><span>Awaiting delivery</span><strong>{data.queued_count}</strong><small>{backlog} request events awaiting handoff</small></div>
      <div className="surface metric"><span>Failed deliveries</span><strong>{data.failed_count}</strong><small>In retained history</small></div>
    </div>}
    {editor&&<section className="surface editor">
      <div className="section-title"><h2>{editor.input.revision===0?"Add Discord destination":"Edit destination"}</h2><button className="secondary" onClick={()=>setEditor(undefined)} disabled={busy}>Cancel</button></div>
      <form onSubmit={e=>{e.preventDefault();void save();}}>
        <label>Destination name<input value={editor.input.name} maxLength={100} required onChange={e=>change({name:e.target.value})} placeholder="Family media requests"/></label>
        <label>Discord webhook URL<input value={editor.input.webhook_url??""} onChange={e=>change({webhook_url:e.target.value})} maxLength={512} required={editor.input.revision===0} type="password" autoComplete="off" placeholder={editor.input.revision===0?"https://discord.com/api/webhooks/…":"Leave blank to keep the saved webhook"}/></label>
        <p className="muted">Create a webhook in Discord's channel settings. Cask sends the media title and event status, never account IDs or emails. The secret URL is never displayed again.</p>
        <fieldset className="event-list"><legend>Request events</legend>{events.map(([id,label])=><label key={id} className="check-label"><input type="checkbox" checked={editor.input.events.includes(id)} onChange={e=>change({events:e.target.checked?[...editor.input.events,id]:editor.input.events.filter(v=>v!==id)})}/>{label}</label>)}</fieldset>
        <label className="check-label"><input type="checkbox" checked={editor.input.is_enabled} onChange={e=>change({is_enabled:e.target.checked})}/> Enable destination</label>
        <p className="muted">Changes cancel queued deliveries for this destination; only future matching events will be sent.</p>
        <button disabled={busy||!editor.input.events.length}>{busy?"Saving…":"Save destination"}</button>
      </form>
    </section>}
    {data&&<section className="source-section">
      <div className="section-title"><h2>Destinations</h2></div>
      {!destinations.length?<div className="surface access"><h3>No destinations configured</h3><p className="muted">Connect Discord to receive notifications when someone requests or approves media.</p><button onClick={()=>open()}>Connect Discord</button></div>:<div className="connection-grid">{destinations.map(d=><article className="surface source connection-card" key={d.id}>
        <div className="source-heading"><div className="source-icon" aria-hidden="true">D</div><div><h3>{d.name}</h3><small>Discord · {d.events?.length??0} events</small></div></div>
        <span className={`pill ${d.is_enabled?"good":"warn"}`}>{d.is_enabled?"Enabled":"Disabled"}</span> <small>Webhook saved</small>
        <div className="actions">{remove===d.id?<><span>Remove destination?</span><button className="danger" disabled={busy} onClick={()=>void removeDestination(d.id)}>Confirm removal</button><button className="secondary" onClick={()=>setRemove(undefined)}>Cancel</button></>:<><button disabled={busy||!d.is_enabled} onClick={()=>void sendTest(d)}>Send test</button><button className="secondary" disabled={busy} onClick={()=>open(d)}>Edit</button><button className="secondary" disabled={busy} onClick={()=>setRemove(d.id)}>Remove</button></>}</div>
      </article>)}</div>}
    </section>}
    {data&&<section className="surface table-section">
      <div className="table-toolbar"><div className="section-title"><h2>Delivery history</h2><button className="secondary" onClick={reload}>Refresh</button></div><label className="status-filter">Status<select value={filter} onChange={e=>setFilter(e.target.value as Delivery["status"]|"")}><option value="">All</option><option value="queued">Queued</option><option value="delivered">Delivered</option><option value="failed">Failed</option><option value="cancelled">Cancelled</option></select></label></div>
      {deliveries.length?<div className="request-list">{deliveries.map(d=><article className="request-row" key={d.id}><div className="delivery-details"><h3>{d.title}</h3><small>{d.destination_name} · {eventLabel(d.event_type)} · {new Date(d.created_at).toLocaleString()}</small>{d.error&&<p className="notice error">{d.error}</p>}{d.status==="queued"&&d.next_attempt_at&&<small>Next attempt: {new Date(d.next_attempt_at).toLocaleString()}</small>}</div><div className="request-controls"><small>{d.attempts} {d.attempts===1?"attempt":"attempts"}</small><span className={`pill ${d.status==="delivered"?"good":d.status==="failed"||d.status==="queued"?"warn":""}`}>{d.status}</span>{d.can_retry&&<button className="secondary" disabled={busy} onClick={()=>void retry(d)}>Retry delivery</button>}</div></article>)}</div>:<div className="empty"><strong>No {filter||""} deliveries yet</strong><p className="muted">Send a test or submit a media request.</p></div>}
    </section>}
    <p className="footnote">History shows the latest 250 deliveries; transient errors retry automatically. Discord delivery is at least once, so a timeout may produce a duplicate.</p>
  </main>;
}
