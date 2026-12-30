"use client";

import {useEffect, useRef, useState} from "react";
import {Button} from "@/components/ui/button";
import {authenticatedApiClient} from "@/lib/api-client";
import type {components} from "@/lib/generated/api";

type S=components["schemas"];
type Page=S["AccountWatchlist"];
type Change=S["AccountWatchlistChange"];
type Approval=S["WatchlistApproval"];
const path="/api/v1/discovery/watchlist/account";

export function useWatchAccount(){
  const [page,setPage]=useState<Page>();
  const [approval,setApproval]=useState<Approval>();
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const request=useRef(0);
  async function load(previous?:Page){
    const id=++request.current;
    setBusy(true);
    setError("");
    try{
      const api=await authenticatedApiClient();
      const {data,error}=await api.GET(path,{cache:"no-store",params:{query:{offset:previous?.items.length??0}}});
      if(id!==request.current)return;
      if(!data){setError(error?.detail??"Could not load your private watchlist.");return;}
      if(previous && (previous.link_id!==data.link_id || previous.checked!==data.checked)){
        void load();
        return;
      }
      setPage(previous?{...data,items:[...previous.items,...data.items]}:data);
    }catch{
      if(id===request.current)setError("Could not reach your private watchlist.");
    }finally{if(id===request.current)setBusy(false);}
  }
  useEffect(()=>{
    void load();
    return ()=>{request.current++};
  },[]);
  async function change(action:Change["action"]|"start"){
    if(busy)return;
    const id=++request.current;
    setBusy(true);
    setError("");
    try{
      const api=await authenticatedApiClient();
      if(action==="start"){
        const {data,error}=await api.POST("/api/v1/discovery/watchlist/account/approval",{});
        if(!data){setError(error?.detail??"Could not start TMDB approval.");return;}
        const target=new URL(data.approval_url);
        if(target.origin!=="https://www.themoviedb.org"||target.pathname!=="/auth/access")throw Error();
        setApproval(data);
      }else{
        const link_id=page?.link_id??approval?.link_id;
        if(!link_id)return;
        const {data,error}=await api.PUT(path,{body:{action,link_id}});
        if(!data){setError(error?.detail??"Could not update your connection.");return;}
        setPage(data);
        setApproval(undefined);
      }
    } catch {setError("Connection interrupted. Check your private watchlist before retrying.");}
    finally{if(id===request.current)setBusy(false);}
  }
  return {page,busy,error,approval,change,load};
}

type Account=ReturnType<typeof useWatchAccount>;

export function AccountControls({account,disabled}:{account:Account;disabled:boolean}){
  const {page,busy,error,approval,change,load}=account;
  const locked=busy||disabled;
  return <div className="list-follow">
    <strong>Private TMDB watchlist</strong>
    {error&&<p role="alert">{error}</p>}
    {page?.link_id?<><small>{page.total} titles. {page.checked&&"Last synced "+new Date(page.checked).toLocaleString()+". "}Next check {page.next&&new Date(page.next).toLocaleString()}.</small>
      {page.problem&&<p role="alert">{page.problem}</p>}
      <small>Disconnecting removes this shelf and its saved access token from Cask. Local bookmarks and requests stay. You can also revoke access in your TMDB account.</small>
      <div className="actions">
        <Button type="button" disabled={locked} onClick={()=>void change("refresh")}>Sync now</Button>
        <Button type="button" variant="secondary" disabled={locked} onClick={()=>void change("disconnect")}>Disconnect TMDB</Button>
      </div>
    </>:approval?<><small>Approve your own account in the new tab, then return here before {new Date(approval.expires).toLocaleTimeString()}. Keep this link private.</small>
      <a href={approval.approval_url} target="_blank" rel="noreferrer">Approve on TMDB</a>
      <div className="actions">
        <Button type="button" disabled={locked} onClick={()=>void change("connect")}>Finish connection</Button>
        <Button type="button" variant="secondary" disabled={locked} onClick={()=>void change("disconnect")}>Cancel connection</Button>
      </div>
    </>:<>
      <small>Show your private movies and TV shows on a separate shelf. This server stores your TMDB access token and refreshes daily. Cask only reads your lists. Syncing never requests a title.</small>
      {page?<Button type="button" variant="secondary" disabled={locked} onClick={()=>void change("start")}>Connect TMDB watchlist</Button>:
      <Button type="button" variant="secondary" disabled={locked} onClick={()=>void load()}>{busy?"Checking connection?":"Check connection"}</Button>}
    </>}
  </div>
}

export function MoreAccountTitles({account}:{account:Account}){
  const ref=useRef<HTMLButtonElement>(null);
  const {page,busy,error,load}=account;
  useEffect(()=>{
    if(!page||busy||error||!ref.current||typeof IntersectionObserver==="undefined")return;
    const observer=new IntersectionObserver(entries=>{
      if(entries.some(e=>e.isIntersecting)){
        observer.disconnect();
        void load(page);
      }
    },{rootMargin:"450px"});
    observer.observe(ref.current);
    return ()=>observer.disconnect();
  },[page,busy,error,load]);
  return <>
    {error&&<p role="alert">{error}</p>}
    <Button ref={ref} variant="secondary" disabled={busy} onClick={()=>void load(page)}>
      {busy?"Loading?":"More from TMDB"} ({page?.items.length} of {page?.total})
    </Button>
  </>;
}
