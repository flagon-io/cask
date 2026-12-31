"use client";

import { useState, type FormEvent } from "react";
import { AuthorCatalog } from "./collection-metadata";
import { ShelfSearch } from "./shelf-search";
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
  const [editing, setEditing] = useState<{index:number; revision:number}>();
  const current = editing && editing.revision === report.revision ? watches[editing.index] : undefined;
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
        setEditing(undefined);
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
    if (watch.frequency === "calendar" && value("calendar")) {
      const rows = value("calendar").split(",").map(field => field.trim().match(/^(\d{1,5})\s+(\d{4}-\d{2}-\d{2})$/));
      if (rows.some(row => !row)) {
        setError("Use an issue number and date for each entry, separated by commas. For example, 15 2027-03-01, 18 2027-07-20.");
        return;
      }
      watch.following_issues = rows.map(row => ({number:Number(row![1]), date:row![2]}));
    }
    if (music) {
      if (!edition && value("album_artist_id")) watch.album_artist_id = value("album_artist_id");
      watch.require_lossless = fields.has("lossless") || undefined;
      watch.release_group = edition && fields.has("group") || undefined;
    }
    if (editing && !current) {
      setEditing(undefined);
      setError("The schedule changed. Open it again to edit the latest version.");
      return;
    }
    void save(editing ? watches.map((w,i) => i===editing.index ? watch : w) : [...watches, watch], event.currentTarget);
  }
  return <section className="publication-watches">
    {report.failed && <p role="alert">Scheduled scan failed. Check the folder and scan again. Previous results are shown.</p>}
    <details>
      <summary>{heading} ({watches.length})</summary>
      <p>Follow local arrivals every 15 minutes. Scan the folder for an immediate check. Files stay in place.</p>
      <form onSubmit={add} key={current?.identifier ?? "new"}>
        {!serial && <>
          <label>{music ? "Artist or folder" : comics ? "Series folder" : "Author folder"}<Input name="author" required maxLength={160}/></label>
          <label className="publication-edition"><input type="checkbox" checked={edition}
            onChange={event=>setEdition(event.target.checked)}/> {music ? "Specific album" : comics ? "Specific volume" : "Specific edition"}</label>
          {music && !edition && <label>MusicBrainz album artist UUID (optional)<Input name="album_artist_id" maxLength={36}/></label>}
          {music && !edition && <p>With an artist UUID, only albums tagged with that ID count. The name serves as a label.</p>}
          {music && <label className="publication-edition"><input type="checkbox" name="lossless"/> Require lossless audio</label>}
        </>}
        {(serial || edition) && <>
          <label>{serial ? "Magazine title" : music ? "Album title" : comics ? "Volume title" : "Book title"}<Input name="title" defaultValue={current?.title} required maxLength={160}/></label>
          <label>{serial ? "ISSN" : music ? "MusicBrainz UUID" : comics ? "Comic Vine volume ID" : "ISBN"}
            <Input name="identifier" defaultValue={current?.identifier} readOnly={!!current} required maxLength={music ? 36 : 24}/></label>
          {music && <label className="publication-edition"><input type="checkbox" name="group"/> Use a release group ID and accept any edition</label>}
          <label>{serial ? "First issue date" : music ? "Release date" : "Publication date"}<Input type="date" name="date" defaultValue={current?.first_date} required min="1900-01-01" max="9998-12-31"/></label>
        </>}
        {serial && <>
          <label>First issue number<Input name="issue" type="number" min={1} max={99999} defaultValue={current?.first_issue ?? 1} required/></label>
          <fieldset><legend>Frequency</legend>
            {["weekly","monthly","quarterly","yearly","calendar"].map(value=><label key={value}>
              <input type="radio" name="frequency" value={value} defaultChecked={value===(current?.frequency ?? "monthly")}/>{value}
            </label>)}
          </fieldset>
          <label>Following issues (calendar only)
            <Input name="calendar" maxLength={1900} placeholder="15 2027-03-01, 18 2027-07-20"
              defaultValue={current?.following_issues?.map(i => i.number+" "+i.date).join(", ")}/>
          </label>
          <small>Choose calendar for irregular issues. After the first issue, enter each number and date in order. Only listed issues are expected.</small>
        </>}
        <Button type="submit" disabled={disabled || (!current && watches.length>=100)}>{current ? "Save schedule" : "Add watch"}</Button>
        {editing && <Button type="button" variant="secondary" disabled={disabled} onClick={()=>setEditing(undefined)}>Cancel edit</Button>}
      </form>
      {error && <p role="alert">{error}</p>}
    </details>
    {(kind === "books" || kind === "audiobooks") &&
      <AuthorCatalog watches={watches} disabled={disabled} add={watch=>void save([...watches,watch])}/>}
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
            {scanned && !report.failed && watch.identifier && (missing > 0 || (music && watch.release_group && !!lossy)) &&
              <ShelfSearch key={JSON.stringify([report.revision,index,gaps])} kind={kind} revision={report.revision} watch={index} issues={serial ? gaps ?? undefined : undefined}/>}
            {next_date && <small>Due {next_date}{next_issue ? " (#"+next_issue+")" : ""}</small>}
          </div>
          {serial && <Button variant="secondary" disabled={disabled} onClick={event=>{
            setEditing({index,revision:report.revision});
            const form = event.currentTarget.closest("section")?.querySelector("details");
            if (form) {form.open=true; form.scrollIntoView({block:"nearest"})}
          }}>Edit schedule</Button>}
          <Button variant="secondary" disabled={disabled || !!editing} onClick={()=>save(watches.filter((_, i)=>i!==index))}>Unfollow</Button>
        </div>
      )}
    </div>
  </section>;
}
