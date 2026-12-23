"use client";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { CalendarClock, ListChecks, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Panel } from "@/components/ui/panel";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Schema = components["schemas"];
type Checks = Schema["FileChecks"];
type Frequency = Schema["CheckSchedule"]["frequency"];
type Monitor = Schema["Monitor"];
type BatchAction = Schema["MonitorBatch"]["action"];

function Review({
  title,
  children,
  commit,
  error,
  busy,
  close,
  apply,
}: {
  title: string;
  children: ReactNode;
  commit: string;
  error: string;
  busy: boolean;
  close: () => void;
  apply: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    ref.current?.showModal();
  }, []);
  return (
    <Panel
      ref={ref}
      className="title-dialog monitor-dialog maintenance-dialog"
      aria-labelledby="maintenance-title"
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) close();
      }}
    >
      <div className="dialog-top">
        <h2 id="maintenance-title">{title}</h2>
        <Button
          variant="ghost"
          size="icon"
          aria-label="Close"
          disabled={busy}
          onClick={close}
        >
          <X size={18} />
        </Button>
      </div>
      <div className="panel-body">{children}</div>
      <div className="panel-foot">
        {error && (
          <p className="notice error" role="alert">
            {error}
          </p>
        )}
        <div className="actions">
          <Button variant="secondary" disabled={busy} onClick={close}>
            Cancel
          </Button>
          <Button disabled={busy} onClick={apply}>
            {busy ? "Saving…" : commit}
          </Button>
        </div>
      </div>
    </Panel>
  );
}

const days = [
  "Sunday",
  "Monday",
  "Tuesday",
  "Wednesday",
  "Thursday",
  "Friday",
  "Saturday",
];
const time = (stamp: string) =>
  new Date(stamp).toLocaleString(undefined, {
    dateStyle: "medium",
    timeStyle: "short",
  });
export function FileSchedule({
  checks,
  busy,
  refresh,
}: {
  checks?: Checks;
  busy: boolean;
  refresh: () => void;
}) {
  const [snapshot, setSnapshot] = useState<Checks>();
  return (
    <>
      <Button
        variant="secondary"
        aria-label="File check schedule"
        title="File check schedule"
        disabled={busy || !checks}
        onClick={() => setSnapshot(checks)}
      >
        <CalendarClock size={16} />
      </Button>
      {snapshot && (
        <ScheduleForm
          original={snapshot}
          close={() => setSnapshot(undefined)}
          refresh={refresh}
        />
      )}
    </>
  );
}
function ScheduleForm({
  original,
  close,
  refresh,
}: {
  original: Checks;
  close: () => void;
  refresh: () => void;
}) {
  const [freq, setFreq] = useState<Frequency>(original.schedule.frequency);
  const [hour, setHour] = useState(
    original.schedule.frequency === "manual" ? 4 : original.schedule.hour,
  );
  const [day, setDay] = useState(original.schedule.weekday);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function save() {
    setBusy(true);
    setError("");
    try {
      const c = await authenticatedApiClient();
      const { data, error } = await c.PUT(
        "/api/v1/monitors/file-checks/schedule",
        {
          params: { header: { "If-Match": '"rev-' + original.revision + '"' } },
          body: {
            frequency: freq,
            hour: freq === "manual" ? 0 : hour,
            weekday: freq === "weekly" ? day : 0,
          },
        },
      );
      if (data) close();
      else setError(error?.detail ?? "Could not save schedule.");
    } catch {
      setError(
        "Check the connection and reopen the schedule to verify your changes.",
      );
    } finally {
      setBusy(false);
      refresh();
    }
  }
  const report = original.report;
  return (
    <Review
      title="File check schedule"
      commit="Save schedule"
      busy={busy}
      error={error}
      apply={save}
      close={close}
    >
      <p>
        Check completed imports for missing or changed files. Restores always
        require your approval.
      </p>
      <div className="schedule-fields">
        <label>
          Frequency
          <SelectField
            aria-label="Frequency"
            value={freq}
            onValueChange={(v) => setFreq(v as Frequency)}
          >
            <SelectItem value="manual">Manual only</SelectItem>
            <SelectItem value="daily">Daily</SelectItem>
            <SelectItem value="weekly">Weekly</SelectItem>
          </SelectField>
        </label>
        {freq === "weekly" && (
          <label>
            Day
            <SelectField
              aria-label="Day"
              value={day}
              onValueChange={(v) => setDay(Number(v))}
            >
              {days.map((d, i) => (
                <SelectItem key={d} value={i}>
                  {d}
                </SelectItem>
              ))}
            </SelectField>
          </label>
        )}
        {freq !== "manual" && (
          <label>
            Hour (UTC)
            <SelectField
              aria-label="Hour (UTC)"
              value={hour}
              onValueChange={(v) => setHour(Number(v))}
            >
              {Array.from({ length: 24 }, (_, i) => (
                <SelectItem key={i} value={i}>
                  {String(i).padStart(2, "0")}:00
                </SelectItem>
              ))}
            </SelectField>
          </label>
        )}
      </div>
      {original.last && report && (
        <div className="maintenance-history">
          <strong>Last check · {time(original.last)}</strong>
          <span>
            {report.verified} verified · {report.missing} missing ·{" "}
            {report.changed} changed · {report.unavailable} inaccessible
          </span>
          {!!(report.untracked + report.skipped) && (
            <span>
              {report.untracked} without a file record · {report.skipped}{" "}
              skipped
            </span>
          )}
        </div>
      )}
    </Review>
  );
}

