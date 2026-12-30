"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { SelectField, SelectItem } from "@/components/ui/select";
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
  const rules = policy?.rules ?? [];
  const channel = policy?.irc_channel;
  const unreachable = rules.some((r,i) => !r.input && !r.include_any?.trim() && i < rules.length-1);
  const minutes = Number(delay);
  const valid = !unreachable && Number.isInteger(minutes) && minutes >= 0 && minutes <= 1440;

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
          <p>Choose which announcements advance a search or send an alert. Scheduled searches and release selection still use the normal rules.</p>
          <fieldset className="quality-fields" disabled={busy}>
            <label className="monitor-check">
              <input type="checkbox" checked={!!policy.paused}
                onChange={(e) => setDraft({ ...draft, policy: { ...policy, paused: e.target.checked } })} />
              Pause polling this feed
            </label>
            <Label>IRC announcements
              <SelectField aria-label="IRC announcements" disabled={busy} value={channel ?? ""}
                onValueChange={value => setDraft({...draft, policy:{...policy, irc_channel:value || undefined}})}>
                <SelectItem value="">Indexer feed only</SelectItem>
                {channel && !draft.channels?.some(c => c.id === channel) &&
                  <SelectItem value={channel}>{channel} (unavailable)</SelectItem>}
                {draft.channels?.map(c => <SelectItem key={c.id} value={c.id}>{c.id} ({c.status})</SelectItem>)}
              </SelectField>
            </Label>
            <small>{draft.channels?.length ? "Pause stops both inputs for this subscription." : "Configure channels in discovery/irc.json and restart to enable IRC."}</small>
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
            <strong>Announcement rules</strong>
            <small>Common filters above apply first. With no rules, every match advances a search.
              Otherwise, the first matching rule wins and unmatched notices are ignored.</small>
            {rules.map((rule,i) => {
              const change = (patch: Partial<typeof rule>) => setDraft({...draft, policy:{...policy,
                rules: rules.map((r,j) => j === i ? {...r,...patch} : r)}});
              return <fieldset className="grid gap-2 min-w-0" key={i}>
                <legend>Rule {i+1}</legend>
                <SelectField aria-label={"Input for rule "+(i+1)} value={rule.input ?? ""} disabled={busy}
                  onValueChange={value => change({input: (value || undefined) as typeof rule.input})}>
                  <SelectItem value="">All inputs</SelectItem>
                  <SelectItem value="feed">Indexer feed</SelectItem>
                  <SelectItem value="irc">IRC</SelectItem>
                </SelectField>
                <Input aria-label={"Phrases for rule "+(i+1)} placeholder="Any phrase, blank matches all" maxLength={240}
                  value={rule.include_any ?? ""} onChange={e => change({include_any:e.target.value})}/>
                <SelectField aria-label={"Action for rule "+(i+1)} value={rule.action} disabled={busy}
                  onValueChange={value => change({action:value as typeof rule.action})}>
                  <SelectItem value="search">Search</SelectItem>
                  <SelectItem value="notify">Notify only</SelectItem>
                  <SelectItem value="both">Search and notify</SelectItem>
                  <SelectItem value="ignore">Ignore</SelectItem>
                </SelectField>
                <div className="actions">
                  {i>0 && <Button type="button" size="sm" variant="secondary" disabled={busy}
                    onClick={() => {
                      const next = [...rules];
                      [next[i-1],next[i]] = [next[i],next[i-1]];
                      setDraft({...draft,policy:{...policy,rules:next}});
                    }}>Move up</Button>}
                  <Button type="button" size="sm" variant="ghost" disabled={busy}
                    onClick={() => setDraft({...draft,policy:{...policy,rules:rules.filter((_,j)=>j!==i)}})}>Remove rule</Button>
                </div>
              </fieldset>;
            })}
            {rules.length<8 && <Button type="button" variant="secondary" disabled={busy}
              onClick={() => setDraft({...draft,policy:{...policy,rules:[...rules,{action:"search"}]}})}>Add announcement rule</Button>}
            {unreachable && <p role="alert">Move the rule matching all inputs and phrases to the end.</p>}
            {rules.some(r => r.input==="irc") && !channel && <small>IRC rules need a configured channel.</small>}
            {rules.some(r => r.action==="notify" || r.action==="both") &&
              <small>Enable Release announcement match on a notification destination. Alerts use the monitored title and do not wait for the search delay.</small>}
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
