"use client";
import { agents, AgentIcon, type Provider } from "./agents";
import { Plus } from "lucide-react";
import { EditorSheet } from "@/components/ui/editor-sheet";
import { SelectField, SelectItem } from "@/components/ui/select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Badge } from "@/components/ui/badge";
import { Rows } from "./skeletons";

import { useEffect, useState } from "react";
import { authenticatedApiClient } from "@/lib/api-client";
import { uuidV7 } from "@/lib/uuid";
import type { components } from "@/lib/generated/api";

type Overview = components["schemas"]["NotificationOverview"];
type Destination = components["schemas"]["Destination"];
type DestinationInput = Omit<components["schemas"]["DestinationConfig"], "events"> & {events:string[];revision:number};
type Delivery = components["schemas"]["Delivery"];
const relays: NonNullable<DestinationInput["smtp_host"]>[] = [
  "smtp.gmail.com", "smtp.mail.yahoo.com", "smtp.mail.me.com",
  "smtp.fastmail.com", "smtp.sendgrid.net", "smtp.mailgun.org", "smtp-relay.brevo.com",
];
function smtpDefaults(provider:Provider):Partial<DestinationInput> {
  return {smtp_host:provider==="email"?relays[0]:undefined,
    smtp_mode:provider==="email"?"starttls":undefined, smtp_user:undefined, sender:undefined};
}
const events = [
  ["request.submitted", "Pending review"],
  ["request.approved", "Approved"],
  ["request.imported", "Movie imported"],
  ["request.declined", "Declined"],
  ["request.cancelled", "Cancelled"],
  ["request.failed", "Request failure or stall"],
  ["monitor.failed", "Wanted failure or stall"],
  ["release.matched", "Release announcement match"],
  ["health.failed", "Service unavailable"],
  ["health.restored", "Service restored"],
] as const;
const eventLabel=(event:string)=>event==="notification.test"?"Test message":events.find(([id])=>id===event)?.[1]??event;
const empty:DestinationInput={name:"",is_enabled:true,provider:"discord",events:events.slice(0,5).map(([id])=>id),revision:0};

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
  function open(destination?:Destination,provider:Provider="discord"){
    setError("");setNotice("");setRemove(undefined);
    setEditor(destination?{id:destination.id,input:{receiver:destination.receiver,smtp_mode:destination.smtp_mode,smtp_host:destination.smtp_host,provider:destination.provider??"discord",media_kind:destination.media_kind,approval_filter:destination.approval_filter,name:destination.name,is_enabled:destination.is_enabled,events:destination.events??[],webhook_url:"",revision:destination.revision}}:{id:uuidV7(),input:{...empty,provider,...smtpDefaults(provider),events:[...empty.events]}});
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
  const [replayIDs,setReplayIDs]=useState<Record<string,string>>({});
  async function replay(delivery:Delivery){
    if(!window.confirm("Send this event again to "+delivery.destination_name+"? The recipient may see a duplicate."))return;
    const id=replayIDs[delivery.id]??uuidV7();
    setReplayIDs(old=>({...old,[delivery.id]:id}));
    setBusy(true);setNotice("");setError("");
    try{
      const c=await authenticatedApiClient();
      const {response,error}=await c.PUT("/api/v1/notification-replays/{id}",{params:{path:{id}},body:{delivery_id:delivery.id,revision:delivery.revision}});
      if(response.ok){
        setNotice("Replay queued. The original delivery remains in history.");
        setReplayIDs(old=>{const next={...old};delete next[delivery.id];return next;});
        reload();
      }else setError(error?.detail??"Could not replay delivery.");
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
  const current=editor?.input.provider??"discord";
  const agent=agents[current];
  const custom=current==="gotify"||current==="webhook";
  const receivers=data?.receivers?.filter(r=>r.provider===current)??[];
  const needsReceiver=custom&&!receivers.some(r=>r.name===editor?.input.receiver);
  const hook=current==="discord"||current==="slack";
  const deliveries=(data?.deliveries??[]).filter(d=>!filter||d.status===filter);
  return <main className="library">
    <div className="heading-row"><div><h1>Notifications</h1><p className="muted">Choose where to send request updates and which events to include.</p></div><Button onClick={()=>open()} disabled={busy||!data||destinations.length>=16}>Add destination</Button></div>
    {loadError&&<p className="notice error" role="alert">{loadError}</p>}
    {!editor&&error&&<p className="notice error" role="alert">{error}</p>}
    {notice&&<p className="notice success" role="status">{notice}</p>}
    {loading&&!data&&<Rows label="Loading notifications"/>}
    {data&&<section aria-label="Notification providers" className="agent-grid">
      {(Object.keys(agents) as Provider[]).map(id=>{
        const count=destinations.filter(d=>(d.provider??"discord")===id).length;
        return <Button key={id} variant="secondary" aria-label={"Connect "+agents[id].name} disabled={busy||destinations.length>=16} onClick={()=>open(undefined,id)}>
          <AgentIcon provider={id}/><span>{agents[id].name}<small>{count?count+" configured":"Connect"}</small></span><Plus size={15}/>
        </Button>;
      })}
    </section>}
    {destinations.length>=16&&<p className="notice">All 16 destinations are in use. Remove one to add another.</p>}
    {data&&<div className="metrics">
      <div className="surface metric"><span>Active destinations</span><strong>{destinations.filter(d=>d.is_enabled).length}</strong><small>Of {destinations.length} configured</small></div>
      <div className="surface metric"><span>Awaiting delivery</span><strong>{data.queued_count}</strong><small>{backlog} request events awaiting handoff</small></div>
      <div className="surface metric"><span>Failed deliveries</span><strong>{data.failed_count}</strong><small>In retained history</small></div>
    </div>}
    {editor&&<EditorSheet
      kind="notifications"
      title={editor.input.revision===0?"Add "+agent.name+" destination":"Edit "+agent.name+" destination"}
      onDismiss={()=>{setEditor(undefined);setError("")}}
      busy={busy}
      error={error}
      onSubmit={e=>{e.preventDefault();void save();}}
      actions={<Button disabled={busy||needsReceiver||!editor.input.events.length}>{busy?"Saving…":"Save destination"}</Button>}
    >
        {!editor.input.revision&&<Label>Provider<SelectField value={current} onValueChange={v=>change({provider:v as Provider,...smtpDefaults(v as Provider),receiver:undefined,credential:undefined,recipient:undefined,webhook_url:undefined})}>
          {(Object.keys(agents) as Provider[]).map(id=><SelectItem key={id} value={id}>{agents[id].name}</SelectItem>)}
        </SelectField></Label>}
        <Label>Destination name<Input value={editor.input.name} maxLength={100} required onChange={e=>change({name:e.target.value})} placeholder="Family media requests"/></Label>
        {custom&&(receivers.length&&(!editor.input.revision||!needsReceiver)?
          <Label>Receiver<SelectField aria-label="Receiver" disabled={!!editor.input.revision} value={editor.input.receiver??""} onValueChange={receiver=>change({receiver,credential:undefined})}>
            <SelectItem value="">Choose a receiver</SelectItem>
            {receivers.map(r=><SelectItem key={r.name} value={r.name}>{r.name}</SelectItem>)}
          </SelectField></Label>:
          <div className="notice" role="status">
            <strong>Set up a receiver first</strong>
            <p>Add a named HTTPS endpoint to CASK_NOTIFICATION_ENDPOINTS in your deployment and restart Cask. Use the full {current==="gotify"?"Gotify /message":"webhook"} URL.</p>
            <code style={{overflowWrap:"anywhere"}}>{JSON.stringify({home:{provider:current,url:current==="gotify"?"https://push.example.com/message":"https://events.example.com/cask"}})}</code>
          </div>)}
        <p className="muted">{agent.hint}</p>
        {current==="email"&&<>
          <Label>SMTP host
            <SelectField aria-label="SMTP host" disabled={!!editor.input.revision} value={editor.input.smtp_host??relays[0]} onValueChange={v=>change({smtp_host:v as DestinationInput["smtp_host"],smtp_user:undefined,credential:undefined})}>
              {relays.map(host=><SelectItem key={host} value={host}>{host}</SelectItem>)}
            </SelectField>
          </Label>
          <Label>Encryption
            <SelectField aria-label="Encryption" value={editor.input.smtp_mode??"starttls"} onValueChange={v=>change({smtp_mode:v as DestinationInput["smtp_mode"]})}>
              <SelectItem value="starttls">STARTTLS required · 587</SelectItem>
              <SelectItem value="tls">Implicit TLS · 465</SelectItem>
            </SelectField>
          </Label>
          <Label>Sender address<Input type="email" maxLength={254} autoComplete="off" required={!editor.input.revision} value={editor.input.sender??""} placeholder={editor.input.revision?"Leave blank to keep saved address":"cask@example.com"} onChange={e=>change({sender:e.target.value})}/></Label>
          <Label>SMTP username<Input maxLength={254} autoComplete="off" required={!editor.input.revision} value={editor.input.smtp_user??""} placeholder={editor.input.revision?"Leave blank to keep saved username":"Your SMTP login"} onChange={e=>change({smtp_user:e.target.value})}/></Label>
          {!!editor.input.revision&&<small>Changing the login requires a new password. To switch hosts, create a new destination.</small>}
        </>}
        <Label>{agent.label}<Input key={current} value={(hook?editor.input.webhook_url:editor.input.credential)??""} onChange={e=>change(hook?{webhook_url:e.target.value}:{credential:e.target.value})} maxLength={hook?512:256} required={!editor.input.revision} type="password" autoComplete="off" placeholder={editor.input.revision?"Leave blank to keep saved value":agent.label}/></Label>
        {agent.recipient&&<Label>{agent.recipient}<Input type={current==="email"?"email":"password"} autoComplete="off" value={editor.input.recipient??""} onChange={e=>change({recipient:e.target.value})} maxLength={current==="email"?254:64} required={!editor.input.revision} placeholder={editor.input.revision?"Leave blank to keep saved value":agent.recipient}/></Label>}
        <p className="muted">Messages include the media title and event. Saved credentials stay hidden.</p>
        <Label>Media type
          <SelectField value={editor.input.media_kind ?? ""} onValueChange={v=>change({media_kind: v==="movie" || v==="series" ? v : undefined})}>
            <SelectItem value="">Movies and series</SelectItem>
            <SelectItem value="movie">Movies only</SelectItem>
            <SelectItem value="series">Series only</SelectItem>
          </SelectField>
        </Label>
        <fieldset className="event-list"><legend>Events</legend>{events.map(([id,label])=><Label key={id} className="check-label"><input type="checkbox" checked={editor.input.events.includes(id)} onChange={e=>change({
          events:e.target.checked?[...editor.input.events,id]:editor.input.events.filter(v=>v!==id),
          approval_filter:id==="request.approved" && !e.target.checked ? undefined : editor.input.approval_filter,
        })}/>{label}</Label>)}</fieldset>
        {editor.input.events.some(id=>id.startsWith("health.")) && <small>Service alerts include each connected Plex server. Alerts use its connection name.</small>}
        {editor.input.events.includes("request.approved") && (
          <Label>Approval notifications
            <SelectField value={editor.input.approval_filter ?? ""} onValueChange={v=>change({approval_filter:v==="manual" || v==="automatic" ? v : undefined})}>
              <SelectItem value="">All approvals</SelectItem>
              <SelectItem value="manual">Manual approvals only</SelectItem>
              <SelectItem value="automatic">Automatic approvals only</SelectItem>
            </SelectField>
          </Label>
        )}
        <Label className="check-label"><input type="checkbox" checked={editor.input.is_enabled} onChange={e=>change({is_enabled:e.target.checked})}/> Enable destination</Label>
        <p className="muted">Changes cancel queued deliveries for this destination. Only future matching events will be sent.</p>
    </EditorSheet>}
    {data&&<section className="source-section">
      <div className="section-title"><h2>Destinations</h2></div>
      {!destinations.length?<p className="muted">Choose a provider above to connect your first destination.</p>:<div className="connection-grid">{destinations.map(d=><article className="surface source connection-card" key={d.id}>
        <div className="source-heading"><div className="source-icon" aria-hidden="true"><AgentIcon provider={d.provider??"discord"}/></div><div><h3>{d.name}</h3><small>{agents[d.provider??"discord"].name} · {d.events?.length??0} events · {d.media_kind==="movie"?"Movies only":d.media_kind==="series"?"Series only":"Movies and series"}{d.approval_filter && " · "+d.approval_filter+" approvals only"}</small></div></div>
        <Badge className={`${d.is_enabled?"good":"warn"}`}>{d.is_enabled?"Enabled":"Disabled"}</Badge> <small>{d.receiver?"Receiver · "+d.receiver:"Credentials saved"}</small>
        <div className="actions">{remove===d.id?<><span>Remove destination?</span><Button className="danger" disabled={busy} onClick={()=>void removeDestination(d.id)}>Confirm removal</Button><Button variant="secondary" onClick={()=>setRemove(undefined)}>Cancel</Button></>:<><Button disabled={busy||!d.is_enabled} onClick={()=>void sendTest(d)}>Send test</Button><Button variant="secondary" disabled={busy} onClick={()=>open(d)}>Edit</Button><Button variant="secondary" disabled={busy} onClick={()=>setRemove(d.id)}>Remove</Button></>}</div>
      </article>)}</div>}
    </section>}
    {data&&<section className="surface table-section">
      <div className="table-toolbar"><div className="section-title"><h2>Delivery history</h2><Button variant="secondary" onClick={reload}>Refresh</Button></div><Label className="status-filter">Status<SelectField value={filter} onValueChange={next=>setFilter(next as Delivery["status"]|"")}><SelectItem value="">All</SelectItem><SelectItem value="queued">Queued</SelectItem><SelectItem value="delivered">Delivered</SelectItem><SelectItem value="failed">Failed</SelectItem><SelectItem value="cancelled">Cancelled</SelectItem></SelectField></Label></div>
      {deliveries.length?<div className="request-list">{deliveries.map(d=><article className="request-row" key={d.id}><div className="delivery-details"><h3>{d.title}</h3><small>{d.destination_name} · {eventLabel(d.event_type)} · {new Date(d.created_at).toLocaleString()}</small>{d.error&&<p className="notice error">{d.error}</p>}{d.status==="queued"&&d.next_attempt_at&&<small>Next attempt: {new Date(d.next_attempt_at).toLocaleString()}</small>}</div><div className="request-controls"><small>{d.attempts} {d.attempts===1?"attempt":"attempts"}</small><Badge className={`${d.status==="delivered"?"good":d.status==="failed"||d.status==="queued"?"warn":""}`}>{d.status}</Badge>{d.replay_of&&<small>Replay</small>}{d.can_replay&&<Button variant="secondary" disabled={busy} onClick={()=>void replay(d)}>Replay event</Button>}{d.can_retry&&<Button variant="secondary" disabled={busy} onClick={()=>void retry(d)}>Retry delivery</Button>}</div></article>)}</div>:<div className="empty"><strong>No {filter||""} deliveries yet</strong><p className="muted">Send a test or submit a media request.</p></div>}
    </section>}
    <p className="footnote">History shows the latest 250 deliveries; transient errors retry automatically. A timeout may result in a duplicate message.</p>
  </main>;
}
