"use client";
import { useEffect, useState } from "react";
import { authClient } from "@/lib/auth-client";

export default function Home() {
  const { data: session, isPending } = authClient.useSession();
  const [apiStatus, setApiStatus] = useState("Checking");
  const [signUp, setSignUp] = useState(false);
  const [message, setMessage] = useState("");
  const [pending, setPending] = useState(false);

  useEffect(() => {
    fetch("/healthz", { cache: "no-store" })
      .then((response) => setApiStatus(response.ok ? "Connected" : "Unavailable"))
      .catch(() => setApiStatus("Unavailable"));
  }, []);

  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setPending(true);
    setMessage("");
    const data = new FormData(event.currentTarget);
    try {
      const email = String(data.get("email"));
      const password = String(data.get("password"));
      const result = signUp
        ? await authClient.signUp.email({ email, password, name: String(data.get("name")) })
        : await authClient.signIn.email({ email, password });
      if (result.error) setMessage(result.error.message ?? "Authentication failed.");
    } catch {
      setMessage("Authentication is unavailable.");
    } finally { setPending(false); }
  }

  return (
    <main>
      <header><strong className="brand">Cask</strong><span className="status">API · {apiStatus}</span></header>
      <section className="hero">
        <p className="eyebrow">Media management</p>
        <h1>Your media, on your terms.</h1>
        <p className="muted">The Cask application foundation is running. Catalog and acquisition features are not yet implemented.</p>
        <div className="panel">
          {isPending ? <p>Loading session…</p> : session ? (
            <><h2>Signed in</h2><p>{session.user.email}</p>
            <button onClick={() => authClient.signOut()}>Sign out</button></>
          ) : (
            <form onSubmit={submit}>
              <h2>{signUp ? "Create an account" : "Sign in"}</h2>
              {signUp && <label>Name<input name="name" autoComplete="name" required /></label>}
              <label>Email<input name="email" type="email" autoComplete="email" required /></label>
              <label>Password<input name="password" type="password" autoComplete={signUp ? "new-password" : "current-password"} required minLength={8} /></label>
              {message && <p role="alert">{message}</p>}
              <button disabled={pending}>{pending ? "Please wait…" : signUp ? "Create account" : "Sign in"}</button>
              <button type="button" className="secondary" onClick={() => { setSignUp(!signUp); setMessage(""); }}>{signUp ? "Back to sign in" : "Create account"}</button>
            </form>
          )}
        </div>
      </section>
    </main>
  );
}
