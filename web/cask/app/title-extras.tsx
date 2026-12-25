"use client";

import { useEffect, useState } from "react";
import { ExternalLink, Play } from "lucide-react";
import { Button } from "@/components/ui/button";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Schema = components["schemas"];

function dateLabel(value: string) {
  return new Date(value).toLocaleDateString(undefined, { dateStyle: "medium", timeZone: "UTC" });
}

export function Biography({ id }: { id: number }) {
  const [open, setOpen] = useState(false);
  const [person, setPerson] = useState<Schema["PersonDetails"]>();
  const [error, setError] = useState("");
  const [attempt, retry] = useState(0);
  useEffect(() => {
    if (!open || person) return;
    const controller = new AbortController();
    const { signal } = controller;
    setError("");
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        const { data, error } = await api.GET("/api/v1/discovery/people/{id}", {
          params: { path: { id } }, signal, cache: "no-store",
        });
        if (signal.aborted) return;
        if (data) setPerson(data);
        else setError(error?.detail ?? "Biography unavailable.");
      } catch {
        if (!signal.aborted) setError("Could not load the biography.");
      }
    })();
    return () => controller.abort();
  }, [id, person, open, attempt]);

  return <div className="person-bio">
    <Button variant="secondary" aria-expanded={open} onClick={() => setOpen(!open)}>
      {open ? "Hide biography" : "Biography"}
    </Button>
    {open && (error ? <p role="alert">{error} <Button variant="secondary" onClick={() => retry(n => n + 1)}>Retry</Button></p>
      : !person ? <p role="status">Loading biography…</p>
      : <div>
        {person.portrait && <img alt="" src={person.portrait} referrerPolicy="no-referrer" />}
        <small>{[person.department, person.birthday && "Born " + dateLabel(person.birthday), person.birthplace,
          person.deathday && "Died " + dateLabel(person.deathday)].filter(Boolean).join(" · ")}</small>
        <p>{person.biography || "No biography available."}</p>
      </div>)}
  </div>;
}

export function Trailers({ media }: { media: Schema["Media"] }) {
  const [list, setList] = useState<Schema["TitleTrailers"]>();
  const [error, setError] = useState("");
  const [attempt, retry] = useState(0);
  const { kind, tmdbId } = media;
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    setError("");
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        const { data, error } = await api.GET("/api/v1/discovery/media/{kind}/{id}/trailers", {
          params: { path: { kind, id: tmdbId } }, signal, cache: "no-store",
        });
        if (signal.aborted) return;
        if (data) setList(data);
        else setError(error?.detail ?? "Trailers unavailable.");
      } catch {
        if (!signal.aborted) setError("Could not load trailers.");
      }
    })();
    return () => controller.abort();
  }, [kind, tmdbId, attempt]);
  if (error) return <p role="alert">{error} <Button variant="secondary" onClick={() => retry(n => n + 1)}>Retry</Button></p>;
  if (!list) return <p role="status">Loading trailers…</p>;
  if (!list.items.length) return <p role="status">No official trailers or teasers available.</p>;
  return <section aria-label="Official trailers and teasers" className="title-trailers">
    {list.items.map(video => (
      <a key={video.video_id} href={"https://www.youtube.com/watch?v=" + encodeURIComponent(video.video_id)}
        target="_blank" rel="noopener noreferrer">
        <Play size={16} />
        <span>{video.name}<small>{video.type}{video.published && " · " + dateLabel(video.published)} · YouTube</small></span>
        <ExternalLink size={15} />
      </a>
    ))}
  </section>;
}
