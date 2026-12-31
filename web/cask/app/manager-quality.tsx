"use client";

import { formatsFit, maxFormats, maxScore } from "./custom-formats";
import { Input } from "@/components/ui/input";
import { languageName, releaseLanguages } from "./format-languages";
import { describeCondition } from "./format-conditions";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import type { Limits } from "./quality-fields";

type Orders = components["schemas"]["ManagerQualityOrders"];

const reasons = {
  unavailable: "Could not read format definitions. Retry the connection.",
  identity: "Check the name, length and format ID in the manager.",
  unsupported: "Recreate these conditions locally.",
  expression: "The pattern cannot run in Cask.",
  score: "Choose a local score between -10,000 and 10,000.",
};

export function ManagerQuality({ series, limits, edit }: {
  limits: Limits;
  series: boolean;
  edit: (changes: Partial<Limits>) => void;
}) {
  const manager = series ? "Sonarr" : "Radarr";
  const [orders, setOrders] = useState<Orders>();
  const [choice, select] = useState("0");
  const [loading, setLoading] = useState(false);
  const [failed, setFailed] = useState(false);
  const profile = orders?.items[Number(choice)];

  const [copyLanguage, setCopyLanguage] = useState(false);
  const language = profile?.release_language;
  const canCopyLanguage = !!language && (language === "any" || releaseLanguages.includes(language));
  const [selected, setSelected] = useState<number[]>([]);
  const [filter, setFilter] = useState("");
  const [thresholds, setThresholds] = useState(false);
  const local = limits.formats ?? [];
  const formats = profile?.formats ?? [];
  const available = (name: string) => !local.some(f => f.name.toLowerCase() === name.toLowerCase());
  const visible = formats.map((f, i) => ({ f, i })).filter(({ f }) => f.name.toLowerCase().includes(filter.trim().toLowerCase()));
  const eligible = (f: (typeof formats)[number]) => available(f.name) && !f.issue && !!(f.pattern || f.conditions?.length);
  const chosen = formats.filter((f, i) => selected.includes(i) && eligible(f));
  const extra = visible.filter(({ f, i }) => eligible(f) && !selected.includes(i)).map(({ i }) => i);
  const draft = [...local, ...chosen.map(f => ({
    ...(f.conditions?.length ? { conditions: f.conditions, labels: "" } : { labels: f.pattern!, regex: true }),
    name: f.name, mode: "score" as const, points: f.points,
  }))];
  const minimum = profile?.minimum_score ?? 0;
  const gain = profile?.upgrade_gain ?? 0;
  const canCopyThresholds = !profile?.formats_omitted && chosen.length === formats.length &&
    Math.abs(minimum) <= maxScore && gain >= 0 && gain <= 2 * maxScore;
  const fits = formatsFit(draft);
  const remaining = maxFormats - draft.length;

  function changeProfile(id: string) {
    select(id);
    setCopyLanguage(false);
    setFilter("");
    setSelected([]);
    setThresholds(false);
  }

  function apply(order: boolean) {
    if (!profile || !fits) return;
    const changes: Partial<Limits> = {};
    if (order && copyLanguage && canCopyLanguage) {
      changes.release_language = language === "any" ? undefined : language;
    }
    if (order) {
      const [quality, fallback, last_choice] = profile.resolutions as Limits["quality"][];
      Object.assign(changes, { quality, fallback, last_choice, quality_tiers: profile.quality_tiers, quality_cutoff: profile.quality_cutoff });
    }
    if (chosen.length) {
      changes.formats = draft;
      if (thresholds && canCopyThresholds) {
        changes.score_minimum = minimum;
        changes.upgrade_delta = gain;
      }
    }
    edit(changes);
    setOrders(undefined);
  }

  async function load() {
    setLoading(true);
    setFailed(false);
    setOrders(undefined);
    try {
      const client = await authenticatedApiClient();
      const { data } = await client.GET("/api/v1/catalog/comparison/quality-profiles", {
        params: { query: { kind: series ? "series" : "movie" } },
        cache: "no-store",
      });
      if (!data) throw new Error();
      changeProfile("0");
      setOrders(data);
    } catch {
      setFailed(true);
    } finally {
      setLoading(false);
    }
  }

  return <div>
    <Button type="button" variant="secondary" disabled={loading} onClick={load}>
      {loading ? "Reading profiles..." : "Read " + manager + " quality orders"}
    </Button>
    {failed && <p role="alert">Could not read {manager} profiles. Check the connection and try again.</p>}
    {!!orders?.unavailable && <p role="alert">Could not read profiles from {orders.unavailable} connections.</p>}
    {orders && !orders.unavailable && !profile && <p role="status">No profiles found. Check your {manager} connection.</p>}
    {profile && <>
      <div className="profile-bar">
        <Label>
          {manager} profile
          <SelectField value={choice} onValueChange={changeProfile}>
            {orders?.items.map((p, i) =>
              <SelectItem key={i} value={String(i)}>{p.source_name} / {p.name}</SelectItem>)}
          </SelectField>
        </Label>
      </div>
      <p>Best first. Formats on the same line tie. Existing formats, label filters, audio checks and size limits stay in place. Automatic upgrades require a separate opt-in.</p>
      {(profile.language_unsupported || !!language && !canCopyLanguage) && <p role="alert">Unrecognized manager language. Check Release language locally before saving.</p>}
      {language && canCopyLanguage && !!profile.quality_tiers.length && <label className="monitor-check">
        <input type="checkbox" checked={copyLanguage} onChange={e => setCopyLanguage(e.target.checked)} />
        <span>Copy Radarr release language ({language === "any" ? "Any" : languageName(language)}) with quality order
          <small className="block">Replaces the current release language ({limits.release_language ? languageName(limits.release_language) : "Any"}). Scores alone leave it unchanged.</small>
        </span>
      </label>}
      <ol className="quality-order">
        {profile.quality_tiers.map(tier => <li key={tier}>{tier.split(",").join(" / ")}{profile.quality_tiers.indexOf(tier) + 1 === profile.quality_cutoff && " (upgrade cutoff)"}</li>)}
      </ol>
      {!profile.quality_cutoff && !!profile.quality_tiers.length && <p>No matching cutoff. The first group is the default target. You can change it before saving.</p>}
      {!!profile.unsupported && <p role="alert">This order omits {profile.unsupported} unsupported {profile.unsupported === 1 ? "quality" : "qualities"} enabled in {manager}.</p>}
      {!!formats.length && <fieldset className="min-w-0 grid gap-2">
        <legend>Custom format scores</legend>
        <p>Cask checks normalized text after the year or episode number. Use Test release labels before saving.</p>
        <p role="status">{chosen.length} selected &middot; {remaining} format slots left.</p>
        {formats.length > 8 && <Label>Filter scores by name
          <Input type="search" value={filter} onChange={e => setFilter(e.target.value)} />
        </Label>}
        <div className="profile-bar">
          <Button type="button" variant="secondary" disabled={!extra.length || extra.length > remaining}
            onClick={() => { setSelected([...selected, ...extra]); setThresholds(false); }}>
            {filter.trim() ? "Select filtered scores" : "Select all available scores"}
          </Button>
          <Button type="button" variant="ghost" disabled={!chosen.length}
            onClick={() => { setSelected([]); setThresholds(false); }}>Clear selection</Button>
        </div>
        {extra.length > remaining && <small>Filter or select individual scores to stay within {maxFormats} formats.</small>}
        {!fits && <p role="alert">Selected rules exceed the 48 KiB format limit. Remove some scores to continue.</p>}
        <div className="grid min-w-0 gap-2" style={{maxHeight:"min(42vh, 26rem)", overflowY:"auto"}}>
          {!visible.length && <small>No matching scores.</small>}
          {visible.map(({ f, i }) => {
            const checked = chosen.includes(f);
            const reason = f.issue ? reasons[f.issue] : !available(f.name) ? "Name already in this draft." : undefined;
            return <label className="monitor-check" key={i}>
              <input type="checkbox" checked={checked} disabled={!eligible(f) || (!checked && remaining <= 0)}
                onChange={() => {
                  setSelected(checked ? selected.filter(n => n !== i) : [...selected, i]);
                  setThresholds(false);
                }}/>
              <span style={{minWidth:0, overflowWrap:"anywhere"}}>
                <strong>{f.name}</strong> ({f.points > 0 ? "+" : ""}{f.points})
                {reason ? <small className="block">{reason}</small> : f.conditions?.length
                  ? f.conditions.map((condition, j) => <code className="block" key={j}>{describeCondition(condition)}</code>)
                  : <code className="block">{f.pattern}</code>}
              </span>
            </label>;
          })}
        </div>
        {!!profile.formats_omitted && <p role="alert">{profile.formats_omitted} additional scores exceed the preview limit.</p>}
        <p>{manager} minimum {minimum}, upgrade gain {gain}, score cutoff {profile.upgrade_score ?? 0}. Set the cutoff separately when enabling upgrades.</p>
        {canCopyThresholds ? <label className="monitor-check">
          <input type="checkbox" checked={thresholds} onChange={e => setThresholds(e.target.checked)}/>
          Replace the local minimum score ({limits.score_minimum ?? 0}) and upgrade gain ({limits.upgrade_delta ?? 0})
        </label> : <small>Local thresholds stay in effect unless all scores are selected and the thresholds fit Cask.</small>}
        {!!chosen.length && <Button type="button" variant="secondary" disabled={!fits} onClick={() => apply(false)}>Add selected scores only</Button>}
      </fieldset>}
      {profile.quality_tiers.length ? <Button type="button" disabled={!fits} onClick={() => apply(true)}>
        {chosen.length ? "Use quality order and selected scores" : "Use quality order"}
      </Button> : <p role="alert">No enabled qualities can be matched by Cask.</p>}
    </>}
  </div>;
}
