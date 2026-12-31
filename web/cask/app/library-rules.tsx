"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import type { Browse } from "./library-navigation";

type Settings = components["schemas"]["LibraryRules"];
const endpoint = "/api/v1/catalog/library-rules";

export function LibraryRules({ browse, apply, pending }: {
  browse: Browse;
  apply: (next: Browse) => void;
  pending: boolean;
}) {
  const [settings, setSettings] = useState<Settings>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [name, setName] = useState("");
  const trimmed = name.trim();
  const duplicate = settings?.rules.some(r => r.name.toLowerCase() === trimmed.toLowerCase());

  async function sync(rules?: Settings["rules"]) {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const result = rules && settings
        ? await api.PUT(endpoint, { body: { revision: settings.revision, rules } })
        : await api.GET(endpoint, { cache: "no-store" });
      if (!result.data) {
        setError(result.response.status === 412 ? "Collections changed on another device. Reload before editing." : "Could not load or save collections.");
        return;
      }
      setSettings(result.data);
      if (rules) setName("");
    } catch {
      setError("Connection interrupted. Reload to check your collections.");
    } finally {
      setBusy(false);
    }
  }

  return <details className="library-rules" onToggle={event => {
    if (event.currentTarget.open && !settings && !busy) void sync();
  }}>
    <summary>My collections</summary>
    <p>Save the current library filters and sort order. Opening a collection finds matching titles in the current library.</p>
    {error && <p role="alert">{error} <Button variant="secondary" disabled={busy} onClick={() => void sync()}>Reload collections</Button></p>}
    {settings && <>
      {settings.rules.map(rule => <div key={rule.name}>
        <Button variant="secondary" onClick={() => apply({
          query: rule.query ?? "", kind: rule.kind ?? "", genre: rule.genre ?? "",
          player: rule.player ?? "", sort: rule.sort ?? "",
        })}>{rule.name}</Button>
        <small>{[rule.query, rule.kind, rule.genre, rule.player, rule.sort].filter(Boolean).join(" / ") || "All titles"}</small>
        <Button variant="ghost" aria-label={"Remove collection " + rule.name} disabled={busy || !!error}
          onClick={() => void sync(settings.rules.filter(r => r !== rule))}>Remove</Button>
      </div>)}
      {settings.rules.length < 24 && <div>
        <Input aria-label="Collection name" maxLength={60} value={name} placeholder="Collection name"
          disabled={busy} onChange={e => setName(e.target.value)}/>
        <Button disabled={busy || pending || !!error || !trimmed || duplicate} onClick={() => void sync([...settings.rules, {
          name: trimmed, kind: browse.kind || undefined, query: browse.query || undefined,
          genre: browse.genre || undefined, player: browse.player || undefined, sort: browse.sort || undefined,
        }])}>Save collection</Button>
        {duplicate && <small>Choose a different name.</small>}
      </div>}
    </>}
  </details>;
}
