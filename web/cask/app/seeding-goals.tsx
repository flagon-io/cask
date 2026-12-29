"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { EditorSheet } from "@/components/ui/editor-sheet";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Schema = components["schemas"];
type Goal = Schema["SeedingGoal"];
type Draft = { origin: string; hours: string; ratio: string; protect: boolean };

export function GoalStatus({item}:{item: Schema["AcquisitionTransfer"] | Schema["TransferChange"]}) {
  const goal=item.seeding_goal;
  if(!goal)return null;
  const descriptions={risk:"Seeding at risk",pending:"Seeding goal pending",met:"Seeding goal met",unknown:"Goal data unavailable"};
  const remaining=goal.hours && item.seeding_seconds!=null ? Math.max(0,goal.hours*3600-item.seeding_seconds) : 0;
  const targets=[goal.hours && goal.hours+"h",goal.ratio && "ratio "+goal.ratio].filter(Boolean);
  return <div className="seed-status">
    <Badge className={goal.status==="risk"?"warn":goal.status==="met"?"good":""}>{descriptions[goal.status]}</Badge>
    <small>Target {targets.join(" and ")}{goal.matches>1&&" across "+goal.matches+" trackers"}</small>
    {remaining>0&&<small>{Math.ceil(remaining/60)} min of seeding left</small>}
    {goal.status==="risk"&&<small>Check the transfer and ratio limits in Deluge.</small>}
  </div>;
}

function toDraft(goal:Goal):Draft {
  return {...goal,hours:String(goal.hours),ratio:String(goal.ratio)};
}
function originOnly(value:string) {
  try {
    const url=new URL(value);
    return url.protocol==="https:" && !!url.hostname && !url.username && !url.password &&
      /^https:\/\/[^/?#@%\\\s]+$/.test(value);
  } catch {return false;}
}

export function SeedingGoals({refresh}:{refresh:()=>void}) {
  const [open,setOpen]=useState(false);
  const [revision,setRevision]=useState<number>();
  const [rows,setRows]=useState<Draft[]>([]);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const [notice,setNotice]=useState("");
  async function load(){
    setOpen(true);setBusy(true);setError("");setNotice("");setRevision(undefined);setRows([]);
    try{
      const api=await authenticatedApiClient();
      const {data,error}=await api.GET("/api/v1/acquisition/seeding-goals",{cache:"no-store"});
      if(!data){setError(error?.detail??"Could not load seeding goals.");return;}
      setRevision(data.revision);
      setRows((data.goals??[]).map(toDraft));
    }catch{setError("Could not load seeding goals.");}
    finally{setBusy(false);}
  }
  function change(index:number,patch:Partial<Draft>){
    setRows(rows.map((g,i)=>i===index?{...g,...patch}:g));
    setError("");
  }
  async function save(){
    if(busy||revision===undefined)return;
    const goals=rows.map(g=>({...g,origin:g.origin.trim(),hours:Number(g.hours),ratio:Number(g.ratio)}));
    if(goals.some(g=>!originOnly(g.origin))){
      setError("Enter an HTTPS origin only. Remove paths, usernames and query strings.");return;
    }
    if(new Set(goals.map(g=>g.origin.toLowerCase())).size!==goals.length){
      setError("Each tracker can have one goal.");return;
    }
    if(goals.some(g=>!(g.hours>0||g.ratio>0))){
      setError("Set a positive seeding time or ratio for each tracker.");return;
    }
    setBusy(true);setError("");
    try{
      const api=await authenticatedApiClient();
      const {data,error}=await api.PUT("/api/v1/acquisition/seeding-goals",{
        params:{header:{"If-Match":'"rev-'+revision+'"'}},body:{goals}
      });
      if(!data){setError(error?.detail??"Could not save goals. Reopen the editor to refresh.");return;}
      setOpen(false);setNotice("Seeding goals saved.");refresh();
    }catch{setError("Could not confirm the save. Reopen the editor to check.");}
    finally{setBusy(false);}
  }
  return <>
    {notice&&<small role="status">{notice}</small>}
    <Button variant="secondary" onClick={()=>void load()} disabled={busy}>Seeding goals</Button>
    {open&&<EditorSheet kind="client" title="Deluge seeding goals" onDismiss={()=>setOpen(false)}
      onSubmit={e=>{e.preventDefault();void save();}} busy={busy} error={error}
      actions={<><Button type="button" variant="secondary" disabled={busy} onClick={()=>setOpen(false)}>Cancel</Button>
        <Button type="submit" disabled={busy||revision===undefined}>Save goals</Button></>}>
      <p>Match the exact HTTPS tracker origin across Deluge clients. Never paste an announce URL or passkey. Set either minimum to zero to ignore it.</p>
      <p>Both minimums must be met. For multiple matching trackers the highest time and ratio apply. Cask never stops or removes a torrent when a goal is met.</p>
      {rows.map((g,i)=><section key={i} className="seed-rule">
        <div className="heading-row"><strong>Tracker {i+1}</strong>
          <Button type="button" variant="secondary" aria-label={"Remove tracker "+(i+1)}
            onClick={()=>setRows(rows.filter((_,j)=>i!==j))}>Remove</Button></div>
        <Label>Tracker origin<Input required type="url" autoComplete="off" maxLength={300} placeholder="https://tracker.example.org"
          value={g.origin} onChange={e=>change(i,{origin:e.target.value})}/></Label>
        <div className="form-grid">
          <Label>Seed hours<Input type="number" min={0} max={8760} step={1} required value={g.hours} onChange={e=>change(i,{hours:e.target.value})}/></Label>
          <Label>Share ratio<Input type="number" min={0} max={1000} step="any" required value={g.ratio} onChange={e=>change(i,{ratio:e.target.value})}/></Label>
        </div>
        <Label className="check-label"><input type="checkbox" checked={g.protect} onChange={e=>change(i,{protect:e.target.checked})}/>
          Keep new matching private torrents seeding past Deluge limits</Label>
        {g.protect&&<small>Disables ratio stops and removal when Cask adds a verified private torrent from this origin. It can keep using bandwidth after the goal is met. Existing transfers and daemon defaults stay unchanged.</small>}
      </section>)}
      {revision!==undefined&&rows.length<32&&<Button type="button" variant="secondary" onClick={()=>setRows([...rows,{origin:"",hours:"0",ratio:"1",protect:false}])}>Add tracker</Button>}
    </EditorSheet>}
  </>;
}
