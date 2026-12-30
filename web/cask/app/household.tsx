"use client";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Copy, Monitor } from "lucide-react";
import { plexRequest, PlexButton } from "./plex-button";

type Contact = { choice: string; name: string };
type Roster = {
  address: string;
  members: { id: string; name: string }[];
  pending: {
    id: string;
    label: string;
    kind: "link" | "plex";
    expires: number;
  }[];
  issued?: string;
  link?: string;
};

// Check the configured invitation origin. The browser host can differ
// behind a reverse proxy and must never replace the trusted origin.
function deviceOnly(address: string) {
  const host = new URL(address).hostname.replace(/\.$/, "");
  return (
    host === "localhost" ||
    host.endsWith(".localhost") ||
    /^127\.\d+\.\d+\.\d+$/.test(host) ||
    host === "[::1]" ||
    host === "[::]" ||
    host === "0.0.0.0"
  );
}

export function Household({
  address,
  onIssued,
}: {
  address: string;
  onIssued: () => void;
}) {
  const [list, setList] = useState<Roster>({
    address,
    members: [],
    pending: [],
  });
  const [review,setReview] = useState<{id:string;name:string;sharing:string;suspended:boolean}[]>();
  const [people, setPeople] = useState<Contact[]>();
  const [query, filter] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState(false);
  const [label, setLabel] = useState("");
  const [editing, setEditing] = useState(false);
  async function update(body: object, signal = AbortSignal.timeout(20000)) {
    setBusy(true);
    setError("");
    setCopied(false);
    try {
      const data: Roster = await plexRequest(body, signal);
      if (signal.aborted) return;
      setList(data);
      if (data.issued) {
        onIssued();
        setLabel("");
        setEditing(false);
      }
      if ("choice" in body)
        setPeople((v) =>
          v?.length === 1
            ? undefined
            : v?.filter((p) => p.choice !== body.choice),
        );
    } catch (e) {
      if (signal.aborted && signal.reason?.name === "AbortError") return;
      setError(
        e instanceof Error ? e.message : "Could not update invitations.",
      );
    } finally {
      if (!signal.aborted || signal.reason?.name !== "AbortError")
        setBusy(false);
    }
  }
  const local = list && deviceOnly(list.address);
  const issued = list?.pending.find((i) => i.id === list.issued);
  const matches = people?.filter((p) =>
    p.name.toLowerCase().includes(query.toLowerCase()),
  );
  return (
    <div className="household">
      {!issued && (
        <p className="muted">
          Invite someone from Plex or share a single-use link. Invitations
          expire in seven days.
        </p>
      )}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {local && (
        <details className="invite-guide">
          <summary>
            <Monitor size={16} aria-hidden />
            <span>Invites only work on this device</span>
          </summary>
          <p>
            Choose an HTTPS address your guests can open. Set it as
            <strong> Public base URL</strong> in Unraid or set{" "}
            <code>CASK_BASE_URL</code> in your Compose .env file. Recreate the
            container and open Cask at that address.
          </p>
          <p>
            Send Plex guests the new address. Revoke any unused private links
            and create replacements.
          </p>
        </details>
      )}
      {!issued && (
        <>
          <div className="invite-actions">
            <PlexButton
              purpose="people"
              disabled={busy}
              onPeople={(items,access) => {
                setReview(access);
                setPeople(items);
                filter("");
                setError("");
                setEditing(false);
              }}
            />
            <Button
              type="button"
              variant="secondary"
              disabled={busy}
              aria-expanded={editing}
              onClick={() => {
                setEditing(!editing);
                setPeople(undefined);
              }}
            >
              Create invite link
            </Button>
          </div>
          {editing && (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void update({ action: "issue", label: label.trim() });
              }}
            >
              <Label>
                Invitation name
                <Input
                  required
                  placeholder="e.g. Taylor"
                  maxLength={100}
                  value={label}
                  onChange={(e) => setLabel(e.target.value)}
                />
              </Label>
              <small>
                Anyone with this private link can join once using Plex or email
                and a password. The name is for your records.
              </small>
              <Button disabled={busy || !label.trim()}>Generate link</Button>
            </form>
          )}
          {people && (
            <div className="contact-picker">
              <div className="people-heading">
                <h3>Plex accounts</h3>
                <Button
                  type="button"
                  variant="secondary"
                  onClick={() => setPeople(undefined)}
                >
                  Done
                </Button>
              </div>
              {!!review?.length && <section>
                <h4>Review Plex sharing</h4>
                <p>Compare linked accounts with this share list. Check any missing shares before suspending access in Members. No permissions change automatically.</p>
                {review.map(m => <p key={m.id}><strong>{m.name}</strong> / {m.sharing === "shared" ? "Shared" : m.sharing === "missing" ? "No longer listed" : "Unknown until next Plex sign-in"}{m.suspended && " / Suspended"}</p>)}
              </section>}
              {!!people.length && (
                <Input
                  type="search"
                  aria-label="Find Plex account"
                  placeholder="Find a Plex account"
                  value={query}
                  onChange={(e) => filter(e.target.value)}
                />
              )}
              <div className="people-list">
                {matches?.map((p) => (
                  <div className="person" key={p.choice}>
                    <span>{p.name}</span>
                    <Button
                      type="button"
                      disabled={busy}
                      aria-label={"Invite " + p.name}
                      onClick={() =>
                        void update({ action: "invite", choice: p.choice })
                      }
                    >
                      Invite
                    </Button>
                  </div>
                ))}
              </div>
              {!matches?.length && (
                <p className="muted">
                  {people.length
                    ? "No matching accounts."
                    : "No shared accounts found. You can still create a private link."}
                </p>
              )}
            </div>
          )}
        </>
      )}
      {issued && list.link && (
        <div className="invite-result">
          <p role="status">
            {local ? (
              <>
                Invitation ready for <b>{issued.label}</b>. Use this address for
                local testing only. Change the base URL before sharing.
              </>
            ) : issued.kind === "plex" ? (
              <>
                Send <b>{issued.label}</b> your Cask address. They can sign in
                directly with their Plex account.
              </>
            ) : (
              <>
                Share this link privately with <b>{issued.label}</b>. Copy it
                now. Cask won’t display it again after you leave.
              </>
            )}
          </p>
          <div className="invite-actions">
            <Input
              readOnly
              aria-label="Invitation address"
              value={list.link}
              onFocus={(e) => e.currentTarget.select()}
            />
            <Button
              type="button"
              variant="secondary"
              onClick={async () => {
                try {
                  await navigator.clipboard.writeText(list.link!);
                  setCopied(true);
                } catch {
                  setError("Select the address to copy it manually.");
                }
              }}
            >
              <Copy size={14} />
              {copied ? "Copied" : "Copy"}
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}
