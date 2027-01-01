"use client";

import { useState } from "react";
import { ChartColumn } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Report = components["schemas"]["ViewingReport"];
type Metric = "starts" | "finishes" | "seconds";
const labels = {starts:"Starts", finishes:"Finishes", seconds:"Estimated time"};

function format(value:number,metric:Metric) {
  if (metric !== "seconds") return value.toLocaleString();
  if (value < 60) return value+"s";
  if (value < 3600) return Math.floor(value/60)+"m";
  return Math.floor(value/3600)+"h "+Math.floor(value%3600/60)+"m";
}

export function ViewingAnalytics() {
  const [report,setReport] = useState<Report>();
  const [busy,setBusy] = useState(false);
  const [failed,setFailed] = useState(false);
  const [metric,setMetric] = useState<Metric>("starts");
  const [index,select] = useState<number>();
  async function load() {
    setBusy(true);
    setFailed(false);
    try {
      const api = await authenticatedApiClient();
      const {data} = await api.GET("/api/v1/playback/analytics",{cache:"no-store",signal:AbortSignal.timeout(10000)});
      if (!data) throw Error();
      setReport(data);
      select(undefined);
    } catch {setFailed(true);}
    finally {setBusy(false);}
  }
  const days = report?.days ?? [];
  const selected = days[index ?? days.length-1];
  const max = Math.max(1,...days.map(d=>d[metric]));
  return <Card className="editor viewing-report">
    <div className="heading-row">
      <h2><ChartColumn size={18} aria-hidden/> Server viewing</h2>
      <Button variant="secondary" disabled={busy} onClick={()=>void load()}>
        {busy?"Loading…":report?"Refresh viewing":"View analytics"}
      </Button>
    </div>
    <small>Last 30 days of saved Cask playback · UTC · Private sessions excluded</small>
    {failed && <p role="alert">Could not refresh viewing analytics. Try again.</p>}
    {report && selected && <>
      <div className="viewing-totals">
        <span><strong>{report.recent_viewers}</strong> Viewers in last 2 min</span>
        <span><strong>{report.viewers}</strong> Unique viewers</span>
        <span><strong>{report.videos}</strong> Videos played</span>
      </div>
      <div className="viewing-metrics" role="group" aria-label="Statistic to chart">
        {(Object.keys(labels) as Metric[]).map(key=><Button key={key} size="sm" variant="secondary"
          aria-pressed={key===metric} onClick={()=>setMetric(key)}>
          {labels[key]} · {format(days.reduce((n,d)=>n+d[key],0),key)}
        </Button>)}
      </div>
      <div className="viewing-chart" aria-hidden="true">
        {days.map((day,i)=><div key={day.date} onPointerDown={()=>select(i)} onPointerEnter={e=>{if(e.pointerType==="mouse")select(i);}}>
          <span data-selected={selected===day} style={{height:Math.max(2,100*day[metric]/max)+"%",opacity:day[metric]?1:.2}}/>
        </div>)}
      </div>
      <input type="range" min={0} max={days.length-1} value={index??days.length-1}
        aria-label="Viewing day" aria-valuetext={selected.date} onChange={e=>select(Number(e.target.value))}/>
      <output aria-live="polite">{selected.date} · {selected.starts} starts · {selected.finishes} finishes · {format(selected.seconds,"seconds")} estimated</output>
      <small>Updated {new Date(report.as_of).toLocaleString()}. Starts include a replay or return after 30 minutes. Time counts short forward intervals between saves. Daily counters begin with this update.</small>
    </>}
  </Card>;
}
