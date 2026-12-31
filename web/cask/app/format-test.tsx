"use client";

import { useState } from "react";
import { FlaskConical } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { sizeBytes } from "./format-conditions";
import { reasons } from "./release-rejections";

type Schema = components["schemas"];
export function FormatTest({ limits, valid }: {
  limits: Schema["QualityLimits"];
  valid: boolean;
}) {
  const [suffix, setSuffix] = useState("");
  const [busy, setBusy] = useState(false);
  const [report, setReport] = useState<{ key: string; data?: Schema["FormatResult"]; error?: string }>();
  const [size, setSize] = useState("");
  const needsSize = limits.formats?.some(f => f.conditions?.some(c => c.kind === "size"));
  const usesGroup = limits.formats?.some(f => f.conditions?.some(c => c.kind === "release_group"));
  const bytes = needsSize ? sizeBytes(Number(size)) : undefined;
  const ready = valid && !busy && !!suffix.trim() &&
    (bytes === undefined || (Number.isSafeInteger(bytes) && bytes > 0));
  const key = JSON.stringify([limits, suffix, bytes]);
  const result = report?.key === key ? report : undefined;

  async function run() {
    setBusy(true);
    setReport(undefined);
    try {
      const api = await authenticatedApiClient();
      const { data, error } = await api.POST("/api/v1/acquisition/format-test", {
        body: { limits, suffix, size_bytes: bytes },
      });
      setReport({ key, data, error: data ? undefined : error?.detail ?? "Check the profile settings." });
    } catch {
      setReport({ key, error: "Could not reach the acquisition service." });
    } finally {
      setBusy(false);
    }
  }

  return (
    <details className="score-editor">
      <summary>Test release labels <small>Offline</small></summary>
      <p>Paste everything after the movie year or episode number. This checks format rules and scores. No source search or download.</p>
      {usesGroup && <p>Keep the group suffix, such as 1080p.WEB-DL-Example. For absolute episodes, put the leading [Group] before the labels.</p>}
      <Label>Sample release labels
        <Input maxLength={512} placeholder="1080p.WEB-DL.HEVC.Atmos" value={suffix}
          onChange={e => setSuffix(e.target.value)}
          onKeyDown={e => { if (e.key === "Enter") { e.preventDefault(); if (ready) void run(); } }}/>
      </Label>
      {needsSize && <Label>Sample size (GiB)
        <Input type="number" min={0} step="any" placeholder="Whole release" value={size}
          onChange={e => setSize(e.target.value)}
          onKeyDown={e => { if (e.key === "Enter") { e.preventDefault(); if (ready) void run(); } }} />
      </Label>}
      <Button type="button" variant="secondary" disabled={!ready} onClick={()=>void run()}>
        <FlaskConical size={15}/>{busy ? "Checking…" : "Test labels"}
      </Button>
      {result?.error && <p role="alert" className="notice error">{result.error}</p>}
      {result?.data && <div role="status" style={{overflowWrap:"anywhere"}}>
        <strong>{result.data.rejection ? reasons[result.data.rejection] : "Label checks passed"} · {result.data.score} points</strong>
        <p>Normalized text · {result.data.normalized}</p>
        {usesGroup && <p>Release group {result.data.release_group ?? "unknown"}</p>}
        {!!result.data.matched.length && <p>Matching formats · {result.data.matched.join(", ")}</p>}
        {result.data.matches?.map(match =>
          limits.formats?.some(f => f.name === match.name && f.alternatives?.length) && (
            <p key={match.name}>{match.name} · {match.branch ? "Alternative " + match.branch : "Primary conditions"}</p>
          ))}
        {result.data.breakdown.map((b,i)=><div key={i}>{b.label} {b.points>0?"+":""}{b.points}</div>)}
      </div>}
    </details>
  );
}
