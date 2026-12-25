"use client";

import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import type { RequestMode } from "./permissions";
import { SeasonCoverage } from "./season-coverage";
import { Biography, Trailers } from "./title-extras";
import { Shelf } from "./explore";

type Media = components["schemas"]["Media"];
type Results = components["schemas"]["SearchResult"];
type Contributor = components["schemas"]["Contributor"];
type Credits = components["schemas"]["TitleCredits"];
const names = { seasons: "Seasons", trailers: "Trailers", credits: "Cast & crew", recommendations: "Recommendations", similar: "Similar titles" };
type List = keyof typeof names;
export type RelatedPage = { list: List; page: number; person?: Contributor };

export function Related({ media, initial, policy, requested, onOpen }: {
  media: Media;
  initial?: RelatedPage;
  policy?: RequestMode;
  requested: Record<string, string>;
  onOpen: (title: Media, from: RelatedPage) => void;
}) {
  const [query, setQuery] = useState(initial);
  const [credits, setCredits] = useState<Credits>();
  const [results, setResults] = useState<Results>();
  const [error, setError] = useState("");
  const section = useRef<HTMLDivElement>(null);
  const { kind, tmdbId } = media;

  function show(next: RelatedPage) {
    setResults(undefined);
    setError("");
    setQuery(next);
  }

  useEffect(() => {
    if (!query || query.list === "trailers" || query.list === "seasons") return;
    const controller = new AbortController();
    const { signal } = controller;
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        if (query.list === "credits" && !query.person) {
          if (credits) return;
          const { data, error } = await api.GET("/api/v1/discovery/media/{kind}/{id}/credits", {
            params: { path: { kind, id: tmdbId } }, signal, cache: "no-store",
          });
          if (signal.aborted) return;
          if (data) setCredits(data);
          else setError(error?.detail ?? "Could not load credits.");
          return;
        }
        const { data, error } = query.person
          ? await api.GET("/api/v1/discovery/people/{id}/titles", {
              params: { path: { id: query.person.id }, query: { page: query.page } }, signal, cache: "no-store",
            })
          : await api.GET("/api/v1/discovery/media/{kind}/{id}/related", {
              params: { path: { kind, id: tmdbId }, query: { list: query.list === "similar" ? "similar" : "recommendations", page: query.page } },
              signal, cache: "no-store",
            });
        if (signal.aborted) return;
        if (data) setResults(data);
        else setError(error?.detail ?? "Could not load related titles.");
      } catch {
        if (!signal.aborted) setError("Could not reach Discovery.");
      }
    })();
    return () => controller.abort();
  }, [kind, tmdbId, query, credits]);

  useEffect(() => {
    if (query?.list === "seasons" || query?.list === "trailers" || results || error || (query?.list === "credits" && !query.person && credits)) section.current?.scrollIntoView({ block: "start" });
  }, [results, error, credits, query]);

  return <div ref={section} className="related-titles">
    <div className="actions" role="group" aria-label="Explore related titles">
      {(["seasons", "recommendations", "similar", "credits", "trailers"] as const).filter(list => list !== "seasons" || kind === "series").map(list =>
        <Button key={list} variant={query?.list === list ? "default" : "secondary"}
          aria-pressed={query?.list === list}
          onClick={() => query?.list === list ? setQuery(undefined) : show({ list, page: 1 })}>
          {names[list]}
        </Button>
      )}
    </div>
    {query?.person && <div className="person-heading">
      <Button variant="secondary" onClick={() => show({ list: "credits", page: 1 })}>All credits</Button>
      <strong>{query.person.name}</strong>
    </div>}
    {query?.person && <Biography key={query.person.id} id={query.person.id} />}
    {query?.list === "trailers" && <Trailers media={media} />}
    {query?.list === "seasons" && <SeasonCoverage media={media} />}
    {query && query.list !== "seasons" && query.list !== "trailers" && (error ? <div role="alert">{error} <Button variant="secondary" onClick={() => show({...query})}>Retry</Button></div>
      : query.list === "credits" && !query.person
        ? credits ? <CreditList credits={credits} choose={person => show({list: "credits", person, page: 1})} />
          : <p role="status">Loading credits…</p>
      : !results ? <p role="status">Loading related titles…</p>
      : <>
        {results.items?.length ?
          <Shelf items={results.items} heading={query.person?.name ?? names[query.list]} mixed={!!query.person} onOpen={m => onOpen(m, query)}
            requested={requested} policy={policy} />
          : <p role="status">No matches on this page.</p>}
        {(results.totalPages > 1 || query.page > 1) && <div className="actions">
          <Button variant="secondary" disabled={query.page === 1} onClick={() => show({...query, page: query.page - 1})}>Previous</Button>
          <small>Page {query.page}</small>
          <Button variant="secondary" disabled={query.page >= results.totalPages} onClick={() => show({...query, page: query.page + 1})}>Next</Button>
        </div>}
      </>)}
  </div>;
}

function CreditList({ credits, choose }: { credits: Credits; choose: (person: Contributor) => void }) {
  const [more, setMore] = useState(false);
  if (!credits.cast.length && !credits.crew.length) return <p role="status">No credits available.</p>;
  return <>
    {(["cast", "crew"] as const).map(group => credits[group].length > 0 && (
      <section key={group} className="credit-list">
        <h3>{group === "cast" ? "Cast" : "Crew"}</h3>
        <div>
          {credits[group].slice(0, more ? 100 : 6).map(person =>
            <Button key={person.id} variant="ghost" onClick={() => choose(person)}>
              {person.portrait ? <img src={person.portrait} alt="" loading="lazy" referrerPolicy="no-referrer" />
                : <span aria-hidden="true">{person.name.slice(0, 1)}</span>}
              <span>{person.name}{person.role && <small>{person.role}</small>}</span>
            </Button>
          )}
        </div>
      </section>
    ))}
    {Math.max(credits.cast.length, credits.crew.length) > 6 &&
      <Button variant="secondary" onClick={() => setMore(!more)}>{more ? "Show fewer credits" : "Show more credits"}</Button>}
  </>;
}
