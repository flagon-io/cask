"use client";

import { useEffect, useState } from "react";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { defaultLimits, QualityFields, validLimits } from "./quality-fields";

type S = components["schemas"];

export function useImportUpgrades(enabled: boolean, series: boolean) {
  const [settings, setSettings] = useState<S["MovieAutomationSettings"]>();
  const [source, setSource] = useState("");
  const [client, setClient] = useState("");
  const [limits, setLimits] = useState(() => defaultLimits(series));
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    if (!enabled || settings) return;
    const controller = new AbortController();
    const signal = controller.signal;
    void authenticatedApiClient().then(api =>
      api.GET("/api/v1/movie-automation", { signal, cache: "no-store" })
    ).then(({ data }) => {
      if (signal.aborted) return;
      if (data?.endpoints_available && data.can_import) setSettings(data);
      else setFailed(true);
    }).catch(() => { if (!signal.aborted) setFailed(true); });
    return () => controller.abort();
  }, [enabled, settings]);

  const sources = settings?.endpoints.sources ?? [];
  const selected = sources.find(s => s.binding === source);
  const clients = (settings?.endpoints.clients ?? []).filter(c => c.protocol === selected?.protocol);
  const rule: S["MovieRule"] | undefined =
    enabled && selected && clients.some(c => c.binding === client) && validLimits(limits)
      ? { ...limits, source_binding: source, client_binding: client, copy_to_library: true }
      : undefined;

  return { sources, clients, source, client, limits, setSource, setClient, setLimits,
    failed, loaded: !!settings, rule, ready: !enabled || !!rule, series, usenet: selected?.protocol === "usenet" };
}

export function ImportUpgradeFields({ state, busy, changed }: {
  state: ReturnType<typeof useImportUpgrades>;
  busy: boolean;
  changed: (orderChanged?: boolean) => void;
}) {
  const { sources, clients, source, client, limits, loaded, failed } = state;
  if (failed || (loaded && !sources.length)) return <p role="alert">
    Set up an indexer, a writable download client and library imports in Settings, then reopen this review.
  </p>;
  if (!loaded) return <p role="status">Checking download connections...</p>;
  return <fieldset className="match-origin" disabled={busy}>
    <legend>Search settings for one-time imports</legend>
    <p>Choose where Cask should search and send new downloads. Existing search rules stay unchanged.
      The original torrent stays in its client.</p>
    <SelectField aria-label="Upgrade source" disabled={busy} value={source}
      onValueChange={value => { changed(); state.setSource(value); state.setClient(""); }}>
      <SelectItem value="">Choose a source</SelectItem>
      {sources.map(s => <SelectItem key={s.binding} value={s.binding}>{s.name}</SelectItem>)}
    </SelectField>
    <SelectField aria-label="Upgrade client" disabled={busy || !source} value={client}
      onValueChange={value => { changed(); state.setClient(value); }}>
      <SelectItem value="">Choose a download client</SelectItem>
      {clients.map(c => <SelectItem key={c.binding} value={c.binding}>{c.name}</SelectItem>)}
    </SelectField>
    {source && !clients.length && <p role="alert">No writable client for this source. Check Settings.</p>}
    <details>
      <summary>Release filters and profiles</summary>
      <QualityFields value={limits} perFileResolution allowSourceOrder series={state.series} usenet={state.usenet}
        change={v => {
          changed(v.quality_cutoff !== limits.quality_cutoff ||
            v.quality_tiers?.join("|") !== limits.quality_tiers?.join("|"));
          state.setLimits(v);
        }} />
    </details>
    {!validLimits(limits) && <p role="alert">Check your release filters.</p>}
  </fieldset>;
}
