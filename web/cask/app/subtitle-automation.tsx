"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { ruleName, type Rule } from "./subtitle-profiles";

type Settings = components["schemas"]["SubtitleAutomation"];
type Config = components["schemas"]["SubtitleAutomationConfig"];
const path = "/api/v1/playback/subtitle-automation";
const scopes = { both: "Movies and episodes", movies: "Movies only", series: "Episodes only" };

export function SubtitleAutomation({rules}:{rules:Rule[]}) {
  const [settings, setSettings] = useState<Settings>();
  const [scope, setScope] = useState<Config["scope"]>("both");
  const [limit, setLimit] = useState("5");
  const [upgrade,setUpgrade] = useState(false);
  const [autoSync,setAutoSync] = useState(false);
  const [review, setReview] = useState<Config>();
  const [busy, setBusy] = useState(false);
  const [error, fail] = useState("");
  const daily = Number(limit);
  const valid = Number.isInteger(daily) && daily >= 1 && daily <= 100;
  async function sync(body?:Config) {
    if (busy) return;
    setBusy(true);
    fail("");
    try {
      const api = await authenticatedApiClient();
      const result = body ? await api.PUT(path,{body}) : await api.GET(path,{cache:"no-store"});
      if (!result.data) {
        fail(result.error?.detail ?? "Could not confirm the subtitle rule. Refresh before trying again.");
        return;
      }
      setSettings(result.data);
      setUpgrade(!!result.data.upgrade);
      setAutoSync(!!result.data.auto_sync);
      setScope(result.data.scope);
      setLimit(String(result.data.daily_limit));
      setReview(undefined);
    } catch {
      fail("Could not reach the subtitle queue. Refresh to check the saved rule.");
    } finally {
      setBusy(false);
    }
  }

  return <details className="sq-schedules" onToggle={e=>{
    if (e.currentTarget.open) void sync();
    else setReview(undefined);
  }}>
    <summary>Automatic library subtitles</summary>
    {settings && <>
      <strong>{settings.enabled ? (settings.available ? "Enabled" : "Paused by server") : "Off"}</strong>
      {settings.enabled && <p>{scopes[settings.scope]} &middot; {settings.rules.map(ruleName).join(", ")}</p>}
      <small>{settings.used} of {settings.daily_limit} automatic searches used today (UTC)</small>
      {settings.enabled && <small role="status">{settings.message} {settings.next && "Next check " + new Date(settings.next).toLocaleString()}</small>}
      {!settings.available && <p>Enable OpenSubtitles downloads on the server to run library checks.</p>}
      {settings.available && !review && <>
        <p>Use the language requirements selected above for existing and future local videos.</p>
        <div className="form-grid">
          <label>Apply to
            <SelectField aria-label="Apply subtitles to" value={scope} onValueChange={v=>setScope(v as Config["scope"])}>
              {Object.entries(scopes).map(([id,name])=><SelectItem key={id} value={id}>{name}</SelectItem>)}
            </SelectField>
          </label>
          <label>Daily search limit
            <Input type="number" min={1} max={100} value={limit} onChange={e=>setLimit(e.target.value)}/>
          </label>
        </div>
        <label className="check-label"><input type="checkbox" checked={upgrade} onChange={e=>setUpgrade(e.target.checked)}/>Upgrade provider tracks to exact release matches</label>
        <label className="check-label"><input type="checkbox" checked={autoSync} onChange={e=>setAutoSync(e.target.checked)}/>Sync new dialogue tracks to local audio</label>
        {!valid && <small>Choose 1 to 100 searches per day.</small>}
      </>}
      {review ? <div className="sq-summary">
        <strong>{scopes[review.scope]}</strong>
        {review.rules.map(r=><p key={r.language+r.kind}>{ruleName(r)}</p>)}
        <p>This replaces the library rule. Cask will send TMDB IDs, episode numbers and subtitle filters to OpenSubtitles for up to {review.daily_limit} searches per UTC day. Each unique exact release match can use one download from your quota.</p>
        {review.upgrade && <p>Replace a non-exact OpenSubtitles download only with a unique exact match in the same language and track type. Uploaded, embedded and sidecar tracks stay untouched.</p>}
        {review.auto_sync && <p>Cask estimates a single timing correction of up to 10 seconds from the first eight minutes of audio. Uncertain matches keep their original timing.</p>}
        <p>Downloads are shared with viewers in Cask. This continues after you close the browser. Editing a profile later leaves the saved rule unchanged.</p>
        <div className="actions">
          <Button variant="secondary" disabled={busy} onClick={()=>setReview(undefined)}>Back</Button>
          <Button disabled={busy} onClick={()=>void sync(review)}>Allow automatic downloads</Button>
        </div>
      </div> : <div className="actions">
        {settings.available && <Button disabled={busy||!valid||!rules.length} onClick={()=>setReview({
          revision:settings.revision,enabled:true,scope,daily_limit:daily,rules,upgrade,auto_sync:autoSync,
        })}>Review library rule</Button>}
        {settings.enabled && <Button variant="secondary" disabled={busy} onClick={()=>void sync({
          revision:settings.revision,enabled:false,upgrade:settings.upgrade,auto_sync:settings.auto_sync,scope:settings.scope,daily_limit:settings.daily_limit,rules:settings.rules,
        })}>Stop library rule</Button>}
      </div>}
      {settings.enabled && <small>Stopping prevents future searches and downloads. Requests already sent can finish. Individual schedules stay active.</small>}
    </>}
    {error && <p role="alert">{error}</p>}
    <Button variant="ghost" disabled={busy} onClick={()=>void sync()}>Refresh library checks</Button>
    {settings?.recent.map((r,i)=><article key={i}>
      <strong>{r.title}</strong>
      <small>{ruleName(r)} &middot; {new Date(r.checked).toLocaleString()}</small>
      <p>{r.message}</p>
    </article>)}
  </details>;
}
