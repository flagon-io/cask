"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { plexRequest } from "./plex-button";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Policy = components["schemas"]["RetentionPolicy"];
type Report = components["schemas"]["RetentionReport"];
const endpoint = "/api/v1/storage/retention";

type Member = {id: string; name: string};

function MemberSearch({protect, rules}: {
  protect: (member: Member) => void;
  rules: Policy["requesters"];
}) {
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<Member[]>([]);
  const [status, setStatus] = useState("");
  const [loading, setLoading] = useState(false);
  async function find() {
    setLoading(true);
    setStatus("");
    setResults([]);
    try {
      const roster = await plexRequest({action:"members",query:query.trim()}, AbortSignal.timeout(8000));
      setResults(roster.members.map(({id,name}: Member) => ({id,name})));
      if (!roster.members.length) setStatus("No matching members.");
      else if (roster.next) setStatus("More members match. Narrow your search.");
    } catch {
      setStatus("Could not search members. Use an exact account ID below.");
    } finally { setLoading(false); }
  }
  return <>
    <div className="retention-search">
      <label>Member name<Input value={query} disabled={loading} onChange={e=>{
        setQuery(e.target.value); setResults([]); setStatus("");
      }} onKeyDown={e=>{if(e.key==="Enter"){e.preventDefault();void find();}}}/></label>
      <Button type="button" variant="secondary" disabled={loading} onClick={()=>void find()}>Find member</Button>
    </div>
    {status && <small role="status">{status}</small>}
    {results.map(member=><div className="retention-result" key={member.id}>
      <span>{member.name} · <small>{member.id}</small></span>
      <Button type="button" size="sm" variant="secondary" disabled={rules.some(r=>r.account===member.id)}
        onClick={()=>protect(member)}>Protect {member.name}</Button>
    </div>)}
  </>;
}

