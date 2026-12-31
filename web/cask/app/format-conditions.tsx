"use client";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { SelectField, SelectItem } from "@/components/ui/select";
import type { components } from "@/lib/generated/api";
import { Plus, Trash2 } from "lucide-react";

type Condition = components["schemas"]["FormatCondition"];
const choices = {
  source: ["WEBDL", "WEBRip", "Bluray", "HDTV"],
  resolution: ["1080p", "720p", "2160p"],
};

export function validPattern(value: string) {
  return !!value.trim() && new TextEncoder().encode(value).length <= 100;
}

export function validCondition({ kind, value }: Condition) {
  return kind === "title" ? validPattern(value) : choices[kind]?.includes(value);
}

export function describeCondition({ kind, value, negate, required }: Condition) {
  const label = kind === "title" ? "Title pattern" : kind === "source" ? "Source" : "Resolution";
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
    </small>
    {conditions.map(({ kind, value, required, negate }, i) => (
      <fieldset className="format-alternative" key={i}>
        <legend>Condition {i + 1}</legend>
        <div className="format-row">
          <Label>
            Type
            <SelectField value={kind} onValueChange={(next) => {
              const type = next as Condition["kind"];
              update(i, { kind: type, value: type === "title" ? "" : choices[type][0] });
            }}>
              <SelectItem value="title">Title pattern</SelectItem>
              <SelectItem value="source">Source</SelectItem>
              <SelectItem value="resolution">Resolution</SelectItem>
            </SelectField>
          </Label>
          <Label>
            {kind === "title" ? "Pattern" : "Value"}
            {kind === "title" ? (
              <Input maxLength={100} value={value} placeholder="web (dl|rip)"
                onChange={e => update(i, { value: e.target.value })} />
            ) : (
              <SelectField value={value} onValueChange={v => update(i, { value: v })}>
                {choices[kind].map(v => <SelectItem key={v} value={v}>{v}</SelectItem>)}
              </SelectField>
            )}
          </Label>
        </div>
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
