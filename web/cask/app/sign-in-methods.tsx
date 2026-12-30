"use client";
import { useState, useEffect, type FormEvent } from "react";
import { authClient } from "@/lib/auth-client";
import { MIN_PASSWORD_LENGTH } from "@/lib/password-policy";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Input } from "@/components/ui/input";
import { Check, KeyRound } from "lucide-react";
import { MediaSignIn } from "./media-sign-in";
import { PlexButton } from "./plex-button";
import { Lines } from "./skeletons";

function PlexAccess({ linked }: { linked: boolean }) {
  return (
    <section aria-label="Plex sign-in" className="plex-access">
      <div>
        <h3>Plex sign-in {linked && <Check size={16} aria-hidden />}</h3>
        <p>
          {linked
            ? "Enabled for your Cask account. Choose Sign in with Plex next time."
            : "Your library is connected. Link your personal Plex account to sign in to Cask."}
        </p>
      </div>
      {!linked && <PlexButton purpose="link" />}
    </section>
  );
}

export function SignInMethods({ plexOnly = false }: { plexOnly?: boolean }) {
  const [methods, setMethods] = useState<string[]>();
  const [editing, toggle] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  useEffect(() => {
    let live = true;
    const linked = () => {
      live = false;
      setError("");
      setMethods((previous) => [...(previous ?? []), "plex"]);
    };
    window.addEventListener("cask:plex-linked", linked);
    authClient
      .listAccounts()
      .then(({ data }) => {
        if (!live) return;
        if (!data) throw Error();
        setMethods(data.map((a) => a.providerId));
      })
      .catch(() => {
        if (live)
          setError(
            plexOnly
              ? "Could not check Plex sign-in. Open your avatar to try again."
              : "Could not load sign-in methods. Reopen your account to retry.",
          );
      });
    return () => {
      live = false;
      window.removeEventListener("cask:plex-linked", linked);
    };
  }, [plexOnly]);
  async function save(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const data = new FormData(e.currentTarget);
    if (data.get("newPassword") !== data.get("repeat")) {
      setError("The passwords don’t match.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const res = await fetch("/api/auth/cask/password", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ newPassword: data.get("newPassword") }),
        signal: AbortSignal.timeout(12000),
      });
      const { message } = await res.json();
      if (!res.ok) {
        setError(message);
        return;
      }
      toggle(false);
      setMethods((m) => [...(m ?? []), "credential"]);
      setNotice(message);
    } catch {
      setError("Unable to save your password. Try again.");
    } finally {
      setBusy(false);
    }
  }
  if (plexOnly) {
    if (error)
      return (
        <p className="muted" role="alert">
          {error}
        </p>
      );
    return methods ? (
      <PlexAccess linked={methods.includes("plex")} />
    ) : (
      <Lines label="Checking Plex sign-in" />
    );
  }
  return (
    <section className="signin-methods">
      <h3>Sign-in methods</h3>
      {!methods && !error && <Lines label="Loading sign-in methods" />}
      {methods && (
        <>
          {methods.includes("plex") ? (
            <div className="method-row">
              <Check size={16} />
              Plex sign-in enabled
            </div>
          ) : (
            <>
              <p className="muted">
                Already connected a Plex server? Link your personal Plex account
                here to use it for sign-in.
              </p>
              <PlexButton purpose="link" />
            </>
          )}
          <MediaSignIn methods={methods}/>
          {methods.includes("credential") ? (
            <div className="method-row">
              <Check size={16} />
              Email and password
            </div>
          ) : !editing ? (
            <Button
              type="button"
              variant="secondary"
              onClick={() => toggle(true)}
            >
              <KeyRound size={15} />
              Add a password
            </Button>
          ) : (
            <form onSubmit={save}>
              <Label>
                New password
                <Input
                  type="password"
                  name="newPassword"
                  autoComplete="new-password"
                  minLength={MIN_PASSWORD_LENGTH}
                  maxLength={128}
                  required
                />
              </Label>
              <Label>
                Confirm password
                <Input
                  type="password"
                  name="repeat"
                  autoComplete="new-password"
                  required
                />
              </Label>
              <div className="actions">
                <Button disabled={busy}>Save password</Button>
                <Button
                  variant="secondary"
                  type="button"
                  disabled={busy}
                  onClick={() => {
                    toggle(false);
                    setError("");
                  }}
                >
                  Cancel
                </Button>
              </div>
            </form>
          )}
        </>
      )}
      {notice && <small role="status">{notice}</small>}
      {error && (
        <small className="error" role="alert">
          {error}
        </small>
      )}
    </section>
  );
}
