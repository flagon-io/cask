"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { uuidV7 } from "@/lib/uuid";

type Overview = components["schemas"]["BrowserOverview"];
const events = [
  ["request.submitted", "Submitted"],
  ["request.approved", "Approved"],
  ["request.declined", "Declined"],
  ["request.cancelled", "Cancelled"],
  ["request.imported", "Movie imported"],
  ["request.failed", "Failure or stall"],
];
const key = "cask-browser-alert-id";

export function BrowserAlerts() {
  const [settings, setSettings] = useState<Overview>();
  const [selected, setSelected] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [problem, setProblem] = useState("");
  const [device, setDevice] = useState("");
  const [supported, setSupported] = useState(false);
  async function run(action: "load" | "save" | "register" | "remove", id = "") {
    if (busy) return;
    setBusy(true);
    setProblem("");
    setMessage("");
    try {
      const supported =
        window.isSecureContext &&
        "serviceWorker" in navigator &&
        "PushManager" in window &&
        "Notification" in window;
      setSupported(supported);
      if (
        action === "register" &&
        (await Notification.requestPermission()) !== "granted"
      )
        throw Error("Allow notifications in your browser settings first.");
      const api = await authenticatedApiClient();
      if (action === "save" && settings) {
        const { data, error } = await api.PUT("/api/v1/browser-alerts", {
          body: { events: selected, revision: settings.revision },
        });
        if (!data) throw Error(error?.detail ?? "Could not save preferences.");
        setMessage("Alert preferences saved.");
      }
      if (action === "register" && settings) {
        await navigator.serviceWorker.register("/alerts-sw.js");
        const worker = await navigator.serviceWorker.ready;
        const sub = await worker.pushManager.subscribe({
          userVisibleOnly: true,
          applicationServerKey: settings.public_key,
        });
        const keys = sub.toJSON().keys;
        if (!keys) throw Error("Missing browser subscription keys.");
        const browserID = localStorage.getItem(key) || uuidV7();
        localStorage.setItem(key, browserID);
        const { data, error } = await api.PUT("/api/v1/browser-alerts/{id}", {
          params: { path: { id: browserID } },
          body: {
            endpoint: sub.endpoint,
            auth: keys.auth,
            p256dh: keys.p256dh,
          },
        });
        if (!data)
          throw Error(error?.detail ?? "Unable to subscribe this browser.");
        setMessage("Browser connected.");
      }
      if (action === "remove") {
        const { data, error } = await api.DELETE(
          "/api/v1/browser-alerts/{id}",
          { params: { path: { id } } },
        );
        if (!data) throw Error(error?.detail ?? "Could not remove browser.");
        if (id === device) {
          localStorage.removeItem(key);
          if (supported) {
            const worker =
              await navigator.serviceWorker.getRegistration("/alerts-sw.js");
            const sub = await worker?.pushManager.getSubscription();
            await sub?.unsubscribe();
          }
        }
        setMessage("Browser removed.");
      }
      const { data } = await api.GET("/api/v1/browser-alerts", {
        cache: "no-store",
      });
      if (!data) throw Error("Cannot load preferences.");
      setDevice(localStorage.getItem(key) ?? "");
      setSettings(data);
      setSelected(data.events);
    } catch (e) {
      setProblem(
        e instanceof Error && !(e instanceof DOMException)
          ? e.message
          : "Browser alerts are unavailable. Check notification permissions and your connection.",
      );
    } finally {
      setBusy(false);
    }
  }
  const dirty =
    settings &&
    (settings.events.length !== selected.length ||
      settings.events.some((event) => !selected.includes(event)));
  return (
    <details
      className="surface stage-wanted"
      onToggle={(e) => {
        if (e.currentTarget.open) void run("load");
      }}
    >
      <summary>My request alerts</summary>
      <p>
        Get browser notifications for your own requests. The lock screen shows
        the event type only. Remove this browser before sharing the device.
      </p>
      {settings && (
        <>
          <fieldset disabled={busy}>
            <legend>Notify me about</legend>
            {events.map(([event, label]) => (
              <label key={event} className="monitor-check">
                <input
                  type="checkbox"
                  checked={selected.includes(event)}
                  onChange={(e) =>
                    setSelected(
                      e.target.checked
                        ? [...selected, event]
                        : selected.filter((x) => x !== event),
                    )
                  }
                />
                {label}
              </label>
            ))}
            <Button disabled={!dirty} onClick={() => void run("save")}>
              Save alerts
            </Button>
            {!supported ? (
              <p>Push requires HTTPS or localhost and a supported browser.</p>
            ) : (
              !settings.devices.includes(device) && (
                <Button
                  variant="secondary"
                  disabled={dirty || !settings.events.length}
                  onClick={() => void run("register")}
                >
                  Enable on this browser
                </Button>
              )
            )}
            {settings.devices.length === 0 && (
              <p>
                Save your preferences and enable a browser to receive alerts.
              </p>
            )}
            {settings.devices.map((id) => (
              <div className="match-row" key={id}>
                {device === id
                  ? "This browser"
                  : "Browser ending " + id.slice(-6)}
                <Button
                  variant="secondary"
                  onClick={() => void run("remove", id)}
                >
                  Remove browser
                </Button>
              </div>
            ))}
            {settings.pending > 0 && <p>{settings.pending} queued</p>}
            {settings.last_failure && (
              <p>
                Last failed delivery{" "}
                {new Date(settings.last_failure).toLocaleString()}
              </p>
            )}
          </fieldset>
        </>
      )}
      {message && <p role="status">{message}</p>}
      {problem && (
        <p role="alert" className="notice error">
          {problem}
        </p>
      )}
    </details>
  );
}
