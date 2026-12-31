"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { languageName } from "./format-languages";
import { snapshot, type Limits } from "./quality-fields";

type S = components["schemas"];
type File = S["FileVersion"];
type Draft = { suffix: string; key?: string; result?: S["FormatResult"]; error?: string; pending?: boolean };

function sample(file: File, limits: Limits, suffix: string): S["FormatSample"] {
  return {
    limits: { ...snapshot(limits), quality: file.quality as Limits["quality"], fallback: undefined, last_choice: undefined },
    size_bytes: file.bytes,
    original_language: file.original_language,
    audio_languages: limits.formats?.some(f => f.conditions?.some(c => c.kind === "language")) ? file.audio_languages : undefined,
    suffix,
  };
}

// Each preview belongs to one inspected file and one snapshot of the rule.
// Changing weights or labels invalidates it before the batch can be saved.
export function useScoreBaselines(resetConsent: () => void) {
  const [drafts, setDrafts] = useState<Record<string, Draft>>({});
  function update(file: File, draft: Draft) {
    resetConsent();
    setDrafts(prev => ({ ...prev, [file.id]: draft }));
  }
  function current(file: File, limits: Limits) {
    const draft = drafts[file.id];
    if (draft?.key === JSON.stringify(sample(file, limits, draft?.suffix ?? ""))) return draft.result;
  }
  function baseline(file: File, limits: Limits | undefined, target: number) {
    if (!limits) return;
    const result = current(file, limits);
    if (result && target > 0 && target >= result.score + (limits.upgrade_delta || 1)) {
      return { suffix: drafts[file.id].suffix, score: result.score };
    }
  }
  function fields(file: File, limits: Limits | undefined, target: number, busy: boolean) {
    if (!limits) return <p>Choose a release profile first.</p>;
    const draft = drafts[file.id] ?? { suffix: "" };
    const result = current(file, limits);
    const body = sample(file, limits, draft.suffix);
    async function check() {
      const suffix = body.suffix;
      update(file, { suffix, pending: true });
      try {
        const api = await authenticatedApiClient();
        const { data, error } = await api.POST("/api/v1/acquisition/format-test", { body });
        if (!data) return update(file, { suffix, error: error?.detail ?? "Check the labels and scoring rules." });
        if (data.resolution !== file.quality || data.rejection === "format" || data.rejection === "resolution" ||
          data.source === "ambiguous" || (file.source_label && file.source_label !== data.source)) {
          return update(file, { suffix, error: "Enter the measured resolution and the source shown in the filename." });
        }
        update(file, { suffix, key: JSON.stringify(body), result: data });
      } catch {
        update(file, { suffix, error: "Could not verify this score. Try again." });
      }
    }
    return <div className="grid min-w-0 gap-2">
      <Label>Current release labels
        <Input placeholder={file.quality + ".WEB-DL.HDR"} maxLength={512} disabled={busy || draft.pending}
          value={draft.suffix} onChange={e => update(file, { suffix: e.target.value })} />
      </Label>
      <small>Enter the labels after the year or episode number, including {file.quality}.
        Use only labels you can confirm. Cask checks resolution, but cannot verify every label.</small>
      {limits.formats?.some(f => f.conditions?.some(c => c.value === "original" && c.kind === "language")) && (
        <small>{file.original_language ? "Original language from TMDB is " + languageName(file.original_language) + "." : "Original language unavailable. Check TMDB or choose a different profile."}</small>
      )}
      <Button type="button" variant="secondary" disabled={busy || draft.pending || !draft.suffix.trim()} onClick={check}>
        {draft.pending ? "Checking..." : "Check current score"}
      </Button>
      {draft.error && <small role="alert">{draft.error}</small>}
      {result && <small role="status">
        Current score {result.score} points. {result.breakdown.map(b => b.label + " " + b.points).join(", ")}
        {limits.formats?.some(f => f.conditions?.some(c => c.kind === "release_group")) && <> Release group {result.release_group ?? "unknown"}.</>}
        {result.languages && <> {file.audio_languages?.length ? "Audio tags" : "Language labels"} {result.languages.map(languageName).join(", ")}.</>}
        {" "}Replacements must keep {file.quality} and gain at least {limits.upgrade_delta || 1} points.
        {!baseline(file, limits, target) && " Set a positive target with that gain."}
      </small>}
      {!result && <small>Assign points under Release scoring, then check this file and set a target score.</small>}
    </div>;
  }
  return { baseline, fields };
}
