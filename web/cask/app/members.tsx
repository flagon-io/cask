"use client";
import { useEffect, useState, useRef, type ReactNode } from "react";
import {
  ChevronRight,
  ChevronLeft,
  UserPlus,
  Search,
  SlidersHorizontal,
  Link2,
  Users,
  MailOpen,
  ShieldCheck,
  X,
} from "lucide-react";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogClose,
} from "@/components/ui/dialog";
import { SelectField, SelectItem } from "@/components/ui/select";
import { LimitFields, validLimit } from "./request-limits";
import { choices, type RequestMode } from "./permissions";
import { plexRequest } from "./plex-button";
import { Household } from "./household";
import { Rows } from "./skeletons";

type Policy = components["schemas"]["RequestPolicy"];
type Access = components["schemas"]["ConfiguredAccess"];
type Person = {
  id: string;
  name: string;
  email: string;
  role: "owner" | "member";
  joined: string;
  plex: boolean;
  jellyfin: boolean;
  emby: boolean;
  suspended: boolean;
  revision: number;
  credential: boolean;
};
type Invitation = {
  id: string;
  label: string;
  expires: number;
  kind: "plex" | "link";
};
type Directory = {
  can_suspend: boolean;
  members: Person[];
  total: number;
  address: string;
  next?: string;
  pending: Invitation[];
};
type Roster = Directory & { policy: Policy; access: Access[] };

