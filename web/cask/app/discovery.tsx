"use client";
import { pageLinks, type PageLinks } from "@/lib/api-client";
import { Panel } from "@/components/ui/panel";
import { HomeActivity, type ActivityProps } from "./home-activity";
import { useWatchlist, SaveTitle, WatchlistError } from "./watchlist";
import { BlockAction } from "./blocklist";
import { MovieDates, windowLabels } from "./movie-dates";
import { DelugeRequestWatch, FindInDeluge } from "./deluge-import";
import { RequestConversation } from "./request-conversation";
import { RequestEpisodes } from "./request-episodes";
import { BrowserAlerts } from "./browser-alerts";
import { RequestUsage } from "./request-limits";
import { SelectField, SelectItem } from "@/components/ui/select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Badge } from "@/components/ui/badge";
import { ExploreSkeleton, Rows, Lines } from "./skeletons";

import { TransferPreview } from "./torrent-preview";
import { DirectPlay, RequestPlayback } from "./playback";
import { Players } from "./library-details";
import { StreamRequests, StreamPicker } from "./streams";
import { WatchSession, StreamMode } from "./watch-session";
import { useContext, useEffect, useRef, useState } from "react";
import { authenticatedApiClient } from "@/lib/api-client";
import { FileInspections } from "./file-inspections";
import { MoviePartRepair } from "./movie-part-repair";
import { TorrentVideos } from "./torrent-videos";
import { FollowTorrent } from "./follow-torrent";
import type { RequestMode } from "./permissions";
import { MonitorDialog, type MovieSelection } from "./monitors";
import { ConversionQueue } from "./conversion-queue";
import { MovieImport, RequestFileCheck } from "./movie-import";
import { ReleasePicker } from "./release-picker";
import { TMDBHelp } from "./setup";
import { Explore, Poster } from "./explore";
import { CollectionPicker } from "./collection";
import { RequestSubtitles, ruleName, type Rule } from "./subtitle-profiles";
import { Related, type RelatedPage } from "./related";
import { ChevronLeft, X, Layers, ChevronRight } from "lucide-react";
import type { components } from "@/lib/generated/api";

type Media = components["schemas"]["Media"];

type RequestList = components["schemas"]["RequestList"];
type Request = components["schemas"]["Request"];
type Kind = Media["kind"];

type Decision = components["schemas"]["Decision"]["status"];

function seasonName(n:number) {
  return n === 0 ? "Specials" : "Season " + n;
}

function EpisodeProgress({progress:p}:{progress:NonNullable<Request["episode_progress"]>}) {
  const counts = [
    p.searching && p.searching+" searching",
    p.active && p.active+" in progress",
    p.submitted && p.submitted+" submitted",
    p.upcoming && p.upcoming+" upcoming",
    p.paused && p.paused+" paused",
    p.attention && p.attention+" need review",
    p.following && "Following new episodes",
  ].filter(Boolean);
  return <div className="episode-progress">
    {p.tracked>0&&<>
      <small>{p.available} of {p.tracked} tracked episodes available</small>
      <progress aria-label="Tracked episodes available" value={p.available} max={p.tracked}/>
    </>}
    {counts.length>0&&<small>{counts.join(" · ")}</small>}
  </div>;
}

function Credits() {
  const [failed,setFailed]=useState(false);
  return <footer className="credits" aria-label="Credits">
    <a href="https://www.themoviedb.org" target="_blank" rel="noreferrer">
      {failed ? "TMDB" : <img src="https://www.themoviedb.org/assets/2/v4/logos/v2/blue_square_2-d537fb228cf3ded904ef09b136fe3fec72548ebc1fea3fbbd1ad9e36364db38b.svg" alt="TMDB" width="55" height="40" referrerPolicy="no-referrer" onError={()=>setFailed(true)} />}
    </a>
    <small>This product uses the TMDB API but is not endorsed or certified by TMDB.</small>
  </footer>;
}

