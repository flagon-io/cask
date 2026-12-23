"use client";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Progress } from "@/components/ui/progress";
import type { components } from "@/lib/generated/api";

type Quota = components["schemas"]["RequestQuota"];
type Usage = components["schemas"]["QuotaUsage"];

export function validLimit(value?: Quota) {
  return (
    !value ||
    (Object.values(value).every(Number.isInteger) &&
      value.days >= 1 &&
      value.days <= 365 &&
      value.movies >= 0 &&
      value.movies <= 5000 &&
      value.series >= 0 &&
      value.series <= 5000)
  );
}

export function LimitFields({
  value,
  change,
  account,
}: {
  value?: Quota;
  change: (q?: Quota) => void;
  account?: string;
}) {
  return (
    <div className="quota-fields">
      <Label className="check-label">
        <input
          type="checkbox"
          checked={!!value}
          onChange={(e) =>
            change(
              e.target.checked ? { movies: 0, series: 0, days: 7 } : undefined,
            )
          }
        />
        {account ? "Customize request limits" : "Set limits per member"}
      </Label>
      {value && (
        <>
          <div className="quota-inputs">
            {(["movies", "series", "days"] as const).map((k) => (
              <Label key={k}>
                {k === "days"
                  ? "Rolling days"
                  : k === "series"
                    ? "Series"
                    : "Movies"}
                <Input
                  aria-label={(account ?? "Default") + " " + k}
                  type="number"
                  inputMode="numeric"
                  min={k === "days" ? 1 : 0}
                  max={k === "days" ? 365 : 5000}
                  step={1}
                  value={Number.isNaN(value[k]) ? "" : value[k]}
                  onChange={(e) =>
                    change({ ...value, [k]: e.target.valueAsNumber })
                  }
                />
              </Label>
            ))}
          </div>
          {!validLimit(value) ? (
            <small role="alert" className="error">
              Use whole numbers, 0–5,000 titles and 1–365 days.
            </small>
          ) : (
            <small>
              Zero means unlimited. Each movie in a collection counts
              separately. Declined and cancelled requests free a slot.
            </small>
          )}
        </>
      )}
    </div>
  );
}

export function RequestUsage({ quotas }: { quotas: Usage[] }) {
  return (
    <section className="quota-usage" aria-label="Your request limits">
      {quotas.map((q) => (
        <div key={q.kind} className="surface">
          <strong>{q.kind === "movie" ? "Movies" : "Series"}</strong>
          <span>
            {q.used} of {q.limit}
          </span>
          <Progress
            value={Math.min(100, (100 * q.used) / q.limit)}
            aria-label={q.kind + " request usage"}
          />
          <small>
            {q.next_slot
              ? "Next slot " +
                new Date(q.next_slot).toLocaleString(undefined, {
                  dateStyle: "medium",
                  timeStyle: "short",
                })
              : q.days === 1
                ? "Last 24 hours"
                : `Last ${q.days} days`}
          </small>
        </div>
      ))}
    </section>
  );
}
