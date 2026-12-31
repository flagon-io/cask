"use client";

import { useState, type FormEvent } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Watch = components["schemas"]["PublicationWatch"];
type Report = components["schemas"]["PublicationReport"];
type Props = {
  kind: components["schemas"]["CollectionPage"]["kind"];
  report: Report;
  scanned: boolean;
  busy: boolean;
  reload: () => void;
};

export function PublicationWatches({ kind, report, scanned, busy, reload }: Props) {
  const [edition, setEdition] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const serial = kind === "magazines";
  const music = kind === "music";
  const comics = kind === "comics";
  const heading = {music:"Artists and releases", comics:"Series and volumes", books:"Authors and editions",
    audiobooks:"Authors and audio editions", magazines:"Issue schedules"}[kind];
  const watches = report.items.map(item => item.watch);
  const disabled = busy || saving;
  async function save(next: Watch[], form?: HTMLFormElement) {
    setSaving(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const result = await api.PUT("/api/v1/catalog/collections/watches", {
        params: { query: { kind } }, body: { revision: report.revision, watches: next },
      });
      if (result.response.status === 412) {
        setError("The list changed. Review the latest watches and try again.");
        reload();
      } else if (result.response.status === 422) {
        setError("Check the identifier, date and existing watches. Each identifier can be followed once.");
      } else if (!result.data) {
        throw Error();
      } else {
        form?.reset();
        setEdition(false);
        reload();
      }
    } catch {
      setError("Couldn't confirm the change. Reopen the library to check your watches.");
    } finally {
      setSaving(false);
    }
  }
  function add(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    const value = (key: string) => String(fields.get(key) ?? "").trim();
    const watch: Watch = serial ? {
      frequency: value("frequency") as Watch["frequency"], first_issue: Number(value("issue")),
    } : { author: value("author") };
    if (serial || edition) {
      watch.title = value("title");
      watch.identifier = value("identifier");
      watch.first_date = value("date");
    }
    if (music) {
      if (!edition && value("album_artist_id")) watch.album_artist_id = value("album_artist_id");
      watch.require_lossless = fields.has("lossless") || undefined;
      watch.release_group = edition && fields.has("group") || undefined;
    }
    void save([...watches, watch], event.currentTarget);
  }
  return <section className="publication-watches">
    {report.failed && <p role="alert">Scheduled scan failed. Check the folder and scan again. Previous results are shown.</p>}
    <details>
      <summary>{heading} ({watches.length})</summary>
      <p>Follow local arrivals every 15 minutes. Scan the folder for an immediate check. Files stay in place.</p>
      <form onSubmit={add}>
        {!serial && <>
          <label>{music ? "Artist or folder" : comics ? "Series folder" : "Author folder"}<Input name="author" required maxLength={160}/></label>
          <label className="publication-edition"><input type="checkbox" checked={edition}
            onChange={event=>setEdition(event.target.checked)}/> {music ? "Specific album" : comics ? "Specific volume" : "Specific edition"}</label>
          {music && !edition && <label>MusicBrainz album artist UUID (optional)<Input name="album_artist_id" maxLength={36}/></label>}
          {music && !edition && <p>With an artist UUID, only albums tagged with that ID count. The name serves as a label.</p>}
          {music && <label className="publication-edition"><input type="checkbox" name="lossless"/> Require lossless audio</label>}
        </>}
        {(serial || edition) && <>
          <label>{serial ? "Magazine title" : music ? "Album title" : comics ? "Volume title" : "Book title"}<Input name="title" required maxLength={160}/></label>
          <label>{serial ? "ISSN" : music ? "MusicBrainz UUID" : comics ? "Comic Vine volume ID" : "ISBN"}
            <Input name="identifier" required maxLength={music ? 36 : 24}/></label>
          {music && <label className="publication-edition"><input type="checkbox" name="group"/> Use a release group ID and accept any edition</label>}
          <label>{serial ? "First issue date" : music ? "Release date" : "Publication date"}<Input type="date" name="date" required min="1900-01-01" max="9998-12-31"/></label>
        </>}
        {serial && <>
          <label>First issue number<Input name="issue" type="number" min={1} max={99999} defaultValue={1} required/></label>
          <fieldset><legend>Frequency</legend>
            {["weekly","monthly","quarterly","yearly"].map(value=><label key={value}>
              <input type="radio" name="frequency" value={value} defaultChecked={value==="monthly"}/>{value}
            </label>)}
          </fieldset>
        </>}
        <Button type="submit" disabled={disabled || watches.length>=100}>Add watch</Button>
      </form>
      {error && <p role="alert">{error}</p>}
    </details>
    <div aria-live="polite">
      {report.items.map(({watch, present, missing, conflicts, incomplete, lossy, gaps, next_date, next_issue}, index) =>
        <div className="publication-row" key={watch.album_artist_id ? "artist:" + watch.album_artist_id : watch.identifier ? (watch.release_group ? "group:" : "edition:") + watch.identifier : "creator:" + watch.author}>
          <div>
            <strong>{watch.title || watch.author}</strong>
            {watch.album_artist_id && <small>Album artist {watch.album_artist_id}</small>}
            {watch.identifier && <small>{[watch.author, watch.release_group && "Release group", watch.identifier, watch.frequency, watch.first_date].filter(Boolean).join(" / ")}</small>}
            {watch.require_lossless && <small>Lossless required</small>}
            <small>{scanned ? present+" present / "+missing+" missing / "+conflicts+" to review" : "Waiting for first scan"}</small>
            {scanned && !!incomplete && <small>{incomplete} incomplete</small>}
            {scanned && !!lossy && <small>{lossy} awaiting lossless audio</small>}
            {scanned && !!gaps?.length && <small>Missing {gaps.join(", ")}{(missing>gaps.length || (!!incomplete && gaps.length===12))?"...":""}</small>}
            {next_date && <small>Due {next_date}{next_issue ? " (#"+next_issue+")" : ""}</small>}
          </div>
          <Button variant="secondary" disabled={disabled} onClick={()=>save(watches.filter((_, i)=>i!==index))}>Unfollow</Button>
        </div>
      )}
    </div>
  </section>;
}
