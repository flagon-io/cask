"use client";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Badge } from "@/components/ui/badge";

import {useEffect,useState} from "react";
import {authenticatedApiClient} from "@/lib/api-client";
import type {components} from "@/lib/generated/api";
import { MediaFolders } from "./media-folders";
import Connections from "./connections";
import Acquisition from "./acquisition";
import Permissions from "./permissions";

type Settings=components["schemas"]["Settings"];
const steps=["Metadata","Downloads","Library","Permissions","Review"] as const;

export function TMDBHelp(){
  return <ol className="setup-instructions">
    <li><a href="https://www.themoviedb.org/signup" target="_blank" rel="noreferrer">Create a free TMDB account</a> or sign in to your existing account.</li>
    <li>Open <a href="https://www.themoviedb.org/settings/api" target="_blank" rel="noreferrer">Settings → API</a> and request a Developer credential for your non-commercial Cask installation.</li>
    <li>Copy the API Read Access Token (not the shorter API key) and paste it below.</li>
  </ol>;
}
export default function Setup({subject,onFinish,onChanged}:{subject:string;onFinish:()=>void;onChanged:()=>void}){
  const progressKey = "cask.setup.step." + subject;
  const [step,setStep]=useState(() => {
    try {
      const index = Number(localStorage.getItem(progressKey));
      if (Number.isInteger(index) && index >= 0 && index < steps.length) return index;
    } catch { /* Private browsing may disable storage. */ }
    return 0;
  });
  const [settings,setSettings]=useState<Settings>();
  const [token,setToken]=useState("");
  const [editingToken,setEditingToken]=useState(false);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const [summary,setSummary]=useState<{catalog:number;acquisition:number;managersLocked:boolean;clientsLocked:boolean}>();
  const [refresh,setRefresh]=useState(0);
  useEffect(()=>{
    const controller=new AbortController();setError("");setSummary(undefined);
    void(async()=>{
      try{
        const c=await authenticatedApiClient();
        const [metadata,catalog,acquisition]=await Promise.all([
          c.GET("/api/v1/discovery/settings",{cache:"no-store",signal:controller.signal}),
          c.GET("/api/v1/catalog/connections",{cache:"no-store",signal:controller.signal}),
          c.GET("/api/v1/acquisition/connections",{cache:"no-store",signal:controller.signal}),
        ]);
        if(controller.signal.aborted)return;
        if(metadata.data)setSettings(metadata.data);else setError(metadata.error?.detail??"Could not load metadata settings.");
        if(catalog.data&&acquisition.data)setSummary({managersLocked:!!catalog.data.managers_read_only,clientsLocked:!!acquisition.data.clients_read_only,catalog:catalog.data.connections?.length??0,acquisition:acquisition.data.items?.length??0});
        else setError("Could not verify all configured connections.");
      }catch{if(!controller.signal.aborted)setError("Could not reach Cask. Your saved configuration has not changed.");}
    })();
    return()=>controller.abort();
  },[step,refresh]);
  async function save(value=token){
    setBusy(true);setError("");
    try{
      const c=await authenticatedApiClient();
      const {data,error}=await c.PUT("/api/v1/discovery/settings",{body:{token:value}});
      if(data){setSettings(data);setToken("");setEditingToken(false);}
      else setError(error?.detail??"Could not verify your token.");
    }catch{setError("Could not reach the metadata service.");}finally{setBusy(false);}
  }
  function move(next:number) {
    try { localStorage.setItem(progressKey, String(next)); } catch { /* Optional progress only. */ }
    setToken(""); setEditingToken(false); setStep(next);
    window.scrollTo(0, 0);
  }
  function complete() {
    try { localStorage.removeItem(progressKey); } catch { /* Storage is optional. */ }
    onFinish();
  }
  return <main className="library setup-wizard">
    <div className="heading-row"><div><h1>Configure Cask</h1><p className="muted">Connect the services you need. Everything here is optional and can be changed later.</p></div><Button variant="secondary" disabled={busy} onClick={onFinish}>Finish later</Button></div>
    <nav aria-label="Setup steps" className="setup-steps">
      {steps.map((name,i)=><Button type="button" key={name} className={step===i?"selected":""} aria-current={step===i?"step":undefined} disabled={busy} onClick={()=>move(i)}><span>{i+1}</span>{name}</Button>)}
    </nav>
    {error&&<div className="notice error" role="alert">{error} <Button variant="secondary" disabled={busy} onClick={()=>setRefresh(v=>v+1)}>Retry</Button></div>}
    {summary?.clientsLocked && summary.managersLocked && <p className="notice" role="status">
      Manager writes and new downloads are blocked. To compare an existing stack, skip Metadata and Downloads and add Plex, Radarr or Sonarr under Library. Check media mount permissions separately.
    </p>}
    {step===0&&<section className="surface editor setup-meta">
      <h2>Media metadata</h2>
      <p className="muted">Connect TMDB to browse movies, series, artwork, and streaming services.</p>
      {!settings?<p role="status">Checking metadata configuration…</p>:settings.configured&&!editingToken?<div className="setup-ready"><p>{settings.managed_by_environment?"Your TMDB credential was supplied by your deployment.":"Your TMDB credential is saved."}</p>{!settings.managed_by_environment&&<div className="actions"><Button variant="secondary" disabled={busy} onClick={()=>setEditingToken(true)}>Change token</Button><Button variant="secondary" disabled={busy} onClick={()=>{if(window.confirm("Disconnect TMDB? Existing requests will be retained."))void save("");}}>Disconnect</Button></div>}</div>:<form onSubmit={e=>{e.preventDefault();void save();}}>
        <TMDBHelp/>
        <Label>TMDB read access token<Input type="password" value={token} onChange={e=>setToken(e.target.value)} autoComplete="off" required maxLength={4096} /></Label>
        <div className="actions"><Button disabled={busy}>{busy?"Verifying…":"Verify and save token"}</Button>{editingToken&&<Button type="button" variant="secondary" disabled={busy} onClick={()=>{setEditingToken(false);setToken("");}}>Cancel</Button>}</div>
        <p className="muted">Saved locally. Never returned to the browser or embedded in Cask’s image.</p>
      </form>}
    </section>}
    {step===1&&<Acquisition embedded/>}
    {step===2&&<><MediaFolders admin setup/><Connections embedded onChanged={()=>{onChanged();setRefresh(v=>v+1);}}/></>}
    {step===3&&<Permissions embedded initialSubject=""/>}
    {step===4&&<section className="surface editor">
      <h2>Configuration review</h2>
      <div className="setup-review"><strong>Owner account</strong><Badge className="good">Ready</Badge><strong>Metadata</strong><Badge className={`${settings?.configured?"good":""}`}>{settings?.configured?"Configured":settings?"Skipped":"Unknown"}</Badge><strong>Media connections</strong><span>{summary?summary.catalog+" configured":"Unknown"}</span><strong>Acquisition connections</strong><span>{summary?summary.acquisition+" configured":"Unknown"}</span></div>
      {summary && <div className="setup-review"><strong>Radarr and Sonarr</strong><span>{summary.managersLocked?"Writes blocked":"Check delegation settings"}</span><strong>Download clients</strong><span>{summary.clientsLocked?"Submissions blocked":"Check client permissions"}</span></div>}
      {summary && !summary.clientsLocked && <p className="muted">New libraries start watching media folders automatically. For hands-free movie imports, configure a source and a download client, then enable a movie rule in Settings → Automation.</p>}
    </section>}
    <div className="setup-footer">
      <Button variant="secondary" disabled={step===0||busy} onClick={()=>move(step-1)}>Back</Button>
      <small className="muted">Step {step+1} of {steps.length}</small>
      {step===steps.length-1?<Button onClick={complete}>Open Cask</Button>:<Button disabled={busy} onClick={()=>move(step+1)}>{step===0&&!settings?.configured?"Skip for now":"Continue"}</Button>}
    </div>
  </main>;
}
