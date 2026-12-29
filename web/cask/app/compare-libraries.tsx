"use client";

import { useEffect, useRef, useState } from "react";
import { ChevronRight, RefreshCw, ShieldCheck } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { SelectField, SelectItem } from "@/components/ui/select";
import {
  authenticatedApiClient,
  pageLinks,
  type PageLinks,
} from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { StageWanted } from "./stage-wanted";
import { EpisodeComparison } from "./episode-comparison";
import "./compare-libraries.css";

type Report = components["schemas"]["Comparison"];
type Group = components["schemas"]["ComparisonGroup"];
type Status = Group["status"];
const labels: Record<Status, [string, string]> = {
  shared: [
    "Shared",
    "A manager and at least one library report the same provider ID.",
  ],
  manager_only: [
    "Manager only",
    "No library record shares this ID. Check unmatched files before downloading.",
  ],
  library_only: ["Library only", "No connected manager reports this ID."],
  conflict: [
    "ID conflict",
    "One provider ID points to multiple IDs from another provider. Check the source metadata.",
  ],
  duplicate: [
    "Possible duplicate",
    "Multiple manager entries or repeated IDs on one source. Check for different editions.",
  ],
  unidentified: [
    "Missing ID",
    "No usable provider ID. Cask never matches on title alone.",
  ],
  incomplete: [
    "Incomplete",
    "A source is offline or a manager or library is missing. Staging needs a connected media server or an indexed local file.",
  ],
};
const statuses = Object.keys(labels) as Status[];

function GroupRow({
  group,
  names,
}: {
  group: Group;
  names: Map<string, string>;
}) {
  const rows = group.records ?? [];
  const first = rows[0];
  if (!first) return null;
  return (
    <details className="compare-group">
      <summary>
        <ChevronRight size={16} />
        <span>
          <strong>{first.title}</strong>
          {first.year ? " (" + first.year + ")" : ""}
          <small>
            {group.kind === "movie" ? "Movie" : "Series"} ·{" "}
            {[
              ...new Set(
                rows.map((r) => names.get(r.source_id) ?? r.source_id),
              ),
            ].join(" · ")}
          </small>
        </span>
        <span className="compare-status" data-status={group.status}>
          {labels[group.status][0]}
        </span>
      </summary>
      <div className="compare-evidence">
        <p>{labels[group.status][1]}</p>
        {rows.map((r, i) => (
          <div key={i}>
            <span>
              <strong>{names.get(r.source_id) ?? r.source_id}</strong>
              <small>
                {r.title}
                {r.year ? " (" + r.year + ")" : ""}
              </small>
            </span>
            <span>
              {[
                r.tmdb_id && "TMDB " + r.tmdb_id,
                r.tvdb_id && "TVDB " + r.tvdb_id,
              ]
                .filter(Boolean)
                .join(" · ") || "No provider ID"}
            </span>
            <span>
              {r.monitored !== undefined &&
                (r.monitored ? "Monitored · " : "Unmonitored · ")}
              {r.file_count == null
                ? "Files unknown"
                : r.file_count + " file" + (r.file_count === 1 ? "" : "s")}
            </span>
          </div>
        ))}
        {group.sonarr_id && <EpisodeComparison group={group} names={names} />}
        {group.record_count > rows.length && (
          <small>
            Showing {rows.length} of {group.record_count} records.
          </small>
        )}
      </div>
    </details>
  );
}

