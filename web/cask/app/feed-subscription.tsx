"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { Review } from "./monitor-maintenance";

type Feed = components["schemas"]["FeedStatus"];

export function FeedSubscription({ feed, refresh }: { feed: Feed; refresh: () => void }) {
  const [draft, setDraft] = useState<Feed>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [delay, setDelay] = useState("");
  const policy = draft?.policy;
  const minutes = Number(delay);
  const valid = Number.isInteger(minutes) && minutes >= 0 && minutes <= 1440;

  async function save() {
    if (!draft?.source_binding || busy || !valid) return;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = await api.PUT("/api/v1/monitors/announcements", {
        body: {
          source_binding: draft.source_binding,
          kind: draft.kind,
          revision: draft.revision,
          policy: { ...draft.policy, delay_minutes: minutes },
        },
      });
      if (!data) {
        setError(error?.detail ?? "Reopen the feed and check your settings.");
        return;
      }
      setDraft(undefined);
      refresh();
    } catch {
      setError("Could not confirm the change. Refresh Wanted before retrying.");
    } finally {
      setBusy(false);
    }
  }

  if (!feed.source_binding) return null;
  return (
    <>
      <Button variant="secondary" onClick={() => {
        setError("");
        setDelay(String(feed.policy.delay_minutes ?? 0));
        setDraft(feed);
      }}>Edit subscription</Button>
      {draft && policy && (
        <Review title="Release announcements" commit="Save subscription" disabled={!valid}
          error={error} busy={busy} close={() => setDraft(undefined)} apply={save}>
          <strong>{draft.source} / {draft.kind === "movie" ? "Movies" : "Series"}</strong>
          <p>Matching announcements bring forward searches for monitored titles.
            Scheduled searches and release selection still use the normal rules.</p>
          <fieldset className="quality-fields" disabled={busy}>
            <label className="monitor-check">
              <input type="checkbox" checked={!!policy.paused}
                onChange={(e) => setDraft({ ...draft, policy: { ...policy, paused: e.target.checked } })} />
              Pause polling this feed
            </label>
            <label className="monitor-check">
              <input type="checkbox" checked={!!policy.require_tmdb}
                onChange={(e) => setDraft({ ...draft, policy: { ...policy, require_tmdb: e.target.checked } })} />
              Require a matching TMDB ID
            </label>
            <Label>Require any phrase
              <Input value={policy.include_any ?? ""} maxLength={240} placeholder="1080p, 2160p"
                onChange={(e) => setDraft({ ...draft, policy: { ...policy, include_any: e.target.value } })} />
            </Label>
            <Label>Exclude any phrase
              <Input value={policy.exclude_any ?? ""} maxLength={240} placeholder="CAM, telesync"
                onChange={(e) => setDraft({ ...draft, policy: { ...policy, exclude_any: e.target.value } })} />
            </Label>
            <small>Separate up to 12 phrases with commas. Matching ignores case and punctuation.
              Exclusions win. Leave both lists blank to accept all titles.</small>
            <Label>Search delay in minutes
              <Input type="number" min={0} max={1440} step={1} value={delay} aria-invalid={!valid}
                onChange={(e) => setDelay(e.target.value)} />
            </Label>
            <small>Use 0 for immediate checks or wait up to 24 hours. Changes apply to new announcements.
              Previously scheduled searches stay in place.</small>
          </fieldset>
        </Review>
      )}
    </>
  );
}
