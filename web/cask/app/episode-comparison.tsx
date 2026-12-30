"use client";

import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

import { StageEpisodes } from "./stage-wanted";

type Report = components["schemas"]["EpisodeComparison"];
type Episode = components["schemas"]["EpisodeObservation"];

const warnings = {
  unmatched: "No matching library record. Only Sonarr's inventory is shown.",
  ambiguous: "Duplicate or unrecognized files make this library's coverage uncertain.",
  unavailable: "Library episode data is unavailable. File differences cannot be verified.",
  verified: "",
};

function different(ep: Episode) {
  return ep.library_file !== undefined && ep.sonarr_file !== ep.library_file;
}

function SeasonResults({ report,group }: { report: Report;group:components["schemas"]["ComparisonGroup"] }) {
  const [season, select] = useState("");
  const [filter, setFilter] = useState("");
  const [page, setPage] = useState(0);
  const all = report.episodes ?? [];
  const seasons = [...new Set(all.map((ep) => ep.season))];
  const rows = all.filter((ep) => !season || String(ep.season) === season);
  const differences = rows.filter(different);
  const gaps = rows.filter((ep) => ep.monitored && !ep.sonarr_file);
  const visible = filter === "different" ? differences : filter === "gaps" ? gaps : rows;
  const start = page * 30;
  const verified = report.library_status === "verified";
  return (
    <>
      <p>Sonarr series {report.series_monitored ? "monitored" : "unmonitored"}. Inventory from {new Date(report.inventory_at).toLocaleString()}.</p>
      {!verified && <p role="status">{warnings[report.library_status]}</p>}
      <div className="episode-selectors">
        <SelectField aria-label="Season coverage" value={season}
          onValueChange={(value) => {select(value ?? "");setPage(0);}}>
          <SelectItem value="">All seasons</SelectItem>
          {seasons.map((n) => <SelectItem key={n} value={String(n)}>{n === 0 ? "Specials" : "Season " + n}</SelectItem>)}
        </SelectField>
        <SelectField aria-label="Episode filter" value={filter}
          onValueChange={(value) => {setFilter(value ?? "");setPage(0);}}>
          <SelectItem value="">All episodes ({rows.length})</SelectItem>
          {verified && <SelectItem value="different">File differences ({differences.length})</SelectItem>}
          <SelectItem value="gaps">Monitored without file ({gaps.length})</SelectItem>
        </SelectField>
      </div>
      <p role="status">{rows.filter(ep => ep.sonarr_file).length} in Sonarr{verified && " / " + rows.filter(ep => ep.library_file).length + " in library / " + differences.length + " file differences"}</p>
      <p>Compared by season and episode number. Check alternate ordering and future air dates before acting.</p>
      {report.series_monitored && filter!=="different" && <StageEpisodes key={season} group={group} gaps={gaps} subscription={season ? undefined : report.subscription}/>}
      {!visible.length ? <p>No matching episodes.</p> :
        <table aria-label="Episode coverage">
          <thead><tr><th>Episode</th><th>Sonarr</th><th>Library</th></tr></thead>
          <tbody>{visible.slice(start,start+30).map((ep) =>
            <tr key={ep.season+"-"+ep.episode} data-different={different(ep)}>
              <th scope="row">S{String(ep.season).padStart(2,"0")}E{String(ep.episode).padStart(2,"0")}
                {ep.air_date_utc && <small>{ep.air_date_utc.slice(0,10)} UTC</small>}
              </th>
              <td>{ep.monitored === undefined ? "Not listed" : ep.sonarr_file ? "File" : "No file"}
                {ep.monitored !== undefined && <small>{ep.monitored ? "Monitored" : "Unmonitored"}</small>}
              </td>
              <td>{ep.library_file === undefined ? "Unknown" : ep.library_file ? "File" : "No file"}</td>
            </tr>)}</tbody>
        </table>}
      {visible.length > 30 && <div className="episode-selectors">
        <Button variant="secondary" disabled={!page} onClick={() => setPage(page-1)}>Previous</Button>
        <span>{start+1} to {Math.min(start+30,visible.length)} of {visible.length}</span>
        <Button variant="secondary" disabled={start+30>=visible.length} onClick={() => setPage(page+1)}>Next</Button>
      </div>}
    </>
  );
}

export function EpisodeComparison({ group, names }: {
  group: components["schemas"]["ComparisonGroup"];
  names: Map<string,string>;
}) {
  const libraries = group.records?.filter(r => r.monitored === undefined) ?? [];
  const [library, setLibrary] = useState(libraries[0]?.source_id ?? "");
  const [report, setReport] = useState<Report>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const active = useRef<AbortController | null>(null);
  useEffect(() => () => active.current?.abort(), []);
  const show = group.records?.find(r => r.monitored !== undefined);
  async function load() {
    if (!group.sonarr_id || !show?.tvdb_id) return;
    const c = new AbortController();
    active.current?.abort();
    active.current = c;
    setReport(undefined);
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const { data, response } = await api.GET("/api/v1/catalog/comparison/episodes", {
        params: {query:{series_id: group.sonarr_id, tvdb_id: show.tvdb_id, library: library || undefined}},
        signal: c.signal, cache:"no-store",
      });
      if (c.signal.aborted) return;
      if (data) setReport(data);
      else setError(response.status === 409 ? "The series inventory changed. Refresh Compare libraries." : "Could not verify episode coverage. Try again.");
    } catch {
      if (!c.signal.aborted) setError("Could not load the episode list. Try again.");
    } finally {
      if (!c.signal.aborted) setBusy(false);
    }
  }
  return (
    <section className="episode-comparison">
      <div className="episode-selectors">
        {libraries.length > 1 && <SelectField aria-label="Library to compare" value={library}
          disabled={busy} onValueChange={(v) => {if (v) {setLibrary(v);setReport(undefined);setError("");}}}>
          {libraries.map(r => <SelectItem key={r.source_id} value={r.source_id}>{names.get(r.source_id) ?? r.source_id}</SelectItem>)}
        </SelectField>}
        <Button variant="secondary" disabled={busy} onClick={() => void load()}>
          {busy ? "Checking episodes..." : report ? "Refresh episodes" : "Check episodes"}
        </Button>
      </div>
      {error && <p role="alert">{error}</p>}
      {report && <SeasonResults group={group} report={report}/>}
    </section>
  );
}