function Availability({media}: {media:Media}) {
  if(!media.availability||media.availability==="no_match")return null;
  return <Badge className={`${media.availability==="on_server"?"good":media.availability==="unknown"?"warn":""}`}>{{on_server:"Available",managed:"Tracked",no_match:"Not in library",unknown:"Availability unknown"}[media.availability]}</Badge>;
}
const mediaKey=(media:Media)=>`${media.kind}:${media.tmdbId}`;
export default function Discovery({ viewer,onLibrary, onRequests,onWanted,onSources }: ActivityProps & { onRequests: () => void;onWanted:()=>void;onSources:()=>void }) {
  const play=useContext(WatchSession);
  const {admin}=viewer;
  const [region, setRegion] = useState(() => {
    try {
      const saved = localStorage.getItem("cask.streaming.region");
      if (saved && /^[A-Z]{2}$/.test(saved)) return saved;
    } catch {}
    return "US";
  });
  const watch=useWatchlist();
 const [monitor,setMonitor]=useState<Media>();
  const [selection,setSelection]=useState<MovieSelection>();
  const onMonitorMovies=admin ? setSelection : undefined;
  const [configured, setConfigured] = useState<boolean>();
  const [settingsError, setSettingsError] = useState("");
  const [token, setToken] = useState("");
  const [saving, setSaving] = useState(false);
  const [notice, setNotice] = useState("");
  const [pending, setPending] = useState<number>();
  const [requested, setRequested] = useState<Record<string,string>>({});
  const [streamMode,setStreamMode]=useState<RequestMode>();
  const [standard,setPolicy]=useState<RequestMode>();
  const [fourK,setFourK]=useState<RequestMode>();
  const [uhd,chooseUHD]=useState(false);
  const requestQuality = fourK ? (uhd || standard==="disabled" ? "4k" : "standard") : undefined;
  const policy = requestQuality==="4k" ? fourK : standard;
  const [collection,setCollection]=useState<Media>();
  const [trail, setTrail] = useState<{ media: Media; page: RelatedPage }[]>([]);
  const [initialPage, setInitialPage] = useState<RelatedPage>();
  const [selected,setSelected]=useState<Media>();
  const [season,setSeason]=useState<number>();
  const [batch,setBatch]=useState<number[]>();
  const [subtitles,setSubtitles]=useState<Rule[]>([]);
  const [detail,setDetail]=useState<Media>();
  const [detailError,setDetailError]=useState("");
  const [detailLoading,setDetailLoading]=useState(false);
  const dialog=useRef<HTMLDialogElement>(null);
  useEffect(()=>{
    if(!selected)return;
    const node=dialog.current;
    if(node&&!node.open)node.showModal();
    const controller=new AbortController();
    chooseUHD(false);setSubtitles([]);setBatch(undefined);setSeason(undefined);setDetail(selected);setDetailLoading(true);setDetailError("");
    void (async()=>{
      try {
        const c=await authenticatedApiClient();
        const {data,error}=await c.GET("/api/v1/discovery/media/{kind}/{id}",{params:{path:{kind:selected.kind,id:selected.tmdbId},query:{region:selected.kind==="movie"?region:undefined}},signal:controller.signal,cache:"no-store"});
        if(controller.signal.aborted)return;
        if(data)setDetail(data);else setDetailError(error?.detail??"Could not load title details.");
      } catch {if(!controller.signal.aborted)setDetailError("Could not load title details.");}
      finally {if(!controller.signal.aborted)setDetailLoading(false);}
    })();
    return ()=>{controller.abort();if(node?.open)node.close();};
  },[selected,region]);
  useEffect(() => {
    let active = true;
    authenticatedApiClient().then(c => c.GET("/api/v1/discovery/settings",{cache:"no-store"}))
      .then(({data}) => { if(active) {if(data) {setConfigured(data.configured);setPolicy(data.requestPolicy);setStreamMode(data.stream_policy);setFourK(data.four_k_policy);} else setSettingsError("Could not load metadata settings.");} })
      .catch(()=>{if(active)setSettingsError("Could not reach discovery.");});
    return ()=>{active=false;};
  },[]);
  async function save(value:string) {
    setSaving(true);setSettingsError("");
    try {
      const c=await authenticatedApiClient();
      const {data,error}=await c.PUT("/api/v1/discovery/settings",{body:{token:value}});
      if(!data){setSettingsError(error?.detail??"Could not save metadata settings.");return;}
      setConfigured(data.configured);setPolicy(data.requestPolicy);setStreamMode(data.stream_policy);setFourK(data.four_k_policy);setToken("");
    } catch {setSettingsError("Could not reach discovery.");}
    finally {setSaving(false);}
  }
  async function request(media:Media,watchNow=false,watchEpisode?:{season:number;episode:number;title:string}) {
    if(!policy||policy==="disabled"||pending!==undefined)return;
    setPending(media.tmdbId);setNotice("");setDetailError("");
    try {
      const c=await authenticatedApiClient();
      if(batch){
        const {data,error}=await c.POST("/api/v1/requests/seasons",{body:{request_quality:requestQuality,tmdb_id:media.tmdbId,seasons:batch,subtitle_requirements:subtitles.length?subtitles:undefined}});
        if(!data){setDetailError(error?.detail??"Could not submit seasons. Check Requests before retrying.");return;}
        const count=data.created.length;
        setNotice(media.title+" · "+count+(count===1?" season":" seasons")+(data.created[0]?.status==="approved"?" automatically approved.":" requested."));
        setSelected(undefined);
        return;
      }
      const {data,error,response}=await c.POST("/api/v1/requests",{body:{request_quality:requestQuality,kind:media.kind,tmdbId:media.tmdbId,season:watchEpisode?.season??season,subtitle_requirements:subtitles.length?subtitles:undefined}});
      if(data){
        if(data.season===undefined)setRequested(prev=>({...prev,[mediaKey(media)]:data.status}));
        const title=media.title+(data.season===undefined?"":" · "+seasonName(data.season));
        setNotice(data.status==="approved"?`${title} was automatically approved.`:`Requested ${title}.`);
        setSelected(undefined);
        if(watchEpisode)play?.({request:data.id,tmdb:media.tmdbId,...watchEpisode});
        else if(watchNow && media.kind==="movie")play?.({request:data.id,title:media.title,tmdb:media.tmdbId});
      } else setDetailError(error?.detail??(response.status===409?"This title is already requested or available.":"Could not create request."));
    } catch {setDetailError("Could not reach the request service.");}
    finally {setPending(undefined);}
  }

  const movieAvailable=selected?.kind==="movie"&&(detail??selected).availability==="on_server";
  const activeRequest=selected&&(requested[mediaKey(selected)]??detail?.requestStatus??selected.requestStatus);
  const seasons=detail?.season_numbers??[];
  const covered=detail?.requested_seasons??[];
  const overlaps=batch?batch.some(n=>covered.includes(n)):season===undefined?covered.length>0:covered.includes(season);
  const selectable=seasons.filter(n=>!covered.includes(n));
  const quota=detail?.request_quota;
  const needed=batch?.length??1;
  const remaining=quota?Math.max(0,quota.limit-quota.used):0;
  const tooMany=!!quota&&needed>quota.limit;
  const opens=quota&&needed>remaining&&!tooMany?quota.openings?.[needed-remaining-1]:undefined;
  const [asOf,setAsOf]=useState(()=>Date.now());
  useEffect(()=>{
    if(!opens||Date.parse(opens)<=asOf)return;
    const timer=setTimeout(()=>setAsOf(Date.now()),Math.min(2147483647,Math.max(0,Date.parse(opens)-Date.now()+25)));
    return ()=>clearTimeout(timer);
  },[opens,asOf]);
  const limited=tooMany||!!opens&&Date.parse(opens)>asOf&&Date.parse(opens)>Date.now();
  const held=detail?.monitored_movie||limited;
  const today=new Date().toISOString().slice(0,10);
  return <main className="library discovery-page">
    {(configured===false||(!configured&&settingsError))&&<h1>Discover</h1>}
    {settingsError && <p className="notice error" role="alert">{settingsError}</p>}
    {configured===undefined && !settingsError && <ExploreSkeleton/>}
    {configured===false && <HomeActivity viewer={viewer} onLibrary={onLibrary} onRequests={onRequests} notice={notice}/>}
    {configured===false && <section className="surface editor">
      <h2>Set up media discovery</h2>
      {admin ? <form onSubmit={e=>{e.preventDefault();void save(token);}}>
        <p className="muted">Connect your free TMDB account to browse movies, series, and streaming availability.</p><TMDBHelp/>
        <Label>TMDB read access token<Input type="password" value={token} onChange={e=>setToken(e.target.value)} autoComplete="off" maxLength={4096} required /></Label>
        <div className="actions"><Button disabled={saving}>{saving?"Checking…":"Test and save"}</Button></div>
      </form> : <p className="muted">Ask your Cask administrator to configure TMDB.</p>}
    </section>}

    {configured && <StreamMode.Provider value={streamMode}><Explore onMonitorMovies={onMonitorMovies} region={region} setRegion={setRegion} watch={watch} viewer={viewer} onLibrary={onLibrary} policy={policy} requested={requested} onOpen={m=>{setTrail([]);setInitialPage(undefined);setDetail(m);setSelected(m);setNotice("")}} notice={notice} onRequests={onRequests}/></StreamMode.Provider>}
    {monitor&&<MonitorDialog media={monitor} onSaved={onWanted} onSources={onSources} onClose={()=>setMonitor(undefined)}/>}
    {selection && <MonitorDialog selection={selection} media={{...selection.sample,date_region:region}}
      onSaved={onWanted} onSources={onSources} onClose={()=>setSelection(undefined)}/>}
    {collection?.collection_id&&<CollectionPicker requestQuality={requestQuality} onMonitorMovies={onMonitorMovies} subject={viewer.subject} id={collection.collection_id} name={collection.collection_name||"Movie collection"} policy={policy}
      back={()=>{setSelected(collection);setCollection(undefined)}}
      close={()=>setCollection(undefined)}
      onRequested={({created,skipped})=>{
        setRequested(prev=>({...prev,...Object.fromEntries(created.map(v=>[mediaKey(v.media),v.status]))}));
        setNotice(`${created.length} ${created.length===1?"movie":"movies"} requested.${skipped.length?" "+skipped.length+" already covered.":""}`);
        setCollection(undefined);
      }}/>}
    {selected&&<Panel ref={dialog} className="title-dialog" aria-labelledby="detail-title" onCancel={e=>{e.preventDefault();if(pending===undefined)setSelected(undefined);}}>
      {(detail??selected).backdropUrl&&<img className="detail-art" src={(detail??selected).backdropUrl} alt="" referrerPolicy="no-referrer"/>}
      <div className="dialog-top">
        {trail.length > 0 && <Button variant="secondary" disabled={pending!==undefined} onClick={()=>{
          const previous = trail[trail.length - 1];
          setTrail(trail.slice(0,-1));
          setInitialPage(previous.page);
          setDetail(previous.media);
          setSelected(previous.media);
        }}><ChevronLeft size={16}/>Back</Button>}
        <small>{selected.kind==="movie"?"Movie":"Series"}</small><Button className="icon-button" disabled={pending!==undefined} onClick={()=>setSelected(undefined)} aria-label="Close details"><X size={18}/></Button></div>
      <div key={mediaKey(selected)} className="panel-body"><div className="detail-grid"><Poster media={detail??selected}/><div className="detail-info">
        <h2 id="detail-title">{selected.title}</h2>
        <p className="muted">{[detail?.release_date??selected.release_date??selected.year,detail?.runtimeMinutes?`${detail.runtimeMinutes} min`:undefined,detail?.seasonCount?`${detail.seasonCount} seasons`:undefined,detail?.rating?`TMDB ${detail.rating.toFixed(1)}/10`:undefined].filter(Boolean).join(" · ")}</p>
        <Availability media={detail??selected}/>
        <DirectPlay title={selected.title} lookup={`${selected.kind}-${selected.tmdbId}`}/>
        <Players links={detail?.players}/>
        {detail?.collection_id&&<Button className="open-collection" disabled={pending!==undefined} onClick={()=>{setCollection(detail);setSelected(undefined)}}><Layers size={18}/><span>{detail.collection_name||"Movie collection"}</span><ChevronRight size={17}/></Button>}
        {detail?.genres?.length?<p className="muted">{detail.genres.join(" · ")}</p>:null}
        {detailLoading&&<Lines label="Loading title details"/>}
        <p>{detail?.overview??selected.overview??"No synopsis available."}</p>
        {detailError&&<p role="alert" className="notice error">{detailError}</p>}
        {fourK && !activeRequest && !movieAvailable && !detail?.request_blocked && (fourK!=="disabled" || standard!=="disabled") &&
          <Label>Request quality
            <SelectField aria-label="Request quality" value={requestQuality ?? "standard"} disabled={pending!==undefined} onValueChange={v=>chooseUHD(v==="4k")}>
              {standard!=="disabled" && <SelectItem value="standard">Standard (720p or 1080p)</SelectItem>}
              {fourK!=="disabled" && <SelectItem value="4k">4K (2160p)</SelectItem>}
            </SelectField>
          </Label>}
        {selected.kind==="series"&&!activeRequest&&policy&&policy!=="disabled"&&(seasons.length>0||detail?.has_specials)&&
          <div className="request-scope">
            <SelectField aria-label="Request scope" value={batch?"batch":season??"all"} disabled={detailLoading||pending!==undefined}
              onValueChange={v=>{setBatch(v==="batch"?[]:undefined);setSeason(v==="all"||v==="batch"?undefined:Number(v));setDetailError("");}}>
              <SelectItem value="all">Entire series</SelectItem>
              {seasons.length+(detail?.has_specials?1:0)>1&&<SelectItem value="batch">Choose seasons</SelectItem>}
              {[...seasons,...(detail?.has_specials?[0]:[])].map(n=>
                <SelectItem value={n} key={n}>{seasonName(n)}{covered.includes(n)?" · Requested":""}</SelectItem>)}
            </SelectField>
            {batch&&<fieldset className="batch-seasons" disabled={pending!==undefined}>
              <legend>{batch.length} of 20 selected</legend>
              <div className="actions">
                <Button variant="secondary" disabled={!selectable.length||selectable.length>20} onClick={()=>setBatch(selectable)}>Select regular seasons</Button>
                <Button variant="secondary" disabled={!batch.length} onClick={()=>setBatch([])}>Clear</Button>
              </div>
              <div className="season-options">
                {[...seasons,...(detail?.has_specials?[0]:[])].map(n=>
                  <Label key={n}>
                    <input type="checkbox" checked={batch.includes(n)} disabled={covered.includes(n)||(batch.length>=20&&!batch.includes(n))}
                      onChange={e=>{setBatch(e.target.checked?[...batch,n]:batch.filter(v=>v!==n));setDetailError("");}}/>
                    {seasonName(n)}{covered.includes(n)?" · Requested":""}
                  </Label>)}
              </div>
            </fieldset>}
            <small className="muted">{overlaps?"An active request overlaps this selection. Choose another season.":
              batch?"Each season uses one request slot. All selections must fit your quota.":season===undefined?"Choose the whole series or specific seasons.":"Each season counts as one series request. An admin sets up monitoring."}</small>
          </div>}
        {detail?.request_blocked&&<p className="notice">Requests are blocked for this title.</p>}
        {!detail?.request_blocked&&!activeRequest&&!movieAvailable&&detail?.monitored_movie&&<p role="status">Cask already monitors this movie. A second request is unnecessary.</p>}
        {!detail?.request_blocked&&!activeRequest&&!movieAvailable&&!detail?.monitored_movie&&policy!=="disabled"&&limited&&
          <p role="status" className="notice">{tooMany?"Choose at most "+quota?.limit+" seasons per request window.":<>Your {detail?.kind} request limit applies. {needed>1?"These seasons fit":"A slot opens"} on <time dateTime={opens}>{opens&&new Date(opens).toLocaleString()}</time> if your other requests stay unchanged.</>}</p>}
        {!movieAvailable&&detail?.availability==="unknown"&&<small>Could not check the library. Availability is unconfirmed.</small>}
        {!movieAvailable&&detail?.availability==="managed"&&<small>A connected manager tracks this title. No playable copy was confirmed.</small>}
        {!movieAvailable&&detail?.search_window&&(!detail.search_date||detail.search_date>today)&&<p className="muted">Automatic searches wait for the {windowLabels[detail.search_window.type].toLowerCase()} release in {detail.search_window.region}. {detail.search_date?<><time dateTime={detail.search_date}>{detail.search_date}</time> is the earliest search date after approval.</>:"No date has been announced."}</p>}
        {!movieAvailable&&!detail?.search_window&&detail?.release_date&&detail.release_date>today&&<p className="muted">Upcoming {detail.kind==="series"?"premiere":"release"} on <time dateTime={detail.release_date}>{detail.release_date}</time>. {detail.kind==="series"?"Episodes become eligible as they air.":"Automatic searches wait for release."}</p>}
        {!detail?.request_blocked&&!activeRequest&&!movieAvailable&&!held&&<p className="muted">{policy==="auto_approve"?"Your requests are automatically approved.":policy==="approval_required"?"An administrator will review your request.":"Requests are not enabled for this account."}</p>}
        {detail?.kind==="movie"&&<MovieDates media={detail}/>}
        <WatchlistError watch={watch}/>
        <SaveTitle watch={watch} media={selected}/>
        {policy&&policy!=="disabled"&&!detail?.request_blocked&&!activeRequest&&!movieAvailable&&!held&&
          <RequestSubtitles key={mediaKey(selected)} subject={viewer.subject} rules={subtitles} change={setSubtitles} busy={pending!==undefined}/>}
        {play && detail && !detailLoading && !detail.request_blocked && !movieAvailable && streamMode && streamMode!=="disabled" &&
          <StreamPicker key={"stream-"+mediaKey(detail)} media={detail} mode={streamMode} season={season}
            keep={streamMode==="auto_approve" && policy && policy!=="disabled" && !batch && !activeRequest && !held && pending===undefined?
              episode=>void request(detail,true,episode):undefined} close={()=>setSelected(undefined)}/>}
        <div className="title-actions">
          {!detail?.request_blocked&&!movieAvailable&&<Button disabled={detailLoading||pending!==undefined||!policy||policy==="disabled"||!!activeRequest||held||overlaps||batch?.length===0} onClick={()=>void request(detail??selected)}>
            {pending!==undefined?"Requesting…":activeRequest==="approved"?"Approved":activeRequest==="pending"?"Requested":selected.kind==="movie"?"Request movie":batch?"Request "+batch.length+(batch.length===1?" season":" seasons"):season===undefined?"Request series":"Request "+seasonName(season).toLowerCase()}
          </Button>}
        {play && (!streamMode || streamMode==="auto_approve") && selected.kind==="movie" && policy && policy!=="disabled" && !detail?.request_blocked && !movieAvailable && !activeRequest && !held &&
          <Button variant="secondary" disabled={detailLoading||pending!==undefined} onClick={()=>void request(detail??selected,true)}>Request and watch</Button>}
        {admin&&<Button variant="secondary" disabled={detailLoading||pending!==undefined} onClick={()=>{setMonitor(detail??selected);setSelected(undefined)}}>{selected.kind==="movie"?"Monitor movie":"Monitor series"}</Button>}</div>
        {admin&&detail&&<BlockAction media={detail} onChange={list=>setDetail(old=>old&&mediaKey(old)===mediaKey(detail)?{...old,request_blocked:list.items?.some(b=>mediaKey(b.media)===mediaKey(old))}:old)}/>}
      </div></div>
      {pending === undefined && <Related media={detail ?? selected} initial={initialPage} requested={requested} policy={policy}
        onOpen={(next,page)=>{
          setTrail([...trail.slice(-19), {media: detail ?? selected, page}]);
          setInitialPage(undefined);
          setDetail(next);
          setSelected(next);
        }} />}
    </div>
    </Panel>}
    <Credits/>
  </main>;
}