const operations: Record<BatchAction, [string, string]> = {
  pause: [
    "Pause monitoring",
    "Stops future searches for the selected monitors. Files and current downloads stay in place.",
  ],
  resume: [
    "Resume monitoring",
    "Restores normal searches and keeps future episodes scheduled for their release dates.",
  ],
  search: [
    "Search now",
    "Starts the next search early. Library, release date and quality checks still apply.",
  ],
  poll: [
    "Check transfers",
    "Checks the original transfers with their download clients without submitting them again.",
  ],
  restore: [
    "Restore files",
    "Rechecks each original download before copying or hardlinking it. Existing library files stay untouched. Each restore reports its own result in Wanted.",
  ],
};
function describe(m: Monitor) {
  const v = m.media;
  const two = (n: number) => String(n).padStart(2, "0");
  return (
    v.title +
    " · " +
    (v.episode_number
      ? "S" +
        two(v.season_number ?? 0) +
        "E" +
        two(v.episode_number) +
        (v.episode_end ? "–E" + two(v.episode_end) : "")
      : v.year)
  );
}

// Keep selected revisions stable across cursor navigation and background polls.
// A review must never silently adopt a new version of a selected monitor.
export function useMonitorBatch(
  items: Monitor[],
  busy: boolean,
  eligible: (m: Monitor) => string[],
  refresh: () => void,
) {
  const [action, setAction] = useState<BatchAction>();
  const [selected, setSelected] = useState<Monitor[]>([]);
  const [review, setReview] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [success, setSuccess] = useState("");
  function reset(next?: BatchAction) {
    setAction(next);
    setSelected([]);
    setReview(false);
    setError("");
    setSuccess("");
  }
  const ids = new Set(selected.map((m) => m.id));
  const page = items.filter((m) => action && eligible(m).includes(action));
  const all = page.length > 0 && page.every((m) => ids.has(m.id));
  const additions = page.filter((m) => !ids.has(m.id));
  async function apply() {
    if (!action || !selected.length) return;
    setSaving(true);
    setError("");
    try {
      const c = await authenticatedApiClient();
      const { data, error } = await c.POST("/api/v1/monitors/batch", {
        body: {
          action,
          targets: selected.map((m) => ({
            id: m.id,
            revision: m.fulfillment.revision,
          })),
        },
      });
      if (!data) {
        setError(
          error?.detail ??
            "Could not update monitors. Review the current list.",
        );
        return;
      }
      reset();
      setSuccess(
        operations[action][0] +
          " · " +
          data.count +
          " " +
          (data.count === 1 ? "monitor" : "monitors") +
          " updated",
      );
    } catch {
      setError(
        "Connection interrupted. Refresh and verify monitor status before retrying.",
      );
    } finally {
      setSaving(false);
      refresh();
    }
  }
  return {
    active: !!action,
    reset,
    trigger: !action && (
      <Button
        variant="secondary"
        disabled={busy || !items.length}
        onClick={() => reset("pause")}
      >
        <ListChecks size={16} />
        Bulk actions
      </Button>
    ),
    toolbar: action ? (
      <section className="batch-tools surface" aria-label="Bulk actions">
        <SelectField
          aria-label="Bulk action"
          value={action}
          onValueChange={(v) => reset(v as BatchAction)}
          disabled={!!selected.length}
        >
          {Object.entries(operations).map(([id, [label]]) => (
            <SelectItem value={id} key={id}>
              {label}
            </SelectItem>
          ))}
        </SelectField>
        <Button
          variant="secondary"
          disabled={
            busy ||
            !page.length ||
            (!all && selected.length + additions.length > 100)
          }
          onClick={() =>
            setSelected(
              all
                ? selected.filter((m) => !page.some((x) => x.id === m.id))
                : [...selected, ...additions],
            )
          }
        >
          {all ? "Clear page" : "Select page"}
        </Button>
        <span aria-live="polite">
          {selected.length} selected · {page.length} eligible here
        </span>
        {selected.length > 0 && (
          <Button variant="ghost" onClick={() => reset(action)}>
            Clear selection
          </Button>
        )}
        <Button
          disabled={busy || !selected.length}
          onClick={() => setReview(true)}
        >
          Review ({selected.length})
        </Button>
        <Button
          variant="ghost"
          size="icon"
          aria-label="Exit bulk actions"
          onClick={() => reset()}
        >
          <X size={17} />
        </Button>
        {review && (
          <Review
            title={operations[action][0] + " (" + selected.length + ")"}
            error={error}
            busy={saving}
            apply={apply}
            close={() => {
              if (error) reset(action);
              else setReview(false);
            }}
            commit={operations[action][0]}
          >
            <p>{operations[action][1]}</p>
            <ul>
              {selected.map((m) => (
                <li key={m.id}>{describe(m)}</li>
              ))}
            </ul>
          </Review>
        )}
      </section>
    ) : success ? (
      <div className="batch-result" role="status">
        {success}
        <Button
          size="icon"
          variant="ghost"
          aria-label="Dismiss update"
          onClick={() => setSuccess("")}
        >
          <X size={15} />
        </Button>
      </div>
    ) : null,
    checkbox: (m: Monitor) => {
      const checked = ids.has(m.id);
      return (
        <label className="monitor-pick">
          <input
            type="checkbox"
            aria-label={"Select " + describe(m)}
            checked={checked}
            disabled={
              busy ||
              !action ||
              (!checked &&
                (!eligible(m).includes(action) || selected.length >= 100))
            }
            onChange={() =>
              setSelected(
                checked
                  ? selected.filter((x) => x.id !== m.id)
                  : [...selected, m],
              )
            }
          />
        </label>
      );
    },
  };
}
