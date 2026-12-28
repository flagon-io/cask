"use client";

import { FolderOpen } from "lucide-react";
import { useId, useState } from "react";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Button } from "@/components/ui/button";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Schema = components["schemas"];
type Selection = Schema["NamingSelection"];

// Mirror processing.ValidTemplate for immediate feedback. The service
// validates again before creating a monitor and at publication.
export function validFilename(value: string, series: boolean) {
  if (!value) return true;
  return value.length <= 96 && !value.includes("..") &&
    value.endsWith("{episode}") === series &&
    value.indexOf("{year}") === value.lastIndexOf("{year}") &&
    value.indexOf("{id}") === value.lastIndexOf("{id}") &&
    /^\{title\}(?:[ ._-]+(?:\{year\}|\(\{year\}\)|\[\{year\}\]|\{id\})){0,2}(?:[ ._-]+\{episode\})?$/.test(value);
}

export function FilenameField({series, value, change, linked}: {
  series: boolean; linked?: boolean; value: string; change: (v: string)=>void;
}) {
  const valid = validFilename(value, series) && !(linked && value.includes("{id}"));
  const fallback = linked ? "{title} - {episode}" : "{title} ({year}) {id}" + (series ? " - {episode}" : "");
  return <details className="filename-options">
    <summary>Filename template{value && (valid ? " · Custom" : " · Check format")}</summary>
    <Label className="series-search-title">
      Filename without extension
      <Input maxLength={96} spellCheck={false} value={value} placeholder={fallback}
        onChange={e=>change(e.target.value)} aria-invalid={!valid}/>
    </Label>
    <small>{linked ? 'Start with {title}. You can include {year}. Omit {id} to keep the series link. ' : 'Start with {title}. Add {year} and {id} once each if needed. '}
      {series && 'End with {episode}. '}Use spaces, dots, underscores or dashes between fields. Leave blank for the default.</small>
    {!valid && <small role="alert" className="error">Check the fields and separators. Example: {fallback}</small>}
    <div className="actions">
      <Button type="button" variant="ghost" onClick={()=>change(series ? "{title} - {episode}" : "{title} ({year})")}>Use short name</Button>
      <Button type="button" variant="ghost" disabled={!value} onClick={()=>change("")}>Reset to default</Button>
    </div>
  </details>;
}

export function LibraryPreview({
  media, season, episodes, combined, converting, template,
}: {
  media: Schema["Media"];
  season?: number;
  episodes?: number[];
  combined?: boolean;
  converting?: boolean;
  template?: string;
}) {
  if (!media.year || (media.kind === "series" && !episodes?.length)) return null;
  const input: Selection = {
    movie_edition: media.movie_edition, kind: media.kind, title: media.title, year: media.year, tmdb_id: media.tmdbId,
    season, episodes, combined, use_linked_series: media.use_linked_series, filename_template: template || undefined,
  };
  // Replacing the selection also discards late responses for the old title.
  return <NameList key={JSON.stringify(input)} input={input} converting={converting}/>;
}

function NameList({input, converting}: {input: Selection; converting?: boolean}) {
  const id = useId();
  const [data, setData] = useState<Schema["NamingPreview"]>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [showAll, setShowAll] = useState(false);
  async function toggle() {
    if (data) {
      setData(undefined);
      setShowAll(false);
      return;
    }
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const response = await api.POST("/api/v1/monitors/naming", {body: input});
      if (response.data) setData(response.data);
      else setError(response.error?.detail ?? "Check the title and episode selection.");
    } catch {
      setError("Could not load filenames. Try again.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="library-preview">
      <Button variant="secondary" type="button" disabled={busy} onClick={toggle}
        aria-expanded={!!data} aria-controls={id}>
        <FolderOpen size={15}/>
        {busy ? "Loading names…" : data ? "Hide library names" : "Preview library names"}
      </Button>
      {error && <p role="alert" className="error">{error}</p>}
      <div id={id} hidden={!data}>
        {data && (
          <section aria-label="Library names">
            <small>Folder in your library</small>
            <code>{data.directory}/</code>
            <ul>
              {(showAll ? data.names : data.names.slice(0, 3)).map(name =>
                <li key={name}><code>{name}.mkv</code></li>)}
            </ul>
            {data.names.length > 3 && (
              <Button variant="ghost" type="button" onClick={() => setShowAll(!showAll)}>
                {showAll ? "Show fewer" : "Show all " + data.names.length + " filenames"}
              </Button>
            )}
            <small>{converting ? "Converted videos use MKV." : "MKV example. Imports keep the source extension."} Existing files are checked at import.</small>
          </section>
        )}
      </div>
    </div>
  );
}
