"use client";

import { LibraryRetention } from "./library-retention";
import { Input } from "@/components/ui/input";
import { useEffect, useState } from "react";
import { Check, CircleAlert, HardDrive, LoaderCircle } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Report = components["schemas"]["StorageCheck"];

export function StorageCheck({
  shared,
  readOnly = false,
  configured,
}: {
  readOnly?: boolean;
  shared: boolean;
  configured: boolean;
}) {
  const [report, setReport] = useState<Report>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function check() {
    setBusy(true);
    setError("");
    setReport(undefined);
    try {
      const c = await authenticatedApiClient();
      const { data } = await c.POST("/api/v1/storage/check", {
        cache: "no-store",
      });
      if (!data) throw Error();
      setReport(data);
    } catch {
      setError(
        "Could not check storage. Verify the service is running and retry.",
      );
    } finally {
      setBusy(false);
    }
  }
  const checks: [string, boolean, string][] = report?.configured
    ? [
        [
          "Downloads",
          report.downloads,
          "Check the download mount and read permissions.",
        ],
        [
          "Library",
          report.library && report.writable,
          "Check the media mount, space and write permissions.",
        ],
        ...(report.shared
          ? [
              [
                "Hardlinks",
                report.hardlink,
                "Use one writable data share for downloads and media.",
              ] as [string, boolean, string],
            ]
          : []),
        [
          "Atomic swaps",
          report.exchange,
          "Keep automatic upgrades off until the filesystem supports atomic swaps.",
        ],
        [
          "Cleanup",
          report.cleanup,
          "Look for leftover .cask-check- files in the configured folders.",
        ],
      ]
    : [];
  return (
    <Card className="editor storage-check">
      <div className="storage-heading">
        <HardDrive aria-hidden size={18} />
        <h2>Storage</h2>
        <Button variant="secondary" onClick={check} disabled={busy}>
          {busy && (
            <LoaderCircle aria-hidden size={14} className="animate-spin" />
          )}
          {busy ? "Checking…" : "Check storage"}
        </Button>
      </div>
      <p className="muted">
        {shared ? "Shared data · Hardlinks" : "Separate folders · Copies"}. Test
        temporary files in{" "}
        {shared ? "the download and library folders" : "the library"}. Media
        stays untouched.
      </p>
      {configured && !readOnly && <><ReserveEditor report={report} /><LibraryRetention /></>}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      <div role="status">
        {report && !report.configured && (
          <p>
            Set the completed download path or use the shared data template to
            enable imports.
          </p>
        )}
        {report?.free_bytes != null && (
          <p>
            {(report.free_bytes / 2 ** 30).toLocaleString(undefined, {
              maximumFractionDigits: 1,
            })}{" "}
            GiB free{" "}
            {report.same_filesystem
              ? "across downloads and library on one filesystem"
              : "in the library"}
            {report.same_filesystem === true && !report.shared && (
              <small> · Copies need space for both files.</small>
            )}
          </p>
        )}
        {report?.download_free_bytes != null && !report.same_filesystem && (
          <p>
            {(report.download_free_bytes / 2 ** 30).toLocaleString(undefined, {
              maximumFractionDigits: 1,
            })}{" "}
            GiB free in downloads
          </p>
        )}
        {checks.map(([name, ok, hint]) => (
          <div className="storage-result" key={name}>
            {ok ? (
              <Check size={16} aria-hidden />
            ) : (
              <CircleAlert size={16} aria-hidden />
            )}
            <div>
              <strong>{name}</strong> · {ok ? "Passed" : "Check needed"}
              {!ok && <small>{hint}</small>}
            </div>
          </div>
        ))}
      </div>
    </Card>
  );
}

type Policy = components["schemas"]["ReserveSettings"];

