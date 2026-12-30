"use client";

import { useApprovalUpgrades } from "./approval-upgrades";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { IndexerPreferences, validSources } from "./indexer-preferences";
import { defaultLimits, QualityFields, validLimits } from "./quality-fields";

type S = components["schemas"];
type Rule = S["MovieRule"];

export function SeriesRuleEditor({ settings, saved, delegated, onChange, reload }: {
  settings: S["MovieAutomationSettings"];
  saved: S["SeriesAutomation"];
  delegated: boolean;
  onChange: (value: S["SeriesAutomation"]) => void;
  reload: () => void;
}) {
  const { sources, clients } = settings.endpoints;
  const [open,setOpen] = useState(false);
  const [rule,setRule] = useState<Rule>(() => saved.rule ?? {
    source_binding: sources[0]?.binding ?? "",
    client_binding: clients.find(c=>c.protocol===sources[0]?.protocol)?.binding ?? "",
    ...defaultLimits(true), copy_to_library:false,
  });
  const [packs,setPacks] = useState(!!saved.prefer_packs);
  const [retry,setRetry] = useState(!!saved.auto_replace);
  const [busy,setBusy] = useState(false);
  const [notice,setNotice] = useState("");
  const [error,setError] = useState("");
  const [confirm,setConfirm] = useState(false);
  const source=sources.find(s=>s.binding===rule.source_binding);
  const client=clients.find(c=>c.binding===rule.client_binding);
  const upgrades = useApprovalUpgrades(saved, rule, false, () => change({}));
  const valid=upgrades.valid && !delegated && settings.endpoints_available && source && client && source.protocol===client.protocol &&
    validSources(sources,source,rule.additional_sources??[],clients,rule.alternate_client) && validLimits(rule) &&
    (!rule.required_audio_languages || rule.copy_to_library) && (!rule.copy_to_library || settings.can_import);

  function change(update: Partial<Rule>) {
    setRule(old=>({...old,...update}));
    setConfirm(false);
    setNotice("");
  }
  async function save(enable:boolean) {
    if(busy || enable && !valid)return;
    setBusy(true);setError("");setNotice("");
    try {
      const api=await authenticatedApiClient();
      const {data,error}=await api.PUT("/api/v1/series-automation",{
        params:{header:{"If-Match":'"rev-'+saved.revision+'"'}},
        body:enable?{is_enabled:true,...upgrades.body,rule,prefer_packs:rule.copy_to_library && packs,auto_replace:rule.copy_to_library && retry}:{is_enabled:false},
      });
      if(!data){setError(error?.detail??"Could not save series settings.");return;}
      onChange(data);
      setNotice(enable?"Automatic series downloads enabled for new approvals.":"Future series approvals require manual monitoring.");
      setOpen(false);
    } catch {
      setError("Could not confirm the change. Refresh to check the rule.");
    } finally {setBusy(false);setConfirm(false);}
  }
  return <section className="surface series-rule">
    <header className="rule-setup">
      <div><h2>Series downloads</h2>
        <p className="muted">{delegated?"Disable Sonarr delegation to automate series in Cask.":saved.rule?
          "New approvals use "+saved.rule.quality+" and "+(saved.prefer_packs?"prefer season packs.":"search for individual episodes.")+(saved.upgrade?" Automatic upgrades enabled.":""):
          "Automatically monitor a requested season, specials or an entire series on approval."}</p>
      </div>
      <div className="actions">
        <span className={saved.is_enabled?"pill rule-live":"pill"}>{saved.is_enabled?"Automatic":delegated?"Delegated":"Manual"}</span>
        {!delegated&&<Button variant="secondary" disabled={busy} aria-expanded={open}
          onClick={()=>{setOpen(!open);setConfirm(false);setNotice("");}}>{open?"Close series settings":"Configure series downloads"}</Button>}
      </div>
    </header>
    {open&&!delegated&&<>
      <div className="rule-columns">
        <fieldset disabled={busy} className="rule-fields">
          {!settings.endpoints_available||!sources.length||!clients.length?
            <p className="notice">Connect a source and enable new downloads on a compatible client first.</p>:<>
            <div className="form-grid">
              <Label>Series source<SelectField value={source?.binding??""} onValueChange={v=>change({
                source_binding:v,client_binding:clients.find(c=>c.protocol===sources.find(s=>s.binding===v)?.protocol)?.binding??"",
                additional_sources:undefined,alternate_client:undefined,
              })}>
                {!source&&<SelectItem value="">Select a source</SelectItem>}
                {sources.map(s=><SelectItem key={s.binding} value={s.binding}>{s.name}</SelectItem>)}
              </SelectField></Label>
              <Label>Series client<SelectField value={client?.binding??""} onValueChange={v=>change({client_binding:v})}>
                {!client&&<SelectItem value="">Select a client</SelectItem>}
                {clients.filter(c=>c.protocol===source?.protocol).map(c=><SelectItem key={c.binding} value={c.binding}>{c.name}</SelectItem>)}
              </SelectField></Label>
            </div>
            <IndexerPreferences sources={sources} primary={source} clients={clients} alternate={rule.alternate_client}
              values={rule.additional_sources??[]} change={(values,alternate_client)=>change({alternate_client,additional_sources:values.length?values:undefined})}/>
            <QualityFields series usenet={source?.protocol==="usenet"&&!rule.alternate_client} value={rule} change={change}/>
            {(settings.can_import||rule.copy_to_library)&&<Label className="automation-check">
              <input type="checkbox" checked={rule.copy_to_library} onChange={e=>change({copy_to_library:e.target.checked})}/>
              Import completed episodes to the library
            </Label>}
            {rule.required_audio_languages&&!rule.copy_to_library&&<small>Enable imports to verify audio languages.</small>}
            {rule.copy_to_library&&<>
              {upgrades.fields}
              <Label className="automation-check"><input type="checkbox" checked={packs} onChange={e=>{setPacks(e.target.checked);change({});}}/>Prefer season packs</Label>
              <small>For fully aired regular seasons, try one pack for multiple gaps. Size limits apply to the whole pack.</small>
              <Label className="automation-check"><input type="checkbox" checked={retry} onChange={e=>{setRetry(e.target.checked);change({});}}/>Try up to two other releases after a confirmed download failure</Label>
            </>}
          </>}
        </fieldset>
        <aside className="rule-test">
          <h3>What approval starts</h3>
          <p className="rule-note">Cask follows the requested season and its new episodes. Whole-series requests cover all current and future regular seasons. Specials require a separate selection.</p>
          <p className="rule-note">This includes automatic approvals. Check member permissions and available storage before enabling downloads.</p>
          <p className="rule-note">Changing or disabling this rule affects future approvals. Manage existing subscriptions and episode searches in Wanted.</p>
          <p className="rule-note">In Requests, use Review and monitor to choose different settings for one approval.</p>
        </aside>
      </div>
      <footer className="rule-setup">
        {confirm?<><p>Start {rule.quality} downloads through {client?.name} on future approvals{rule.copy_to_library?" and import completed episodes":""}?{upgrades.summary}</p>
          <div className="actions"><Button disabled={busy} onClick={()=>void save(true)}>Confirm series rule</Button>
          <Button variant="secondary" disabled={busy} onClick={()=>setConfirm(false)}>Cancel</Button></div></>:
          <div className="actions">
            <Button disabled={busy||!valid} onClick={()=>setConfirm(true)}>{saved.is_enabled?"Save series rule":"Enable series downloads"}</Button>
            {saved.is_enabled&&<Button variant="secondary" disabled={busy} onClick={()=>void save(false)}>Disable series downloads</Button>}
          </div>}
      </footer>
    </>}
    {error&&<div className="rule-setup" role="alert">{error}<Button variant="secondary" onClick={reload}>Refresh settings</Button></div>}
    {notice&&<p className="rule-setup" role="status">{notice}</p>}
  </section>;
}
