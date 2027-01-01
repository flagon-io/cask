"use client";
import {
  SelectField,
  SelectItem,
} from "@/components/ui/select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { LimitFields, validLimit } from "./request-limits";
import { Rows } from "./skeletons";

import { useEffect, useState } from "react";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Policy = components["schemas"]["RequestPolicy"];
type Grant = components["schemas"]["RequestGrant"];
export type RequestMode = Grant["policy"];
export const choices: { value: RequestMode; label: string }[] = [
  { value: "approval_required", label: "Approval required" },
  { value: "auto_approve", label: "Automatic approval" },
  { value: "disabled", label: "Requests disabled" },
];
function Mode({
  value,
  onChange,
  label,
}: {
  value: RequestMode;
  onChange: (value: RequestMode) => void;
  label: string;
}) {
  return (
    <SelectField
      aria-label={label}
      value={value}
      onValueChange={(next) => onChange(next as RequestMode)}
    >
      {choices.map((c) => (
        <SelectItem key={c.value} value={c.value}>
          {c.label}
        </SelectItem>
      ))}
    </SelectField>
  );
}
export default function Permissions({
  initialSubject,
  embedded = false,
}: {
  initialSubject: string;
  embedded?: boolean;
}) {
  const [policy, setPolicy] = useState<Policy>();
  const [subject, setSubject] = useState(initialSubject);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [dirty, setDirty] = useState(false);
  useEffect(() => {
    let active = true;
    authenticatedApiClient()
      .then((c) => c.GET("/api/v1/requests/policy", { cache: "no-store" }))
      .then(({ data, error }) => {
        if (!active) return;
        if (data) setPolicy({ ...data, grants: data.grants ?? [] });
        else setError(error?.detail ?? "Could not load request permissions.");
      })
      .catch(() => {
        if (active) setError("Could not reach the request service.");
      });
    return () => {
      active = false;
    };
  }, []);
  function change(next: Policy) {
    setPolicy(next);
    setDirty(true);
    setNotice("");
    setError("");
  }
  async function save() {
    if (!policy) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const c = await authenticatedApiClient();
      const { data, error } = await c.PUT("/api/v1/requests/policy", {
        body: {
          memberDefault: policy.memberDefault,
          stream_policy: policy.stream_policy,
          four_k_policy: policy.four_k_policy,
          adminAutoApprove: policy.adminAutoApprove,
          quota: policy.quota,
          grants: (policy.grants ?? []).map(({ subject, policy, quota, four_k_policy, stream_policy, inherit_download }) => ({
            inherit_download,
            stream_policy,
            four_k_policy,
            subject,
            policy,
            quota,
          })),
        },
      });
      if (data) {
        setPolicy({ ...data, grants: data.grants ?? [] });
        setDirty(false);
        setNotice("Request permissions saved.");
      } else setError(error?.detail ?? "Could not save request permissions.");
    } catch {
      setError("Could not reach the request service.");
    } finally {
      setBusy(false);
    }
  }
  const grants = policy?.grants ?? [];
  const Root = embedded ? "section" : "main";
  return (
    <Root className={embedded ? "setup-module" : "library"}>
      <div className="heading-row">
        <div>
          <h1>Permissions</h1>
          <p className="muted">
            Choose who can request media and who needs approval.
          </p>
        </div>
      </div>
      {error && (
        <p className="notice error" role="alert">
          {error}
        </p>
      )}
      {!policy && !error && <Rows label="Loading permissions" />}
      {policy && (
        <fieldset disabled={busy} className="permission-form">
          <section className="surface editor">
            <h2>Default request permissions</h2>
            <Label>Temporary streams
              <Mode label="Default stream approval" value={policy.stream_policy??"disabled"} onChange={stream_policy=>change({...policy,stream_policy})}/>
            </Label>
            <small>Streams use a temporary torrent cache. Download requests below can add a permanent library copy. Both require configured clients and sources.</small>
            <Label>
              {policy.four_k_policy ? "Members / Standard" : "Members"}
              <Mode
                label="Default member permissions"
                value={policy.memberDefault}
                onChange={(memberDefault) =>
                  change({ ...policy, memberDefault })
                }
              />
            </Label>
            <Label className="check-label">
              <input type="checkbox" checked={!!policy.four_k_policy}
                onChange={e => change({...policy, four_k_policy:e.target.checked ? "approval_required" : undefined,
                  grants:e.target.checked ? grants : grants.map(g => ({...g, four_k_policy:undefined}))})}/>
              Separate standard and 4K requests
            </Label>
            {policy.four_k_policy && <>
              <Label>Members / 4K
                <Mode label="Default 4K permissions" value={policy.four_k_policy}
                  onChange={four_k_policy => change({...policy,four_k_policy})}/>
              </Label>
              <p>Standard allows 720p and 1080p. 4K requires 2160p. Native downloads use only resolutions enabled in the movie or series rule. Both share the same quota and title history. Manager delegation cannot fulfill these requests.</p>
            </>}
            <LimitFields
              value={policy.quota}
              change={(quota) => change({ ...policy, quota })}
            />
            <Label className="check-label">
              <input
                type="checkbox"
                checked={policy.adminAutoApprove}
                onChange={(e) =>
                  change({ ...policy, adminAutoApprove: e.target.checked })
                }
              />{" "}
              Automatically approve administrator requests
            </Label>
            <p className="muted">
              Administrators can always review requests and manage these
              permissions. Member permissions do not grant administrative or
              library access.
            </p>
          </section>
          <section className="surface editor">
            <h2>Account overrides</h2>
            <p className="muted">
              Override the member default for a specific account. Copy the
              account ID from the user's Requests page or choose an account from
              the review queue.
            </p>
            {grants.map((grant, i) => (
              <div className="permission-row" key={grant.subject}>
                <code>{grant.subject}</code>
                <Mode
                  label={`Request permissions for ${grant.subject}`}
                  value={grant.inherit_download ? policy.memberDefault : grant.policy}
                  onChange={(mode) =>
                    change({
                      ...policy,
                      grants: grants.map((g, j) =>
                        j === i ? { ...g, policy: mode, inherit_download:undefined } : g,
                      ),
                    })
                  }
                />
                {grant.inherit_download && <small>Downloads follow the household default.</small>}
                <SelectField aria-label={"Stream permissions for "+grant.subject}
                  value={grant.stream_policy??"inherit"} onValueChange={v=>change({...policy,
                    grants:grants.map((g,j)=>j===i?{...g,stream_policy:v==="inherit"?undefined:v as RequestMode}:g)})}>
                  <SelectItem value="inherit">Stream household default</SelectItem>
                  {choices.map(c=><SelectItem key={c.value} value={c.value}>Stream / {c.label}</SelectItem>)}
                </SelectField>
                {policy.four_k_policy && <SelectField aria-label={"4K permissions for "+grant.subject}
                  value={grant.four_k_policy ?? "inherit"} onValueChange={next => change({...policy,
                    grants:grants.map((g,j) => j===i ? {...g,four_k_policy:next==="inherit" ? undefined : next as RequestMode} : g)})}>
                  <SelectItem value="inherit">4K household default</SelectItem>
                  {choices.map(c=><SelectItem key={c.value} value={c.value}>4K / {c.label}</SelectItem>)}
                </SelectField>}
                <Button
                  variant="secondary"
                  onClick={() =>
                    change({
                      ...policy,
                      grants: grants.filter((_, j) => i !== j),
                    })
                  }
                >
                  Remove
                </Button>
                <LimitFields
                  value={grant.quota}
                  account={grant.subject}
                  change={(quota) =>
                    change({
                      ...policy,
                      grants: grants.map((g, j) =>
                        i === j ? { ...g, quota } : g,
                      ),
                    })
                  }
                />
              </div>
            ))}
            <form
              className="actions override-add"
              onSubmit={(e) => {
                e.preventDefault();
                const id = subject.trim();
                if (!id || grants.some((g) => g.subject === id)) return;
                change({
                  ...policy,
                  grants: [
                    ...grants,
                    { subject: id, policy: policy.memberDefault },
                  ],
                });
                setSubject("");
              }}
            >
              <Input
                id="override-account"
                aria-label="Account ID"
                placeholder="Account ID"
                value={subject}
                onChange={(e) => setSubject(e.target.value)}
                maxLength={256}
                required
              />
              <Button
                variant="secondary"
                disabled={
                  !subject.trim() ||
                  grants.length >= 100 ||
                  grants.some((g) => g.subject === subject.trim())
                }
              >
                Add override
              </Button>
            </form>
            <p className="muted">
              Limits apply to pending and approved requests in the rolling
              window. Administrators are exempt.
            </p>
          </section>
          <Button
            disabled={
              !dirty ||
              busy ||
              !validLimit(policy.quota) ||
              grants.some((g) => !validLimit(g.quota))
            }
            onClick={() => void save()}
          >
            {busy ? "Saving…" : "Save permissions"}
          </Button>
          {notice && (
            <p className="notice success" role="status">
              {notice}
            </p>
          )}
        </fieldset>
      )}
    </Root>
  );
}
