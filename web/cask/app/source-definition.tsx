"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import type { components } from "@/lib/generated/api";

type Config = components["schemas"]["AcquisitionConnectionConfig"];
const fields = new Set(["version", "kind", "name", "url", "movies", "series", "episode_query", "tags"]);

function categories(value: unknown): number[] | undefined {
  if (value === undefined) return [];
  if (!Array.isArray(value) || value.length > 8 || new Set(value).size !== value.length ||
      value.some(id => !Number.isInteger(id) || id < 1 || id > 9999999)) return;
  return value;
}

// Only populate the editable connection form. Never pass imported properties
// through to a request, and never copy credentials from another draft.
function parseDefinition(text: string): Config | undefined {
  if (text.length > 4096) return;
  try {
    const data = JSON.parse(text);
    if (!data || typeof data !== "object" || Array.isArray(data) || data.version !== 1 ||
        Object.keys(data).some(k => !fields.has(k))) return;
    const {name, kind, url, episode_query, tags = []} = data;
    if (typeof name !== "string" || !name.trim() || name.length > 100 || /[\u0000-\u001f\u007f]/.test(name)) return;
    if (typeof url !== "string" || url.length > 2048 || !/^https:\/\/[^\s@?#\\]+$/.test(url)) return;
    const endpoint = new URL(url);
    if (!endpoint.hostname || endpoint.username || endpoint.password || endpoint.protocol !== "https:") return;
    if (!["torznab", "newznab", "torrent_rss"].includes(kind)) return;
    if (kind === "torrent_rss" && (data.movies !== undefined || data.series !== undefined || episode_query !== undefined)) return;
    if (episode_query !== undefined && !["tvsearch", "1x02", "01x02"].includes(episode_query)) return;
    const movies = categories(data.movies), series = categories(data.series);
    if (!movies || !series || !Array.isArray(tags) || tags.length > 8 ||
        tags.some(t => typeof t !== "string" || !/^[a-z0-9][a-z0-9_-]{0,31}$/.test(t)) ||
        new Set(tags).size !== tags.length) return;
    return {
      name: name.trim(), kind, url: endpoint.href, is_enabled: true, source_tags: tags,
      movie_category: movies[0], additional_movie_categories: movies.slice(1),
      series_category: series[0], additional_series_categories: series.slice(1), episode_query,
    };
  } catch {
    return;
  }
}

export function SourceDefinition({apply, disabled}: {apply: (config: Config) => void; disabled: boolean}) {
  const [text, setText] = useState("");
  const [error, setError] = useState(false);
  return <details className="span-two">
    <summary>Use a provider definition</summary>
    <p>Paste a Cask v1 definition from a trusted source. Applying it replaces this draft and clears credentials. Check the endpoint before entering a key or saving.</p>
    <textarea aria-label="Provider JSON" rows={5} maxLength={4096} spellCheck={false} autoComplete="off"
      style={{width:"100%", overflowWrap:"anywhere"}} value={text}
      placeholder={'{"version":1,"kind":"torznab","name":"Movies","url":"https://example.org/api","movies":[2000]}'}
      onChange={e => {setError(false); setText(e.target.value);}}/>
    {error && <p role="alert" className="error">Check the definition version, HTTPS URL, type and category IDs. Remove credentials, URL parameters and unknown fields.</p>}
    <Button type="button" variant="secondary" disabled={disabled || !text.trim()} onClick={e => {
      const config = parseDefinition(text);
      if (!config) return setError(true);
      apply(config);
      setText("");
      e.currentTarget.closest("details")?.removeAttribute("open");
    }}>Apply to draft</Button>
  </details>;
}
