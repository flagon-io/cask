"use client";

import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import type { RequestMode } from "./permissions";
import { Shelf } from "./explore";

type Media = components["schemas"]["Media"];
type Results = components["schemas"]["SearchResult"];
const names = { recommendations: "Recommendations", similar: "Similar titles" };
type List = keyof typeof names;
export type RelatedPage = { list: List; page: number };

export function Related({ media, initial, policy, requested, onOpen }: {
  media: Media;
  initial?: RelatedPage;
  policy?: RequestMode;
  requested: Record<string, string>;
  onOpen: (title: Media, from: RelatedPage) => void;
}) {
  const [query, setQuery] = useState(initial);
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
    if (!query) return;
    const controller = new AbortController();
    const { signal } = controller;
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        const { data, error } = await api.GET("/api/v1/discovery/media/{kind}/{id}/related", {
          params: { path: { kind, id: tmdbId }, query }, signal, cache: "no-store",
        });
        if (signal.aborted) return;
        if (data) setResults(data);
        else setError(error?.detail ?? "Could not load related titles.");
      } catch {
        if (!signal.aborted) setError("Could not reach Discovery.");
      }
    })();
    return () => controller.abort();
  }, [kind, tmdbId, query]);

  useEffect(() => {
    if (results || error) section.current?.scrollIntoView({ block: "start" });
  }, [results, error]);

  return <div ref={section} className="related-titles">
    <div className="actions" role="group" aria-label="Explore related titles">
      {(["recommendations", "similar"] as const).map(list =>
        <Button key={list} variant={query?.list === list ? "default" : "secondary"}
          aria-pressed={query?.list === list}
          onClick={() => query?.list === list ? setQuery(undefined) : show({ list, page: 1 })}>
          {names[list]}
        </Button>
      )}
    </div>
    {query && (error ? <div role="alert">{error} <Button variant="secondary" onClick={() => show({...query})}>Retry</Button></div>
      : !results ? <p role="status">Loading related titles…</p>
      : <>
        {results.items?.length ?
          <Shelf items={results.items} heading={names[query.list]} onOpen={m => onOpen(m, query)}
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
