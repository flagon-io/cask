"use client";
import { CircleAlert, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useEffect, useRef, useState } from "react";
import { authClient } from "@/lib/auth-client";

type Option = { id: string; name: string; url: string; local: boolean };
type ServerSignIn =
  | { status: "available"; name: string; email: string }
  | { status: "linked" | "unavailable" };
type Props = {
  purpose: "login" | "link" | "servers" | "people";
  invitation?: string;
  onPeople?: (people: { choice: string; name: string }[], review?: {id:string;name:string;sharing:string;suspended:boolean}[]) => void;
  setup?: boolean;
  onManual?: () => void;
  onLinkNeeded?: (needed: boolean) => void;
  onDone?: () => void;
  disabled?: boolean;
};

class LinkNeeded extends Error {}

export async function plexRequest(
  body: object,
  signal: AbortSignal,
  code?: string,
  invitation?: string,
) {
  const response = await fetch("/api/auth/plex", {
    method: "POST",
    cache: "no-store",
    headers: {
      "Content-Type": "application/json",
      ...(invitation ? { "x-cask-invitation": invitation } : {}),
      ...(code ? { "x-cask-setup-token": code } : {}),
    },
    body: JSON.stringify(body),
    signal: AbortSignal.any([signal, AbortSignal.timeout(40000)]),
  });
  const value = await response.json();
  if (!response.ok && value.code === "PLEX_LINK_REQUIRED")
    throw new LinkNeeded(value.message);
  if (!response.ok)
    throw new Error(value.message ?? "Plex authorization failed.");
  return value;
}

