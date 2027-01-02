"use client";

import { createContext, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { Play, Radio } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { Progress } from "@/components/ui/progress";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { PlaybackOptions } from "./playback-options";
import { conversionFor, playablePosition, streamConverted, type Conversion, type OutputOptions } from "./compatibility";
import { DirectPlay, PlaybackAccess, playbackTime } from "./playback";

type BufferState = components["schemas"]["TransferBuffer"];
type RequestState = components["schemas"]["MovieWatch"];
type Position = components["schemas"]["PlaybackProgress"];
type Target = {title:string;stream:components['schemas']['StreamTitle'];ticket?:string} | {title:string; transfer:string; privateView?:boolean} | {title:string; request:string; tmdb:number; season?:number; episode?:number};
export const StreamMode = createContext<string|undefined>(undefined);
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
  tracking:"Waiting for episode tracking", stream_approval:"Stream approval required", stream_disabled:"Early playback is disabled",
  checking:"Checking stream permissions", searching:"Searching Cask sources", expired:"Stream declined or expired",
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
  const [error,report]=useState("");
  const [approval,requestAccess]=useState<components["schemas"]["StreamTitle"]>();
  const stream="stream" in target?target.stream:approval;
  const temporary=!!stream&&!status?.retained;
  const ticket=useRef("stream" in target?target.ticket:undefined);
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
    const began=Date.now();
    async function poll(){
      const elapsed=Date.now()-began;
      let delay=elapsed<15000?800:elapsed<60000?1800:4000;
      try {
        const api=await authenticatedApiClient();
        const options={cache:"no-store" as const,signal:AbortSignal.any([signal,AbortSignal.timeout(12000)])};
        if(!id && stream){
          let active:components["schemas"]["StreamTicket"]|undefined;
          if(!ticket.current){
            show({state:"checking"});
            const {data,error}=await api.POST("/api/v1/streams",{...options,body:stream});
            if(signal.aborted)return;
            if(!data)return report(error?.detail??"Cannot open this stream.");
            ticket.current=data.id;
            active=data;
          }else{
            const {data}=await api.GET("/api/v1/streams",options);
            if(signal.aborted)return;
            if(!data)throw Error();
            active=data.items.find(t=>t.id===ticket.current);
          }
          warn(false);
          if(!active||active.state==="cancelled"||active.state==="declined"){show({state:"expired"});return;}
          if(active.state==="approved"){
            show({state:"searching"});
            const result=await api.POST("/api/v1/streams/{id}/start",{
              params:{path:{id:active.id}},signal:AbortSignal.any([signal,AbortSignal.timeout(105000)])
            });
            if(signal.aborted)return;
            if(!result.data?.transfer)return report(result.error?.detail??"Cannot prepare a matching release.");
            show(result.data);
            setID(result.data.transfer);
            return;
          }
          show({state:"pending"});delay=elapsed<15000?1000:4000;
        } else if (!id && "request" in target) {
          const query=target.episode?{season:String(target.season),episode:String(target.episode)}:undefined;
          const {data,response}=await api.PUT("/api/v1/requests/{id}/watch",{...options,params:{path:{id:target.request},query}});
          if(signal.aborted)return;
          if(!data && [403,404].includes(response.status))return report("This request or episode is unavailable.");
          if(!data)throw Error();
          show(data);
          warn(false);
          if(data.transfer){setID(data.transfer);return;}
          if(["stream_disabled","stream_approval","declined","rejected","cancelled","blocked","needs_review","import_failed","imported","available"].includes(data.state))return;
          if(data.hold || ["space_hold","approved","pending"].includes(data.state))delay=elapsed<20000?2000:10000;
          else if(elapsed<6000)delay=400;
          else if(data.state==="tracking")delay=elapsed<20000?2000:10000;
        } else if(id) {
          const {data}=await api.GET("/api/v1/playback/transfers/{id}",{...options,params:{path:{id}}});
          if(signal.aborted)return;
          if(!data)throw Error();
          setBuffer(data);
          warn(false);
          if(data.complete && !temporary)return;
          if(buffered(data))delay=8000;
          else if(elapsed<12000)delay=400;
        }
      } catch {if(signal.aborted)return;warn(true);delay=12000;}
      timer=setTimeout(poll,delay);
    }
    void poll();
    return ()=>{ controller.abort(); clearTimeout(timer); };
  },[target,id,attempt,stream,temporary]);

  async function dismiss(){
    if(closing.current)return;
    closing.current=true;
    setSaving(true);
    try { await Promise.race([finish.current(),new Promise(resolve=>setTimeout(resolve,2500))]); }
    finally {close();}
  }
  const ready=buffered(buffer);
  const phase=status?.state??"checking";
  const stopped=!!error || ["stream_disabled","stream_approval","expired","declined","rejected","cancelled","blocked","needs_review","import_failed"].includes(phase);
  const step=ready || library ? 3 : id || ["waiting","submitted","importing"].includes(phase)?2:
    ["monitoring","searching","queued","dispatching","retrying"].includes(phase)?1:0;
  const headline=error?"Stream unavailable":status?.hold==="storage"?"Waiting for free space":
    status?.hold==="release"?"Waiting for release":status?.hold==="scheduled"?"Waiting for the next search":
    status?.hold==="backoff"?"Source unavailable · Retry scheduled":states[phase]??"Checking request";
  return <Dialog open onOpenChange={open=>{if(!open)void dismiss();}}>
    <DialogContent className="watch-session" aria-describedby={undefined}
      style={{width:"94vw",maxWidth:ready?"64rem":"34rem",maxHeight:"92dvh",overflowY:"auto"}}>
      <DialogTitle style={{paddingRight:28,overflowWrap:"anywhere"}}>{target.title}</DialogTitle>
      <ol className="stream-steps" aria-label="Playback progress">
        {["Access","Search","Buffer","Play"].map((label,i)=><li key={label}
          aria-current={i===step?"step":undefined} data-phase={i<step?"complete":i===step?(stopped?"error":"active"):"pending"}>{label}</li>)}
      </ol>
      {!id && <div role="status">
        <strong>{headline}</strong>
        {error?<><p role="alert">{error}</p><Button onClick={()=>{report("");retry(n=>n+1);}}>Try again</Button></>:<>
          {phase==="searching" && <small>Looking for the best matching release using your configured quality and size limits.</small>}
          {phase==="monitoring" && !!status?.sources && <small>{status.sources} configured {status.sources===1?"source":"sources"} · {status.searches??0} searches completed</small>}
          {status?.next_check && <small>Next check <time dateTime={status.next_check}>{new Date(status.next_check).toLocaleString()}</time></small>}
        </>}
        {status?.message && <p>{status.message}</p>}
        {status?.progress!=null && <Progress value={100*status.progress} aria-label="Download progress"/>}
        {phase==="stream_approval" && "tmdb" in target &&
          <Button onClick={()=>requestAccess({kind:target.episode?"series":"movie",tmdb_id:target.tmdb,season:target.season,episode:target.episode})}>Request stream</Button>}
        {library && "tmdb" in target && <DirectPlay title={target.title} season={target.season} startEpisode={target.episode} lookup={(target.episode?"series-":"movie-")+target.tmdb}/>}
        {!stopped && !library && <small>{temporary?"Playback starts when enough pieces are verified. No library copy will be added.":"Leave this open to watch a supported transfer. Closing keeps your download request."}</small>}
      </div>}
      {id && !buffer && <small role="status">Release found · Checking video buffer…</small>}
      {buffer && <>
        <div className="watch-buffer">
          <Radio aria-hidden size={16}/>
          <strong>{buffer.complete?"Download complete":ready?"Streaming while downloading":"Buffering start and index"}</strong>
          <span>{Math.floor(buffer.progress*100)}% downloaded</span>
        </div>
        <Progress value={100*buffer.progress} aria-label="Download progress"/>
        <div className="watch-buffer">
          {buffer.peers!=null && !buffer.complete && <small>{buffer.peers===0?"Looking for peers":buffer.peers+" connected "+(buffer.peers===1?"peer":"peers")}</small>}
          {!!buffer.bytes && <span>{((buffer.downloaded??0)/1048576).toFixed(1)} / {(buffer.bytes/1048576).toFixed(1)} MiB</span>}
        </div>
        {!ready && <Progress value={100*buffer.verified/buffer.required} aria-label="Playback buffer"/>}
        {!ready && <small role="status">{buffer.verified}/{buffer.required} pieces verified · Playback starts when ready</small>}
      </>}
      {issue && <Button variant="secondary" onClick={()=>retry(n=>n+1)}>Connection interrupted · Check again</Button>}
      {!library && !ready && <label className="monitor-check"><input type="checkbox" checked={privateView} onChange={e=>setPrivate(e.target.checked)}/>Watch without saving progress</label>}
      {ready && <StreamingVideo id={id} temporary={temporary} matroska={buffer?.container==="mkv"} finish={finish} privateView={privateView} />}
      {saving && <small role="status">Closing player…</small>}
    </DialogContent>
  </Dialog>;
}

