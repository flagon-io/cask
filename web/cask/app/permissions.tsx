"use client";
import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { LimitFields, validLimit } from "./request-limits";
import { Household } from "./household";
import { Rows } from "./skeletons";

import { useEffect, useState } from "react";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Policy = components["schemas"]["RequestPolicy"];
type Grant = components["schemas"]["RequestGrant"];
export type RequestMode = Grant["policy"];
const choices: { value: RequestMode; label: string }[] = [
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
    <NativeSelect
      aria-label={label}
      value={value}
      onChange={(e) => onChange(e.target.value as RequestMode)}
    >
      {choices.map((c) => (
        <NativeSelectOption key={c.value} value={c.value}>
          {c.label}
        </NativeSelectOption>
      ))}
    </NativeSelect>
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
          adminAutoApprove: policy.adminAutoApprove,
          quota: policy.quota,
          grants: (policy.grants ?? []).map(({ subject, policy, quota }) => ({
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
      {!embedded && (
        <Household
          choose={(id) => {
            setSubject(id);
            document.getElementById("override-account")?.focus();
          }}
        />
      )}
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
            <Label>
              Members
              <Mode
                label="Default member permissions"
                value={policy.memberDefault}
                onChange={(memberDefault) =>
                  change({ ...policy, memberDefault })
                }
              />
            </Label>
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
                  value={grant.policy}
                  onChange={(mode) =>
                    change({
                      ...policy,
                      grants: grants.map((g, j) =>
                        j === i ? { ...g, policy: mode } : g,
                      ),
                    })
                  }
                />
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
