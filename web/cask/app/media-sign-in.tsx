"use client";

import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Input } from "@/components/ui/input";

export function MediaSignIn({ methods, servers }: {methods?:string[]; servers?:string[]}) {
  const [options, setOptions] = useState(servers ?? []);
  const [active, choose] = useState("");
  const [busy,setBusy] = useState(false);
  const [linked,setLinked] = useState<string[]>([]);
  const [error,setError] = useState("");
  useEffect(() => {
    if (servers) return;
    const ctrl = new AbortController();
    fetch("/api/auth/cask/setup", {signal:ctrl.signal,cache:"no-store"})
      .then(r => r.json()).then(data => setOptions(data.signInServers ?? []))
      .catch(() => {});
    return () => ctrl.abort();
  },[servers]);

  return <>{options.map(provider => {
    const name = provider === "jellyfin" ? "Jellyfin" : "Emby";
    if (methods?.includes(provider) || linked.includes(provider))
      return <p key={provider}>{name} sign-in enabled</p>;
    const label = (methods ? "Link " : "Sign in with ") + name;
    return <div key={provider}>
      <Button type="button" className="full" variant="secondary" disabled={busy}
        aria-expanded={active === provider}
        onClick={() => {choose(active === provider ? "" : provider);setError("");}}>{label}</Button>
      {active === provider && <form onSubmit={async e => {
        e.preventDefault();
        const data = new FormData(e.currentTarget);
        e.currentTarget.reset();
        setBusy(true);setError("");
        try {
          const response = await fetch("/api/auth/media-server", {
            method:"POST",headers:{"Content-Type":"application/json"},cache:"no-store",
            signal:AbortSignal.timeout(20000),
            body:JSON.stringify({action:methods ? "link":"login",provider,username:data.get("username"),password:data.get("password")}),
          });
          if (!response.ok) throw Error();
          const result = await response.json();
          if (!methods && result.signed_in) {window.location.reload();return;}
          if (!result.linked) throw Error();
          setLinked(prev => [...prev,provider]);
          choose("");
        } catch {
          setError("Could not verify your " + name + " account. Check your password and server access." +
            (methods ? "" : " Sign in another way first to link it in Account."));
        } finally {setBusy(false);}
      }}>
        <p className="muted">Cask sends these credentials to the configured {name} server for verification. {methods ? "Link only your own account." : "Requires a linked Cask account."}</p>
        <Label>{name} username<Input name="username" autoComplete="username" required maxLength={128}/></Label>
        <Label>{name} password<Input name="password" type="password" autoComplete="current-password" required maxLength={256}/></Label>
        {error && <p role="alert">{error}</p>}
        <Button type="submit" disabled={busy}>{busy ? "Verifying..." : methods ? "Confirm link" : "Continue"}</Button>
      </form>}
    </div>;
  })}</>;
}
