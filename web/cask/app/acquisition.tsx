"use client";
import { pageLinks, type PageLinks } from "@/lib/api-client";
import { EditorSheet } from "@/components/ui/editor-sheet";
import { SelectField, SelectItem } from "@/components/ui/select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Badge } from "@/components/ui/badge";
import { Progress } from "@/components/ui/progress";
import { Table, TableHeader, TableRow, TableBody, TableCell, TableHead } from "@/components/ui/table";
import { Tabs, TabsList, TabsContent, TabsTrigger } from "@/components/ui/tabs";
import { Cards, Rows } from "./skeletons";

import { useEffect, useState } from "react";
import { authenticatedApiClient } from "@/lib/api-client";
import { DelugeImport } from "./deluge-import";
import { CrossSeed } from "./cross-seed";
import { TransferPreview } from "./torrent-preview";
import { GoalStatus, SeedingGoals } from "./seeding-goals";
import { SourceDefinition } from "./source-definition";
import { SourceHealth } from "./source-health";
import { ClientPaths, SourceOptions, downloadPathProblem, validCategoryLists } from "./source-options";
import { uuidV7 } from "@/lib/uuid";
import type { components } from "@/lib/generated/api";

type S = components["schemas"];
type Connection = S["AcquisitionConnection"];
type Config = S["AcquisitionConnectionConfig"];
type Probe = S["AcquisitionProbe"];
type SearchResult = S["AcquisitionSearchResult"];
type Overview = S["AcquisitionTransferOverview"];
type Adapter = S["AcquisitionAdapter"];

function sourceBudget(adapter: Adapter, previous?: Config) {
  if (!adapter.capabilities.includes("search")) {
    return { hourly_queries: undefined, interactive_reserve: undefined, feed_hourly_limit: undefined };
  }
  if (previous) {
    const { hourly_queries, interactive_reserve, feed_hourly_limit } = previous;
    return { hourly_queries, interactive_reserve, feed_hourly_limit };
  }
  return { hourly_queries: 60, interactive_reserve: 10 };
}

const authLabels: Record<string,string> = {none:"None",cookie:"Session cookie",api_key:"API key",password:"Password",username_password:"Username and password"};
function authenticationMode(adapter:Adapter,connection?:Connection) {
  if(connection?.has_rss_cookie&&adapter.authentication.includes("cookie"))return "cookie";
  if(connection?.username&&adapter.authentication.includes("username_password"))return "username_password";
  if(connection?.has_secret)return adapter.authentication.find(mode=>mode==="api_key"||mode==="password")??adapter.authentication[0];
  if(connection&&adapter.authentication.includes("none"))return "none";
  return adapter.authentication[0];
}
const size = (bytes?: number) => bytes == null ? "—" : bytes >= 1e9 ? (bytes/1e9).toFixed(2)+" GB" : bytes >= 1e6 ? (bytes/1e6).toFixed(1)+" MB" : (bytes/1e3).toFixed(1)+" KB";
function ratioRule({ratio_action,stop_ratio}: S["AcquisitionTransfer"] | S["TransferChange"]) {
  if (!ratio_action) return null;
  if (ratio_action==="continue") return "No ratio stop";
  const action = ratio_action==="remove" ? "Remove" : ratio_action==="pause" ? "Pause" : "Stop";
  return action+" at ratio "+(stop_ratio==null?"limit":String(stop_ratio));
}

