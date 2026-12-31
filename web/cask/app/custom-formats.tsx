"use client";
import { GroupedConditions, validCondition, validPattern } from "./format-conditions";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { SelectField, SelectItem } from "@/components/ui/select";
import { Plus, Trash2 } from "lucide-react";
import type { components } from "@/lib/generated/api";

type Format = components["schemas"]["FormatRule"];
export function validFormats(formats: Format[]) {
  const phrases = (s: string) =>
    s.length <= 100 && s.split(",").every((v) => /[\p{L}\p{N}]/u.test(v));
  return (
    formats.length <= 8 &&
    formats.every(
      (f, i) =>
        f.name.trim() &&
        f.name === f.name.trim() &&
        !formats
          .slice(0, i)
          .some((v) => v.name.toLowerCase() === f.name.toLowerCase()) &&
        (f.conditions?.length
          ? f.conditions.length <= 16 && !f.labels && !f.all && !f.regex && f.conditions.every(validCondition)
          : f.regex ? !f.all && validPattern(f.labels) : phrases(f.labels)) &&
        (f.groups?.length ?? 0) <= 3 &&
        (f.groups ?? []).every(phrases) &&
        (f.alternatives?.length ?? 0) <= 3 &&
        (f.alternatives ?? []).every(({ groups, except }) =>
          (!except || phrases(except)) && groups.length >= 1 && groups.length <= 3 && groups.every(phrases)) &&
        (!f.primary_except || phrases(f.primary_except)) &&
        (!f.except || phrases(f.except)) &&
        Number.isInteger(f.points) &&
        Math.abs(f.points) <= 1000 &&
        (f.mode === "score" ? f.points !== 0 : f.points === 0),
    )
  );
}
function Alternatives({ format, change }: {
  format: Format;
  change: (next: Format["alternatives"]) => void;
}) {
  const options = format.alternatives ?? [];
  function setGroups(index: number, groups: string[]) {
    if (!groups.length) {
      change(options.length > 1 ? options.filter((_, i) => i !== index) : undefined);
      return;
    }
    change(options.map((option, i) => i === index ? { ...option, groups } : option));
  }
  return (
    <>
      {options.map(({ groups, except }, i) => (
        <fieldset className="format-alternative" key={i}>
          <legend>Or · Alternative {i + 1}</legend>
          {groups.map((group, j) => (
            <div className="format-row" key={j}>
              <Label>
                {j ? "And any of" : "Any of"}
                <Input
                  aria-label={`Alternative ${i + 1} condition ${j + 1}`}
                  value={group}
                  maxLength={100}
                  placeholder={j ? "Atmos, TrueHD" : "BluRay, Remux"}
                  onChange={e => setGroups(i, groups.map((g, k) => j === k ? e.target.value : g))}
                />
              </Label>
              <Button type="button" variant="ghost" size="icon"
                aria-label={groups.length === 1 ? `Remove alternative ${i + 1}` :
                  `Remove condition ${j + 1} from alternative ${i + 1}`}
                onClick={() => setGroups(i, groups.filter((_, k) => j !== k))}>
                <Trash2 />
              </Button>
            </div>
          ))}
          {groups.length < 3 && (
            <Button type="button" variant="secondary"
              aria-label={`Add condition to alternative ${i + 1}`}
              onClick={() => setGroups(i, [...groups, ""])}>
              <Plus /> Add condition
            </Button>
          )}
          <Label>
            Skip this alternative if present
            <Input aria-label={`Alternative ${i + 1} exceptions`} placeholder="Optional phrases"
              maxLength={100} value={except ?? ""}
              onChange={e=>change(options.map((option,k)=>k===i ? {...option,except:e.target.value || undefined} : option))}/>
          </Label>
        </fieldset>
      ))}
      {options.length < 3 && (
        <Button type="button" variant="secondary" onClick={() => change([...options, { groups: [""] }])}>
          <Plus /> Add alternative
        </Button>
      )}
    </>
  );
}

