"use client";

import { useEffect, useState } from "react";
import { EditorSheet } from "@/components/ui/editor-sheet";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type S = components["schemas"];
type Props = { transfer?: S["AcquisitionTransfer"]; close: () => void; };
const endpoint = "/api/v1/acquisition/cross-seeds";

export function CrossSeed({transfer,close}:Props) {
  const [overview,setOverview]=useState<S["CrossSeedOverview"]>();
  const [source,setSource]=useState("");
  const [query,setQuery]=useState(transfer?.title.slice(0,200)??"");
  const [matches,setMatches]=useState<S["CrossSeedMatches"]>();
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const [refresh,setRefresh]=useState(0);
  useEffect(()=>{
    const controller=new AbortController();
    const {signal}=controller;
    let timer: ReturnType<typeof setTimeout> | undefined;
    async function load() {
      try {
        const api=await authenticatedApiClient();
        const {data}=await api.GET(endpoint,{cache:"no-store",signal});
        if(!data)throw Error();
        if(signal.aborted)return;
        setOverview(data);
        if(data.jobs.some(j=>j.status==="verifying"))timer=setTimeout(load,2000);
      } catch {
        if(!signal.aborted)setError("Could not check jobs. Reopen cross-seeding to refresh.");
      }
    }
    void load();
    return ()=>{controller.abort();clearTimeout(timer)};
  },[refresh]);

  async function submit(candidate?:string) {
    if(!transfer||busy||!source)return;
    const search={client_id:transfer.connection_id,transfer_id:transfer.id,source_id:source,query:query.trim()};
    setBusy(true);
    setError("");
    setMatches(undefined);
    try {
      const api=await authenticatedApiClient();
      if(candidate){
        const {data,error}=await api.POST(endpoint,{body:{search,candidate_id:candidate}});
        if(!data)setError(error?.detail??"Check the job list before retrying.");
        setRefresh(v=>v+1);
      } else {
        const {data,error}=await api.POST("/api/v1/acquisition/cross-seeds/search",{body:search});
        if(!data)setError(error?.detail??"Could not check this tracker.");
        else setMatches(data);
      }
    } catch {
      setError("The request was interrupted. Check recent jobs before retrying.");
      setRefresh(v=>v+1);
    } finally {setBusy(false)}
  }
  const jobs=overview?.jobs.filter(j=>!transfer||j.transfer_id===transfer.id);
  return <EditorSheet kind="client" title={transfer?"Cross-seed with Deluge":"Cross-seeding jobs"}
    onDismiss={close} busy={busy} error={error} onSubmit={event=>{event.preventDefault();void submit()}}
    actions={transfer&&<Button type="submit" disabled={!source||query.trim().length<2||busy}>{busy?"Checking...":"Find matches"}</Button>}>
    {transfer&&<>
      <strong className="span-two break-words">{transfer.title}</strong>
      <p className="span-two muted">Choose a different tracker. Searching and confirming can each fetch up to eight torrent files and count against tracker limits.</p>
      {overview?.sources.length===0?<p className="span-two">Set a private tracker origin on a Torznab or Torrent RSS source in Settings.</p>:
        <Label className="span-two">Private source<SelectField aria-label="Private source" value={source}
          onValueChange={id=>{setSource(id);setMatches(undefined);setError("")}} disabled={busy}>
          <SelectItem value="">Choose a source</SelectItem>
          {overview?.sources.map(s=><SelectItem key={s.id} value={s.id}>{s.name}</SelectItem>)}
        </SelectField></Label>}
      <Label className="span-two">Release search<Input required minLength={2} maxLength={200} value={query}
        onChange={e=>{setQuery(e.target.value);setMatches(undefined)}}/></Label>
    </>}
    {matches&&<>
      <p className="span-two" role="status">{matches.items.length} possible matches / {matches.inspected} inspected / {matches.duplicates} duplicates.
        {matches.limited&&" Search limited. Try a narrower query or check source limits."}</p>
      {matches.items.length>0&&<small className="span-two">Each job can use a full extra copy. Cask verifies every piece before adding a new seeding torrent. The original stays in place.</small>}
      {matches.items.map(m=><div className="span-two grid gap-2 break-words" key={m.id}>
        <strong>{m.title}</strong>
        <small>{m.files} {m.files===1?"file":"files"} / {(m.size_bytes/1e6).toFixed(1)} MB</small>
        <Button type="button" disabled={busy} onClick={()=>submit(m.id)}>Verify and seed</Button>
      </div>)}
    </>}
    {jobs?.length===0&&!transfer&&<p className="span-two">No cross-seeding jobs yet. Open a seeding Deluge transfer to find matches.</p>}
    {jobs?.map(job=><div className="span-two grid gap-1 break-words" key={job.id} role="status">
      <strong>{job.title}</strong>
      <small>{job.source_name} / {new Date(job.updated_at).toLocaleString()}</small>
      <span>{job.message}</span>
      <small>Folder {job.id}</small>
      {job.status==="submitted"&&<a href={"#activity/"+job.target_id} onClick={close}>View in Activity</a>}
    </div>)}
  </EditorSheet>;
}