async function directory(
  query: string,
  cursor: string | undefined,
  signal: AbortSignal,
): Promise<Roster> {
  const [people, api]: [
    Directory,
    Awaited<ReturnType<typeof authenticatedApiClient>>,
  ] = await Promise.all([
    plexRequest({ action: "members", query, cursor }, signal),
    authenticatedApiClient(),
  ]);
  const subjects = people.members
    .filter((m) => m.role === "member")
    .map((m) => m.id);
  const [policy, access] = await Promise.all([
    api.GET("/api/v1/requests/policy", { cache: "no-store", signal }),
    subjects.length
      ? api.POST("/api/v1/members/access", { body: { subjects }, signal })
      : { data: [] },
  ]);
  if (!policy.data || !access.data || access.data.length !== subjects.length)
    throw new Error("Could not load member permissions.");
  return { ...people, policy: policy.data, access: access.data };
}
function role(p: Person, a?: Access) {
  return p.role === "owner" ? "Owner" : a?.admin ? "Admin" : "Member";
}
function signIn(p: Person) {
  return (
    [p.plex && "Plex", p.jellyfin && "Jellyfin", p.emby && "Emby", p.credential && "Password"]
      .filter(Boolean)
      .join(" · ") || "Unknown"
  );
}
function date(value: string | number) {
  return new Date(value).toLocaleDateString(undefined, {
    month: "short",
    day: "numeric",
    year: "numeric",
  });
}
function approval(policy: Policy, p: Person, a?: Access) {
  const mode =
    role(p, a) === "Member"
      ? (policy.grants?.find((g) => g.subject === p.id && !g.inherit_download)?.policy ??
        policy.memberDefault)
      : policy.adminAutoApprove
        ? "auto_approve"
        : "approval_required";
  return choices.find((c) => c.value === mode)?.label;
}
function Identity({ person: p, self }: { person: Person; self: boolean }) {
  return (
    <span className="member-id">
      <span aria-hidden className={"member-avatar " + p.role}>
        {p.name
          .trim()
          .split(/\s+/)
          .slice(0, 2)
          .map((w) => Array.from(w)[0])
          .join("")
          .toUpperCase()}
      </span>
      <span>
        <strong>
          {p.name}
          {self && <em>You</em>}
        </strong>
        <small>{p.email}</small>
      </span>
    </span>
  );
}
function Panel({
  title,
  children,
  close,
  busy = false,
}: {
  title: string;
  children: ReactNode;
  close: () => void;
  busy?: boolean;
}) {
  const [trigger] = useState(() => document.activeElement);
  return (
    <Dialog
      open
      onOpenChange={(v) => {
        if (!v && !busy) close();
      }}
    >
      <DialogContent
        className="member-dialog"
        showCloseButton={false}
        aria-describedby={undefined}
        onCloseAutoFocus={(e) => {
          if (trigger instanceof HTMLElement && trigger.isConnected) {
            e.preventDefault();
            trigger.focus();
          }
        }}
      >
        <header>
          <DialogTitle>{title}</DialogTitle>
          <DialogClose asChild>
            <Button
              disabled={busy}
              variant="ghost"
              aria-label="Close"
              size="icon"
            >
              <X />
            </Button>
          </DialogClose>
        </header>
        {children}
      </DialogContent>
    </Dialog>
  );
}
function Manage({
  canSuspend,
  person,
  access,
  policy,
  self,
  close,
  saved,
}: {
  canSuspend: boolean;
  person: Person;
  access?: Access;
  policy: Policy;
  self: boolean;
  close: () => void;
  saved: (policy: Policy) => void;
}) {
  const [confirm,setConfirm] = useState(false);
  const expected = policy.grants?.find((g) => g.subject === person.id);
  const [mode, setMode] = useState<RequestMode | "default">(
    expected?.inherit_download ? "default" : expected?.policy ?? "default",
  );
  const [stream,setStream]=useState<RequestMode|"default">(expected?.stream_policy??"default");
  const [fourK,setFourK] = useState<RequestMode | "default">(expected?.four_k_policy ?? "default");
  const [quota, setQuota] = useState(expected?.quota);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const member = role(person, access) === "Member";
  const active = mode !== "default" && (mode !== "disabled" || !!policy.four_k_policy && (fourK === "default" ? policy.four_k_policy : fourK) !== "disabled");
  const limits = active && quota ? quota : policy.quota;
  async function save() {
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = await api.PUT("/api/v1/members/request-grant", {
        body: {
          subject: person.id,
          expected,
          grant:
            mode === "default" && stream==="default"
              ? undefined
              : {
                  subject: person.id,
                  policy: mode==="default" ? policy.memberDefault : mode,
                  inherit_download: mode==="default" || undefined,
                  stream_policy: stream==="default"?undefined:stream,
                  four_k_policy: fourK === "default" ? undefined : fourK,
                  quota: active ? quota : undefined,
                },
        },
        signal: AbortSignal.timeout(15000),
      });
      if (!data) setError(error?.detail ?? "Could not save member settings.");
      else saved(data);
    } catch {
      setError("Could not reach Cask. Try again.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Panel title="Member details" close={close} busy={busy}>
      <div className="member-body">
        <Identity person={person} self={self} />
        <dl>
          {[
            ["Role", role(person, access)],
            ["Joined", date(person.joined)],
            ["Sign-in", signIn(person)],
            ["Account",person.suspended ? "Suspended" : "Active"],
            ["Library", !member || access?.catalog ? "Allowed" : "Restricted"],
            [
              "Direct play",
              !member || access?.playback ? "Allowed" : "Restricted",
            ],
          ].map(([k, v]) => (
            <div key={k}>
              <dt>{k}</dt>
              <dd>{v}</dd>
            </div>
          ))}
        </dl>
        {canSuspend && !self && person.role === "member" && <fieldset disabled={busy}>
          {confirm && <p>{person.suspended ? "Allow sign-in again with the existing permissions?" : "End all Cask sessions and block every sign-in method? Existing API tokens can last five more minutes. Files, requests and upstream accounts stay unchanged."}</p>}
          <Button type="button" variant="secondary" onClick={async () => {
            if (!confirm) {setConfirm(true);return;}
            setBusy(true);setError("");
            try {
              await plexRequest({action:"memberAccess",subject:person.id,suspended:!person.suspended,revision:person.revision},AbortSignal.timeout(12000));
              close();
            } catch {setError("Access could not be changed. Refresh Members and try again.");}
            finally {setBusy(false);}
          }}>{confirm ? "Confirm access change" : person.suspended ? "Restore access" : "Suspend access"}</Button>
          {confirm && <Button type="button" variant="ghost" onClick={() => setConfirm(false)}>Cancel change</Button>}
        </fieldset>}
        {member ? (
          <fieldset disabled={busy}>
            <strong>Temporary streams</strong>
            <SelectField aria-label="Stream approval" value={stream} onValueChange={v=>setStream(v as typeof stream)}>
              <SelectItem value="default">Household / {choices.find(c=>c.value===(policy.stream_policy??"disabled"))?.label}</SelectItem>
              {choices.map(c=><SelectItem key={c.value} value={c.value}>{c.label}</SelectItem>)}
            </SelectField>
            <strong>{policy.four_k_policy ? "Standard requests" : "Requests"}</strong>
            <SelectField
              aria-label="Request approval"
              value={mode}
              onValueChange={(v) => setMode(v as typeof mode)}
            >
              <SelectItem value="default">
                Use default ·{" "}
                {choices.find((c) => c.value === policy.memberDefault)?.label}
              </SelectItem>
              {choices.map((c) => (
                <SelectItem value={c.value} key={c.value}>
                  {c.label}
                </SelectItem>
              ))}
            </SelectField>
            {policy.four_k_policy && <>
              <strong>4K requests</strong>
              <SelectField aria-label="4K request approval" value={mode==="default" ? "default" : fourK}
                onValueChange={v => {if(mode==="default")setMode(policy.memberDefault);setFourK(v as typeof fourK);}}>
                <SelectItem value="default">Household / {choices.find(c=>c.value===policy.four_k_policy)?.label}</SelectItem>
                {choices.map(c => <SelectItem value={c.value} key={c.value}>{c.label}</SelectItem>)}
              </SelectField>
              <small>Choosing a 4K override also saves the current standard setting. Use default under Standard to clear both.</small>
            </>}
            {active && (
              <LimitFields
                account={person.name}
                value={quota}
                change={setQuota}
              />
            )}
            {mode !== "disabled" &&
              !(mode === "default" && policy.memberDefault === "disabled") &&
              (!active || !quota) && (
                <small>
                  {limits && (limits.movies || limits.series)
                    ? `Household limits · ${limits.movies || "Unlimited"} movies and ${limits.series || "unlimited"} series per ${limits.days} days`
                    : "No household request limits"}
                </small>
              )}
          </fieldset>
        ) : (
          <p className="muted">
            Administrators have full library access and no request limits.
            Change their approval rules in Request defaults.
          </p>
        )}
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
      </div>
      <footer>
        <Button variant="secondary" disabled={busy} onClick={close}>
          {member ? "Cancel" : "Done"}
        </Button>
        {member && (
          <Button
            disabled={busy || (active && !validLimit(quota))}
            onClick={save}
          >
            {busy ? "Saving…" : "Save changes"}
          </Button>
        )}
      </footer>
    </Panel>
  );
}
export default function Members({
  subject,
  onDefaults,
}: {
  subject: string;
  onDefaults: () => void;
}) {
  const [pending, setPending] = useState(false);
  const [query, setQuery] = useState("");
  const [pages, setPages] = useState<string[]>([]);
  const [roster, setRoster] = useState<Roster>();
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [revision, refresh] = useState(0);
  const [invite, setInvite] = useState(false);
  const [selected, select] = useState<{
    person: Person;
    policy: Policy;
    access?: Access;
  }>();
  const [revoke, setRevoke] = useState<Invitation>();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const shown = useRef<{ query: string; cursor?: string }>({ query: "" });
  const input = useRef<HTMLInputElement>(null);
  const cursor = pages.at(-1);
  const search = pending ? "" : query.trim();
  function reload() {
    refresh((n) => n + 1);
  }
  useEffect(() => {
    const c = new AbortController();
    // Keep the current rows in place during background refreshes.
    if (search !== shown.current.query || cursor !== shown.current.cursor)
      setLoading(true);
    setError("");
    const timer = setTimeout(
      () => {
        directory(search, cursor, c.signal)
          .then((data) => {
            if (!c.signal.aborted) {
              shown.current = { query: search, cursor };
              setRoster(data);
            }
          })
          .catch((e) => {
            if (!c.signal.aborted)
              setError(e.message || "Could not load members.");
          })
          .finally(() => {
            if (!c.signal.aborted) setLoading(false);
          });
      },
      search ? 220 : 0,
    );
    return () => {
      clearTimeout(timer);
      c.abort();
    };
  }, [search, cursor, revision, pending]);
  useEffect(() => {
    window.addEventListener("focus", reload);
    return () => window.removeEventListener("focus", reload);
  }, []);
  function tab(next: boolean) {
    setQuery("");
    setPages([]);
    setPending(next);
    setNotice("");
  }
  async function cancelInvite() {
    if (!revoke) return;
    setProblem("");
    setBusy(true);
    try {
      await plexRequest(
        { action: "revoke", id: revoke.id },
        AbortSignal.timeout(15000),
      );
      setRevoke(undefined);
      reload();
      setNotice("Invitation removed.");
    } catch {
      setProblem("Could not revoke this invitation. Try again.");
    } finally {
      setBusy(false);
    }
  }
  const invitations =
    roster?.pending.filter((i) =>
      i.label.toLowerCase().includes(query.trim().toLowerCase()),
    ) ?? [];
  const empty = pending ? !invitations.length : !roster?.members.length;
  return (
    <main className="library members">
      <div className="members-heading">
        <h1>Members</h1>
        <div>
          <Button variant="secondary" onClick={onDefaults}>
            <SlidersHorizontal />
            Request defaults
          </Button>
          <Button disabled={!roster} onClick={() => setInvite(true)}>
            <UserPlus />
            Invite member
          </Button>
        </div>
      </div>
      <div className="members-tools">
        <div className="member-tabs">
          <button aria-pressed={!pending} onClick={() => tab(false)}>
            Members <span>{roster?.total ?? "–"}</span>
          </button>
          <button
            aria-pressed={pending}
            aria-label="Pending invitations"
            onClick={() => tab(true)}
          >
            Invitations <span>{roster?.pending.length ?? "–"}</span>
          </button>
        </div>
        <div className="member-search">
          <Search size={16} />
          <Input
            ref={input}
            type="search"
            aria-label={pending ? "Search invitations" : "Search members"}
            placeholder={
              pending ? "Search invitations" : "Find by name or email"
            }
            maxLength={160}
            value={query}
            onChange={(e) => {
              setPages([]);
              setQuery(e.target.value);
              setNotice("");
            }}
          />
        </div>
      </div>
      {notice && (
        <p role="status" className="member-feedback">
          {notice}
        </p>
      )}
      {error ? (
        <div role="alert">
          {error}{" "}
          <Button variant="secondary" onClick={reload}>
            Try again
          </Button>
        </div>
      ) : !roster || loading ? (
        <Rows label="Loading members" count={3} />
      ) : empty ? (
        <div className="members-empty">
          {pending ? <MailOpen /> : <Users />}
          <h2>
            {query.trim()
              ? "No matches"
              : pending
                ? "No pending invitations"
                : "No members on this page"}
          </h2>
          {query.trim() ? (
            <Button
              variant="secondary"
              onClick={() => {
                setQuery("");
                input.current?.focus();
              }}
            >
              Clear search
            </Button>
          ) : pending ? (
            <p>
              Unclaimed Plex invitations and private links appear here for seven
              days.
            </p>
          ) : (
            <Button onClick={() => setPages([])}>First page</Button>
          )}
        </div>
      ) : pending ? (
        <div className="member-list">
          {invitations.map((i) => (
            <div className="pending-row" key={i.id}>
              <span className="member-avatar">
                {i.kind === "plex" ? <Users /> : <Link2 />}
              </span>
              <div>
                <strong>{i.label}</strong>
                <small>
                  {i.kind === "plex" ? "Plex account" : "Private link"} ·
                  Expires {date(i.expires)}
                </small>
              </div>
              <Button
                variant="secondary"
                aria-label={"Revoke " + i.label}
                onClick={() => {
                  setProblem("");
                  setRevoke(i);
                }}
              >
                Revoke
              </Button>
            </div>
          ))}
        </div>
      ) : (
        <>
          <div className="member-list">
            <div className="member-row member-columns" aria-hidden>
              <span>Account</span>
              <span>Role</span>
              <span>Requests</span>
              <span>Sign-in</span>
              <span>Joined</span>
            </div>
            {roster.members.map((p) => {
              const a = roster.access.find((v) => v.subject === p.id);
              return (
                <button
                  className="member-row"
                  aria-label={"Manage " + p.name}
                  key={p.id}
                  onClick={() =>
                    select({ person: p, policy: roster.policy, access: a })
                  }
                >
                  <Identity person={p} self={p.id === subject} />
                  <span className="member-role">
                    {role(p, a) !== "Member" && <ShieldCheck size={14} />}
                    {p.suspended ? "Suspended" : role(p, a)}
                  </span>
                  <span>{approval(roster.policy, p, a)}</span>
                  <span>{signIn(p)}</span>
                  <span>{date(p.joined)}</span>
                  <ChevronRight size={16} />
                </button>
              );
            })}
          </div>
          {(cursor || roster.next) && (
            <nav aria-label="Members pages" className="member-pages">
              <Button
                variant="secondary"
                disabled={!cursor}
                onClick={() => setPages((p) => p.slice(0, -1))}
              >
                <ChevronLeft />
                Previous
              </Button>
              <span>Page {pages.length + 1}</span>
              <Button
                variant="secondary"
                disabled={!roster.next}
                onClick={() => setPages([...pages, roster.next!])}
              >
                Next
                <ChevronRight />
              </Button>
            </nav>
          )}
        </>
      )}
      {invite && roster && (
        <Panel title="Invite member" close={() => setInvite(false)}>
          <div className="member-body">
            <Household
              address={roster.address}
              onIssued={() => {
                tab(true);
                reload();
              }}
            />
          </div>
          <footer>
            <Button variant="secondary" onClick={() => setInvite(false)}>
              Done
            </Button>
          </footer>
        </Panel>
      )}
      {selected && (
        <Manage
          {...selected}
          canSuspend={!!roster?.can_suspend}
          self={selected.person.id === subject}
          close={() => {
            select(undefined);
            reload();
          }}
          saved={(policy) => {
            setRoster((current) => current && { ...current, policy });
            select(undefined);
            reload();
            setNotice(
              "Request settings saved for " + selected.person.name + ".",
            );
          }}
        />
      )}
      {revoke && (
        <Panel
          title="Revoke invitation?"
          close={() => setRevoke(undefined)}
          busy={busy}
        >
          <div className="member-body">
            <p>
              The invitation for <b>{revoke.label}</b> will stop working
              immediately. Anyone who already joined keeps their account.
            </p>
            {problem && (
              <p className="error" role="alert">
                {problem}
              </p>
            )}
          </div>
          <footer>
            <Button
              variant="secondary"
              disabled={busy}
              onClick={() => setRevoke(undefined)}
            >
              Cancel
            </Button>
            <Button
              variant="destructive"
              disabled={busy}
              onClick={cancelInvite}
            >
              Revoke invitation
            </Button>
          </footer>
        </Panel>
      )}
    </main>
  );
}
