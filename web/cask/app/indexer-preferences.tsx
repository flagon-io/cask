"use client";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { SelectField, SelectItem } from "@/components/ui/select";
import type { components } from "@/lib/generated/api";

type Schema = components["schemas"];
type Source = Schema["MovieEndpoint"];
export type Preferences = Schema["SourcePreference"][];

type Client = Schema["ProtocolClient"];

function secondProtocol(sources: Source[], primary: Source | undefined, values: Preferences) {
  if (!primary) return;
  const protocol = primary.protocol === "torrent" ? "usenet" : "torrent";
  return values.some(v => sources.some(s => s.binding === v.binding && s.protocol === protocol)) ? protocol : undefined;
}

export function validSources(sources: Source[], primary: Source | undefined, values: Preferences, clients: Source[], alternate?: Client) {
  const other = secondProtocol(sources, primary, values);
  if (other !== alternate?.protocol || (other && !clients.some(c => c.protocol === other && c.binding === alternate?.binding))) return false;
  return values.every(({binding, delay_minutes: delay, wait_minutes: wait = 0}) =>
    primary && sources.some(s => s.binding === binding && (s.protocol === primary.protocol || s.protocol === other)) &&
    binding !== primary.binding && Number.isInteger(delay) && delay >= 0 && delay <= 10080 && Number.isInteger(wait) && wait >= 0 && wait <= 10080);
}

export function IndexerPreferences({ sources, clients, primary, values, alternate, change }: {
  sources: Source[];
  clients: Source[];
  primary?: Source;
  values: Preferences;
  alternate?: Client;
  change: (values: Preferences, alternate?: Client) => void;
}) {
  const other = secondProtocol(sources, primary, values);
  const choices = clients.filter(c => c.protocol === other);
  const available = sources.filter(s => primary && s.binding !== primary.binding &&
    !values.some(v => v.binding === s.binding));
  function edit(next: Preferences) {
    change(next, secondProtocol(sources, primary, next) === alternate?.protocol ? alternate : undefined);
  }
  if (!available.length && !values.length) return null;
  return <div className="space-y-2">
    <small>Search selected indexers together. Resolution and score come first. Ties favor the primary source, then the order below. Minimum age uses publication time and includes the protocol delay. The first eligible fallback starts one timer for this search. Set a wait to give other indexers a chance to match before this one can win.</small>
    {values.map((v,i) => {
      const source = sources.find(s => s.binding === v.binding);
      const name = source?.name ?? "Indexer changed or missing";
      return <div key={v.binding} className="flex flex-wrap items-end gap-2">
        <Label className="min-w-0 flex-1">{i+2}. {name} · {source?.protocol} · Minimum age (min)
          <Input type="number" min={0} max={10080} required value={Number.isNaN(v.delay_minutes) ? "" : v.delay_minutes}
            onChange={e => edit(values.map((x,j) => i === j ? {...x, delay_minutes: e.target.valueAsNumber} : x))}/>
        </Label>
        <Label className="min-w-0 flex-1">Wait from first match (min)
          <Input type="number" min={0} max={10080} required aria-label={name+" wait from first match (min)"}
            value={Number.isNaN(v.wait_minutes) ? "" : (v.wait_minutes ?? 0)}
            onChange={e => edit(values.map((x,j) => i === j ? {...x, wait_minutes: e.target.valueAsNumber || (e.target.value === "" ? NaN : undefined)} : x))}/>
        </Label>
        {i > 0 && <Button type="button" variant="secondary" aria-label={"Move "+name+" up"} onClick={() => {
          const sorted = [...values];
          [sorted[i-1], sorted[i]] = [sorted[i], sorted[i-1]];
          edit(sorted);
        }}>Move up</Button>}
        <Button type="button" variant="secondary" aria-label={"Remove "+name} onClick={() => edit(values.filter((_,j) => i !== j))}>Remove</Button>
      </div>;
    })}
    {!!available.length && values.length < 11 && <SelectField aria-label="Add another indexer" value="" onValueChange={binding => {
      if (binding) edit([...values, {binding, delay_minutes: 0}]);
    }}>
      <SelectItem value="">Add another indexer</SelectItem>
      {available.map(s => <SelectItem key={s.binding} value={s.binding}>{s.name}</SelectItem>)}
    </SelectField>}
    {other && <>
      <Label>{other === "usenet" ? "Usenet" : "Torrent"} download client
        <SelectField aria-label={other === "usenet" ? "Usenet download client" : "Torrent download client"}
          value={choices.find(c => c.binding === alternate?.binding)?.binding ?? ""}
          onValueChange={binding => change(values, binding ? {binding, protocol:other} : undefined)}>
          <SelectItem value="">Choose a client</SelectItem>
          {choices.map(c => <SelectItem key={c.binding} value={c.binding}>{c.name}</SelectItem>)}
        </SelectField>
      </Label>
      <small>{choices.length ? "Only the winning release goes to its matching client." : "Enable a matching client in Sources & clients before saving."}</small>
    </>}
    {!validSources(sources, primary, values, clients, alternate) && <small role="alert">Check the selected clients, remove unavailable sources and enter whole minutes from 0 to 10080.</small>}
  </div>;
}
