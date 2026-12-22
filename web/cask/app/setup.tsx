"use client";

import {useEffect,useState} from "react";
import {authenticatedApiClient} from "@/lib/api-client";
import type {components} from "@/lib/generated/api";
import Connections from "./connections";
import Acquisition from "./acquisition";
import Permissions from "./permissions";

type Settings=components["schemas"]["Settings"];
const steps=["Metadata","Media servers","Sources & clients","Permissions","Review"] as const;

export function TMDBHelp(){
  return <ol className="setup-instructions">
    <li><a href="https://www.themoviedb.org/signup" target="_blank" rel="noreferrer">Create a free TMDB account</a> or sign in to your existing account.</li>
    <li>Open <a href="https://www.themoviedb.org/settings/api" target="_blank" rel="noreferrer">Settings → API</a> and request a Developer credential for your non-commercial Cask installation.</li>
    <li>Copy the API Read Access Token (not the shorter API key) and paste it below.</li>
  </ol>;
}
export default function Setup({onFinish,onChanged}:{onFinish:()=>void;onChanged:()=>void}){
  const [step,setStep]=useState(0);
  const [settings,setSettings]=useState<Settings>();
  const [token,setToken]=useState("");
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const [summary,setSummary]=useState<{catalog:number;acquisition:number}>();
  const [refresh,setRefresh]=useState(0);
  useEffect(()=>{
    const controller=new AbortController();setError("");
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
        if(catalog.data&&acquisition.data)setSummary({catalog:catalog.data.connections?.length??0,acquisition:acquisition.data.items?.length??0});
        else setError("Could not verify all configured connections.");
      }catch{if(!controller.signal.aborted)setError("Could not reach Cask. Your saved configuration has not changed.");}
    })();
    return()=>controller.abort();
  },[step,refresh]);
  async function save(){
    setBusy(true);setError("");
    try{
      const c=await authenticatedApiClient();
      const {data,error}=await c.PUT("/api/v1/discovery/settings",{body:{token}});
      if(data){setSettings(data);setToken("");}
      else setError(error?.detail??"Could not verify your token.");
    }catch{setError("Could not reach the metadata service.");}finally{setBusy(false);}
  }
  function move(next:number){setToken("");setStep(next);}
  return <main className="library setup-wizard">
    <div className="heading-row"><div><h1>Make Cask yours</h1><p className="muted">Your owner account is ready. Configure what you need and skip what you don’t.</p></div><button className="secondary" onClick={onFinish}>Finish later</button></div>
    <nav aria-label="Setup steps" className="setup-steps">
      {steps.map((name,i)=><button type="button" key={name} className={step===i?"selected":""} aria-current={step===i?"step":undefined} disabled={busy} onClick={()=>move(i)}><span>{i+1}</span>{name}</button>)}
    </nav>
    {error&&<div className="notice error" role="alert">{error} <button className="secondary" disabled={busy} onClick={()=>setRefresh(v=>v+1)}>Retry</button></div>}
    {step===0&&<section className="surface editor setup-meta">
      <h2>Discover movies and series</h2>
      <p className="muted">Cask uses TMDB for artwork, release details and streaming information. Your own token keeps you in control.</p>
      {!settings?<p role="status">Checking metadata configuration…</p>:settings.configured?<div className="setup-ready"><span className="pill good">Configured</span><p>{settings.managed_by_environment?"Your TMDB credential was supplied by your deployment.":"Your TMDB credential is saved."}</p><p className="muted">You can browse Discover after setup.</p></div>:<form onSubmit={e=>{e.preventDefault();void save();}}>
        <TMDBHelp/>
        <label>TMDB read access token<input type="password" value={token} onChange={e=>setToken(e.target.value)} autoComplete="off" required maxLength={4096} /></label>
        <button disabled={busy}>{busy?"Verifying…":"Verify and save token"}</button>
        <p className="muted">Saved locally. Never returned to the browser or embedded in Cask’s image.</p>
      </form>}
    </section>}
    {step===1&&<Connections embedded onChanged={()=>{onChanged();setRefresh(v=>v+1);}}/>}
    {step===2&&<Acquisition embedded/>}
    {step===3&&<Permissions embedded initialSubject=""/>}
    {step===4&&<section className="surface editor">
      <h2>Ready to explore</h2>
      <div className="setup-review"><strong>Owner account</strong><span className="pill good">Ready</span><strong>Metadata</strong><span className={`pill ${settings?.configured?"good":""}`}>{settings?.configured?"Configured":settings?"Skipped":"Unknown"}</span><strong>Media connections</strong><span>{summary?summary.catalog+" configured":"Unknown"}</span><strong>Acquisition connections</strong><span>{summary?summary.acquisition+" configured":"Unknown"}</span></div>
      <p className="muted">All connections are optional. Existing media managers remain in control unless you explicitly enable delegation in Automation. Return to Setup any time.</p>
    </section>}
    <div className="setup-footer">
      <button className="secondary" disabled={step===0||busy} onClick={()=>move(step-1)}>Back</button>
      <small className="muted">Step {step+1} of {steps.length}</small>
      {step===steps.length-1?<button onClick={onFinish}>Open Cask</button>:<button disabled={busy} onClick={()=>move(step+1)}>{step===0&&!settings?.configured?"Skip for now":"Continue"}</button>}
    </div>
  </main>;
}