export function Requests({ admin,subject,onManagePermissions,onWanted,onSources }: { admin:boolean;subject:string;onManagePermissions:(id:string)=>void;onWanted:()=>void;onSources:()=>void }) {
  const play=useContext(WatchSession);
 const [monitor,setMonitor]=useState<Request>();
  async function review(item: Request) {
    if (item.season !== undefined) {
      setMonitor(item);
      return;
    }
    setPending(item.id);
    setError("");
    try {
      // Request history omits the season list. Load current numbering before choosing a starting point.
      const c = await authenticatedApiClient();
      const {data,error} = await c.GET("/api/v1/discovery/media/{kind}/{id}",{
        params:{path:{kind:"series",id:item.media.tmdbId}},cache:"no-store",
      });
      if (!data || data.kind!=="series" || data.tmdbId!==item.media.tmdbId) {
        setError(error?.detail ?? "Could not verify the requested series.");
        return;
      }
      setMonitor({...item,media:data});
    } catch {
      setError("Could not load the current seasons. Try again.");
    } finally {
      setPending(undefined);
    }
  }
  const [list,setList]=useState<RequestList>();
  const [thread,setThread]=useState<Request>();
  const [page,setPage]=useState<string>();
  const [links,setLinks]=useState<PageLinks>({});
  const [status,setStatus]=useState<Request["status"]|"issues"|"replies"|"">("");
  const [revision,setRevision]=useState(0);
  const [loading,setLoading]=useState(true);
  const [error,setError]=useState("");
  const [pending,setPending]=useState<string>();
  const [enabledRoutes,setEnabledRoutes]=useState<Kind[]>();
  const [searchConflict, setSearchConflict] = useState<string>();
  const [approvalUntil, setApprovalUntil] = useState(0);
  const [seriesRule,setSeriesRule]=useState<number>();
  const [movieRule,setMovieRule]=useState<number>();
  const [routeAttempt, reloadRoutes] = useState(0);
  const [routesFailed, setRoutesFailed] = useState(false);
  function refreshRequests() {
    setRevision(v => v + 1);
    reloadRoutes(v => v + 1);
  }
  const [picker,setPicker]=useState<Request>();
  useEffect(()=>{
    setEnabledRoutes(undefined);
    setMovieRule(undefined);
    setSeriesRule(undefined);
    setRoutesFailed(false);
    if(!admin)return;
    const controller=new AbortController();
    void(async()=>{
      try{
        const client=await authenticatedApiClient();
        const {data}=await client.GET("/api/v1/fulfillment-routes",{cache:"no-store",signal:controller.signal});
        if (!data) throw new Error();
        if (!controller.signal.aborted) {
          setEnabledRoutes((data.routes??[]).filter(route=>route.is_enabled).map(route=>route.kind));
          setMovieRule(data.movie_rule_revision);
          setSeriesRule(data.series_rule_revision);
        }
      } catch {
        if (!controller.signal.aborted) setRoutesFailed(true);
      }
    })();
    return ()=>controller.abort();
  },[admin, routeAttempt]);
  useEffect(()=>{
    const controller=new AbortController();
    setLoading(true);setError("");
    void (async()=>{
      try {
        const c=await authenticatedApiClient(page);
        const {data,error,response}=await c.GET("/api/v1/requests",{params:{query:{
          limit:25,
          status:status==="issues"||status==="replies"?undefined:status||undefined,
          open_issues:status==="issues"||undefined,
          needs_reply:status==="replies"||undefined,
        }},cache:"no-store",signal:controller.signal});
        if(controller.signal.aborted)return;
        if(data){
          const navigation=pageLinks(response);
          setLinks(navigation);setList(data);
          if(!data.items?.length && page)setPage(navigation.prev);
        }else if(page && response.status===422)setPage(undefined);
        else setError(error?.detail??"Could not load requests.");
      } catch {if(!controller.signal.aborted)setError("Could not reach the request service.");}
      finally{if(!controller.signal.aborted)setLoading(false);}
    })();
    return()=>controller.abort();
  },[page,revision,status]);
  const hasImports = list?.items?.some(item=>item.episode_progress?.active || item.fulfillment && ["waiting","importing"].includes(item.fulfillment.status)) ?? false;
  const hasSearches = list?.items?.some(item=>item.episode_progress || item.fulfillment?.status==="monitoring" || !!item.fulfillment?.next_search_at) ?? false;
  const watchDue = Math.min(...(list?.items ?? []).map(item =>
    item.deluge_follow?.binding && item.deluge_follow.next_check ? Date.parse(item.deluge_follow.next_check) : Infinity));
  const hasActive = list?.items?.some(item=>item.deluge_follow?.binding && !item.deluge_follow.message || item.fulfillment && !item.fulfillment.next_search_at && ["queued","dispatching","retrying","reconciling","monitoring"].includes(item.fulfillment.status)) ?? false;
  const awaitingReview = !admin && list?.items?.some(item=>item.status==="pending");
  useEffect(()=>{
    if(loading || pending || (!hasActive&&!hasImports&&!hasSearches&&!awaitingReview&&!Number.isFinite(watchDue)))return;
    const refresh=()=>{
      if(document.visibilityState==="visible")setRevision(v=>v+1);
    };
    // A new approval can pass through a scheduled check before the first
    // result is visible. Keep watching briefly even when next_search_at is set.
    const watchingApproval = hasSearches && Date.now() < approvalUntil;
    // Include idle watches without any tracked episodes. Give the worker
    // a tick after its deadline before checking for a newly queued batch.
    const watchDelay = Number.isFinite(watchDue) ? Math.max(10000, watchDue - Date.now() + 5000) : 60000;
    const timer=window.setInterval(refresh,hasActive||watchingApproval?3000:hasImports||awaitingReview?10000:Math.min(60000, watchDelay));
    document.addEventListener("visibilitychange",refresh);
    return ()=>{
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange",refresh);
    };
  },[hasActive,hasImports,hasSearches,awaitingReview,loading,pending,approvalUntil,watchDue]);
  async function changeSearch(item: Request, action: "start" | "stop" | "recheck") {
    const start = action !== "stop";
    if (start && !movieRule) return;
    setSearchConflict(undefined);
    setPending(item.id); setError("");
    try {
      const c = await authenticatedApiClient();
      const params = {path:{id:item.id},header:{"If-Match":`"rev-${item.fulfillment?.revision??0}"`}};
      const {data,error,response} = start && movieRule
        ? await c.PUT("/api/v1/requests/{id}/start-search", {params,body:{rule_revision:movieRule,recheck_release:action === "recheck" || undefined}})
        : await c.PUT("/api/v1/requests/{id}/stop-search", {params});
      if (!data) {
        if (response.status === 412 || response.status === 409) {
          // Refresh both revisions, but never replay a write against an unseen rule.
          setSearchConflict(item.id);
          setLoading(true);
          refreshRequests();
          return;
        }
        setError(error?.detail ?? "Could not change the search.");
        return;
      }
      // Use the confirmed revision even if the following list refresh fails.
      setList(previous => previous?.items ? {
        ...previous,
        items: previous.items.map(row => row.id === data.id ? data : row),
      } : previous);
      setRevision(v => v + 1);
    } catch { setError("Could not reach automation."); }
    finally { setPending(undefined); }
  }
  async function checkTransfer(item:Request){
    if(!item.fulfillment)return;
    setPending(item.id);setError("");
    try{
      const c=await authenticatedApiClient();
      const {data,error,response}=await c.PUT("/api/v1/requests/{id}/check-transfer",{
        params:{path:{id:item.id},header:{"If-Match":`"rev-${item.fulfillment.revision}"`}},
      });
      if(data){
        setList(previous=>previous?.items?{...previous,items:previous.items.map(row=>row.id===data.id?data:row)}:previous);
        setRevision(v=>v+1);
      }else if(response.status===412||response.status===409){
        // The scheduled poll may have won the race. Never retry against
        // a newer transfer without another administrator action.
        refreshRequests();
      }else setError(error?.detail??"Could not check the transfer.");
    }catch{setError("Could not reach the request service.");}
    finally{setPending(undefined);}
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
      if(data){
        if(status==="approved")setApprovalUntil(Date.now()+30000);
        setList(previous=>previous?.items?{...previous,items:previous.items.map(row=>row.id===data.id?data:row)}:previous);
        setRevision(v=>v+1);
      }else setError(error?.detail??"Could not update request.");
    } catch {setError("Could not reach the request service.");}
    finally {setPending(undefined);}
  }
  return <main className="library">
    <div className="heading-row"><div><h1>Requests</h1><p className="muted">{admin?"Review and track media requests.":"Track your media requests."}</p></div><div className="actions heading-actions">{admin && <>
      <FindInDeluge disabled={loading || !!pending} refresh={refreshRequests} />
      <ConversionQueue refresh={refreshRequests} />
    </>}<Button variant="secondary" disabled={loading} onClick={refreshRequests}>Refresh</Button></div></div>
    {play && <StreamRequests admin={admin} subject={subject}/>}
    {admin && routesFailed && (
      <p role="alert" className="notice error">
        Could not load download actions.{" "}
        <Button variant="secondary" onClick={() => reloadRoutes(v => v + 1)}>Retry actions</Button>
      </p>
    )}
    {monitor&&<MonitorDialog media={monitor.media} requestedSeason={monitor.season} approveRequestId={monitor.status==="pending"?monitor.id:undefined} onSaved={onWanted} onSources={onSources} onClose={()=>setMonitor(undefined)}/>}
    {thread&&<RequestConversation item={thread} close={()=>{setThread(undefined);setRevision(v=>v+1);}}/>}
    {picker&&<ReleasePicker item={picker} close={refresh=>{setPicker(undefined);if(refresh)setRevision(v=>v+1);}}/>}
    {!!list?.quotas?.length && <RequestUsage quotas={list.quotas}/>}
    <details className="account-id"><summary>Your account ID</summary><code>{subject}</code></details>
    {error && <p role="alert" className="notice error">{error}</p>}
    {loading && !list && <Rows label="Loading requests" posters/>}
    <BrowserAlerts key={subject}/>
    {list && <section className="surface table-section"><div className="table-toolbar"><h2>{admin?"All requests":"Your requests"}</h2><Label className="status-filter">Status<SelectField value={status} onValueChange={next=>{setStatus(next as typeof status);setPage(undefined);setLinks({});}}><SelectItem value="">All</SelectItem><SelectItem value="replies">Needs reply</SelectItem><SelectItem value="issues">Open issues</SelectItem><SelectItem value="pending">Pending review</SelectItem><SelectItem value="approved">Approved</SelectItem><SelectItem value="declined">Declined</SelectItem><SelectItem value="cancelled">Cancelled</SelectItem></SelectField></Label></div>
      {list.items?.length?<div className="request-list">{(list.items ?? []).map(item=><article key={item.id} className="request-row">
        <div className="request-info"><Poster media={item.media}/><div><h3>{item.media.title}{item.season!==undefined&&" · "+seasonName(item.season)}</h3><small>{item.media.kind==="movie"?"Movie":"Series"} · {item.media.year ?? "Unknown year"} · {new Date(item.createdAt).toLocaleDateString()}</small>{admin&&<small className="requester">Requested by {item.requestedBy === subject ? "you" : item.requestedBy}</small>}{item.request_quality && <small>{item.request_quality==="4k"?"4K (2160p)":"Standard (720p or 1080p)"}</small>}<Availability media={item.media}/>{item.approvalMode==="automatic"&&<small className="requester">Automatically approved</small>}
          {item.fulfillment&&<div className="fulfillment-state"><Badge className={`${item.fulfillment.space_hold?"warn":["delegated","already_managed","imported"].includes(item.fulfillment.status)?"good":["blocked","needs_review","import_failed"].includes(item.fulfillment.status)?"warn":""}`}>{item.fulfillment.release_hold?"Awaiting release":item.fulfillment.space_hold?"Low space":({available:"Available",monitoring:"Searching",waiting:"Waiting for download",importing:"Importing",imported:"Imported",import_failed:"Import failed",queued:"Queued",submitted:"Submitted",dispatching:item.fulfillment.is_native?"Checking release":"Checking managers",retrying:"Retry scheduled",reconciling:"Reconciling",delegated:"Delegated",already_managed:"Already managed",blocked:"Blocked",needs_review:"Needs review",cancelled:"Cancelled"})[item.fulfillment.status]}</Badge><small>{item.fulfillment.message}</small>{(item.fulfillment.space_hold||!!item.fulfillment.transfer_checks_failed)&&item.fulfillment.next_poll&&<small>Next check {new Date(item.fulfillment.next_poll).toLocaleString()}</small>}{item.fulfillment.next_search_at&&<small className="muted">Next check {new Date(item.fulfillment.next_search_at).toLocaleString()}</small>}</div>}
          {admin && item.fulfillment?.inspections && <FileInspections results={item.fulfillment.inspections}/>}
          {item.fulfillment?.status==="waiting" && item.fulfillment.progress!==undefined &&
            <small>Download progress · {Math.floor(item.fulfillment.progress*100)}%</small>}
          {!!item.subtitle_requirements?.length && <small className="requested-tracks">Requested subtitles · {item.subtitle_requirements.map(ruleName).join(", ")}</small>}
          {searchConflict === item.id && (
            <p role="alert" className="notice">
              Search action declined.
              {loading ? " Refreshing request…" : error || routesFailed
                ? " Refresh before trying again."
                : " Review the current request and movie rule before trying again."}
            </p>
          )}
          {admin && item.deluge_follow?.binding && <small className="muted">Watching {item.deluge_follow.client}. {item.deluge_follow.message || "Check pending."} {item.deluge_follow.next_check && <>Next check {new Date(item.deluge_follow.next_check).toLocaleString()}.</>}</small>}
          {item.deluge_follow?.binding && !item.episode_progress ? null : item.episode_progress?<EpisodeProgress progress={item.episode_progress}/>:item.status==="approved"&&!item.fulfillment&&<small className="muted">{item.season===undefined?"Awaiting fulfillment":
            admin&&enabledRoutes?.includes("series")?"Season requests require native monitoring. Whole-series delegation is enabled.":"Awaiting episode selection"}</small>}</div></div>
        <div className="request-controls">
          <RequestPlayback item={item}/>
          {play && item.media.kind==="movie" && !item.fulfillment?.preview_id && (item.status==="pending" || (item.status==="approved" && ["queued","dispatching","monitoring","waiting","submitted","importing","retrying"].includes(item.fulfillment?.status??""))) &&
            <Button size="sm" variant="secondary" onClick={()=>play({request:item.id,title:item.media.title,tmdb:item.media.tmdbId})}>Watch when ready</Button>}
          {item.status==="approved" && item.fulfillment?.preview_id && <TransferPreview key={item.fulfillment.preview_id} id={item.fulfillment.preview_id} title={item.media.title}/>}
          <RequestEpisodes item={item}/>
          {admin && item.status==="approved" && !item.fulfillment && (item.deluge_follow?.binding || enabledRoutes && !enabledRoutes.includes(item.media.kind)) && <DelugeRequestWatch item={item} refresh={refreshRequests}/>}
          {item.needs_reply && item.last_message_at && <small className="reply-flag">Needs reply · <time dateTime={item.last_message_at}>{new Date(item.last_message_at).toLocaleString()}</time></small>}
          <Button variant="secondary" onClick={()=>setThread(item)}>
            {item.open_issue ? "Open issue" : "Discussion"}{item.conversation_count ? " ("+item.conversation_count+")" : ""}
          </Button>
          {admin&&<Button variant="secondary" onClick={()=>onManagePermissions(item.requestedBy)}>Set permission</Button>}<Badge className={`${item.status==="approved"?"good":item.status==="pending"?"warn":""}`}>{item.status}</Badge>
        {admin&&item.status==="approved"&&!item.fulfillment&&item.media.kind==="series"&&enabledRoutes&&!enabledRoutes.includes("series")&&<Button onClick={()=>setMonitor(item)}>{item.season===undefined?"Monitor series":"Monitor "+seasonName(item.season).toLowerCase()}</Button>}
        {admin && item.fulfillment?.status === "monitoring" && <>
          {movieRule && item.fulfillment.release_hold && item.fulfillment.next_search_at &&
            <Button variant="secondary" disabled={pending!==undefined || (searchConflict===item.id && (loading || !!error))}
              onClick={()=>void changeSearch(item,"recheck")}>Check release date</Button>}
          <Button variant="secondary" disabled={pending!==undefined || (searchConflict===item.id && (loading || !!error))}
            onClick={()=>void changeSearch(item,"stop")}>Stop search</Button>
        </>}
        {admin&&item.status==="approved"&&item.fulfillment?.can_import&&<MovieImport item={item} onQueued={()=>setRevision(v=>v+1)}/>}
        {admin&&item.fulfillment?.transfer_id&&<a className="link-button" href={"#activity/"+item.fulfillment.transfer_id}>View transfer</a>}
        {admin&&item.status==="approved"&&item.fulfillment?.can_follow_torrent&&<FollowTorrent key={item.fulfillment.revision} job={item.fulfillment} title={item.media.title} refresh={()=>setRevision(v=>v+1)} disabled={pending!==undefined}/> }
        {admin&&item.status==="approved"&&!!item.fulfillment?.movie_parts&&<MoviePartRepair key={item.fulfillment.revision} job={item.fulfillment} title={item.media.title} refresh={()=>setRevision(v=>v+1)} disabled={pending!==undefined}/> }
        {admin&&item.status==="approved"&&item.fulfillment?.can_choose_video&&<TorrentVideos key={item.fulfillment.revision} job={item.fulfillment} title={item.media.title} refresh={()=>setRevision(v=>v+1)} disabled={pending!==undefined}/> }
        {admin&&item.status==="approved"&&item.fulfillment?.can_check_file&&<RequestFileCheck key={item.id+":"+item.fulfillment.revision} item={item} onQueued={()=>setRevision(v=>v+1)}/>}
        {admin&&item.status==="approved"&&item.media.kind==="movie"&&item.fulfillment?.status==="waiting"&&!!item.fulfillment.transfer_checks_failed&&item.fulfillment.next_poll&&!item.fulfillment.space_hold&&
          <Button variant="secondary" disabled={pending!==undefined} onClick={()=>void checkTransfer(item)}>Check transfer</Button>}
        {admin&&item.status==="approved"&&item.media.kind==="movie"&&item.media.year&&enabledRoutes&&!enabledRoutes.includes("movie")&&(!item.fulfillment||(item.fulfillment.is_native&&!item.fulfillment.can_check_file&&item.fulfillment.status==="blocked"))&&<>
          {movieRule && <Button disabled={pending!==undefined || (searchConflict===item.id && (loading || !!error))} onClick={()=>void changeSearch(item,"start")}>Apply movie rule</Button>}
          <Button className={movieRule?"secondary":undefined} disabled={pending!==undefined} onClick={()=>setPicker(item)}>Find releases</Button>
        </>}
        {admin&&item.season===undefined&&item.status==="approved"&&(!item.fulfillment?.is_native||(item.fulfillment.status==="blocked"&&enabledRoutes?.includes("movie")))&&((!item.fulfillment&&enabledRoutes?.includes(item.media.kind))||(item.fulfillment&&["blocked","needs_review"].includes(item.fulfillment.status)))&&<Button variant="secondary" disabled={pending!==undefined} onClick={()=>void queue(item)}>{item.fulfillment?.status==="needs_review"?"Check manager":item.fulfillment&&!item.fulfillment.is_native?"Retry delegation":"Queue delegation"}</Button>}
        {(item.status==="pending" || (admin && item.status==="approved")) && <div className="actions">
          {admin && item.status==="pending" && <>
            {item.media.request_blocked ? <small>Unblock this title to approve</small> : <>
              {item.media.kind==="series" && enabledRoutes && !enabledRoutes.includes("series") &&
                <Button disabled={pending!==undefined} onClick={()=>void review(item)}>Review and monitor</Button>}
              {item.media.kind==="series"&&!!seriesRule&&<small>Approve starts automatic episode monitoring. Review and monitor lets you choose different settings.</small>}
              <Button disabled={pending!==undefined} onClick={()=>void decide(item,"approved")}>Approve</Button>
            </>}
            <Button variant="secondary" disabled={pending!==undefined} onClick={()=>void decide(item,"declined")}>Decline</Button>
          </>}
          <Button variant="secondary" disabled={pending!==undefined||item.fulfillment?.status==="dispatching"||item.fulfillment?.status==="importing"} onClick={()=>void decide(item,"cancelled")}>Cancel request</Button>
        </div>}</div>
      </article>)}</div>:<div className="empty"><strong>{status==="replies"?"No replies pending":status==="issues"?"No open issues":status?"No matching requests":"No requests yet"}</strong><p className="muted">{status?"Choose All to see every request.":"Find something to watch in Discover."}</p></div>}
      <div className="pagination"><span className="muted">{list.total} {list.total === 1 ? "request" : "requests"}</span><div><Button variant="secondary" disabled={loading||!links.prev} onClick={()=>{setPage(links.prev);window.scrollTo(0,0);}}>Previous</Button><Button variant="secondary" disabled={loading||!links.next} onClick={()=>{setPage(links.next);window.scrollTo(0,0);}}>Next</Button></div></div>
    </section>}
    <Credits/>
  </main>;
}
