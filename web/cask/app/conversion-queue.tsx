"use client";

import { useEffect, useRef, useState } from "react";
import { Pause, Play, X } from "lucide-react";
import { Progress } from "@/components/ui/progress";
import { SelectField, SelectItem } from "@/components/ui/select";
import { Panel } from "@/components/ui/panel";
import { Button } from "@/components/ui/button";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Queue = components["schemas"]["ConversionQueue"];
type Job = Queue["items"][number] | Queue["library"][number];
function jobID(job: Job) {
  return "monitor_id" in job ? job.monitor_id : job.request_id;
}
const priority = { importing: 0, waiting: 1, import_failed: 2, imported: 3 };
const encoderNames = {
  cpu: "CPU (x264)",
  nvenc: "NVIDIA NVENC",
  vaapi: "VA-API",
};

const labels = {
  importing: "Processing",
  waiting: "Waiting",
  import_failed: "Failed",
  imported: "Completed",
};

function clock(seconds: number) {
  const n = Math.floor(seconds);
  const pair = (v: number) => String(v).padStart(2, "0");
  return [Math.floor(n / 3600), pair(Math.floor(n / 60) % 60), pair(n % 60)].join(":");
}

function EncodingProgress({ job }: { job: Job }) {
  if (!job.progress) return null;
  const { seconds, duration, speed, disc, discs } = job.progress;
  const percent = duration ? Math.min(99, Math.floor(100 * seconds / duration)) : undefined;
  return (
    <div className="my-2">
      {percent !== undefined && <Progress value={percent} aria-label={`Conversion progress for ${job.title}`} />}
      <small>
        {percent !== undefined && `${percent}% · `}
        {disc && discs ? `Disc ${disc} of ${discs} / ` : ""}{clock(seconds)}{duration ? ` of ${clock(duration)}` : " processed"}
        {speed ? ` · ${speed.toLocaleString(undefined, {maximumSignificantDigits: 3})}×` : ""}
      </small>
    </div>
  );
}

export function ConversionQueue({ refresh }: { refresh: () => void }) {
  const [open, setOpen] = useState(false);
  return <>
    <Button variant="secondary" onClick={() => setOpen(true)}>Conversions</Button>
    {open && <QueueDialog refresh={refresh} close={() => setOpen(false)} />}
  </>;
}

