"use client";

import { useEffect, useState } from "react";
import { ChevronRight, CircleAlert, RefreshCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { authenticatedApiClient } from "@/lib/api-client";
import type { View } from "./shell";
import { StorageCheck } from "./storage-check";

type Section = {
  title: string;
  target: View;
  summary: string;
  issues: string[];
};

function count(n:number, noun:string) {
  return n.toLocaleString()+" "+noun+(n===1?"":"s");
}

function report(title:string, target:View, summary:string, issues:string[]=[]):Section {
  return {title,target,summary,issues};
}

async function snapshot(signal: AbortSignal) {
  const api = await authenticatedApiClient();
  const opts = {signal:AbortSignal.any([signal,AbortSignal.timeout(15_000)]),cache:"no-store" as const};
  // Fail independently so an unavailable service does not hide the others.
  const [library,clients,sources,wanted,jobs,alerts,automation] = await Promise.all([
    api.GET("/api/v1/catalog/inventory",{...opts,params:{query:{limit:1}}}).then(r=>r.data).catch(()=>undefined),
    api.GET("/api/v1/acquisition/transfers",opts).then(r=>r.data).catch(()=>undefined),
    api.GET("/api/v1/acquisition/connections",opts).then(r=>r.data).catch(()=>undefined),
    api.GET("/api/v1/monitors",{...opts,params:{query:{limit:3,status:"attention"}}}).then(r=>r.data).catch(()=>undefined),
    api.GET("/api/v1/conversions",opts).then(r=>r.data).catch(()=>undefined),
    api.GET("/api/v1/notifications",opts).then(r=>r.data).catch(()=>undefined),
    api.GET("/api/v1/movie-automation",opts).then(r=>r.data).catch(()=>undefined),
  ]);
  const rows: Section[] = [];
  const missing = (title:string,target:View) => report(title,target,"",["Status unavailable. Refresh or open this section."]);
  if (library) {
    const issues = (library.sources??[]).filter(s=>s.status==="unavailable").map(s=>s.name+" is unavailable");
    const age = Date.now()-Date.parse(library.refreshedAt);
    if (age>86400000) issues.push("Inventory snapshot is over 24 hours old");
    rows.push(report("Library","library",count((library.sources??[]).length,"source")+" · Inventory updated "+new Date(library.refreshedAt).toLocaleString(),issues));
  } else rows.push(missing("Library","library"));
  if (clients) {
    const issues = (clients.sources??[]).filter(s=>s.status==="unavailable").map(s=>s.name+" is unavailable");
    const failed = (clients.items??[]).filter(t=>t.status==="failed").length;
    if (failed) issues.push(count(failed,"failed transfer"));
    rows.push(report("Download clients","activity",count((clients.sources??[]).length,"client")+" · "+count((clients.items??[]).length,"transfer")+" observed",issues));
  } else rows.push(missing("Download clients","activity"));
  if (sources) {
    const enabled = (sources.items??[]).filter(item=>item.is_enabled);
    const issues:string[] = [];
    for (const item of enabled) {
      const h = item.health;
      if (h?.retry_at && Date.parse(h.retry_at)>Date.now()) {
        issues.push(item.name+" · Backing off until "+new Date(h.retry_at).toLocaleString());
      } else if ([h?.probe,h?.search,h?.feed,h?.download].some(check=>check?.consecutive_failures)) {
        issues.push(item.name+" · Latest check failed");
      }
    }
    rows.push(report("Sources & clients","acquisition",enabled.length+" enabled · Last recorded checks",issues));
  } else rows.push(missing("Sources & clients","acquisition"));
  if (wanted) {
    const issues = (wanted.feeds??[]).filter(f=>f.problem).map(f=>f.source+" · "+f.problem);
    if (wanted.total) issues.unshift(count(wanted.total,"monitor")+" needing attention · "+wanted.items.map(m=>m.media.title).join(", ")+(wanted.total>wanted.items.length?" …":""));
    rows.push(report("Wanted","wanted",count(wanted.monitor_count,"monitor")+" · "+count((wanted.feeds??[]).length,"feed"),issues));
  } else rows.push(missing("Wanted","wanted"));
  rows.push(jobs ? report("Conversions","requests",jobs.active+" active · "+jobs.waiting+" waiting",
    jobs.failed ? [count(jobs.failed,"failed conversion")] : []) : missing("Conversions","requests"));
  rows.push(alerts ? report("Notifications","notifications",alerts.queued_count+" queued",
    alerts.failed_count ? [alerts.failed_count+(alerts.failed_count===1?" failed delivery":" failed deliveries")+" in retained history"] : []) : missing("Notifications","notifications"));
  return {rows,automation,library,health:alerts?.health??[],attention:!!wanted?.total,checked:new Date()};
}

export function SystemHealth({navigate}:{navigate:(view:View,attention?:boolean)=>void}) {
  const [result,setResult] = useState<Awaited<ReturnType<typeof snapshot>>>();
  const [revision,refresh] = useState(0);
  const [busy,setBusy] = useState(true);
  const [error,setError] = useState("");
  useEffect(()=>{
    const controller = new AbortController();
    const {signal} = controller;
    setBusy(true);
    setError("");
    void snapshot(signal).then(data=>{
      if (!signal.aborted) setResult(data);
    }).catch(()=>{
      if (!signal.aborted) setError("Could not refresh system health. Check your session and try again.");
    }).finally(()=>{
      if (!signal.aborted) setBusy(false);
    });
    return ()=>controller.abort();
  },[revision]);
  return <main className="library preferences system-health">
    <div className="heading-row">
      <div><h1>System health</h1>
        <p className="muted" role="status">{busy ? "Checking services…" : result ? "Last checked "+result.checked.toLocaleString() : ""}</p>
      </div>
      <Button variant="secondary" disabled={busy} onClick={()=>refresh(v=>v+1)}><RefreshCw size={16}/>Refresh</Button>
    </div>
    {error && <p className="notice error" role="alert">{error}</p>}
    {result && <>
      {[true,false].map(problems=>{
        const rows = result.rows.filter(row=>!!row.issues.length===problems);
        if (!rows.length) return null;
        return <section key={String(problems)}>
          <h2>{problems?"Needs attention":"Service activity"}</h2>
          <div className="surface">
            {rows.map(row=><Button className="settings-tile" key={row.title}
              onClick={()=>navigate(row.target,row.target==="wanted" && result.attention)}>
              {problems && <CircleAlert size={17}/>}
              <span><strong>{row.title}</strong>
                {row.issues.slice(0,3).map((issue,i)=><small className="health-issue" key={i}>{issue}</small>)}
                {row.issues.length>3 && <small>+{row.issues.length-3} more</small>}
                {row.summary && <small>{row.summary}</small>}
              </span>
              <ChevronRight className="tile-arrow" size={15}/>
            </Button>)}
          </div>
        </section>;
      })}
      {result.health.length>0 && <section>
        <h2>Service health history</h2>
        <p className="muted">Recent checks from Notifications. A gap means no sample was recorded.</p>
        <div className="surface">
          {[...new Set(result.health.map(h=>h.service))].map(name=>{
            const samples=result.health.filter(h=>h.service===name);
            const last=samples[0];
            return <details key={name} className="stage-wanted">
              <summary>{name.startsWith("plex/")?"Plex · "+(result.library?.sources?.find(s=>s.id===name.slice(5))?.name??name.slice(5)):name} / {last.healthy?"Online":"Unavailable"} / {samples.filter(h=>!h.healthy).length} failed of {samples.length} checks</summary>
              {samples.map(h=><p key={h.at}>{new Date(h.at).toLocaleString()} / {h.healthy?"Online":"Unavailable"} / {h.milliseconds} ms</p>)}
            </details>;
          })}
        </div>
      </section>}
      {result.automation
        ? <StorageCheck readOnly configured={!!result.automation.can_import} shared={!!result.automation.hardlink_imports}/>
        : <p className="notice error">Storage settings unavailable. Refresh to try again.</p>}
    </>}
  </main>;
}
