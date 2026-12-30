"use client";

import { useState } from "react";
import { Label } from "@/components/ui/label";
import type { components } from "@/lib/generated/api";
import { hasLowerQuality, upgradeTarget } from "./source-order";
import { UpgradeScore, validUpgradeScore } from "./quality-fields";

type S = components["schemas"];
type Options = Pick<S["MovieAutomation"], "upgrade" | "upgrade_score" | "auto_extension">;

export function useApprovalUpgrades(saved: Options, rule: S["MovieRule"], converting: boolean, changed: () => void) {
  const [enabled, setEnabled] = useState(!!saved.upgrade);
  const [points, setPoints] = useState(saved.upgrade_score?.toString() ?? "");
  const [extension, setExtension] = useState(!!saved.auto_extension);
  const available = rule.copy_to_library && !converting;
  const upgrade = available && enabled;
  const score = upgrade ? Number(points) : 0;
  const needTarget = upgrade && !hasLowerQuality(rule) && !score;
  const body = { upgrade, upgrade_score: score || undefined, auto_extension: upgrade && extension };
  const dirty = upgrade !== !!saved.upgrade || score !== (saved.upgrade_score ?? 0) ||
    body.auto_extension !== !!saved.auto_extension;
  const fields = available ? <>
    <Label className="automation-check">
      <input type="checkbox" checked={enabled} onChange={e => { setEnabled(e.target.checked); changed(); }}/>
      Automatically upgrade approved downloads
    </Label>
    {upgrade && <>
      <small>Wanted keeps looking after the first verified import. Better releases replace the library file and keep the previous version as a backup. Manage existing searches in Wanted.</small>
      <UpgradeScore limits={rule} value={points} change={value => { setPoints(value); changed(); }} disabled={false}/>
      {needTarget && <small role="alert">Add a lower quality below the cutoff or set a target score.</small>}
      <Label className="automation-check">
        <input type="checkbox" checked={extension} onChange={e => { setExtension(e.target.checked); changed(); }}/>
        Allow verified upgrades to change the file extension
      </Label>
    </>}
  </> : converting ? <small>Automatic upgrades require importing the original video.</small> : null;
  const summary = upgrade ? " Keep upgrading to " + upgradeTarget(rule) + (score ? " at " + score + " points" : "") +
    (extension ? ", allowing file extension changes." : ".") : "";
  return { body, fields, dirty, summary, valid: !needTarget && validUpgradeScore(rule, score) };
}
