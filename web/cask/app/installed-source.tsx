"use client";

import { SelectField, SelectItem } from "@/components/ui/select";
import type { components } from "@/lib/generated/api";
import type { Limits } from "./quality-fields";
import { upgradeTarget } from "./source-order";

type S = components["schemas"];
export type Origin = NonNullable<S["LibraryUpgradeChoice"]["installed_source"]>;
const origins: Origin[] = ["HDTV", "WEBDL", "WEBRip", "Bluray", "Remux"];

export function sourceOptions(file: S["FileVersion"], limits: Limits) {
  const tiers = limits.quality_tiers ?? [];
  return origins.flatMap(origin => {
    if (file.source_label && file.source_label !== origin) return [];
    const index = tiers.findIndex(group => group.split(",").includes(origin + "-" + file.quality));
    if (file.quality_tier && index + 1 !== file.quality_tier) return [];
    return index < (limits.quality_cutoff || 1) ? [] : [{origin, index}];
  });
}

export function InstalledSource({ file, limits, name, value, busy, change }: {
  file: S["FileVersion"];
  limits: Limits;
  name: string;
  value?: string;
  busy: boolean;
  change: (v?: Origin) => void;
}) {
  const options = sourceOptions(file, limits);
  return <div>
    <small>{file.source_label ? "Filename source: " + file.source_label : "No filename label. Choose a source only if you can confirm it."}</small>
    {options.length ? <>
      <SelectField
        aria-label={"Current source for " + name}
        value={options.some(o => o.origin === value) ? value! : "skip"}
        disabled={busy}
        onValueChange={v => change(origins.find(o => o === v))}
      >
        <SelectItem value="skip">Skip</SelectItem>
        {options.map(({origin, index}) =>
          <SelectItem key={origin} value={origin}>{origin} (group {index+1})</SelectItem>
        )}
      </SelectField>
      <small>Upgrade cutoff: {upgradeTarget(limits)}. Review the order for lower resolutions.</small>
    </> : <small>{file.source_label === "ambiguous"
      ? "Conflicting sources in the filename. Check the video before adopting it."
      : "Skipped. The current source must be in a group below the cutoff."}</small>}
  </div>;
}
