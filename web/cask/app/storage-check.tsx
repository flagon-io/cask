"use client";

import { useState } from "react";
import { Check, CircleAlert, HardDrive, LoaderCircle } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Report = components["schemas"]["StorageCheck"];

export function StorageCheck({ shared }: { shared: boolean }) {
  const [report, setReport] = useState<Report>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function check() {
    setBusy(true);
    setError("");
    setReport(undefined);
    try {
      const c = await authenticatedApiClient();
      const { data } = await c.POST("/api/v1/storage/check", {
        cache: "no-store",
      });
      if (!data) throw Error();
      setReport(data);
    } catch {
      setError(
        "Could not check storage. Verify the service is running and retry.",
      );
    } finally {
      setBusy(false);
    }
  }
  const checks: [string, boolean, string][] = report?.configured
    ? [
        [
          "Downloads",
          report.downloads,
          "Check the download mount and read permissions.",
        ],
        [
          "Library",
          report.library && report.writable,
          "Check the media mount, space and write permissions.",
        ],
        ...(report.shared
          ? [
              [
                "Hardlinks",
                report.hardlink,
                "Use one writable data share for downloads and media.",
              ] as [string, boolean, string],
            ]
          : []),
        [
          "Atomic swaps",
          report.exchange,
          "Keep automatic upgrades off until the filesystem supports atomic swaps.",
        ],
        [
          "Cleanup",
          report.cleanup,
          "Look for leftover .cask-check- files in the configured folders.",
        ],
      ]
    : [];
  return (
    <Card className="editor storage-check">
      <div className="storage-heading">
        <HardDrive aria-hidden size={18} />
        <h2>Storage</h2>
        <Button variant="secondary" onClick={check} disabled={busy}>
          {busy && (
            <LoaderCircle aria-hidden size={14} className="animate-spin" />
          )}
          {busy ? "Checking…" : "Check storage"}
        </Button>
      </div>
      <p className="muted">
        {shared ? "Shared data · Hardlinks" : "Separate folders · Copies"}. Test
        temporary files in{" "}
        {shared ? "the download and library folders" : "the library"}. Media
        stays untouched.
      </p>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      <div role="status">
        {report && !report.configured && (
          <p>
            Set the completed download path or use the shared data template to
            enable imports.
          </p>
        )}
        {report?.free_bytes != null && (
          <p>
            {(report.free_bytes / 2 ** 30).toLocaleString(undefined, {
              maximumFractionDigits: 1,
            })}{" "}
            GiB free in the library
          </p>
        )}
        {checks.map(([name, ok, hint]) => (
          <div className="storage-result" key={name}>
            {ok ? (
              <Check size={16} aria-hidden />
            ) : (
              <CircleAlert size={16} aria-hidden />
            )}
            <div>
              <strong>{name}</strong> · {ok ? "Passed" : "Check needed"}
              {!ok && <small>{hint}</small>}
            </div>
          </div>
        ))}
      </div>
    </Card>
  );
}