export function LibraryRetention() {
  const [report, show] = useState<Report>();
  const [policy, set] = useState<Policy>();
  const [previewed, preview] = useState(false);
  const [confirmed, confirm] = useState(false);
  const [busy, wait] = useState(false);
  const [message, note] = useState("");
  const [account, enter] = useState("");
  const [filter, search] = useState("");
  const [names, setNames] = useState<Record<string,string>>({});
  function change(values: Partial<Policy>) {
    if (!policy) return;
    set({...policy, ...values});
    preview(false);
    confirm(false);
    note("Preview your changes before saving.");
  }
  async function run(action: "load" | "preview" | "save") {
    if (busy) return;
    wait(true);
    note("");
    try {
      const client = await authenticatedApiClient();
      const body = {policy: policy!, confirm: confirmed};
      const { data, response } = action === "load" ? await client.GET(endpoint,{cache:"no-store"}) :
        action === "preview" ? await client.POST(endpoint,{body}) : await client.PUT(endpoint,{body});
      if (!data) {
        note(response.status === 412 ? "Settings changed. Reload to review them." : "Check the rules and storage configuration, then try again.");
        preview(false);
        return;
      }
      show(data);
      set(data.policy);
      preview(action === "preview");
      confirm(false);
      note(action === "save" ? "Cleanup settings saved." : action === "preview" ? "Preview only. No files changed." : "");
    } catch {note("Could not reach library cleanup. Reload to check the saved settings."); preview(false);}
    finally {wait(false);}
  }
  const items = report?.items ?? [];
  const matches = items.filter(r => (r.title+" "+r.key+" "+r.requester).toLowerCase().includes(filter.toLowerCase()));
  const users = [...new Set(items.map(i=>i.requester).filter((id): id is string=>!!id))];
  const update = (i:number, fields:Partial<Policy["requesters"][number]>) =>
    change({requesters:policy!.requesters.map((r,n)=>i===n?{...r,...fields}:r)});
  return <details className="surface" style={{padding:"1rem",overflowWrap:"anywhere"}}
    onToggle={e=>{if(e.currentTarget.open && !report)void run("load")}}>
    <summary>Library cleanup</summary>
    <p>Review Cask imports when storage runs low. Protected titles and requesters always stay. Linked downloads and upgrade versions are excluded.</p>
    {policy && report && <fieldset disabled={busy} style={{border:0,padding:0,minWidth:0,display:"grid",gap:12}}>
      <strong>{report.storage_known ? report.used_percent+"% of the library drive used" : "Storage unavailable · cleanup blocked"}</strong>
      {report.message && <p>{report.message}</p>}
      <label className="monitor-check"><input type="checkbox" checked={policy.enabled} onChange={e=>change({enabled:e.target.checked})}/>Enable automatic removal</label>
      <label>File type
        <select value={policy.kind} onChange={e=>change({kind:e.target.value as Policy["kind"]})}>
          <option value="movie">Movies</option><option value="series">Episodes</option><option value="both">Movies and episodes</option>
        </select>
      </label>
      {([["threshold","Drive usage threshold (%)",100],["limit","Maximum files per batch",50],["days","Minimum days to keep",3650]] as const).map(([key,label,max])=>
        <label key={key}>{label}<Input type="number" min={1} max={max} value={policy[key]} onChange={e=>change({[key]:Number(e.target.value)})}/></label>)}
      <label className="monitor-check"><input type="checkbox" checked={!!policy.watch_days}
        onChange={e=>change({watch_days:e.target.checked?30:0})}/>Require requester to finish watching</label>
      {!!policy.watch_days && <>
        <label>Days since last saved viewing<Input type="number" min={1} max={3650} value={policy.watch_days}
          onChange={e=>change({watch_days:Math.max(1,Number(e.target.value))})}/></label>
        <small>Only a completed view of this file after import counts. Any unfinished household view or unavailable viewing record protects the file. Private sessions leave no record.</small>
      </>}
      <strong>Requester exceptions</strong>
      <MemberSearch rules={policy.requesters} protect={member=>{
        setNames(prev=>({...prev,[member.id]:member.name}));
        change({requesters:[...policy.requesters,{account:member.id,keep:true,days:policy.days}]});
      }}/>
      <label>Account ID<Input value={account} onChange={e=>enter(e.target.value)} list="retention-accounts" placeholder="Choose a requester or enter an ID"/></label>
      <datalist id="retention-accounts">{users.map(id=><option key={id} value={id}/>)}</datalist>
      <Button variant="secondary" type="button" disabled={!account.trim() || policy.requesters.some(r=>r.account===account.trim())} onClick={()=>{
        change({requesters:[...policy.requesters,{account:account.trim(),keep:true,days:policy.days}]});enter("");
      }}>Protect requester</Button>
      {policy.requesters.map((r,i)=><section key={r.account}>
        <strong>{Object.hasOwn(names,r.account) && names[r.account]+" · "}{r.account}</strong>
        <label className="monitor-check"><input type="checkbox" checked={r.keep} onChange={e=>update(i,{keep:e.target.checked})}/>Always keep</label>
        {!r.keep && <label>Days to keep for this requester<Input type="number" min={1} max={3650} value={r.days} onChange={e=>update(i,{days:Number(e.target.value)})}/></label>}
        <Button type="button" variant="secondary" onClick={()=>change({requesters:policy.requesters.filter(v=>v.account!==r.account)})}>Use default rule</Button>
      </section>)}
      <strong>Protected titles</strong>
      {policy.keep.map(key=><Button key={key} type="button" variant="secondary" onClick={()=>change({keep:policy.keep.filter(k=>k!==key)})}>
        Unprotect {items.find(i=>i.key===key)?.title ?? key}
      </Button>)}
      <p>Each batch waits at least 24 hours. Disabling cleanup or changing a rule cancels the pending batch. Final removal permanently deletes the library file.</p>
      <Button type="button" variant="secondary" onClick={()=>void run("preview")}>Preview cleanup</Button>
      <strong>{items.filter(i=>i.eligible).length} selected · {(items.reduce((total,i)=>total+(i.eligible?i.bytes:0),0)/2**30).toFixed(2)} GiB · {items.length} reviewed</strong>
      {!!items.length && <Input aria-label="Filter cleanup list" value={filter} placeholder="Filter by title or requester" onChange={e=>search(e.target.value)}/>}
      {matches.slice(0,100).map(item=><article key={item.id}>
        <strong>{item.title}</strong> · {(item.bytes/1073741824).toFixed(2)} GiB
        <p>{item.requester || "No requester"} · {item.reason}</p>
        {item.remove_after && <p>Removal scheduled after {new Date(item.remove_after).toLocaleString()}</p>}
        {!policy.keep.includes(item.key) && <Button type="button" variant="secondary" onClick={()=>change({keep:[...policy.keep,item.key]})}>Keep {item.key.startsWith("movie")?"movie":"series"}</Button>}
      </article>)}
      {matches.length>100 && <small>Showing the first 100. Filter by title or requester to narrow the list.</small>}
      {policy.enabled && previewed && <label className="monitor-check"><input type="checkbox" checked={confirmed} onChange={e=>confirm(e.target.checked)}/>Allow permanent removal after the 24-hour review period, including future eligible imports.</label>}
      <Button type="button" disabled={!previewed || (policy.enabled && !confirmed)} onClick={()=>void run("save")}>Save cleanup rules</Button>
    </fieldset>}
    <p role="status">{busy?"Checking cleanup rules…":message}</p>
    <Button type="button" variant="secondary" disabled={busy} onClick={()=>void run("load")}>Reload saved rules</Button>
  </details>;
}