function QueueDialog({ close, refresh }: { close: () => void; refresh: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [queue, setQueue] = useState<Queue>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [choice, setChoice] = useState<{ encoder: Queue["encoder"]; revision: number }>();
  const [tested, setTested] = useState<number>();
  const [testing, setTesting] = useState(false);
  const [confirm, setConfirm] = useState<string>();
  const [stopped, setStopped] = useState("");
  const [offline, setOffline] = useState(false);
  useEffect(() => { dialog.current?.showModal(); }, []);
  useEffect(() => {
    if (busy) return;
    const controller = new AbortController();
    const { signal } = controller;
    let timer: number;
    async function load() {
      try {
        const api = await authenticatedApiClient();
        const { data } = await api.GET("/api/v1/conversions", { signal, cache: "no-store" });
        if (signal.aborted) return;
        if (data) setQueue(data);
        setOffline(!data);
      } catch {
        if (!signal.aborted) setOffline(true);
      } finally {
        if (!signal.aborted) timer = window.setTimeout(load, 5000);
      }
    }
    void load();
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [busy]);

  async function stop(job: Job) {
    if (busy || !job.can_stop) return;
    setBusy(true);
    setError("");
    setStopped("");
    try {
      const api = await authenticatedApiClient();
      const params = { path: { id: jobID(job) }, header: { "If-Match": '"rev-' + job.revision + '"' } };
      const { data, error } = "monitor_id" in job
        ? await api.PUT("/api/v1/conversions/library/{id}/stop", { params })
        : await api.PUT("/api/v1/conversions/{id}/stop", { params });
      if (data) {
        setQueue(data);
        setStopped("monitor_id" in job
          ? `Stopped ${job.title}. The original stays active. Monitoring remains paused.`
          : `Stopped ${job.title}. You can import the original from Requests.`);
        refresh();
      } else setError(error?.detail ?? "Could not stop the conversion.");
    } catch {
      setError("Connection interrupted. Check the queue before trying again.");
    } finally {
      setConfirm(undefined);
      setBusy(false);
    }
  }

  async function applyEncoder(encoder: Queue["encoder"]) {
    if (!queue || busy) return;
    setBusy(true);
    setTesting(true);
    setTested(undefined);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = await api.PUT("/api/v1/conversions/encoder", {
        params: { header: { "If-Match": '"rev-' + queue.revision + '"' } },
        body: { encoder },
      });
      if (data) {
        setQueue(data);
        setChoice(undefined);
        setTested(data.revision);
      } else setError(error?.detail ?? "Could not verify the encoder.");
    } catch {
      setError("Connection interrupted. Check the current encoder before trying again.");
    } finally {
      setTesting(false);
      setBusy(false);
    }
  }

  const selected = choice && choice.revision === queue?.revision ? choice.encoder : queue?.encoder;

  async function toggle() {
    if (!queue || busy) return;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = await api.PUT("/api/v1/conversions", {
        params: { header: { "If-Match": '"rev-' + queue.revision + '"' } },
        body: { paused: !queue.paused },
      });
      if (data) setQueue(data);
      else setError(error?.detail ?? "Unable to change the queue.");
    } catch {
      setError("Connection interrupted. Check the queue before trying again.");
    } finally { setBusy(false); }
  }

  const jobs: Job[] = [...(queue?.items ?? []), ...(queue?.library ?? [])];
  jobs.sort((a, b) => priority[a.status] - priority[b.status] || Date.parse(b.updated_at) - Date.parse(a.updated_at));

  return <Panel ref={dialog} className="title-dialog monitor-dialog maintenance-dialog"
    aria-label="Conversions" onCancel={e => { e.preventDefault(); if (!busy) close(); }}>
    <div className="dialog-top">
      <h2>Conversions</h2>
      <Button variant="ghost" size="icon" aria-label="Close conversions" disabled={busy} onClick={close}><X size={18} /></Button>
    </div>
    <div className="panel-body">
      {offline && <p role="alert">Queue unavailable. Retrying in five seconds.</p>}
      {!offline && !queue && <p>Loading queue…</p>}
      {queue && <>
        <strong role="status">{queue.paused ? "Queue paused" : "Queue enabled"}</strong>
        <p>{queue.active} processing · {queue.waiting} waiting · {queue.failed} failed · {queue.completed} completed</p>
        {queue.serialized && <p>Library writes run one at a time to protect your free space reserve.</p>}
        {queue.paused && <p>Current work will finish. Waiting conversions will resume when you enable the queue.</p>}
        {selected && <>
          <strong>Video encoder · {encoderNames[queue.encoder]}</strong>
          <p>Changes apply when a job starts. Selective imports still copy H.264 video.</p>
          <SelectField aria-label="Video encoder" value={selected} disabled={busy || offline}
            onValueChange={value => {
              setChoice({ encoder: value as Queue["encoder"], revision: queue.revision });
              setTested(undefined);
              setError("");
            }}>
            {Object.entries(encoderNames).map(([value, label]) =>
              <SelectItem value={value} key={value}>{label}</SelectItem>
            )}
          </SelectField>
          <div className="actions">
            <Button variant="secondary" disabled={busy || offline} onClick={() => void applyEncoder(selected)}>
              {testing ? "Testing…" : selected === queue.encoder ? "Test encoder" : "Test and use"}
            </Button>
          </div>
          {tested === queue.revision && <p role="status">Sample encode passed.</p>}
        </>}
        {!jobs.length && <p>Choose an MKV import in Requests or prepare a compatible copy in Wanted → Versions.</p>}
        {queue.items.some(job => job.status === "import_failed") && <p>Open the failed movie in Requests to retry its import.</p>}
        {stopped && <p role="status">{stopped}</p>}
        <ul>
          {jobs.map((job) => (
            <li key={jobID(job)}>
              {"monitor_id" in job ? <>
                <strong>{job.title}</strong>
                <div>{labels[job.status]} · Library copy</div>
                {!!job.max_source_percent && <div>Output limit · {job.max_source_percent}% of original</div>}
                <small>Wanted → Versions · Monitoring paused</small>
              </> : <>
              <strong>{job.title} ({job.year})</strong>
              <div>{labels[job.status]} · {job.mode === "selective" ? "Reuse H.264 and AAC" : "Full conversion"}</div>
              {job.keep_subtitles && <div>Keep embedded subtitles</div>}
              {!!job.max_output_gib && <small>Output limit · {job.max_output_gib} GiB</small>}
              </>}
              <EncodingProgress job={job} />
              <div className="muted">{job.message}</div>
              <small><time dateTime={job.updated_at}>{new Date(job.updated_at).toLocaleString()}</time></small>
              {job.can_stop && (confirm === jobID(job) + ":" + job.revision ? (
                <>
                  <p>{"monitor_id" in job
                    ? "Discard the unfinished copy? The original stays active and monitoring remains paused."
                    : "Discard the unfinished conversion? The download stays in your client."}</p>
                  <div className="actions">
                    <Button variant="secondary" disabled={busy} onClick={() => setConfirm(undefined)}>Keep job</Button>
                    <Button disabled={busy || offline} onClick={() => void stop(job)}>Confirm stop</Button>
                  </div>
                </>
              ) : (
                <div className="actions">
                  <Button variant="secondary" disabled={busy || offline}
                    onClick={() => setConfirm(jobID(job) + ":" + job.revision)}>Stop conversion</Button>
                </div>
              ))}
            </li>
          ))}
        </ul>
        {queue.active + queue.waiting + queue.failed + queue.completed > jobs.length && <p>Showing up to 50 jobs per source, with active work first.</p>}
      </>}
    </div>
    <div className="panel-foot">
      {error && <p role="alert" className="notice error">{error}</p>}
      <div className="actions">
        <Button variant="secondary" disabled={busy} onClick={close}>Done</Button>
        {queue && <Button disabled={busy || offline} onClick={() => void toggle()}>
          {queue.paused ? <Play size={15} /> : <Pause size={15} />}
          {queue.paused ? "Resume queue" : "Pause queue"}
        </Button>}
      </div>
    </div>
  </Panel>;
}
