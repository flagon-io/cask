"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import type { Limits } from "./quality-fields";

type Orders = components["schemas"]["ManagerQualityOrders"];

export function ManagerQuality({ series, edit }: {
  series: boolean;
  edit: (changes: Partial<Limits>) => void;
}) {
  const manager = series ? "Sonarr" : "Radarr";
  const [orders, setOrders] = useState<Orders>();
  const [choice, select] = useState("0");
  const [loading, setLoading] = useState(false);
  const [failed, setFailed] = useState(false);
  const profile = orders?.items[Number(choice)];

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
      select("0");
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
          <SelectField value={choice} onValueChange={select}>
            {orders?.items.map((p, i) =>
              <SelectItem key={i} value={String(i)}>{p.source_name} / {p.name}</SelectItem>)}
          </SelectField>
        </Label>
      </div>
      <p>Best first. Formats on the same line tie. Your Cask scores, language and size limits stay in effect. Automatic upgrades still require a separate opt-in.</p>
      <ol className="quality-order">
        {profile.quality_tiers.map(tier => <li key={tier}>{tier.split(",").join(" / ")}{profile.quality_tiers.indexOf(tier) + 1 === profile.quality_cutoff && " (upgrade cutoff)"}</li>)}
      </ol>
      {!profile.quality_cutoff && !!profile.quality_tiers.length && <p>No matching cutoff. The first group is the default target. You can change it before saving.</p>}
      {!!profile.unsupported && <p role="alert">This order omits {profile.unsupported} unsupported {profile.unsupported === 1 ? "quality" : "qualities"} enabled in {manager}.</p>}
      {profile.quality_tiers.length ? <Button type="button" onClick={() => {
        const [quality, fallback, last_choice] = profile.resolutions as Limits["quality"][];
        edit({ quality, fallback, last_choice, quality_tiers: profile.quality_tiers, quality_cutoff: profile.quality_cutoff });
        setOrders(undefined);
      }}>Use quality order</Button> : <p role="alert">No enabled qualities can be matched by Cask.</p>}
    </>}
  </div>;
}
