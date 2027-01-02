"use client";

import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { SelectField, SelectItem } from "@/components/ui/select";
import type { Limits } from "./quality-fields";

const formats = (["1080p", "2160p", "720p", "480p", "576p"] as const).flatMap(res =>
  ["WEBDL", "WEBRip", "Bluray", "HDTV", ...(res === "1080p" || res === "2160p" ? ["Remux"] : [])]
    .map(source => source + "-" + res));

export function groupName(group: string) {
  return group.split(",").join(" / ");
}

export function upgradeTarget(v: Limits) {
  const tier = v.quality_tiers?.[(v.quality_cutoff ?? 1) - 1];
  return tier ? groupName(tier) : v.quality;
}

export function hasLowerQuality(v: Limits) {
  return v.quality_tiers?.length
    ? v.quality_tiers.length > (v.quality_cutoff ?? 1)
    : !!v.fallback;
}

export function SourceOrder({ value, edit }: {
  value: Limits;
  edit: (change: Partial<Limits>) => void;
}) {
  const tiers = value.quality_tiers ?? [];
  const cutoff = tiers[(value.quality_cutoff ?? 1) - 1];
  const used = new Set(tiers.flatMap(t => t.split(",")));
  const active = new Set(Array.from(used, f => f.split("-")[1]));
  const remaining = formats.filter(f => !used.has(f) && (active.size < 3 || active.has(f.split("-")[1])));

  function apply(next: string[], target = cutoff) {
    if (!next.length) {
      edit({ quality_tiers: undefined, quality_cutoff: undefined });
      return;
    }
    const resolutions = new Set(next.flatMap(t => t.split(",").map(f => f.split("-")[1])));
    const [quality, fallback, last_choice] = Array.from(resolutions) as Limits["quality"][];
    edit({ quality, fallback, last_choice, quality_tiers: next, quality_cutoff: Math.max(1, next.indexOf(target) + 1) });
  }

  function changeGroup(i: number, group: string) {
    const next = [...tiers];
    next.splice(i, 1, ...(group ? [group] : []));
    apply(next, tiers[i] === cutoff ? group : cutoff);
  }

  return <details className="source-order">
    <summary>{tiers.length ? "Edit sources and upgrade cutoff" : "Choose sources by resolution"}</summary>
    <p>List the best group first. Choose up to three resolutions. Only listed releases qualify. Scores break ties within each group. A plain WEB label requires WEB-DL and WEBRip in the same group.</p>
    {tiers.map((tier, i) => <div key={tier} className="profile-actions">
      <strong>{i + 1}.</strong>
      {tier.split(",").map(f => <Button key={f} type="button" variant="secondary"
        aria-label={"Remove " + f} onClick={() => changeGroup(i, tier.split(",").filter(x => x !== f).join(","))}>
        {f} &times;
      </Button>)}
      {i > 0 && <>
        <Button type="button" variant="ghost" aria-label={"Move group " + (i + 1) + " up"} onClick={() => {
          const next = [...tiers];
          [next[i - 1], next[i]] = [tier, next[i - 1]];
          apply(next);
        }}>Move up</Button>
        <Button type="button" variant="ghost" onClick={() => {
          const next = [...tiers];
          const merged = tiers[i - 1] + "," + tier;
          next.splice(i - 1, 2, merged);
          apply(next, cutoff === tier || cutoff === tiers[i - 1] ? merged : cutoff);
        }}>Tie with group {i}</Button>
      </>}
    </div>)}
    <div className="profile-bar">
      {!!remaining.length && <Label>
        Add release quality
        <SelectField value="" onValueChange={f => { if (f) apply([...tiers, f]); }}>
          <SelectItem value="">Choose a format</SelectItem>
          {remaining.map(f => <SelectItem key={f} value={f}>{f}</SelectItem>)}
        </SelectField>
      </Label>}
      {!!tiers.length && <Label>
        Upgrade cutoff
        <SelectField value={cutoff} onValueChange={t => apply(tiers, t)}>
          {tiers.map((t, i) => <SelectItem key={t} value={t}>{i + 1}. {groupName(t)}</SelectItem>)}
        </SelectField>
      </Label>}
    </div>
    {!!tiers.length && <p>With upgrades enabled, searches stop at this group or better once the score target is met. Removing the cutoff group resets the target to the first group.</p>}
  </details>;
}