const eta = (seconds?: number) => seconds == null ? "—" : seconds < 60 ? seconds+" s" : seconds < 3600 ? Math.ceil(seconds/60)+" min" : Math.ceil(seconds/3600)+" hr";
function SourceStatus({sources}: {sources:S["AcquisitionSourceStatus"][]}) {
  if(!sources.length)return null;
  const connected=sources.filter(source=>source.status==="connected").length;
  return <details className="activity-sources">
    <summary><span className={`dot ${connected===sources.length?"online":""}`}/>{connected} of {sources.length} sources connected{connected<sources.length?" · Connection issues":""}</summary>
    <div className="connection-grid acquisition-status">{sources.map(s=><article className="surface" key={s.connection_id}><div className="heading-row"><strong>{s.name}</strong><Badge className={`${s.status==="connected"?"good":"warn"}`}>{s.status==="connected"?"Connected":"Unavailable"}</Badge></div><small>{s.message ?? `${s.count} results${s.is_truncated?" · More available":""}`}</small></article>)}</div>
  </details>;
}
function Editor({existing,adapters,onSaved,onCancel,caps,locked}: {locked:boolean;caps?:S["AcquisitionCapabilities"];existing?:Connection;adapters:Adapter[];onSaved:(connection:Connection)=>void;onCancel:()=>void}) {
  const [tagText,setTagText]=useState(existing?.source_tags?.join(", ") ?? "");
  const tags=tagText.trim() ? tagText.split(",").map(tag=>tag.trim().toLowerCase()) : [];
  const validTags=tags.length<=8 && new Set(tags).size===tags.length && tags.every(tag=>/^[a-z0-9][a-z0-9_-]{0,31}$/.test(tag));
  const initialAdapter=adapters.find(a=>a.id===existing?.kind)??adapters[0];
  const [body,setBody]=useState<Config>(existing?{name:existing.name,kind:existing.kind,url:existing.url,is_enabled:existing.is_enabled,username:existing.username,allow_submissions:existing.allow_submissions,archive_limit_gib:existing.archive_limit_gib??0,read_only_deluge:existing.read_only_deluge??false,protect_seeding:existing.protect_seeding??false,remote_download_root:existing.remote_download_root,download_subfolder:existing.download_subfolder,movie_folder:existing.movie_folder,series_folder:existing.series_folder,flaresolverr_url:existing.flaresolverr_url,priority:existing.priority,hourly_queries:existing.hourly_queries,feed_hourly_limit:existing.feed_hourly_limit,interactive_reserve:existing.interactive_reserve,movie_category:existing.movie_category,series_category:existing.series_category,additional_movie_categories:existing.additional_movie_categories,additional_series_categories:existing.additional_series_categories,episode_query:existing.episode_query,resume_feed:existing.resume_feed,private_tracker_origin:existing.private_tracker_origin,rss_history_days:existing.rss_history_days??0,inspect_private_enclosures:existing.inspect_private_enclosures??false,search_pages:existing.search_pages,feed_pages:existing.feed_pages}:{name:"",kind:initialAdapter.id,url:"",is_enabled:true,...sourceBudget(initialAdapter)});
  const adapter=adapters.find(a=>a.id===body.kind)??initialAdapter;
  const [mode,setMode]=useState(()=>authenticationMode(initialAdapter,existing));
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const [id]=useState(()=>existing?.id??uuidV7());
  const credentialsChanged=!!existing&&(existing.url!==body.url||existing.flaresolverr_url!==body.flaresolverr_url||existing.kind!==body.kind||(existing.username??"")!==(body.username??"")||mode!==authenticationMode(initialAdapter,existing));
  const optIn=adapter.capabilities.includes("submission_opt_in");
  const retain=!!existing?.has_secret&&!credentialsChanged&&mode!=="none";
  function changeMode(next:string) {
    setMode(next);
    updateSource({...body,allow_submissions:undefined,username:"",secret:"",clear_secret:next==="none"&&!!existing},true);
  }
  function changeAdapter(kind:string) {
    setSuggested({});
    setDetection("");
    const next=adapters.find(a=>a.id===kind);
    if(!next)return;
    const nextMode=authenticationMode(next);
    setMode(nextMode);
    setBody({...body,kind,archive_limit_gib:undefined,read_only_deluge:false,protect_seeding:false,rss_history_days:undefined,inspect_private_enclosures:false,private_tracker_origin:existing?.private_tracker_origin?'':undefined,movie_folder:undefined,series_folder:undefined,remote_download_root:undefined,download_subfolder:undefined,allow_submissions:undefined,flaresolverr_url:undefined,priority:undefined,...sourceBudget(next,source?body:undefined),movie_category:undefined,series_category:undefined,additional_movie_categories:undefined,additional_series_categories:undefined,episode_query:undefined,resume_feed:undefined,search_pages:undefined,feed_pages:undefined,secret:"",username:"",clear_secret:nextMode==="none"&&!!existing});
  }
  const [detecting,setDetecting]=useState(false);
  const [detection,setDetection]=useState("");
  const [suggested,setSuggested]=useState<S["CategoryMapping"]>({});
  function updateSource(next:Config,modeChanged=false) {
    if(mode==="cookie" && next.url!==body.url)next.secret="";
    if(next.url!==body.url)next.rss_history_days=undefined;
    if(next.url!==body.url || next.private_tracker_origin!==body.private_tracker_origin)next.inspect_private_enclosures=false;
    const changed=modeChanged || next.url!==body.url || next.secret!==body.secret || next.flaresolverr_url!==body.flaresolverr_url;
    const keep={...suggested};
    for(const field of ["movie_category","series_category"] as const) {
      if(next[field]!==body[field])delete keep[field];
      if(changed && keep[field])next[field]=undefined;
    }
    setSuggested(changed ? {} : keep);
    setDetection("");
    setBody(next);
  }
  function fillCategories(mapping:S["CategoryMapping"]) {
    const added={...suggested};
    if(!body.movie_category && mapping.movie_category)added.movie_category=mapping.movie_category;
    if(!body.series_category && mapping.series_category)added.series_category=mapping.series_category;
    setSuggested(added);
    const next={...body,...added};
    setBody(next);
    return next;
  }
  async function detect() {
    if(existing || busy || detecting || (body.kind!=="torznab" && body.kind!=="newznab"))return;
    if(mode==="api_key" && !body.secret){
      setError("Enter the API key or select a different authentication method.");
      return;
    }
    setDetecting(true);
    setError("");
    setDetection("");
    try {
      const c=await authenticatedApiClient();
      const {data,error}=await c.POST("/api/v1/acquisition/categories/detect",{
        body:{kind:body.kind,url:body.url,secret:mode==="api_key"?body.secret:undefined,flaresolverr_url:body.flaresolverr_url},
      });
      if(!data){setError(error?.detail??"Could not read categories.");return;}
      const {movie_category:movie,series_category:tv}=fillCategories(data);
      setDetection(movie && tv ? "Review the category IDs before saving." :
        "No clear match for " + (!movie && !tv ? "movies or TV" : !movie ? "movies" : "TV") +
        ". Enter an ID or leave blank to search all categories.");
    } catch {
      setError("Could not read categories. Check the source and try again.");
    } finally {setDetecting(false);}
  }
  const cookieTLS=mode!=="cookie"||/^https:\/\//i.test(body.url);
  const days=body.rss_history_days ?? 0;
  const source = adapter.capabilities.includes("search");
  const valid = (!source || validTags) && validCategoryLists(body) && !downloadPathProblem(body) && cookieTLS && Number.isInteger(days) && days>=0 && days<=30;
  async function save() {
    if(detecting || !valid)return;
    setBusy(true);setError("");
    try {
      const c=await authenticatedApiClient();
      const {data,error}=await c.PUT("/api/v1/acquisition/connections/{id}",{params:{path:{id},header:existing?{"If-Match":`"rev-${existing.revision}"`}:{"If-None-Match":"*"}},body:{...body,allow_submissions:locked?false:body.allow_submissions,read_only_deluge:locked&&body.kind==="deluge"?true:body.read_only_deluge,source_tags:source?tags:undefined,username:mode==="username_password"?body.username:undefined,rss_cookie:mode==="cookie"?body.secret||undefined:undefined,secret:mode!=="cookie"&&mode!=="none"?body.secret||undefined:undefined,clear_secret:mode==="none"&&!!existing||undefined}});
      if(data)onSaved(data); else setError(error?.detail??"Could not save connection.");
    }catch{setError("Could not reach acquisition.");}finally{setBusy(false);}
  }
  return <EditorSheet
    kind={source ? "source" : "client"}
    title={existing ? "Edit connection" : source ? "Add search source" : "Add download client"}
    onDismiss={onCancel}
    busy={busy||detecting}
    error={error}
    onSubmit={e=>{e.preventDefault();void save();}}
    actions={<Button disabled={busy||detecting||!valid}>{busy?"Saving…":"Save connection"}</Button>}
  >
    <div className="form-grid">
      {source && !existing && <SourceDefinition disabled={busy || detecting} apply={draft => {
        const next = adapters.find(a => a.id === draft.kind && a.capabilities.includes("search"));
        if (!next) return setError("This provider type is unavailable.");
        setMode(authenticationMode(next));
        setSuggested({});
        setDetection("");
        setError("");
        setTagText(draft.source_tags?.join(", ") ?? "");
        setBody({...draft,...sourceBudget(next,body)});
      }}/>}
      <Label>Name<Input value={body.name} required maxLength={100} onChange={e=>setBody({...body,name:e.target.value})}/></Label>
      <Label>Type<SelectField aria-label="Type" value={body.kind} onValueChange={next=>changeAdapter(next)}>{adapters.map(a=><SelectItem key={a.id} value={a.id}>{a.name}</SelectItem>)}</SelectField></Label>
      <Label className="span-two">Endpoint URL<Input type="url" value={body.url} required maxLength={2048} placeholder={adapter.endpoint_example} onChange={e=>updateSource({...body,allow_submissions:undefined,url:e.target.value})}/><small>{adapter.endpoint_help}</small></Label>
      {adapter.authentication.length>1&&<Label className="span-two">Authentication<SelectField value={mode} onValueChange={next=>changeMode(next)}>{adapter.authentication.map(m=><SelectItem key={m} value={m}>{authLabels[m]??m}</SelectItem>)}</SelectField></Label>}
      {mode==="username_password"&&<Label className="span-two">Username<Input value={body.username??""} required maxLength={256} autoComplete="off" onChange={e=>setBody({...body,allow_submissions:undefined,username:e.target.value})}/></Label>}
      {mode!=="none"&&<Label className="span-two">{mode==="api_key"?"API key":mode==="cookie"?"Cookie value":"Password"}<Input type="password" autoComplete="new-password" value={body.secret??""} required={!retain} maxLength={4096} placeholder={retain?"Stored · leave blank to retain":""} onChange={e=>updateSource({...body,secret:e.target.value})}/></Label>}
      {mode==="cookie"&&<small className="span-two">Enter the cookie pairs supplied by your provider, such as <code>session=value</code>. Cask sends them only to this HTTPS feed and torrent links on the same origin. Replace them here if they expire.</small>}
      {!cookieTLS&&<p className="error span-two">Session cookies require an HTTPS feed URL.</p>}
      {mode==="none"&&existing?.has_secret&&<p className="notice span-two">Saving will remove the stored credential.</p>}
      {adapter.capabilities.includes("download_mapping")&&<ClientPaths canRoute={adapter.capabilities.includes("download_folders")} config={body} update={setBody}/>}
      {source && <div className="span-two">
        <Label>Indexer tags<Input value={tagText} maxLength={270} placeholder="movies, hd" onChange={e=>setTagText(e.target.value)} /></Label>
        <small>Separate up to eight tags with commas. Choose a tag in Activity to search those indexers together.</small>
        {!validTags && <p role="alert" className="error">Use distinct tags of 1–32 letters, digits, hyphens or underscores. Start with a letter or digit.</p>}
      </div>}
      <SourceOptions adapter={adapter} config={body} update={updateSource} fill={fillCategories}
        caps={existing && !credentialsChanged && !body.secret ? caps : undefined}
        detect={existing ? undefined : detect} detecting={detecting} detection={detection}/>
      <Label className="check-label span-two"><input type="checkbox" checked={body.is_enabled} onChange={e=>setBody({...body,is_enabled:e.target.checked,allow_submissions:e.target.checked?body.allow_submissions:undefined})}/> {optIn || body.read_only_deluge || locked && !source?"Monitor the transfer queue":adapter.capabilities.includes("submit_magnet")?"Enable queue monitoring and download submissions":"Include in searches or transfer observation"}</Label>
      {body.kind==="deluge"&&<div className="span-two client-grant">
        <Label className="check-label"><input type="checkbox" disabled={locked} checked={locked || !!body.read_only_deluge} onChange={e=>setBody({...body,read_only_deluge:e.target.checked})}/>Read-only Deluge queue</Label>
        <small>Import completed videos manually or through watches you enable in Requests. Blocks new downloads and cross-seeding from Cask. Review jobs and restart watches after editing this connection.</small>
        <Label className="check-label"><input type="checkbox" disabled={locked || body.read_only_deluge} checked={!!body.protect_seeding} onChange={e=>setBody({...body,protect_seeding:e.target.checked})}/>Keep new torrents seeding past the ratio limit</Label>
        <small>Disable Deluge's ratio stop and removal rules for new Cask downloads. They can keep using disk space and upload bandwidth until you stop them. Existing torrents keep their settings.</small>
        <Label htmlFor="archive-limit">Maximum unpacked video size (GiB)</Label>
        <Input id="archive-limit" type="number" min={0} max={128} step={1} value={body.archive_limit_gib??0} onChange={e=>setBody({...body,archive_limit_gib:Number(e.target.value)})}/>
        <small>Set 1 to 128 GiB to import videos from one ZIP or RAR set. Cask uses temporary library space and keeps the archive for seeding. For a protected archive, put its password in /config/discovery/archive-passwords/ under the lowercase torrent hash. Zero disables unpacking.</small>
      </div>}
      {optIn&&!locked&&<div className="span-two client-grant">
        <Label className="check-label"><input type="checkbox" disabled={!body.is_enabled} checked={!!body.allow_submissions} onChange={e=>setBody({...body,allow_submissions:e.target.checked})}/>Allow new downloads</Label>
        <small>{body.allow_submissions?"Cask can send downloads when you select this client for a release or rule. Existing transfers stay untouched.":"Read-only. Turn this on to choose this client for movie and TV downloads."}</small>
      </div>}
    </div>
    {credentialsChanged&&mode!=="none"&&<p className="notice">Re-enter the credential after changing the endpoint, connection method or account.</p>}
  </EditorSheet>;
}
function ConnectionCard({connection,adapter,onEdit,onRemove,onTest,locked}: {locked:boolean;onTest:()=>void;connection:Connection;adapter?:Adapter;onEdit:(caps?:S["AcquisitionCapabilities"])=>void;onRemove:()=>void}) {
  const [probe,setProbe]=useState<Probe>();const [busy,setBusy]=useState(false);const [error,setError]=useState("");
  async function test() {
    setBusy(true);setError("");setProbe(undefined);
    try {const c=await authenticatedApiClient();const {data,error}=await c.GET("/api/v1/acquisition/connections/{id}/probe",{params:{path:{id:connection.id}},cache:"no-store"});if(data){setProbe(data);onTest();}else setError(error?.detail??"Could not test connection.");}
    catch{setError("Could not reach acquisition.");}finally{setBusy(false);}
  }
  return <article className="surface acquisition-card"><div className="heading-row"><h3>{connection.name}</h3><Badge className={`${connection.is_enabled?"good":""}`}>{connection.is_enabled?"Enabled":"Disabled"}</Badge></div><p className="muted">{adapter?.name??connection.kind} · {connection.has_rss_cookie?"Session cookie stored":connection.has_secret?"Credential stored":"No credential"}</p><p className="connection-url">{connection.url}</p>
    {!!connection.archive_limit_gib&&<p className="muted">ZIP and RAR imports up to {connection.archive_limit_gib} GiB per video</p>}
    {connection.read_only_deluge && <p className="muted">Read-only queue and reviewed imports</p>}
    {!locked && !connection.read_only_deluge && connection.protect_seeding&&<p className="muted">New torrents ignore Deluge ratio limits</p>}
    {locked && adapter?.capabilities.includes("observe_transfers") && !connection.read_only_deluge && <p className="muted">Queue observation only</p>}
    {!locked && adapter?.capabilities.includes("submission_opt_in")&&connection.is_enabled&&<p className="muted">{connection.allow_submissions?"New downloads allowed":"Read-only queue"}</p>}
    {connection.remote_download_root&&<p className="muted">Custom import paths</p>}
    {(connection.movie_folder||connection.series_folder)&&<p className="muted">{[connection.movie_folder&&`Movies → ${connection.movie_folder}`,connection.series_folder&&`TV → ${connection.series_folder}`].filter(Boolean).join(" · ")}</p>}
    {(connection.flaresolverr_url||connection.movie_category||connection.series_category||connection.episode_query)?<p className="muted">{[connection.flaresolverr_url?"Via FlareSolverr":"Direct",connection.movie_category&&`Movies #${[connection.movie_category,...(connection.additional_movie_categories??[])].join(", #")}`,connection.series_category&&`TV #${[connection.series_category,...(connection.additional_series_categories??[])].join(", #")}`,connection.episode_query==="tvsearch"?"Structured TV search":connection.episode_query&&`Episodes ${connection.episode_query}`].filter(Boolean).join(" · ")}</p>:null}
    {!!connection.source_tags?.length && <small>Tags · {connection.source_tags.join(", ")}</small>}
    {adapter?.capabilities.includes("search") && <small>Priority {connection.priority||25}</small>}
    {!!connection.hourly_queries && (
      <p className="muted">
        {connection.queries_used ?? 0} of {connection.hourly_queries} queries used this hour
        <br/>
        {connection.title_used ?? 0} movie and episode queries, {connection.pack_used ?? 0} pack queries, {connection.feed_used ?? 0}{connection.feed_hourly_limit ? " of " + connection.feed_hourly_limit : ""} feed pages
        {!!connection.feed_hourly_limit && (connection.feed_used ?? 0) >= connection.feed_hourly_limit && " (feeds paused until the next UTC hour)"}
        {", "}{connection.interactive_used ?? 0} manual queries{!!connection.interactive_reserve && " (" + connection.interactive_reserve + " reserved per hour)"}
        {(connection.queries_used ?? 0) >= connection.hourly_queries ? " · Paused until the next UTC hour"
          : (connection.queries_used ?? 0) - (connection.interactive_used ?? 0) >= connection.hourly_queries - (connection.interactive_reserve ?? 0)
            ? " · Manual searches only until the next UTC hour" : null}
      </p>
    )}
    {connection.is_enabled && adapter?.capabilities.includes("search") && <SourceHealth health={connection.health} />}
    {probe&&<><p className={`notice ${probe.reachable?"success":"error"}`} role="status">{probe.message}</p>{probe.capabilities&&<details><summary>Capabilities and categories</summary><p>{[probe.capabilities.search?"Search":"",probe.capabilities.movie_search?"Movies":"",probe.capabilities.tv_search?"TV":""].filter(Boolean).join(" · ") || "No advertised search types"}</p><ul>{probe.capabilities.categories?.map(v=><li key={v.id}>{v.id} · {v.name}</li>)}</ul></details>}{probe.observed_transfers!==undefined&&<p>{probe.observed_transfers} observed {probe.observed_transfers===1?"transfer":"transfers"}</p>}</>}
    {error&&<p role="alert" className="notice error">{error}</p>}
    <div className="actions"><Button variant="secondary" disabled={busy} onClick={()=>void test()}>{busy?"Testing…":"Test connection"}</Button><Button variant="secondary" onClick={()=>onEdit(probe?.capabilities)}>Edit</Button><Button variant="secondary" onClick={onRemove}>Remove</Button></div>
  </article>;
}
function ReleaseSearch({
  connections,
  adapters,
}: {
  connections: Connection[];
  adapters: Adapter[];
}) {
  const [query, setQuery] = useState("");
  const [source, setSource] = useState("");
  const [category, setCategory] = useState("");
  const [result, setResult] = useState<SearchResult>();
  const [links, setLinks] = useState<PageLinks>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [submitted, setSubmitted] = useState({
    query: "",
    source: "",
    category: "",
  });
  const changed =
    submitted.query !== query ||
    submitted.source !== source ||
    submitted.category !== category;
  async function search(url?: string) {
    if (busy) return;
    setBusy(true);
    setError("");
    if (!url) {
      setResult(undefined);
      setSubmitted({ query, source, category });
    }
    try {
      const c = await authenticatedApiClient(url);
      const { data, error, response } = await c.GET(
        "/api/v1/acquisition/releases",
        {
          params: {
            query: {
              query,
              source_id: source || undefined,
              category: category ? Number(category) : undefined,
              limit: 25,
            },
          },
          cache: "no-store",
        },
      );
      if (data) {
        setLinks(pageLinks(response));
        setResult(data);
        if (url) window.scrollTo(0, 0);
      } else setError(error?.detail ?? "Could not search sources.");
    } catch {
      setError("Could not reach acquisition.");
    } finally {
      setBusy(false);
    }
  }
  const sources = connections.filter(
    (c) =>
      c.is_enabled &&
      adapters.some(
        (a) => a.id === c.kind && a.capabilities.includes("search"),
      ),
  );
  return (
    <>
      <form
        className="surface editor"
        onSubmit={(e) => {
          e.preventDefault();
          void search();
        }}
      >
        <div className="form-grid">
          <Label className="span-two">
            Search releases
            <Input
              required
              value={query}
              maxLength={200}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Search configured indexers"
            />
          </Label>
          <Label>
            Indexer
            <SelectField
              value={source}
              onValueChange={(next) => setSource(next)}
            >
              <SelectItem value="">All enabled indexers</SelectItem>
              {Array.from(new Set(sources.flatMap(c=>c.source_tags ?? []))).sort().map(tag=>(
                <SelectItem key={tag} value={"tag:"+tag}>Tag · {tag}</SelectItem>
              ))}
              {sources.map((c) => (
                <SelectItem key={c.id} value={c.id}>
                  {c.name}
                </SelectItem>
              ))}
            </SelectField>
          </Label>
          <Label>
            Category ID (optional)
            <Input
              type="number"
              min={1}
              max={9999999}
              value={category}
              onChange={(e) => setCategory(e.target.value)}
            />
          </Label>
        </div>
        <Button disabled={busy || !sources.length}>
          {busy ? "Searching…" : "Search releases"}
        </Button>
        {!sources.length && (
          <p className="notice">Add and enable an indexer first.</p>
        )}
      </form>
      {error && (
        <p role="alert" className="notice error">
          {error}
        </p>
      )}
      {busy && !result && <Rows label="Searching releases" />}
      {result && !changed && (
        <>
          <SourceStatus sources={result.sources ?? []} />
          <section className="surface">
            <div className="acquisition-summary">
              <h2>{result.items?.length ?? 0} results</h2>
              <small className="muted">Priority, then newest · 25 per source</small>
            </div>
            {result.items?.length ? (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Release</TableHead>
                    <TableHead>Source</TableHead>
                    <TableHead>Size</TableHead>
                    <TableHead>Seeders</TableHead>
                    <TableHead>Published</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {result.items.map((r) => (
                    <TableRow key={r.id}>
                      <TableCell>{r.title}{r.rss_last_seen && <small className="block">RSS history. Last seen {new Date(r.rss_last_seen).toLocaleString()}</small>}</TableCell>
                      <TableCell data-label="Source">
                        {r.source_name}
                        <br />
                        <small>{r.protocol} · Priority {r.priority||25}</small>
                      </TableCell>
                      <TableCell data-label="Size">
                        {size(r.size_bytes)}
                      </TableCell>
                      <TableCell data-label="Seeders">
                        {r.seeders ?? "—"}
                      </TableCell>
                      <TableCell data-label="Published">
                        {r.published_at
                          ? new Date(r.published_at).toLocaleDateString()
                          : "—"}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            ) : (
              <p className="empty">No matching releases returned.</p>
            )}
          </section>
          {(links.prev || links.next) && (
            <nav className="pagination" aria-label="Release pages">
              <span>{busy ? "Searching…" : "Release results"}</span>
              <div>
                <Button
                  variant="secondary"
                  disabled={busy || !links.prev}
                  onClick={() => void search(links.prev)}
                >
                  Previous
                </Button>
                <Button
                  variant="secondary"
                  disabled={busy || !links.next}
                  onClick={() => void search(links.next)}
                >
                  Next
                </Button>
              </div>
            </nav>
          )}
        </>
      )}
    </>
  );
}
function Transfers({transfer}:{transfer:string}) {
  const limit=50;
  const [result,setResult]=useState<Overview>();
  const [cross,setCross]=useState<S["AcquisitionTransfer"]|"history">();
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const [term,setTerm]=useState(transfer);
  const [page,setPage]=useState({offset:0,query:transfer,observed_at:""});
  const start=(query:string)=>{
    if(transfer&&query.trim()!==transfer&&window.location.hash==="#activity/"+transfer)window.history.replaceState(null,"","#activity");
    setPage({offset:0,query:query.trim(),observed_at:""});
  };
  function move(offset:number){
    if(result)setPage({...page,offset,observed_at:result.observed_at});
  }
  useEffect(()=>{
    const controller=new AbortController();
    const signal=controller.signal;
    setBusy(true);
    setError("");
    void(async()=>{
      try{
        const c=await authenticatedApiClient();
        const {data,error,response}=await c.GET("/api/v1/acquisition/transfers",{
          params:{query:{limit,offset:page.offset,query:page.query||undefined,observed_at:page.observed_at||undefined}},
          cache:"no-store",signal,
        });
        if(signal.aborted)return;
        if(data)setResult(data);
        else {
          setResult(undefined);
          setError(response.status===409?"The queue changed. Refresh to return to the first page.":error?.detail??"Could not load transfers.");
        }
      }catch{
        if(!signal.aborted){setResult(undefined);setError("Could not reach acquisition.");}
      }finally{if(!signal.aborted)setBusy(false);}
    })();
    return()=>controller.abort();
  },[page]);
  const total=result?.total??result?.items?.length??0;
  return <>
    <div className="heading-row">
      <div><h2>Transfer queue</h2>
        <small className="muted">{result?"Observed "+new Date(result.observed_at).toLocaleTimeString():"Read-only observation"}</small>
      </div>
      <div className="actions">
        {result?.cross_seeding&&<Button variant="secondary" onClick={()=>setCross("history")}>Cross-seeding jobs</Button>}
        {cross&&<CrossSeed transfer={cross==="history"?undefined:cross} close={()=>setCross(undefined)}/>}
        <SeedingGoals refresh={()=>start(term)}/>
        <Button variant="secondary" disabled={busy} onClick={()=>start(term)}>{busy?"Refreshing…":"Refresh"}</Button>
      </div>
    </div>
    {error&&<p role="alert" className="notice error">{error}</p>}
    <form className="actions transfer-search" onSubmit={e=>{e.preventDefault();start(term);}}>
      <Input type="search" aria-label="Filter transfers" maxLength={200} value={term}
        placeholder="Title, client, label, category, status or ID" onChange={e=>setTerm(e.target.value)}/>
      <Button type="submit" disabled={busy}>Filter</Button>
      <Button type="button" variant="secondary" disabled={busy}
        onClick={()=>{setTerm("ratio:remove");start("ratio:remove");}}>Show ratio removals</Button>
      <Button type="button" variant="secondary" disabled={busy}
        onClick={()=>{setTerm("goal:risk");start("goal:risk");}}>Seeding risks</Button>
      {(term||page.query)&&<Button type="button" variant="secondary" disabled={busy}
        onClick={()=>{setTerm("");start("");}}>Clear</Button>}
    </form>
    {!result&&!error&&<Rows label="Loading transfers"/>}
    {result&&<>
      <SourceStatus sources={result.sources??[]}/>
      {result.history_unsaved&&<p role="alert" className="notice error">Transfer history could not be saved. Refresh to retry.</p>}
      {!!result.history?.length&&<details className="surface" style={{padding:"1rem",overflowWrap:"anywhere"}}>
        <summary style={{cursor:"pointer"}}>Torrent history ({result.history.length})</summary>
        <p className="muted">Latest 50 matching changes observed during queue checks, including removed torrents. Filter by ID to follow one transfer.</p>
        {result.history.map(h=><article key={h.id+h.observed_at} style={{paddingBlock:".5rem"}}>
          <Badge className={h.status==="failed"?"warn":""}>{h.status}</Badge>{" "}
          <strong>{h.title}</strong>
          {h.category&&<span> / Category {h.category}</span>}
          {h.label&&<span> / Label {h.label}</span>}
          {h.share_ratio!=null&&<span> / Share ratio {h.share_ratio.toFixed(2)}</span>}
          {h.ratio_action&&<span> / {ratioRule(h)}</span>}
          <GoalStatus item={h}/>
          <br/><small className="muted"><time dateTime={h.observed_at}>{new Date(h.observed_at).toLocaleString()}</time> / {h.source_name} / {h.id.slice(0,12)}</small>
        </article>)}
      </details>}
      {result.sources?.some(s=>s.is_truncated)&&<p className="notice">Some client queues exceed the observation limit. Filters cover only the transfers shown to Cask.</p>}
      {total>0&&<nav aria-label="Transfer pages" className="pagination">
        <span role="status">{busy?"Loading transfers...":<>{page.offset+1} to {Math.min(page.offset+limit,total)} of {total} {total===1?"transfer":"transfers"}</>}</span>
        {total>limit&&<div>
          <Button variant="secondary" disabled={busy||!page.offset} onClick={()=>move(page.offset-limit)}>Previous</Button>
          <Button variant="secondary" disabled={busy||page.offset+limit>=total} onClick={()=>move(page.offset+limit)}>Next</Button>
        </div>}
      </nav>}
      <section className="surface">
        {result.items?.length?<Table>
          <TableHeader><TableRow>
            <TableHead>Transfer</TableHead><TableHead>Status</TableHead><TableHead>Progress</TableHead><TableHead>Speed</TableHead><TableHead>ETA</TableHead>
          </TableRow></TableHeader>
          <TableBody>{result.items.map(r=><TableRow key={r.id}>
            <TableCell>
              {r.title}<br/><small className="muted">{r.source_name} · {size(r.size_bytes)}</small>
              {r.category&&<><br/><small>Category {r.category}</small></>}
              {r.label&&<><br/><small>Label {r.label}</small></>}
              {r.added_at&&<><br/><small>Added <time dateTime={r.added_at}>{new Date(r.added_at).toLocaleString()}</time></small></>}
              <br/><small className="muted">ID {r.id.slice(0,12)}</small>
              {r.uploaded_bytes!=null&&<><br/><small>Uploaded {size(r.uploaded_bytes)}</small></>}
            </TableCell>
            <TableCell data-label="Status">
              <Badge className={r.status==="failed"?"warn":r.status==="completed"||r.status==="seeding"?"good":""}>{r.status}</Badge>
              {r.share_ratio!=null&&<><br/><small>Ratio {r.share_ratio.toFixed(2)}</small></>}
              {r.seeding_seconds!=null && r.seeding_seconds>0 && <><br/><small>Seeded {Math.floor(r.seeding_seconds/3600)}h {Math.floor(r.seeding_seconds%3600/60)}m {r.seeding_seconds%60}s</small></>}
              {r.ratio_action&&<><br/><small>{ratioRule(r)}</small></>}
              <GoalStatus item={r}/>
              {r.buffer && <TransferPreview key={r.id} id={r.id} title={r.title} initial={r.buffer}/>}
              {r.can_import_deluge&&<div><DelugeImport transfer={r}/></div>}
              {r.can_cross_seed&&<div><Button size="sm" variant="secondary" onClick={()=>setCross(r)}>Cross-seed</Button></div>}
            </TableCell>
            <TableCell data-label="Progress">{r.progress==null?"—":<>
              <Progress value={r.progress*100} aria-label={"Progress for "+r.title}/>
              <small>{Math.round(r.progress*100)}%</small>
            </>}</TableCell>
            <TableCell data-label="Speed">
              {r.download_bytes_per_second==null&&r.upload_bytes_per_second==null&&"—"}
              {r.download_bytes_per_second!=null&&<div>Down {size(r.download_bytes_per_second)}/s</div>}
              {r.upload_bytes_per_second!=null&&<div>Up {size(r.upload_bytes_per_second)}/s</div>}
            </TableCell>
            <TableCell data-label="ETA">{eta(r.eta_seconds)}</TableCell>
          </TableRow>)}</TableBody>
        </Table>:<p className="empty">{transfer&&page.query===transfer?"Torrent not found in this queue. Check the client connection or refresh transfers.":page.query?"No matching transfers.":result.sources?.length?"No observed transfers.":"Add and enable a transfer client first."}</p>}
      </section>
    </>}
  </>;
}
export default function Acquisition({embedded=false,mode="settings",onSettings,transfer=""}:{transfer?:string;embedded?:boolean;mode?:"settings"|"activity";onSettings?:()=>void}) {
  const [locked,setLocked]=useState(false);
  const [proxy,setProxy]=useState<boolean>();
  const [managedVPN,setManagedVPN]=useState(false);
  const [connections,setConnections]=useState<Connection[]>();const [adapters,setAdapters]=useState<Adapter[]>([]);const [error,setError]=useState("");const [revision,setRevision]=useState(0);const [editing,setEditing]=useState<Connection|"new-client"|"new-source">();
  useEffect(()=>{const controller=new AbortController();void(async()=>{try{const c=await authenticatedApiClient();const [connectionsResult,adapterResult]=await Promise.all([c.GET("/api/v1/acquisition/connections",{cache:"no-store",signal:controller.signal}),c.GET("/api/v1/acquisition/adapters",{cache:"no-store",signal:controller.signal})]);if(controller.signal.aborted)return;if(connectionsResult.data&&adapterResult.data){setLocked(!!connectionsResult.data.clients_read_only);setConnections(connectionsResult.data.items??[]);setAdapters(adapterResult.data.items??[]);setProxy(!!adapterResult.data.source_proxy);setManagedVPN(!!adapterResult.data.managed_vpn);}else setError(connectionsResult.error?.detail??adapterResult.error?.detail??"Could not load acquisition adapters and connections.");}catch{if(!controller.signal.aborted)setError("Could not reach acquisition.");}})();return()=>controller.abort();},[revision]);
  async function remove(cn:Connection){if(!window.confirm(`Remove Cask's connection to ${cn.name}? The upstream client and its data will not change.`))return;setError("");try{const c=await authenticatedApiClient();const {error,response}=await c.DELETE("/api/v1/acquisition/connections/{id}",{params:{path:{id:cn.id},header:{"If-Match":`"rev-${cn.revision}"`}}});if(response.ok)setRevision(v=>v+1);else setError(error?.detail??"Could not remove connection.");}catch{setError("Could not reach acquisition.");}}
  const [caps,setCaps]=useState<S["AcquisitionCapabilities"]>();
  function connectionSaved(saved: Connection) {
    // The PUT returns the committed, redacted connection. Show it immediately
    // while refreshing the list for changes from other administrators.
    setConnections(current => current?.some(c => c.id === saved.id)
      ? current.map(c => c.id === saved.id ? saved : c)
      : [...(current ?? []), saved]);
    setEditing(undefined);
    setError("");
    setRevision(v => v + 1);
  }
  const Root=embedded?"section":"main";
  const availableAdapters=editing==="new-client"?adapters.filter(a=>a.capabilities.includes("observe_transfers")):editing==="new-source"?adapters.filter(a=>a.capabilities.includes("search")):adapters;
  return <Root className={embedded?"setup-module":"library"}>
    {mode==="settings" && managedVPN && <p className="muted">Check the gateway and choose protected traffic in <a href="#vpn">VPN &amp; routing</a>.</p>}
    {mode==="settings" && !managedVPN && proxy!==undefined && <details className="surface">
      <summary>Network routing · Sources {proxy?"via configured proxy":"direct"}</summary>
      <p>Searches, feeds and release files {proxy?"require the configured proxy. Failed connections stop the search.":"use the server network."} Download clients have their own network settings.</p>
      <p>Use the VPN Compose overlay for Cask Torrent. Check your VPN gateway for tunnel health before enabling transfers.</p>
    </details>}
    <div className="heading-row"><div><h1>{mode==="activity"?"Activity":embedded?"Acquisition":"Sources & clients"}</h1><p className="muted">{mode==="activity"?"Track downloads and find releases.":"Configure the services Cask uses to find and retrieve media."}</p></div>
      {mode==="settings"&&<div className="actions heading-actions"><Button variant="secondary" disabled={!adapters.some(a=>a.capabilities.includes("search"))} onClick={()=>setEditing("new-source")}>Add search source</Button><Button disabled={!adapters.some(a=>a.capabilities.includes("observe_transfers"))} onClick={()=>setEditing("new-client")}>Add download client</Button></div>}{mode==="activity"&&onSettings&&<Button variant="secondary" onClick={onSettings}>Manage sources & clients</Button>}
    </div>
    {error&&<p role="alert" className="notice error">{error} <Button variant="secondary" onClick={()=>{setError("");setRevision(v=>v+1);}}>Reload</Button></p>}
    {locked && <p className="notice" role="status">Download clients are read-only. Cask can check queues but cannot submit downloads or cross-seed. Saving a client keeps it read-only.</p>}
    {mode==="settings"&&<>{editing&&availableAdapters.length>0&&<Editor locked={locked} caps={caps} adapters={availableAdapters} key={typeof editing==="string"?editing:editing.id} existing={typeof editing==="string"?undefined:editing} onCancel={()=>setEditing(undefined)} onSaved={connectionSaved}/>}{!connections&&!error&&<Cards label="Loading connections"/>}{connections?.length?<div className="connection-grid">{connections.map(c=><ConnectionCard locked={locked} key={c.id+":"+c.revision} connection={c} onTest={()=>setRevision(v=>v+1)} adapter={adapters.find(a=>a.id===c.kind)} onEdit={(values)=>{setCaps(values);setEditing(c);}} onRemove={()=>void remove(c)}/>)}</div>:connections&&<div className="surface empty">No sources or download clients configured.</div>}</>}
    {mode==="activity"&&<Tabs defaultValue="transfers">
      <TabsList className="tabs acquisition-tabs" aria-label="Activity">
        <TabsTrigger value="transfers">Transfers</TabsTrigger>
        <TabsTrigger value="search">Release search</TabsTrigger>
      </TabsList>
      <TabsContent value="transfers"><Transfers transfer={transfer}/></TabsContent>
      <TabsContent value="search"><ReleaseSearch connections={connections??[]} adapters={adapters}/></TabsContent>
    </Tabs>}
  </Root>;
}
