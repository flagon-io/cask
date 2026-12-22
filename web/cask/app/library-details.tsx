"use client";

import { useEffect, useRef, useState } from "react";
import { Film, Tv, X } from "lucide-react";
import type { components } from "@/lib/generated/api";
import { authenticatedApiClient } from "@/lib/api-client";

type Item=components["schemas"]["Item"];
type Media=components["schemas"]["Media"];
type Source=components["schemas"]["Source"];

export function LibraryDetails({item,source,onClose}:{item:Item;source?:Source;onClose:()=>void}) {
  const dialog=useRef<HTMLDialogElement>(null);
  const [media,setMedia]=useState<Media>();
  const [loading,setLoading]=useState(!!item.tmdbId);
  const [failed,setFailed]=useState(false);
  useEffect(()=>{
    const node=dialog.current;
    node?.showModal();
    const controller=new AbortController();
    if(item.tmdbId)void(async()=>{
      try{
        const client=await authenticatedApiClient();
        const {data}=await client.GET("/api/v1/discovery/media/{kind}/{id}",{params:{path:{kind:item.kind,id:item.tmdbId!}},signal:controller.signal,cache:"no-store"});
        if(!controller.signal.aborted&&data)setMedia(data);
      }catch{/* Local library facts are still available without metadata. */}
      finally{if(!controller.signal.aborted)setLoading(false);}
    })();
    return ()=>{controller.abort();if(node?.open)node.close();};
  },[item]);
  const onServer=source?.kind==="plex"||source?.kind==="jellyfin"||source?.kind==="emby";
  const availability=onServer?"On media server":item.fileState==="has_files"?"Available":item.fileState==="no_files"?"Missing":"Unknown";
  return <dialog ref={dialog} className="title-dialog" aria-labelledby="library-detail-title" onCancel={e=>{e.preventDefault();onClose();}}>
    <div className="dialog-top"><small>{item.kind==="movie"?"Movie":"Series"}</small><button className="icon-button" aria-label="Close details" onClick={onClose}><X size={20}/></button></div>
    <div className="detail-grid">
      <div className="poster">{item.kind==="movie"?<Film size={32}/>:<Tv size={32}/>}
        {media?.posterUrl&&!failed&&<img src={media.posterUrl} alt="" referrerPolicy="no-referrer" onError={()=>setFailed(true)}/>}
      </div>
      <div className="detail-info">
        <h2 id="library-detail-title">{item.title}</h2>
        <p className="muted">{[item.year??media?.year,media?.runtimeMinutes?`${media.runtimeMinutes} min`:undefined,media?.seasonCount?`${media.seasonCount} seasons`:undefined].filter(Boolean).join(" · ")}</p>
        <span className={`pill ${onServer||item.fileState==="has_files"?"good":item.fileState==="no_files"?"warn":""}`}>{availability}</span>
        {loading?<p role="status" className="muted">Loading title details…</p>:media?.overview?<p>{media.overview}</p>:null}
        {media?.genres?.length?<p className="muted">{media.genres.join(" · ")}</p>:null}
        <dl className="library-facts">
          <dt>Library source</dt><dd>{source?.name??item.sourceId}</dd>
          {item.kind==="series"&&item.fileCount!==undefined&&<><dt>{source?.kind==="local"?"Video files":"Episodes reported"}</dt><dd>{item.fileCount}</dd></>}
          {item.tmdbId&&<><dt>TMDB</dt><dd><a href={`https://www.themoviedb.org/${item.kind==="movie"?"movie":"tv"}/${item.tmdbId}`} target="_blank" rel="noreferrer">{item.tmdbId}</a></dd></>}
          {item.tvdbId&&<><dt>TVDB</dt><dd>{item.tvdbId}</dd></>}
        </dl>
      </div>
    </div>
  </dialog>;
}
