"use client";
import { useState } from "react";
import { Plus, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { SelectField, SelectItem } from "@/components/ui/select";
import { languages } from "./subtitle-manager";
import type { components } from "@/lib/generated/api";

const kinds = {
  full: "Full dialogue",
  accessible: "SDH or CC",
  forced: "Forced only",
};
export type Rule = components["schemas"]["SubtitleRequirement"];
type Profile = { name: string; rules: Rule[] };
export function ruleName(r: Rule) {
  return (
    (new Intl.DisplayNames(navigator.languages, { type: "language" }).of(
      r.language,
    ) ?? r.language) +
    " · " +
    kinds[r.kind]
  );
}
function read(key: string): Profile[] {
  try {
    const data = JSON.parse(localStorage.getItem(key) ?? "[]");
    if (Array.isArray(data))
      return data
        .filter(
          (p) =>
            typeof p?.name === "string" &&
            p.name.length <= 40 &&
            Array.isArray(p.rules) &&
            p.rules.length > 0 &&
            p.rules.length <= 5 &&
            p.rules.every(
              (r: Rule) =>
                languages.includes(r?.language) && Object.hasOwn(kinds, r.kind),
            ),
        )
        .slice(0, 12);
  } catch {}
  return [];
}
export function RequestSubtitles({subject, rules, change, busy}: {
  subject: string;
  rules: Rule[];
  change: (rules: Rule[]) => void;
  busy: boolean;
}) {
  return (
    <details className="request-subtitles">
      <summary>Request subtitles{rules.length ? " (" + rules.length + ")" : " (optional)"}</summary>
      <small>Visible to you and administrators. Check each file in Requests under Playback. These preferences do not start subtitle downloads.</small>
      <fieldset disabled={busy}>
        <Profiles subject={subject} rules={rules} change={change} optional />
      </fieldset>
    </details>
  );
}

export function Profiles({
  subject,
  rules,
  change,
  optional = false,
}: {
  subject: string;
  rules: Rule[];
  change: (rules: Rule[]) => void;
  optional?: boolean;
}) {
  const key = "cask:subtitle-profiles:" + subject;
  const [saved, setSaved] = useState(() => read(key));
  const [name, setName] = useState("");
  const [error, fail] = useState("");
  const current = saved.find(
    (p) => JSON.stringify(p.rules) === JSON.stringify(rules),
  );
  function persist(next: Profile[]) {
    try {
      localStorage.setItem(key, JSON.stringify(next));
      setSaved(next);
      fail("");
      setName("");
    } catch {
      fail("Storage is unavailable. You can still check this library.");
    }
  }
  function patch(i: number, r: Rule) {
    const next = rules.map((old, n) => (n === i ? r : old));
    change(
      next.filter(
        (v, n) =>
          next.findIndex(
            (w) => w.language === v.language && w.kind === v.kind,
          ) === n,
      ),
    );
  }
  const names = new Intl.DisplayNames(navigator.languages, {
    type: "language",
  });
  const nextLanguage = languages.find(
    (c) => !rules.some((r) => r.language === c),
  );
  return (
    <>
      {saved.length > 0 && (
        <label>
          Language profile
          <SelectField
            aria-label="Language profile"
            value={current?.name ?? ""}
            onValueChange={(value) => {
              const p = saved.find((p) => p.name === value);
              if (p) change(p.rules);
            }}
          >
            <SelectItem value="">Custom</SelectItem>
            {saved.map((p) => (
              <SelectItem key={p.name} value={p.name}>
                {p.name}
              </SelectItem>
            ))}
          </SelectField>
        </label>
      )}
      {rules.map((r, i) => (
        <div key={i} className="sq-rule">
          <SelectField
            aria-label={"Language " + (i + 1)}
            value={r.language}
            onValueChange={(language) => patch(i, { ...r, language: language as Rule["language"] })}
          >
            {languages.map((c) => (
              <SelectItem key={c} value={c}>
                {names.of(c) ?? c}
              </SelectItem>
            ))}
          </SelectField>
          <SelectField
            aria-label={"Track type " + (i + 1)}
            value={r.kind}
            onValueChange={(kind) =>
              patch(i, { ...r, kind: kind as Rule["kind"] })
            }
          >
            {Object.entries(kinds).map(([k, v]) => (
              <SelectItem key={k} value={k}>
                {v}
              </SelectItem>
            ))}
          </SelectField>
          {(optional || rules.length > 1) && (
            <Button
              variant="ghost"
              size="icon"
              aria-label={"Remove requirement " + (i + 1)}
              onClick={() => change(rules.filter((_, n) => n !== i))}
            >
              <X size={15} />
            </Button>
          )}
        </div>
      ))}
      <div className="sq-tools">
        {rules.length < 5 && nextLanguage && (
          <Button
            variant="ghost"
            onClick={() =>
              change([...rules, { language: nextLanguage as Rule["language"], kind: "full" }])
            }
          >
            <Plus size={14} />
            Add requirement
          </Button>
        )}
        {rules.length > 0 && <details key={current?.name ?? "new"}>
          <summary>{current ? "Delete profile" : "Save profile"}</summary>
          {current ? (
            <Button
              variant="destructive"
              onClick={() => persist(saved.filter((p) => p !== current))}
            >
              Delete {current.name}
            </Button>
          ) : (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                if (!name.trim()) return;
                if (
                  saved.some(
                    (p) => p.name.toLowerCase() === name.trim().toLowerCase(),
                  )
                )
                  return fail("Choose a different profile name.");
                if (saved.length >= 12)
                  return fail("Delete a profile before adding another.");
                persist([...saved, { name: name.trim(), rules }]);
              }}
            >
              <Input
                aria-label="Profile name"
                placeholder="Profile name"
                value={name}
                maxLength={40}
                onChange={(e) => setName(e.target.value)}
              />
              <Button disabled={!name.trim()} type="submit">
                Save
              </Button>
            </form>
          )}
          <small>Saved for your account on this browser.</small>
        </details>}
      </div>
      {error && <p role="alert">{error}</p>}
    </>
  );
}