export function PlexButton({
  purpose,
  setup,
  onDone,
  onManual,
  onLinkNeeded,
  disabled,
  invitation,
  onPeople,
}: Props) {
  const [waiting, setWaiting] = useState(false);
  const [error, setError] = useState("");
  const [success, setSuccess] = useState("");
  const [link, setLink] = useState("");
  const [lan, setLan] = useState<Option>();
  const [signIn, setSignIn] = useState<ServerSignIn>();
  const [enable, setEnable] = useState(false);
  const [servers, setServers] = useState<Option[]>([]);
  const trigger = useRef<HTMLButtonElement>(null);
  const popup = useRef<Window | null>(null);
  const attempt = useRef<AbortController | null>(null);
  function stop() {
    attempt.current?.abort();
    attempt.current = null;
    popup.current?.close();
    popup.current = null;
  }
  useEffect(() => {
    // One browser-bound PIN can be active at a time, even when the
    // connection picker and personal sign-in action are both visible.
    function supersede() {
      if (attempt.current) finish();
    }
    window.addEventListener("cask:plex-start", supersede);
    return () => {
      window.removeEventListener("cask:plex-start", supersede);
      stop();
    };
  }, []);
  function finish() {
    stop();
    setLink("");
    setServers([]);
    setSignIn(undefined);
    setEnable(false);
    setLan(undefined);
    setWaiting(false);
  }
  function cancel() {
    finish();
    void plexRequest({ action: "cancel" }, AbortSignal.timeout(3000)).catch(
      () => {},
    );
  }
  async function start(button: HTMLButtonElement) {
    onLinkNeeded?.(false);
    const email = button.form?.elements.namedItem("email");
    const field = button.form?.elements.namedItem("setupCode");
    const code = field instanceof HTMLInputElement ? field.value.trim() : "";
    if (setup && !code) {
      setError("Enter the Cask setup code first.");
      if (field instanceof HTMLInputElement) field.focus();
      return;
    }
    window.dispatchEvent(new Event("cask:plex-start"));
    const controller = new AbortController();
    attempt.current = controller;
    const { signal } = controller;
    setError("");
    setSuccess("");
    setWaiting(true);
    try {
      const win = window.open(
        "about:blank",
        "_blank",
        "popup,width=760,height=710",
      );
      popup.current = win;
      if (win) win.opener = null;
      const { auth_url } = await plexRequest(
        { action: "start", purpose },
        signal,
        code,
        invitation,
      );
      if (signal.aborted) return;
      if (!auth_url?.startsWith("https://app.plex.tv/auth#?"))
        throw new Error("Plex sign-in is unavailable.");
      setLink(auth_url);
      if (win) win.location.replace(auth_url);
      const deadline = Date.now() + 300000;
      while (Date.now() < deadline) {
        await new Promise((resolve) => setTimeout(resolve, 2000));
        if (signal.aborted) return;
        const result = await plexRequest(
          { action: "poll" },
          signal,
          code,
          invitation,
        );
        if (signal.aborted) return;
        if (result.pending) continue;
        popup.current?.close();
        popup.current = null;
        setLink("");
        if (result.people) {
          finish();
          onPeople?.(result.people,result.review);
          return;
        }
        if (result.servers) {
          setSignIn(result.sign_in);
          setServers(result.servers);
          return;
        }
        if (result.signed_in) {
          onDone?.();
          await authClient.getSession();
          await authClient.$store.notify("$sessionSignal");
        } else if (result.linked) {
          window.dispatchEvent(new Event("cask:plex-linked"));
          onDone?.();
          setSuccess(
            "Plex linked. You can sign in with Plex on this Cask server.",
          );
        } else throw new Error("Plex did not confirm this authorization.");
        finish();
        return;
      }
      throw new Error("Plex sign-in expired. Please try again.");
    } catch (e) {
      if (signal.aborted) return;
      finish();
      if (e instanceof LinkNeeded) {
        onLinkNeeded?.(true);
        if (email instanceof HTMLInputElement) email.focus();
      }
      setError(e instanceof Error ? e.message : "Unable to connect to Plex.");
    }
  }
  async function connect(choice: string, confirmLan = false) {
    const signal = attempt.current?.signal;
    if (!signal) return;
    const previous = servers;
    setLan(undefined);
    setServers([]);
    setError("");
    try {
      const result = await plexRequest(
        {
          action: "connect",
          choice,
          confirmLan,
          linkSignIn: enable || undefined,
        },
        signal,
      );
      if (result.retry && !signal.aborted) {
        setError(result.retry);
        setServers(previous);
        return;
      }
      if (signal.aborted) return;
      finish();
      if (result.linked) window.dispatchEvent(new Event("cask:plex-linked"));
      setSuccess(
        result.linked
          ? "Server connected. You can now sign in with Plex."
          : result.linked === false
            ? "Server connected. Sign-in could not be enabled. Use Link Plex account below to try again."
            : "Plex server connected.",
      );
      onDone?.();
    } catch (e) {
      if (!signal.aborted) {
        finish();
        setError(e instanceof Error ? e.message : "Unable to connect.");
      }
    }
  }
  const text = {
    login: "Sign in with Plex",
    link: "Link Plex account",
    servers: "Connect Plex",
    people: "Choose from Plex",
  }[purpose];
  return (
    <div className="plex-flow">
      {(!waiting || purpose === "servers") && (
        <Button
          className="plex-button"
          ref={trigger}
          aria-label={text}
          disabled={disabled || waiting}
          type="button"
          onClick={(e) => void start(e.currentTarget)}
        >
          <span aria-hidden />
          {purpose === "servers" ? "Plex" : text}
        </Button>
      )}
      {waiting && (
        <div className="plex-pending" role="status">
          {lan ? (
            <>
              <strong>Connect to {lan.name} over HTTP?</strong>
              <small>{lan.url}</small>
              {enable && signIn?.status === "available" && (
                <small>
                  This also enables {signIn.name} to sign in to Cask as{" "}
                  {signIn.email}.
                </small>
              )}
              <p>
                This sends your Plex credential and library data unencrypted.
                Only continue on a trusted home network.
              </p>
              <Button type="button" onClick={() => void connect(lan.id, true)}>
                Use local HTTP
              </Button>
              <Button
                type="button"
                variant="secondary"
                onClick={() => setLan(undefined)}
              >
                Back to addresses
              </Button>
            </>
          ) : servers.length ? (
            <>
              <strong>Choose your Plex server</strong>
              {signIn?.status === "available" ? (
                <label className="plex-consent">
                  <input
                    type="checkbox"
                    checked={enable}
                    onChange={(e) => setEnable(e.target.checked)}
                  />
                  <span>
                    <strong>Also enable Plex sign-in</strong>
                    <small>
                      Use {signIn.name} to sign in to Cask as {signIn.email}.
                      Leave unchecked to connect the library only.
                    </small>
                  </span>
                </label>
              ) : (
                <small>
                  {signIn?.status === "linked"
                    ? "You already use this Plex account to sign in."
                    : "This connects the library only. Manage Plex sign-in from your avatar."}
                </small>
              )}
              {servers.map((server) => (
                <Button
                  type="button"
                  key={server.id}
                  onClick={() =>
                    server.url.startsWith("http:")
                      ? setLan(server)
                      : void connect(server.id)
                  }
                  className="secondary"
                >
                  <span>
                    {server.name} · {server.local ? "Local" : "Remote"} ·{" "}
                    {server.url.startsWith("https:") ? "Secure" : "HTTP"}
                  </span>
                  <small>{server.url}</small>
                </Button>
              ))}
            </>
          ) : link ? (
            <>
              <strong>
                {purpose === "servers"
                  ? "Approve library access on Plex"
                  : purpose === "link"
                    ? "Approve Plex sign-in for this Cask account"
                    : "Approve access on Plex"}
              </strong>
              <a href={link} target="_blank" rel="noopener noreferrer">
                Open Plex sign-in ↗
              </a>
            </>
          ) : (
            <span>Connecting to Plex…</span>
          )}
          <Button variant="secondary" type="button" onClick={cancel}>
            Cancel
          </Button>
        </div>
      )}
      {error && onManual ? (
        <div className="connection-failure">
          <CircleAlert size={17} aria-hidden />
          <div>
            <div role="alert">
              <strong>Couldn’t connect to Plex</strong>
              <p>{error}</p>
            </div>
            {!waiting && (
              <Button
                variant="link"
                type="button"
                onClick={() => {
                  setError("");
                  trigger.current?.focus();
                  onManual();
                }}
              >
                Enter server details manually
              </Button>
            )}
          </div>
          <Button
            className="icon-button"
            type="button"
            aria-label="Dismiss Plex error"
            onClick={() => {
              setError("");
              trigger.current?.focus();
            }}
          >
            <X size={16} />
          </Button>
        </div>
      ) : (
        error && (
          <p role="alert" className="error">
            {error}
          </p>
        )
      )}
      {success && <p role="status">{success}</p>}
    </div>
  );
}