export function CustomFormats({
  formats,
  change,
}: {
  formats: Format[];
  change: (formats: Format[]) => void;
}) {
  function update(i: number, patch: Partial<Format>) {
    change(formats.map((f, index) => (index === i ? { ...f, ...patch } : f)));
  }
  return (
    <details className="score-editor">
      <summary>
        Custom formats{" "}
        <small>{formats.length ? formats.length + " of 8" : "Off"}</small>
      </summary>
      <p>
        Match phrases after the title. Separate phrases with commas. Each
        extra condition needs at least one match. An alternative can match
        on its own. Skip a single match or exclude the entire format. Each format scores once.
      </p>
      {formats.map((f, i) => (
        <fieldset key={i} className="custom-format">
          <legend>Format {i + 1}</legend>
          <div className="format-row">
            <Label>
              Format name
              <Input
                placeholder="Streaming HDR"
                value={f.name}
                maxLength={32}
                onChange={(e) => update(i, { name: e.target.value })}
              />
            </Label>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              aria-label={"Remove format " + (i + 1)}
              onClick={() => change(formats.filter((_, index) => i !== index))}
            >
              <Trash2 />
            </Button>
          </div>
          {f.conditions?.length ? (
            <GroupedConditions conditions={f.conditions} change={conditions => update(i, { conditions })} />
          ) : <>
          <div className="format-row">
            <Label>
              Match
              <SelectField
                value={f.regex ? "regex" : f.all ? "all" : "any"}
                onValueChange={(v) =>
                  update(i, { all: v === "all" || undefined, regex: v === "regex" || undefined })
                }
              >
                <SelectItem value="any">Any phrase</SelectItem>
                <SelectItem value="all">All phrases</SelectItem>
                <SelectItem value="regex">Regular expression</SelectItem>
              </SelectField>
            </Label>
            <Label>
              {f.regex ? "Release pattern" : "Release phrases"}
              <Input
                placeholder={f.regex ? "web (dl|rip)" : "WEB, HDR"}
                value={f.labels}
                maxLength={100}
                onChange={(e) => update(i, { labels: e.target.value })}
              />
            </Label>
          </div>
          {f.regex && <small>Go regular expression, up to 100 bytes. Case-insensitive by default. Punctuation becomes spaces. Try web (dl|rip) in Test release labels. Conditions and exceptions still use phrases.</small>}
          </>}
          {(f.groups ?? []).map((group, index) => (
            <div className="format-row" key={index}>
              <Label>
                Also require any of
                <Input
                  placeholder="HDR, HDR10, Dolby Vision"
                  value={group}
                  maxLength={100}
                  onChange={(e) =>
                    update(i, {
                      groups: f.groups?.map((v, j) =>
                        j === index ? e.target.value : v,
                      ),
                    })
                  }
                />
              </Label>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                aria-label={`Remove condition ${index + 1} from format ${i + 1}`}
                onClick={() =>
                  update(i, {
                    groups: f.groups?.length === 1
                      ? undefined
                      : f.groups?.filter((_, j) => index !== j),
                  })
                }
              >
                <Trash2 />
              </Button>
            </div>
          ))}
          {(f.groups?.length ?? 0) < 3 && (
            <Button
              type="button"
              variant="secondary"
              onClick={() => update(i, { groups: [...(f.groups ?? []), ""] })}
            >
              <Plus />
              Add condition
            </Button>
          )}
          {(!!f.alternatives?.length || !!f.primary_except) && (
            <Label>
              Skip primary conditions if present
              <Input placeholder="Optional phrases" maxLength={100} value={f.primary_except ?? ""}
                onChange={e=>update(i,{primary_except:e.target.value || undefined})}/>
            </Label>
          )}
          <Alternatives format={f} change={alternatives => update(i, { alternatives })} />
          <Label>
            Exclude entire format if present
            <Input
              placeholder="Optional exceptions"
              value={f.except ?? ""}
              maxLength={100}
              onChange={(e) =>
                update(i, { except: e.target.value || undefined })
              }
            />
          </Label>
          <div className="format-row">
            <Label>
              Action
              <SelectField
                value={f.mode}
                onValueChange={(v) =>
                  update(i, {
                    mode: v as Format["mode"],
                    points: v === "score" ? 50 : 0,
                  })
                }
              >
                <SelectItem value="score">Add points</SelectItem>
                <SelectItem value="require">Require</SelectItem>
                <SelectItem value="reject">Block</SelectItem>
              </SelectField>
            </Label>
            {f.mode === "score" && (
              <Label>
                Points
                <Input
                  type="number"
                  min={-1000}
                  max={1000}
                  value={Number.isNaN(f.points) ? "" : f.points}
                  onChange={(e) =>
                    update(i, { points: e.target.valueAsNumber })
                  }
                />
              </Label>
            )}
          </div>
        </fieldset>
      ))}
      {!validFormats(formats) && (
        <p role="alert">
          Give each format a unique name and each condition a valid value. Use nonzero
          whole points from −1000 to 1000 for scoring.
        </p>
      )}
      {formats.length < 8 && (
        <Button
          type="button"
          variant="secondary"
          onClick={() =>
            change([
              ...formats,
              { name: "", labels: "", mode: "score", points: 50 },
            ])
          }
        >
          <Plus />
          Add format
        </Button>
      )}
      {formats.length < 8 && (
        <Button type="button" variant="secondary" onClick={() => change([...formats,
          { name: "", labels: "", conditions: [{ kind: "title", value: "" }], mode: "score", points: 50 },
        ])}>
          <Plus /> Add grouped format
        </Button>
      )}
    </details>
  );
}
