"use client";

import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Panel } from "@/components/ui/panel";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { uuidV7 } from "@/lib/uuid";
import { milestone } from "./fulfillment-history";

type Schema = components["schemas"];
type Write = Schema["ConversationWrite"];
type Category = NonNullable<Write["category"]>;
const labels = { playback: "Playback", audio: "Audio", subtitles: "Subtitles", file: "Wrong file", other: "Other" };
const actions = { submitted: "Submitted", approved: "Approved", declined: "Declined", cancelled: "Cancelled" };
const roles = { admin: "Administrator", requester: "Requester", automatic: "Automatic approval" };
const path = "/api/v1/requests/{id}/conversation";

export function RequestConversation({ item, close, onTitle }: { item: Schema["Request"]; close: () => void; onTitle?:()=>void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [thread, setThread] = useState<Schema["RequestConversation"]>();
  const [text, edit] = useState("");
  const [mode, choose] = useState<"comment" | "resolve" | Category>("comment");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [attempt, refresh] = useState(0);
  const pending = useRef<Write | undefined>(undefined);
  const id = item.id;
  useEffect(() => { dialog.current?.showModal(); }, []);
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    setError("");
    setBusy(true);
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        const { data, error } = await api.GET(path, { params: { path: { id } }, signal, cache: "no-store" });
        if (signal.aborted) return;
        if (!data) { setError(error?.detail ?? "Could not load discussion."); return; }
        if (data.items.some(v => v.id === pending.current?.id && v.mine)) edit("");
        pending.current = undefined;
        choose("comment");
        setThread(data);
      } catch {
        if (!signal.aborted) setError("Could not load discussion.");
      } finally { if (!signal.aborted) setBusy(false); }
    })();
    return () => controller.abort();
  }, [attempt, id]);

  async function send() {
    if (!thread || busy || (!text.trim() && mode !== "resolve")) return;
    const body: Write = pending.current ?? {
      id: uuidV7(), revision: thread.revision, text: text.trim(),
      ...(mode === "comment" || mode === "resolve" ? { action: mode } : { action: "report", category: mode }),
    };
    pending.current = body;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = await api.PUT(path, { params: { path: { id } }, body });
      if (!data) { setError(error?.detail ?? "Could not save this entry."); return; }
      setThread(data);
      pending.current = undefined;
      edit("");
      choose("comment");
    } catch {
      setError("Connection interrupted. Retry or refresh to check the discussion.");
    } finally { setBusy(false); }
  }
  return <Panel ref={dialog} className="title-dialog conversation" aria-label="Request discussion"
    onCancel={event => { event.preventDefault(); if (!busy) close(); }}>
    <div className="dialog-top"><h2>Request discussion</h2><Button variant="secondary" onClick={close} disabled={busy}>Done</Button></div>
    <div className="panel-body">
      <h3>{item.media.title}{item.season !== undefined && (item.season === 0 ? " · Specials" : " · Season " + item.season)}</h3>
      {onTitle&&<Button variant="secondary" disabled={busy} onClick={onTitle}>View title details</Button>}
      <small>Visible only to the requester and administrators.</small>
      {thread && <>
        {thread.open_issue && <p className="notice">Open issue · {labels[thread.open_issue]}</p>}
        <details>
          <summary>Request history</summary>
          <ol>{thread.activity.map(event => <li key={event.action}>
            {actions[event.action]}{event.role && " · " + roles[event.role]}
            <small><time dateTime={event.at}>{new Date(event.at).toLocaleString()}</time></small>
          </li>)}</ol>
          {!!thread.fulfillment?.length && <>
            <h4>Fulfillment</h4>
            <ol aria-label="Fulfillment history">{thread.fulfillment.map(event => <li key={event.id}>
              {milestone[event.status]}
              <small><time dateTime={event.at}>{new Date(event.at).toLocaleString()}</time></small>
            </li>)}</ol>
          </>}
        </details>
        <ol aria-label="Messages" aria-live="polite">
          {thread.items.slice().reverse().map(entry => <li key={entry.id}>
            <small>{entry.mine ? "You" : entry.admin ? "Administrator" : "Requester"} · <time dateTime={entry.created_at}>{new Date(entry.created_at).toLocaleString()}</time></small>
            {entry.category && <strong>Reported · {labels[entry.category]}</strong>}
            {entry.action === "resolve" && <strong>Issue resolved</strong>}
            {entry.text && <p>{entry.text}</p>}
          </li>)}
        </ol>
        {!thread.items.length && <p className="muted">Add a comment or report an issue with this title.</p>}
      </>}
    </div>
    <div className="panel-foot">
      {error && <p role="alert">{error}</p>}
      {thread && <>
        <SelectField aria-label="Discussion action" value={mode} disabled={busy}
          onValueChange={v => { pending.current = undefined; choose(v as typeof mode); }}>
          <SelectItem value="comment">Comment</SelectItem>
          {thread.open_issue ? <SelectItem value="resolve">Resolve issue</SelectItem> :
            Object.entries(labels).map(([value, label]) => <SelectItem value={value} key={value}>Report · {label}</SelectItem>)}
        </SelectField>
        <textarea aria-label="Message" rows={2} maxLength={1000} disabled={busy} value={text}
          placeholder={mode === "resolve" ? "Resolution notes (optional)" : "Write a message"}
          onChange={e => { pending.current = undefined; edit(e.target.value); }} />
      </>}
      <div className="actions">
        <Button variant="secondary" disabled={busy} onClick={() => refresh(n => n + 1)}>Refresh discussion</Button>
        {thread && <Button disabled={busy || (!text.trim() && mode !== "resolve")} onClick={() => void send()}>
          {mode === "comment" ? "Add comment" : mode === "resolve" ? "Resolve issue" : "Report issue"}
        </Button>}
      </div>
    </div>
  </Panel>;
}