function ReserveEditor({report}:{report?: Report}) {
  const [percent, setPercent] = useState("0");
  const [maximum, setMaximum] = useState("0");
  const [policy, setPolicy] = useState<Policy>();
  const [value, setValue] = useState("");
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const [revision, reload] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    async function load() {
      try {
        const c = await authenticatedApiClient();
        const { data } = await c.GET("/api/v1/storage/reserve", {
          cache: "no-store",
          signal,
        });
        if (!data) throw Error();
        if (!signal.aborted) {
          setPolicy(data);
          setValue(String(data.gib));
        setPercent(String(data.max_used_percent ?? 0));
        setMaximum(String(data.max_used_gib ?? 0));
        }
      } catch {
        if (!signal.aborted) setError("Could not load the free space reserve.");
      }
    }
    void load();
    return () => controller.abort();
  }, [revision]);
  async function save() {
    if (!policy) return;
    setSaving(true);
    setError("");
    setNotice("");
    try {
      const c = await authenticatedApiClient();
      const { data, error } = await c.PUT("/api/v1/storage/reserve", {
        params: { header: { "If-Match": '"rev-' + policy.revision + '"' } },
        body: { gib: Number(value), max_used_gib:Number(maximum), max_used_percent:Number(percent) },
      });
      if (data) {
        setPolicy(data);
        setValue(String(data.gib));
        setPercent(String(data.max_used_percent ?? 0));
        setMaximum(String(data.max_used_gib ?? 0));
        setNotice(data.gib || data.max_used_percent || data.max_used_gib ? "Reserve saved" : "Reserve disabled");
      } else setError(error?.detail ?? "Could not save the reserve.");
    } catch {
      setError(
        "Connection interrupted. Check the saved reserve before retrying.",
      );
    } finally {
      setSaving(false);
    }
  }
  const valid =
    value.trim() !== "" &&
    Number.isInteger(Number(value)) &&
    Number(value) >= 0 &&
    Number(value) <= 1048576 && /^[0-9]+$/.test(percent) && Number(percent)<=100 &&
    /^[0-9]+$/.test(maximum) && Number(maximum)<=1048576;
  const changed=Number(value)!==policy?.gib || Number(percent)!==(policy?.max_used_percent??0) || Number(maximum)!==(policy?.max_used_gib??0);
  function capacity(name:string,total?:number,free?:number|null) {
    if(!valid || !total || free==null)return null;
    const gib=2**30;
    const floor=Math.max(Number(value)*gib,total*(1-(Number(percent)||100)/100), Number(maximum)?total-Number(maximum)*gib:0);
    const used = Math.min(total, Math.max(0, total - free));
    const room = Math.max(0, free - floor);
    const limit = Math.max(0, total - floor);
    const size = (bytes: number) => (bytes/gib).toLocaleString(undefined,{maximumFractionDigits:1})+" GiB";
    return <section className="drive-budget" aria-label={name+" storage budget"}>
      <strong>{name} · {size(room)} available within these limits</strong>
      <div className="drive-gauge" aria-hidden="true">
        <span style={{width:100*used/total+"%"}}/>
        <span style={{width:100*room/total+"%"}}/>
        {limit>0 && limit<total && <i style={{left:100*limit/total+"%"}}/>}
      </div>
      <small>{size(used)} used of {size(total)} · {size(limit)} ceiling</small>
      {room===0 && <small role="status">No room for new work. Free space or adjust these limits.</small>}
    </section>;
  }
  return (
    <form
      className="reserve-editor"
      onSubmit={(e) => {
        e.preventDefault();
        if (!saving && valid) void save();
      }}
    >
      <strong>Storage budget</strong>
      <small>Set a ceiling per mounted filesystem. All files on it count. Zero turns off that limit. Cask waits before writing more and never deletes files to meet a budget.</small>
      <label htmlFor="storage-percent">Maximum drive usage (%)</label>
      <div>
        <Input id="storage-percent" type="number" min={0} max={100} value={percent} disabled={!policy||saving} onChange={e=>{setPercent(e.target.value); setNotice("");}}/>
        {[50,80].map(n=><Button key={n} type="button" variant="secondary" size="sm" disabled={!policy||saving} aria-pressed={Number(percent)===n} onClick={()=>{setPercent(String(n));setNotice("");}}>{n}%</Button>)}
      </div>
      <label htmlFor="storage-maximum">Maximum used space (GiB)</label>
      <Input id="storage-maximum" type="number" min={0} max={1048576} value={maximum} disabled={!policy||saving} onChange={e=>{setMaximum(e.target.value); setNotice("");}}/>
      <small>For half of a dedicated drive, enter 50%. On Unraid a share may span disks. Use a free space reserve and configure per-disk minimums on the host.</small>
      {capacity(report?.same_filesystem?"Shared drive":"Library",report?.total_bytes,report?.free_bytes)}
      {!report?.same_filesystem && capacity("Downloads",report?.download_total_bytes,report?.download_free_bytes)}
      <label htmlFor="reserve-gib">Free space reserve (GiB)</label>
      <div>
        <Input
          id="reserve-gib"
          type="number"
          inputMode="numeric"
          value={value}
          disabled={!policy || saving}
          min={0}
          max={1048576}
          step={1}
          required
          aria-describedby="reserve-hint"
          onChange={(e) => {
            setValue(e.target.value);
            setNotice("");
          }}
        />
        <Button
          variant="secondary"
          disabled={saving || !policy || !valid || !changed}
        >
          {saving ? "Saving…" : "Save reserve"}
        </Button>
      </div>
      <small id="reserve-hint">
        Keep this much free on each mounted volume. Automatic downloads with
        imports enabled and library writes wait when space runs low. Set 0 to
        disable.
      </small>
      {notice && <small role="status">{notice}</small>}
      {error && (
        <div role="alert" className="error">
          {error}
          <Button
            type="button"
            variant="secondary"
            onClick={() => {
              setError("");
              setPolicy(undefined);
              reload((n) => n + 1);
            }}
          >
            Reload reserve
          </Button>
        </div>
      )}
    </form>
  );
}
