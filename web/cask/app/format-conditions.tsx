"use client";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { SelectField, SelectItem } from "@/components/ui/select";
import type { components } from "@/lib/generated/api";
import { languageChoices, languageName } from "./format-languages";
import { Plus, Trash2 } from "lucide-react";

type Condition = components["schemas"]["FormatCondition"];
const choices = {
  language: languageChoices,
  source: ["WEBDL", "WEBRip", "Bluray", "HDTV"],
  resolution: ["1080p", "720p", "2160p", "480p", "576p"],
};

export function validPattern(value: string) {
  return !!value.trim() && new TextEncoder().encode(value).length <= 100;
}

// Match the manager's byte conversion at fractional GiB boundaries.
export function sizeBytes(gib: number) {
  const bytes = gib * 2 ** 30;
  return bytes % 2 === 0.5 ? Math.floor(bytes) : Math.round(bytes);
}

export function validCondition({ kind, value, size, except_language }: Condition) {
  if (except_language && kind !== "language") return false;
  if (kind === "size") {
    return !value && !!size && size.min_gib >= 0 && size.max_gib < 2 ** 33 &&
      sizeBytes(size.min_gib) < sizeBytes(size.max_gib);
  }
  if (size) return false;
  return kind === "title" || kind === "release_group" ? validPattern(value) : choices[kind]?.includes(value);
}

export function describeCondition({ kind, value, size, negate, required, except_language }: Condition) {
  if (kind === "language") {
    return [required && "Required", negate && "Invert", except_language ? "Any language other than" : "Includes", languageName(value)].filter(Boolean).join(" ");
  }
  if (kind === "size" && size) {
    return [required && "Required", negate && "Invert", `${size.min_gib} GiB < size <= ${size.max_gib} GiB`].filter(Boolean).join(" ");
  }
  const label = { title: "Title pattern", release_group: "Release group", source: "Source", resolution: "Resolution", size: "Size" }[kind];
  return [required && "Required", label, negate && "excluding", value].filter(Boolean).join(" ");
}

export function GroupedConditions({ conditions, change }: {
  conditions: Condition[];
  change: (next: Condition[]) => void;
}) {
  function update(i: number, patch: Partial<Condition>) {
    change(conditions.map((c, j) => i === j ? { ...c, ...patch } : c));
  }
  return <>
    <small>
      Each type needs one match. If you mark any conditions required for a type,
      all of those must match and the others of that type are ignored.
      Invert flips a condition before matching. Title patterns use Go regular
      expressions on normalized text after the year or episode number.
      Release group patterns match the parsed group alone. Inverting a group pattern also matches untagged releases.
    </small>
    {conditions.map(({ kind, value, size, required, negate, except_language }, i) => (
      <fieldset className="format-alternative" key={i}>
        <legend>Condition {i + 1}</legend>
        <div className="format-row">
          <Label>
            Type
            <SelectField value={kind} onValueChange={(next) => {
              const type = next as Condition["kind"];
              update(i, type === "size"
                ? { kind: type, value: "", except_language: undefined, size: { min_gib: 0, max_gib: 1 } }
                : { kind: type, value: type === "title" || type === "release_group" ? "" : choices[type][0], size: undefined, except_language: undefined });
            }}>
              <SelectItem value="title">Title pattern</SelectItem>
              <SelectItem value="release_group">Release group</SelectItem>
              <SelectItem value="language">Language</SelectItem>
              <SelectItem value="source">Source</SelectItem>
              <SelectItem value="resolution">Resolution</SelectItem>
              <SelectItem value="size">Release size</SelectItem>
            </SelectField>
          </Label>
          {kind === "size" ? <>
            <Label>Over (GiB)
              <Input type="number" min={0} step="any" value={Number.isFinite(size?.min_gib) ? size?.min_gib : ""}
                onChange={e => update(i, { size: { min_gib: e.target.valueAsNumber, max_gib: size?.max_gib ?? 1 } })} />
            </Label>
            <Label>Up to and including (GiB)
              <Input type="number" min={0} step="any" value={Number.isFinite(size?.max_gib) ? size?.max_gib : ""}
                onChange={e => update(i, { size: { min_gib: size?.min_gib ?? 0, max_gib: e.target.valueAsNumber } })} />
            </Label>
            <small>Use the full download size, including every episode in a pack.</small>
          </> : <Label>
            {kind === "title" || kind === "release_group" ? "Pattern" : "Value"}
            {kind === "title" || kind === "release_group" ? (
              <Input maxLength={100} value={value} placeholder={kind === "release_group" ? "^Example$" : "web (dl|rip)"}
                onChange={e => update(i, { value: e.target.value })} />
            ) : (
              <SelectField value={value} onValueChange={v => update(i, { value: v })}>
                {choices[kind].map(v => <SelectItem key={v} value={v}>{kind === "language" ? languageName(v) : v}</SelectItem>)}
              </SelectField>
            )}
          </Label>}
        </div>
        {kind === "language" && <>
          <label>
            <input type="checkbox" checked={!!except_language} onChange={e => update(i, { except_language: e.target.checked })} />
            {" "}Match any language other than the selected one
          </label>
          <small>English and French together count as both English and another language. Cask reads release labels. Use required audio tracks to verify tags on import.</small>
        </>}
        <div className="format-flags">
          <label>
            <input type="checkbox" checked={!!required} onChange={e => update(i, { required: e.target.checked })} />
            Required
          </label>
          <label>
            <input type="checkbox" checked={!!negate} onChange={e => update(i, { negate: e.target.checked })} />
            Invert
          </label>
          {conditions.length > 1 && (
            <Button type="button" variant="ghost" size="icon" aria-label={"Remove grouped condition " + (i + 1)}
              onClick={() => change(conditions.filter((_, j) => i !== j))}>
              <Trash2 />
            </Button>
          )}
        </div>
      </fieldset>
    ))}
    {conditions.length < 16 && (
      <Button type="button" variant="secondary" onClick={() => change([...conditions, { kind: "title", value: "" }])}>
        <Plus /> Add grouped condition
      </Button>
    )}
  </>;
}
