"use client";

import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Schema = components["schemas"];

export function SeasonCoverage({ media }: { media: Schema["Media"] }) {
  const seasons = media.season_numbers ?? [];
  const [choice, setChoice] = useState<number>();
  const season = choice ?? seasons[0] ?? (media.has_specials ? 0 : 1);
  return <section className="season-coverage" aria-label="Season details">
    <SelectField aria-label="Browse season" value={season} onValueChange={v => setChoice(Number(v))}>
      {(seasons.length || media.has_specials ? seasons : [1]).map(n =>
        <SelectItem key={n} value={n}>Season {n}</SelectItem>)}
      {media.has_specials && <SelectItem value={0}>Specials</SelectItem>}
    </SelectField>
    <Episodes key={season} id={media.tmdbId} season={season} />
  </section>;
}

const states = { on_server: "In library", no_match: "No match", managed: "Managed series", unknown: "Unknown" };

function Episodes({ id, season }: { id: number; season: number }) {
  const [data, setData] = useState<Schema["Season"]>();
  const [error, setError] = useState("");
  const [attempt, retry] = useState(0);
  const [gaps, setGaps] = useState(false);
  const [limit, setLimit] = useState(40);

  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    setError("");
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        const { data, error } = await api.GET("/api/v1/discovery/series/{id}/seasons/{season}", {
          params: { path: { id, season }, query: { coverage: true } }, signal, cache: "no-store",
        });
        if (signal.aborted) return;
        if (data) setData(data);
        else setError(error?.detail ?? "Could not load this season.");
      } catch {
        if (!signal.aborted) setError("Could not reach Discovery.");
      }
    })();
    return () => controller.abort();
  }, [attempt, id, season]);

  if (error) return <p role="alert">{error} <Button variant="secondary" onClick={() => retry(n => n + 1)}>Retry</Button></p>;
  if (!data) return <p role="status">Checking episodes…</p>;
  if (!data.episodes.length) return <p>No episodes listed yet.</p>;
  const today = new Date().toISOString().slice(0, 10);
  const episodes = [...data.episodes].sort((a, b) => a.number - b.number);
  const aired = episodes.filter(e => e.air_date && e.air_date <= today);
  const missing = aired.filter(e => e.availability === "no_match");
  const visible = gaps ? missing : episodes;
  const coverage = episodes.some(e => e.availability);
  return <>
    <p role="status">{episodes.length} listed · {aired.length} aired
      {coverage && <> · {aired.filter(e => e.availability === "on_server").length} aired in library · {missing.length} aired without a match</>}
    </p>
    {coverage && episodes.some(e => e.availability === "unknown" || e.availability === "managed") &&
      <small>Unknown coverage and managed series don’t count as missing episodes.</small>}
    {missing.length > 0 && <Button variant="secondary" aria-pressed={gaps} onClick={() => { setGaps(!gaps); setLimit(40); }}>
      {gaps ? "Show all episodes" : "Show aired gaps"}
    </Button>}
    <ol>
      {visible.slice(0, limit).map(e => <li key={e.number}>
        <div><strong>{e.number}. {e.name || "Untitled episode"}</strong>
          <small>{e.air_date ? (e.air_date > today ? "Upcoming · " : "") + e.air_date : "Air date unknown"}
            {e.runtime_minutes ? " · " + e.runtime_minutes + " min" : ""}
          </small>
        </div>
        {e.availability && <span>{states[e.availability]}</span>}
      </li>)}
    </ol>
    {visible.length > limit && <Button variant="secondary" onClick={() => setLimit(n => n + 40)}>More episodes</Button>}
  </>;
}
