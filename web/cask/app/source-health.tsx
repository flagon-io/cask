import { useEffect, useState } from "react";
import type { components } from "@/lib/generated/api";

type Health = components["schemas"]["SourceHealth"];
type Check = components["schemas"]["SourceCheck"];

const labels = {
  search: "Release search",
  feed: "Recent feed",
  probe: "Connection test",
  download: "Release file",
} satisfies Record<Exclude<keyof Health,"retry_at">, string>;

const errors = {
  credentials: "Access denied. Check the indexer credentials.",
  rate_limit: "The indexer limited requests.",
  timeout: "Timed out. Check the endpoint and network.",
  unavailable: "Source unavailable or response invalid.",
};

function Timestamp({ label, value }: { label: string; value: string }) {
  const date = new Date(value);
  if (Number.isNaN(date.valueOf())) return null;
  return (
    <small>
      {label}{" "}
      <time dateTime={value}>
        {date.toLocaleString(undefined, {dateStyle: "medium", timeStyle: "short"})}
      </time>
    </small>
  );
}

function Observation({ label, check }: { label: string; check: Check }) {
  const count = check.consecutive_failures;
  return (
    <div>
      <dt>{label}</dt>
      <dd>
        {count > 0 ? (
          <>
            <strong>{count} consecutive {count === 1 ? "failure" : "failures"}</strong>
            <small>{errors[check.failure ?? "unavailable"]}</small>
          </>
        ) : check.last_failure ? "Recovered" : "Succeeded"}
        {check.last_success && <Timestamp label="Last success" value={check.last_success} />}
        {check.last_failure && <Timestamp label="Last failure" value={check.last_failure} />}
      </dd>
    </div>
  );
}

export function SourceHealth({ health }: { health?: Health }) {
  const retryAt = health?.retry_at;
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!retryAt) return;
    const delay = Date.parse(retryAt) - Date.now();
    if (delay <= 0 || !Number.isFinite(delay)) return;
    const timer = setTimeout(() => setNow(Date.now()), delay + 50);
    return () => clearTimeout(timer);
  }, [retryAt]);
  if (!health) return <p className="muted">No source checks yet.</p>;
  const paused = retryAt && Date.parse(retryAt) > now;
  const operations = Object.keys(labels) as (keyof typeof labels)[];
  const failed = operations.filter(key => health[key]?.consecutive_failures);
  return (
    <details className="source-health" data-failed={!!paused || failed.length > 0}>
      <summary>
        {paused
          ? <>Rate limited · resumes <time dateTime={retryAt}>{new Date(retryAt).toLocaleString()}</time></>
          : failed.length > 0
          ? failed.map(key => labels[key]).join(", ") + " failed"
          : "Source health"}
      </summary>
      <dl>
        {operations.map(key => {
          const check = health[key];
          return check && <Observation key={key} label={labels[key]} check={check} />;
        })}
      </dl>
    </details>
  );
}