export function CompareLibraries({
  onConnections,
}: {
  onConnections: () => void;
}) {
  const [report, setReport] = useState<Report>();
  const [links, setLinks] = useState<PageLinks>({});
  const [page, setPage] = useState<string>();
  const [kind, setKind] = useState<Group["kind"]>();
  const [status, setStatus] = useState<Status>();
  const [draft, setDraft] = useState("");
  const [query, setQuery] = useState("");
  const [revision, setRevision] = useState(0);
  const [loading, setLoading] = useState(true);
  const results = useRef<HTMLElement>(null);
  const [error, setError] = useState("");
  function refresh() {
    setPage(undefined);
    setRevision((v) => v + 1);
  }
  useEffect(() => {
    if (draft.trim() === query) return;
    const id = setTimeout(() => {
      setQuery(draft.trim());
      setPage(undefined);
    }, 300);
    return () => clearTimeout(id);
  }, [draft, query]);
  useEffect(() => {
    const c = new AbortController();
    setLoading(true);
    setError("");
    void (async () => {
      try {
        const api = await authenticatedApiClient(page);
        const { data, response } = await api.GET("/api/v1/catalog/comparison", {
          params: { query: { kind, status, query: query || undefined } },
          signal: c.signal,
          cache: "no-store",
        });
        if (c.signal.aborted) return;
        if (page && response.status === 422) {
          setPage(undefined);
          return;
        }
        if (!data) {
          setError(
            response.status === 403
              ? "Administrator access required."
              : "Comparison unavailable. Check the catalog service and try again.",
          );
          return;
        }
        setReport(data);
        setLinks(pageLinks(response));
        if (page) {
          results.current?.focus({ preventScroll: true });
          results.current?.scrollIntoView({ block: "start" });
        }
      } catch {
        if (!c.signal.aborted)
          setError("Could not reach the catalog. Try again.");
      } finally {
        if (!c.signal.aborted) setLoading(false);
      }
    })();
    return () => c.abort();
  }, [page, kind, status, query, revision]);
  const sources = report?.sources ?? [];
  const names = new Map(sources.map((s) => [s.id, s.name]));
  const total = Object.values(report?.counts ?? {}).reduce((a, b) => a + b, 0);
  return (
    <main className="library compare-page">
      <div className="heading-row">
        <div>
          <h1>Compare libraries</h1>
          <p className="muted">
            Compare Radarr and Sonarr with local files and media servers. This
            view only reads inventory.
          </p>
        </div>
        <Button variant="secondary" disabled={loading} onClick={refresh}>
          <RefreshCw size={15} />
          Refresh
        </Button>
      </div>
      {error ? (
        <div role="alert" className="notice error">
          {error}
        </div>
      ) : !report ? (
        <p role="status">Loading inventory…</p>
      ) : (
        <>
          <section
            className="surface compare-sources"
            aria-label="Inventory sources"
          >
            <div className="compare-bar">
              <div>
                <h2>Sources</h2>
                <small>
                  Updated {new Date(report.refreshed_at).toLocaleString()} · 30s
                  cache
                </small>
              </div>
              <Button variant="secondary" onClick={onConnections}>
                Media connections
              </Button>
            </div>
            {!!sources.length && (
              <details
                className="compare-source-details"
                open={window.matchMedia("(min-width: 641px)").matches}
              >
                <summary>
                  {sources.filter((s) => s.status === "connected").length} of{" "}
                  {sources.length} sources connected
                </summary>
                <div className="compare-source-list">
                  {sources.map((s) => (
                    <span key={s.id}>
                      <i
                        className={
                          s.status === "connected" ? "dot online" : "dot"
                        }
                      />
                      {s.name}{" "}
                      <small>
                        {s.kind} ·{" "}
                        {s.status === "connected"
                          ? s.records.toLocaleString() + " records"
                          : "Unavailable"}
                      </small>
                    </span>
                  ))}
                </div>
              </details>
            )}
            {!sources.length && (
              <p>
                Add Radarr or Sonarr and a media server to compare their
                inventories.
              </p>
            )}
            {sources.some((s) => s.status !== "connected") && (
              <p className="error" role="status">
                Unavailable sources limit comparison for affected titles.
              </p>
            )}
            <p className="compare-lock">
              {report.managers_read_only && <ShieldCheck size={16} />}
              {report.managers_read_only
                ? "Radarr and Sonarr writes blocked."
                : "Manager write protection is off. Saved delegation rules still apply."}
            </p>
          </section>
          <div className="compare-tools">
            <Input
              type="search"
              aria-label="Search by title or provider ID"
              placeholder="Search title or provider ID"
              value={draft}
              maxLength={100}
              onChange={(e) => setDraft(e.target.value)}
            />
            <SelectField
              aria-label="Media type"
              value={kind ?? ""}
              onValueChange={(v) => {
                setKind(v === "movie" || v === "series" ? v : undefined);
                setPage(undefined);
              }}
            >
              <SelectItem value="">All media</SelectItem>
              <SelectItem value="movie">Movies</SelectItem>
              <SelectItem value="series">Series</SelectItem>
            </SelectField>
          </div>
          <div
            className="compare-filters"
            role="group"
            aria-label="Comparison filters"
          >
            {[undefined, ...statuses].map((key) => (
              <Button
                key={key ?? "all"}
                variant="secondary"
                aria-pressed={key === status}
                onClick={() => {
                  setStatus(key);
                  setPage(undefined);
                }}
              >
                {key ? labels[key][0] : "All"}{" "}
                <strong>
                  {(key ? (report.counts[key] ?? 0) : total).toLocaleString()}
                </strong>
              </Button>
            ))}
          </div>
          <p className="notice" role="status">
            {loading
              ? "Refreshing…"
              : status
                ? labels[status][1]
                : "Expand a group to check provider IDs and reported files. Shared IDs alone cannot verify episode coverage."}
          </p>
          {!loading && <StageWanted key={report.refreshed_at+":"+revision} groups={report.groups??[]} names={names}/>}
          <section
            ref={results}
            tabIndex={-1}
            className="surface compare-results"
            aria-label="Comparison results"
            aria-busy={loading}
          >
            {report.groups?.length ? (
              report.groups.map((group) => (
                <GroupRow key={report.refreshed_at + ":" + group.id + ":" + revision} group={group} names={names} />
              ))
            ) : (
              <p className="muted">
                {total || kind || query || status
                  ? "No groups match these filters."
                  : "No inventory records to compare yet."}
              </p>
            )}
          </section>
          {(links.next || links.prev) && (
            <div className="compare-bar compare-pages">
              <small>{report.total.toLocaleString()} groups</small>
              <Button
                variant="secondary"
                disabled={loading || !links.prev}
                onClick={() => setPage(links.prev)}
              >
                Previous
              </Button>
              <Button
                variant="secondary"
                disabled={loading || !links.next}
                onClick={() => setPage(links.next)}
              >
                Next
              </Button>
            </div>
          )}
        </>
      )}
    </main>
  );
}
