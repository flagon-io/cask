"use client";

import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { ruleName, type Rule } from "./subtitle-profiles";

type Profiles = components["schemas"]["SubtitleProfiles"];
type Requirement = components["schemas"]["SubtitleRequirement"];
const path = "/api/v1/subtitle-profiles";

export function SharedSubtitleProfiles({
  rules,
  change,
}: {
  rules: Rule[];
  change: (rules: Rule[]) => void;
}) {
  const [profiles, setProfiles] = useState<Profiles>();
  const [name, setName] = useState("");
  const [removing, remove] = useState("");
  const [error, fail] = useState("");
  const [busy, setBusy] = useState(false);
  const [attempt, reload] = useState(0);

  useEffect(() => {
    const ctrl = new AbortController();
    async function load() {
      try {
        const api = await authenticatedApiClient();
        const { data } = await api.GET(path, { signal: ctrl.signal, cache: "no-store" });
        if (ctrl.signal.aborted) return;
        if (!data) throw new Error();
        setProfiles(data);
      } catch {
        if (!ctrl.signal.aborted) fail("Could not load shared profiles.");
      }
    }
    void load();
    return () => ctrl.abort();
  }, [attempt]);

  async function save(items: Profiles["items"]) {
    if (!profiles || busy) return;
    setBusy(true);
    fail("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = await api.PUT(path, {
        body: { items },
        params: { header: { "If-Match": `"rev-${profiles.revision}"` } },
      });
      if (!data) return fail(error?.detail ?? "Could not save shared profiles.");
      setProfiles(data);
      setName("");
      remove("");
    } catch {
      fail("Reload shared profiles to check whether the change was saved.");
    } finally {
      setBusy(false);
    }
  }

  const duplicate = profiles?.items.some((p) => p.name.toLowerCase() === name.trim().toLowerCase());
  return (
    <details className="sq-shared">
      <summary>Shared profiles {profiles && <small>{profiles.items.length} of 12</small>}</summary>
      <p>Available to all Cask administrators. Applying a profile changes this scan only.</p>
      {error && (
        <div role="alert">
          {error}{" "}
          <Button variant="secondary" disabled={busy} onClick={() => {
            fail("");
            remove("");
            setProfiles(undefined);
            reload((n) => n + 1);
          }}>Reload shared profiles</Button>
        </div>
      )}
      {profiles?.items.map((p) => (
        <div key={p.name} className="sq-preset">
          <strong>{p.name}</strong>
          <small>{p.rules.map(ruleName).join(", ")}</small>
          <div className="sq-tools">
            {removing === p.name ? (
              <>
                <span>Remove this profile for all admins?</span>
                <Button disabled={busy} variant="secondary" onClick={() => remove("")}>Cancel</Button>
                <Button disabled={busy} variant="destructive" onClick={() => void save(profiles.items.filter((v) => v !== p))}>
                  Confirm removal
                </Button>
              </>
            ) : (
              <>
                <Button variant="secondary" aria-label={"Apply " + p.name} onClick={() => change(p.rules)}>Apply</Button>
                <Button disabled={busy} variant="ghost" aria-label={"Remove " + p.name} onClick={() => remove(p.name)}>Remove</Button>
              </>
            )}
          </div>
        </div>
      ))}
      {profiles && profiles.items.length < 12 && !removing && (
        <form onSubmit={(e) => {
          e.preventDefault();
          if (!name.trim() || duplicate) return;
          void save([...profiles.items, { name: name.trim(), rules: rules as Requirement[] }]);
        }}>
          <label>
            Shared profile name
            <Input maxLength={40} disabled={busy} value={name} onChange={(e) => setName(e.target.value)} />
          </label>
          {duplicate && <small>That name is already shared.</small>}
          <Button type="submit" disabled={busy || !name.trim() || duplicate}>Share current requirements</Button>
        </form>
      )}
    </details>
  );
}
