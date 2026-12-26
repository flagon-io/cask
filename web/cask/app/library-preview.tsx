"use client";

import { FolderOpen } from "lucide-react";
import { useId, useState } from "react";
import { Button } from "@/components/ui/button";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Schema = components["schemas"];
type Selection = Schema["NamingSelection"];

export function LibraryPreview({
  media, season, episodes, combined, converting,
}: {
  media: Schema["Media"];
  season?: number;
  episodes?: number[];
  combined?: boolean;
  converting?: boolean;
}) {
  if (!media.year || (media.kind === "series" && !episodes?.length)) return null;
  const input: Selection = {
    kind: media.kind, title: media.title, year: media.year, tmdb_id: media.tmdbId,
    season, episodes, combined,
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
