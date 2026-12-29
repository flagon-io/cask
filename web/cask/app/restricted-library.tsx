"use client";

import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { LockKeyhole, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Panel } from "@/components/ui/panel";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import "./local-collections.css";

type Schema = components["schemas"];
type Watch = Schema["RestrictedWatch"];
const labels = {available:"Available",missing:"Missing",conflict:"Check files",unmatched:"No provider tag"};

export function RestrictedLibrary() {
  const [allowed,setAllowed]=useState(false);
  const [open,setOpen]=useState(false);
  useEffect(()=>{
    const controller=new AbortController();
    void authenticatedApiClient().then(api=>api.GET("/api/v1/catalog/restricted/access",{
      cache:"no-store",signal:controller.signal,
    })).then(({data})=>{
      if(!controller.signal.aborted)setAllowed(!!data?.enabled);
    }).catch(()=>{});
    function close(){setOpen(false)}
    document.addEventListener("visibilitychange",close);
    window.addEventListener("pagehide",close);
    return ()=>{
      controller.abort();
      document.removeEventListener("visibilitychange",close);
      window.removeEventListener("pagehide",close);
    };
  },[]);
  if(!allowed)return null;
  return <>
    <Button variant="ghost" aria-label="Restricted library" title="Restricted library" onClick={()=>setOpen(true)}>
      <LockKeyhole size={17}/>
    </Button>
    {open&&createPortal(<PrivateBrowser close={()=>setOpen(false)}/>,document.body)}
  </>;
}

// The component owns all private fields. Closing it drops the search, titles
// and form inputs without touching the normal library or browser history.
function PrivateBrowser({close}:{close:()=>void}) {
  const dialog=useRef<HTMLDialogElement>(null);
  const [request,setRequest]=useState({query:"",offset:0,missing:false});
  const [query,setQuery]=useState("");
  const [page,setPage]=useState<Schema["RestrictedPage"]>();
  const [busy,setBusy]=useState(true);
  const [error,setError]=useState("");
  useEffect(()=>{dialog.current?.showModal()},[]);
  useEffect(()=>{
    const controller=new AbortController();
    const {signal}=controller;
    setBusy(true);
    setError("");
    void authenticatedApiClient().then(api=>api.POST("/api/v1/catalog/restricted/search",{
      body:request,cache:"no-store",signal,
    })).then(({data})=>{
      if(signal.aborted)return;
      if(!data)throw Error();
      setPage(data);
    }).catch(()=>{
      if(!signal.aborted){setPage(undefined);setError("Could not scan this library. Check the mount and access settings.")}
    }).finally(()=>{if(!signal.aborted)setBusy(false)});
    return ()=>controller.abort();
  },[request]);

  async function update(input:Omit<Watch,"revision">,form?:HTMLFormElement) {
    if(!page||busy)return;
    setBusy(true);
    setError("");
    try {
      const api=await authenticatedApiClient();
      const {data,response}=await api.PUT("/api/v1/catalog/restricted/watches",{body:{...input,revision:page.revision}});
      if(!data){
        if(response.status===403)setPage(undefined);
        setError(response.status===412?"The list changed. Scan again before editing.":response.status===409?"The watchlist holds up to 500 titles.":"Check the provider, UUID, title and access settings.");
        setBusy(false);
        return;
      }
      form?.reset();
      setQuery("");
      setRequest({query:"",offset:0,missing:false});
    } catch {
      setError("Change unconfirmed. Scan again to check your watchlist.");
      setBusy(false);
    }
  }
  return <Panel className="collection-browser" ref={dialog} onClose={close} aria-label="Restricted library">
    <header>
      <div><small>PRIVATE INVENTORY</small><h2>Restricted library</h2></div>
      <Button variant="ghost" aria-label="Close restricted library" onClick={close}><X size={18}/></Button>
    </header>
    <p>Titles stay out of shared search, requests and notifications. Watches check local files each time you scan.</p>
    <form className="collection-search" autoComplete="off" onSubmit={event=>{
      event.preventDefault();setRequest({...request,offset:0,query:query.trim()});
    }}>
      <Input type="search" autoComplete="off" spellCheck={false} maxLength={120}
        aria-label="Search private titles" placeholder="Title, studio or ID" value={query}
        onChange={event=>setQuery(event.target.value)}/>
      <Button disabled={busy}>{busy?"Scanning...":"Scan and search"}</Button>
      <label><input type="checkbox" checked={request.missing} disabled={busy}
        onChange={e=>setRequest({query:query.trim(),offset:0,missing:e.target.checked})}/> Missing watches ({page?.missing??0})</label>
    </form>
    {error&&<p role="alert">{error}</p>}
    {page&&<>
      <details className="publication-watches">
        <summary>Track a private title</summary>
        <p>Label files like Studio/Title {"{stashdb-UUID}"}.mkv or use a tpdb tag. Each provider has its own list.</p>
        <form autoComplete="off" onSubmit={event=>{
          event.preventDefault();
          const fields=new FormData(event.currentTarget);
          void update({provider:fields.get("provider")==="tpdb"?"tpdb":"stashdb",provider_id:String(fields.get("id")).trim(),title:String(fields.get("title")).trim(),follow:true},event.currentTarget);
        }}>
          <fieldset><legend>Provider</legend>
            <label><input type="radio" name="provider" value="stashdb" defaultChecked/>StashDB</label>
            <label><input type="radio" name="provider" value="tpdb"/>TPDB</label>
          </fieldset>
          <label>Private title<Input name="title" maxLength={200} spellCheck={false} required/></label>
          <label>Provider UUID<Input name="id" maxLength={36} spellCheck={false} required/></label>
          <Button type="submit" disabled={busy}>Add private watch</Button>
        </form>
      </details>
      <ul aria-busy={busy}>
        {page.items.map((item,i)=><li key={i}>
          <div className="min-w-0"><strong>{item.title}</strong>
            <small>{[item.studio,item.provider,item.provider_id].filter(Boolean).join(" / ")}</small>
            <small>{item.files} {item.files===1?"file":"files"}</small>
          </div>
          <div className="grid gap-2">
            <span>{labels[item.status]}</span>
            {item.provider_id&&item.provider&&<Button variant="secondary" disabled={busy}
              onClick={()=>update({provider:item.provider==="tpdb"?"tpdb":"stashdb",provider_id:item.provider_id!,title:item.title,follow:!item.watched})}>
              {item.watched?"Unfollow":"Follow"}</Button>}
          </div>
        </li>)}
      </ul>
      <footer>
        <Button variant="secondary" disabled={busy||request.offset===0} onClick={()=>setRequest({...request,offset:request.offset-50})}>Previous</Button>
        <span aria-live="polite">{page.total?request.offset+1+"-"+(request.offset+page.items.length)+" of "+page.total:"No matches"}</span>
        <Button variant="secondary" disabled={busy||request.offset+50>=page.total} onClick={()=>setRequest({...request,offset:request.offset+50})}>Next</Button>
      </footer>
    </>}
  </Panel>;
}
