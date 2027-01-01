"use client";

import { createContext, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { Play, Radio } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { Progress } from "@/components/ui/progress";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { conversionFor, streamConverted, type Conversion } from "./compatibility";
import { DirectPlay, PlaybackAccess, playbackTime } from "./playback";

type BufferState = components["schemas"]["TransferBuffer"];
type RequestState = components["schemas"]["MovieWatch"];
type Position = components["schemas"]["PlaybackProgress"];
type Target = {title:string; transfer:string; privateView?:boolean} | {title:string; request:string; tmdb:number};
export const WatchSession = createContext<((target:Target)=>void) | undefined>(undefined);

export function buffered(b?:BufferState):boolean {
  return !!b && b.required>0 && b.verified===b.required;
}

// Keep playback independent of the request list. A refresh, completed
// import, page change or disappearing Activity entry must not stop a stream.
export function WatchProvider({children}:{children:ReactNode}) {
  const { allowed }=useContext(PlaybackAccess);
  const [target,set]=useState<Target>();
  useEffect(()=>{ if(!allowed)set(undefined); },[allowed]);
  return <WatchSession.Provider value={allowed?set:undefined}>
    {children}
    {allowed && target && <WatchDialog target={target} close={()=>set(undefined)}/>}
  </WatchSession.Provider>;
}

const states:Record<string,string>={
  pending:"Waiting for approval", approved:"Approved · Waiting for a download rule",
  monitoring:"Looking for a matching release", queued:"Queued for download",
  dispatching:"Checking release", submitted:"Download submitted", retrying:"Retry scheduled",
  waiting:"Downloading", importing:"Importing to the library", space_hold:"Waiting for storage",
  declined:"Request declined", rejected:"Request denied", blocked:"Download blocked",
  needs_review:"Administrator review needed", cancelled:"Download cancelled",
  import_failed:"Import failed", available:"Available", imported:"Saved in your library",
};

function WatchDialog({target,close}:{target:Target;close:()=>void}) {
  const [status,show]=useState<RequestState>();
  const [id,setID]=useState("transfer" in target?target.transfer:"");
  const [buffer,setBuffer]=useState<BufferState>();
  const [issue,warn]=useState(false);
  const [attempt,retry]=useState(0);
  const [privateView,setPrivate]=useState('transfer' in target && !!target.privateView);
  const finish=useRef<()=>Promise<void>>(async()=>{});
  const closing=useRef(false);
  const [saving,setSaving]=useState(false);
  const library=status?.state==="imported" || status?.state==="available";
  useEffect(()=>{
    const controller=new AbortController();
    const {signal}=controller;
    let timer:ReturnType<typeof setTimeout>;
    async function poll(){
      let delay=4000;
      try {
        const api=await authenticatedApiClient();
        const options={cache:"no-store" as const,signal:AbortSignal.any([signal,AbortSignal.timeout(12000)])};
        if (!id && "request" in target) {
          const {data}=await api.GET("/api/v1/requests/{id}/watch",{...options,params:{path:{id:target.request}}});
          if(signal.aborted)return;
          if(!data)throw Error();
          show(data);
          warn(false);
          if(data.transfer){setID(data.transfer);return;}
          if(["declined","rejected","cancelled","blocked","needs_review","import_failed","imported","available"].includes(data.state))return;
          if(["monitoring","space_hold","approved"].includes(data.state))delay=15000;
        } else if(id) {
          const {data}=await api.GET("/api/v1/playback/transfers/{id}",{...options,params:{path:{id}}});
          if(signal.aborted)return;
          if(!data)throw Error();
          setBuffer(data);
          warn(false);
          if(data.complete)return;
          if(buffered(data))delay=8000;
        }
      } catch {if(signal.aborted)return;warn(true);delay=12000;}
      timer=setTimeout(poll,delay);
    }
    void poll();
    return ()=>{ controller.abort(); clearTimeout(timer); };
  },[target,id,attempt]);

  async function dismiss(){
    if(closing.current)return;
    closing.current=true;
    setSaving(true);
    try { await Promise.race([finish.current(),new Promise(resolve=>setTimeout(resolve,2500))]); }
    finally {close();}
  }
  const ready=buffered(buffer);
  return <Dialog open onOpenChange={open=>{if(!open)void dismiss();}}>
    <DialogContent className="watch-session" aria-describedby={undefined}
      style={{width:"94vw",maxWidth:ready?"64rem":"34rem",maxHeight:"92dvh",overflowY:"auto"}}>
      <DialogTitle style={{paddingRight:28,overflowWrap:"anywhere"}}>{target.title}</DialogTitle>
      {!id && <div role="status">
        <strong>{status ? states[status.state] ?? status.state : "Checking request…"}</strong>
        {status?.message && <p>{status.message}</p>}
        {status?.progress!=null && <Progress value={100*status.progress} aria-label="Download progress"/>}
        {library && "tmdb" in target && <DirectPlay title={target.title} lookup={"movie-"+target.tmdb}/>}
        {!library && <small>Leave this open to start a supported Cask Torrent stream when ready. Closing keeps your request in Requests.</small>}
      </div>}
      {id && !buffer && <small>Checking video buffer…</small>}
      {buffer && <>
        <div className="watch-buffer">
          <Radio aria-hidden size={16}/>
          <strong>{buffer.complete?"Download complete":ready?"Streaming while downloading":"Buffering start and index"}</strong>
          <span>{Math.floor(buffer.progress*100)}% downloaded</span>
        </div>
        <Progress value={100*buffer.progress} aria-label="Download progress"/>
        {!ready && <small role="status">{buffer.verified}/{buffer.required} pieces verified · Playback starts when ready</small>}
      </>}
      {issue && <Button variant="secondary" onClick={()=>retry(n=>n+1)}>Connection interrupted · Check again</Button>}
      {!library && !ready && <label className="monitor-check"><input type="checkbox" checked={privateView} onChange={e=>setPrivate(e.target.checked)}/>Watch without saving progress</label>}
      {ready && <StreamingVideo id={id} matroska={buffer?.container==="mkv"} finish={finish} privateView={privateView} />}
      {saving && <small role="status">Closing player…</small>}
    </DialogContent>
  </Dialog>;
}

type Finish = {current:()=>Promise<void>};
function StreamingVideo({id,matroska,privateView,finish}:{id:string;matroska:boolean;privateView:boolean;finish:Finish}){
  const [converted,convert]=useState<Conversion>();
  const [direct,useOriginal]=useState(false);
  const transcode=direct?undefined:converted;
  const [loaded,setLoaded]=useState(false);
  const [failure,fail]=useState(false);
  const [attempt,retry]=useState(0);
  const [message,note]=useState("");
  const [warning,alert]=useState("");
  const video=useRef<HTMLVideoElement>(null);
  const position=useRef(0);
  const saved=useRef<Position | undefined>(undefined);
  const writes=useRef(Promise.resolve());
  const last=useRef(0);
  const started=useRef(false);
  const stopped=useRef(false);
  useEffect(()=>{
    const ctrl=new AbortController();
    void (async()=>{
      try {
        const api=await authenticatedApiClient();
        const {data}=await api.GET("/api/v1/playback/transfers/{id}/progress",{
          cache:"no-store",signal:AbortSignal.any([ctrl.signal,AbortSignal.timeout(8000)]),params:{path:{id}}
        });
        if(!data)throw Error();
        if(ctrl.signal.aborted)return;
        saved.current=data.progress;
        position.current=data.progress && !data.progress.completed ? data.progress.seconds : 0;
      } catch {
        if(ctrl.signal.aborted)return;
        stopped.current=true;
        if(!privateView)alert("Saved position unavailable. Progress is off for this stream.");
      }
      if(matroska){
        try {
          const api=await authenticatedApiClient();
          const {data}=await api.GET("/api/v1/playback/transfers/{id}/format",{
            cache:"no-store",signal:AbortSignal.any([ctrl.signal,AbortSignal.timeout(10000)]),params:{path:{id}}
          });
          if(ctrl.signal.aborted)return;
          if(data)convert(conversionFor(data));
        } catch {
          if(ctrl.signal.aborted)return;
          // Fall back to the browser when the probe or converter is unavailable.
        }
      }
      setLoaded(true);
    })();
    return ()=>ctrl.abort();
  },[id,matroska,privateView]);

  useEffect(()=>{
    const node=video.current;
    if(!loaded || !node || !transcode)return;
    return streamConverted(node,id,transcode,position.current,()=>{
      fail(true);
      note("Conversion stopped. Retry when more pieces are available or try the original file.");
    },"transfers");
  },[loaded,transcode,id,attempt]);

  function save(node:HTMLVideoElement|null) {
    if(!node || !started.current || !Number.isFinite(node.duration) || node.duration<=0)return writes.current;
    const duration=node.duration, completed=node.ended;
    const seconds=completed?duration:Math.min(node.currentTime,duration);
    if(!Number.isFinite(seconds)||seconds<=0)return writes.current;
    position.current=seconds;
    last.current=Date.now();
    if(privateView||stopped.current)return writes.current;
    writes.current=writes.current.then(async()=>{
      if(stopped.current)return;
      const old=saved.current;
      if(old?.seconds===seconds&&old.completed===completed)return;
      const api=await authenticatedApiClient();
      const {data,response}=await api.PUT("/api/v1/playback/transfers/{id}/progress",{
        params:{path:{id}},body:{revision:old?.revision??0,seconds,duration,completed},
        keepalive:true,signal:AbortSignal.timeout(8000)
      });
      if(response.status===409){
        stopped.current=true;
        alert("Progress changed elsewhere. Reopen the movie to sync.");
      } else if(data){saved.current=data;alert("");}
      else throw Error();
    }).catch(()=>alert("Could not save progress. Playback will continue."));
    return writes.current;
  }
  useEffect(()=>{
    const leave=()=>{void save(video.current);};
    finish.current=()=>{video.current?.pause();return save(video.current);};
    window.addEventListener("pagehide",leave);
    return ()=>{window.removeEventListener("pagehide",leave);};
  },[id,finish,privateView]);
  function restart(original:boolean){
    started.current=false;
    note("");
    fail(false);
    useOriginal(original);
    retry(n=>n+1);
  }
  if(!loaded)return <small>{matroska?"Checking playback format…":"Checking saved position…"}</small>;
  return <>
    <video ref={video} key={attempt} aria-label="Cask transfer player" controls playsInline preload="auto"
      style={{width:"100%",maxHeight:"60dvh",background:"black",borderRadius:8}}
      src={transcode?undefined:`/api/v1/playback/transfers/${id}/stream`}
      onLoadedMetadata={e=>{
        const node=e.currentTarget;
        if(position.current>0 && position.current<node.duration)node.currentTime=position.current;
        void node.play().catch(()=>note("Press play to start."));
      }}
      onPlaying={()=>{started.current=true;last.current=Date.now();note("");}}
      onWaiting={()=>note("Waiting for verified pieces…")}
      onTimeUpdate={e=>{
        const node=e.currentTarget;
        if(started.current && !node.seeking && node.currentTime>0)position.current=node.currentTime;
        if(!node.paused && Date.now()-last.current>=10000)void save(node);
      }}
      onPause={e=>{void save(e.currentTarget);}}
      onEnded={e=>{void save(e.currentTarget);note("Finished");}}
      onError={()=>{fail(true);note("The stream stopped or this browser cannot decode the video. Retry or use server conversion after import.");}}/>
    {converted && <div className="watch-buffer"><small>{direct?"Original file":"Server conversion · H.264 up to 720p"}</small>
      <Button size="sm" variant="secondary" onClick={()=>restart(!direct)}>{direct?"Use server conversion":"Try original"}</Button>
    </div>}
    {failure && <Button onClick={()=>restart(direct)}>
      <Play size={16}/>Retry from {playbackTime(position.current)}
    </Button>}
    <small role="status">{warning || message || (privateView?"Progress off":"Your place follows the movie into your library.")}</small>
  </>;
}
