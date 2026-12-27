"use client";

import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Panel } from "@/components/ui/panel";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { uuidV7 } from "@/lib/uuid";
import { ruleName } from "./subtitle-profiles";

type Schema = components["schemas"];
type Job = Schema["SubtitleJob"];
const statuses: Record<Job["status"],string> = {
  pending: "Scheduled", review: "Check download", expired: "Expired",
  cancelled: "Cancelled", imported: "Imported", covered: "Already covered",
};
const path = "/api/v1/playback/subtitle-jobs/{id}";

export function ScheduleSubtitle({title, plan}: {title: string; plan: Schema["SubtitlePlan"]}) {
  const [open, show] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, fail] = useState("");
  const [job, setJob] = useState<Job>();
  const dialog = useRef<HTMLDialogElement>(null);
  const id = useRef("");
  useEffect(() => { if (open) dialog.current?.showModal(); }, [open]);
  async function save() {
    setBusy(true);
    fail("");
    try {
      id.current ||= uuidV7();
      const client = await authenticatedApiClient();
      const {data,error} = await client.PUT(path, {params:{path:{id:id.current}},body:plan});
      if (!data) { fail(error?.detail ?? "Could not schedule this subtitle."); return; }
      setJob(data);
      show(false);
    } catch {
      fail("Could not confirm the schedule. Retry or check the subtitle queue.");
    } finally { setBusy(false); }
  }
  if (job) return <p role="status">{statuses[job.status]} · See Scheduled checks in the subtitle queue.</p>;
  return <>
    <Button variant="secondary" onClick={() => show(true)}>Schedule exact match</Button>
    {open && <Panel ref={dialog} className="title-dialog conversation" aria-label="Schedule subtitle"
      onCancel={e => {e.preventDefault(); if (!busy) show(false);}}>
      <div className="dialog-top"><h2>Schedule subtitle</h2></div>
      <div className="panel-body">
        <strong>{title}</strong>
        <p>{ruleName(plan)}</p>
        <p>Check OpenSubtitles daily for seven days, even with this browser closed.
          A single matching release name allows one download using your provider quota.
          Timing and translation quality can vary.</p>
        <p>Cask will share the imported track with viewers of this file. You can cancel future checks in the subtitle queue.</p>
        {error && <p role="alert">{error}</p>}
      </div>
      <div className="panel-foot"><div className="actions">
        <Button variant="secondary" disabled={busy} onClick={() => show(false)}>Cancel</Button>
        <Button disabled={busy} onClick={() => void save()}>Allow one download</Button>
      </div></div>
    </Panel>}
  </>;
}

export function SubtitleSchedules() {
  const [jobs, setJobs] = useState<Schema["SubtitleJobs"]>();
  const [busy, setBusy] = useState(false);
  const [error, fail] = useState("");
  async function load(id?: string) {
    setBusy(true);
    fail("");
    try {
      const api = await authenticatedApiClient();
      if (id) {
        const {data} = await api.DELETE(path, {params:{path:{id}}});
        if (!data) { fail("Could not confirm cancellation. Refresh checks."); return; }
      }
      const {data} = await api.GET("/api/v1/playback/subtitle-jobs",{cache:"no-store"});
      if (!data) { fail("Could not load scheduled checks."); return; }
      setJobs(data);
    } catch { fail("Could not reach the subtitle queue."); }
    finally { setBusy(false); }
  }
  return <details className="sq-schedules" onToggle={e => { if (e.currentTarget.open && !busy) void load(); }}>
    <summary>Scheduled checks</summary>
    <Button variant="secondary" disabled={busy} onClick={() => void load()}>Refresh checks</Button>
    {error && <p role="alert">{error}</p>}
    {jobs && !jobs.enabled && <p>Checks paused. OpenSubtitles downloads are disabled.</p>}
    {jobs && !jobs.items.length && <p>No scheduled checks yet.</p>}
    {jobs?.items.map(j => <article key={j.id}>
      <strong>{j.title}</strong>
      <small>{ruleName(j)} · {statuses[j.status]} · Checks {j.checks}</small>
      <p>{j.message}</p>
      {j.next && <>
        <small>Next check {new Date(j.next).toLocaleString()} · Ends {new Date(j.expires).toLocaleString()}</small>
        <Button variant="secondary" disabled={busy} onClick={() => void load(j.id)}>Cancel checks</Button>
      </>}
    </article>)}
  </details>;
}