type Finish = {current:()=>Promise<void>};
function StreamingVideo({id,temporary,matroska,privateView,finish}:{id:string;temporary:boolean;matroska:boolean;privateView:boolean;finish:Finish}){
  const [converted,convert]=useState<Conversion>();
  const [direct,useOriginal]=useState(false);
  const transcode=direct?undefined:converted;
  const [options,setOptions]=useState<OutputOptions>({});
  const resumePlayback=useRef(true);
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
    async function readProgress(){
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
    }
    async function readFormat(){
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
    }
    void Promise.all([readProgress(),readFormat()]).then(()=>{if(!ctrl.signal.aborted)setLoaded(true);});
    return ()=>ctrl.abort();
  },[id,matroska,privateView]);

  useEffect(()=>{
    const node=video.current;
    if(!loaded || !node || !transcode)return;
    return streamConverted(node,id,transcode,position.current,()=>{
      fail(true);
      note("Conversion stopped. Retry when more pieces are available or try the original file.");
    },"transfers",options);
  },[loaded,transcode,id,attempt,options]);

  function save(node:HTMLVideoElement|null) {
    if(!node || !started.current || !Number.isFinite(node.duration) || node.duration<=0)return writes.current;
    const duration=node.duration, completed=node.ended;
    const seconds=completed?duration:Math.min(playablePosition(node,position.current),duration);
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
  function restart(original:boolean, next:OutputOptions=options){
    const node=video.current;
    resumePlayback.current=failure || !node?.paused;
    if(node && !failure){
      node.pause();
      void save(node);
      position.current=playablePosition(node,position.current);
    }
    started.current=false;
    setOptions(next);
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
        if(resumePlayback.current)void node.play().catch(()=>note("Press play to start."));
      }}
      onPlaying={()=>{started.current=true;last.current=Date.now();note("");}}
      onWaiting={()=>note("Waiting for verified pieces…")}
      onTimeUpdate={e=>{
        const node=e.currentTarget;
        if(started.current)position.current=playablePosition(node,position.current);
        if(!node.paused && Date.now()-last.current>=10000)void save(node);
      }}
      onPause={e=>{void save(e.currentTarget);}}
      onSeeked={e=>{if(e.currentTarget.paused)void save(e.currentTarget);}}
      onEnded={e=>{void save(e.currentTarget);note("Finished");}}
      onError={()=>{fail(true);note("The stream stopped or this browser cannot decode the video. Retry or use server conversion after import.");}}/>
    {transcode && <PlaybackOptions conversion={transcode} value={options} change={next=>restart(false,next)} original={false}/>}
    {converted && <div className="watch-buffer"><small>{direct?"Original file":"Server conversion · H.264 up to "+(options.quality??"720p")}</small>
      <Button size="sm" variant="secondary" onClick={()=>restart(!direct)}>{direct?"Use server conversion":"Try original"}</Button>
    </div>}
    {failure && <Button onClick={()=>restart(direct)}>
      <Play size={16}/>Retry from {playbackTime(position.current)}
    </Button>}
    <small role="status">{warning || message || (privateView?"Progress off":temporary?"Temporary stream · No library copy":"Your place follows the movie into your library.")}</small>
  </>;
}
