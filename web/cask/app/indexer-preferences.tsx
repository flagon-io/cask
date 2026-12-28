"use client";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { SelectField, SelectItem } from "@/components/ui/select";
import type { components } from "@/lib/generated/api";

type Schema = components["schemas"];
type Source = Schema["MovieEndpoint"];
export type Preferences = Schema["SourcePreference"][];

export function validSources(sources: Source[], primary: Source | undefined, values: Preferences) {
  return values.every(({binding, delay_minutes: delay}) =>
    primary && sources.some(s => s.binding === binding && s.protocol === primary.protocol) &&
    binding !== primary.binding && Number.isInteger(delay) && delay >= 0 && delay <= 10080);
}

export function IndexerPreferences({ sources, primary, values, change }: {
  sources: Source[];
  primary?: Source;
  values: Preferences;
  change: (values: Preferences) => void;
}) {
  const available = sources.filter(s => primary && s.protocol === primary.protocol &&
    s.binding !== primary.binding && !values.some(v => v.binding === s.binding));
  if (!available.length && !values.length) return null;
  return <div className="space-y-2">
    <small>Search selected indexers together. Resolution and score come first. Ties favor the primary source, then the order below. The longer of the source and protocol delays applies from publication.</small>
    {values.map((v,i) => {
      const name = sources.find(s => s.binding === v.binding)?.name ?? "Indexer changed or missing";
      return <div key={v.binding} className="flex flex-wrap items-end gap-2">
        <Label className="min-w-0 flex-1">{i+2}. {name} · Minimum age (min)
          <Input type="number" min={0} max={10080} required value={Number.isNaN(v.delay_minutes) ? "" : v.delay_minutes}
            onChange={e => change(values.map((x,j) => i === j ? {...x, delay_minutes: e.target.valueAsNumber} : x))}/>
        </Label>
        {i > 0 && <Button type="button" variant="secondary" aria-label={"Move "+name+" up"} onClick={() => {
          const sorted = [...values];
          [sorted[i-1], sorted[i]] = [sorted[i], sorted[i-1]];
          change(sorted);
        }}>Move up</Button>}
        <Button type="button" variant="secondary" aria-label={"Remove "+name} onClick={() => change(values.filter((_,j) => i !== j))}>Remove</Button>
      </div>;
    })}
    {!!available.length && values.length < 11 && <SelectField aria-label="Add another indexer" value="" onValueChange={binding => {
      if (binding) change([...values, {binding, delay_minutes: 0}]);
    }}>
      <SelectItem value="">Add another indexer</SelectItem>
      {available.map(s => <SelectItem key={s.binding} value={s.binding}>{s.name}</SelectItem>)}
    </SelectField>}
    {!validSources(sources, primary, values) && <small role="alert">Remove unavailable sources and enter whole minutes from 0 to 10080.</small>}
  </div>;
}
