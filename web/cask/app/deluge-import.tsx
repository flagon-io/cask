"use client";

import { useEffect, useState } from "react";
import { SelectField, SelectItem } from "@/components/ui/select";
import { Input } from "@/components/ui/input";
import { searchMedia } from "./media-search";
import { editions } from "./movie-editions";
import { Button } from "@/components/ui/button";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { Review, videoSize } from "./monitor-maintenance";

type S = components["schemas"];
type Transfer = S["AcquisitionTransfer"];
type Option = S["DelugeImportOption"] | S["WantedDelugeOption"];

export function DelugeRequestWatch({ item, refresh }: { item: S["Request"]; refresh: () => void }) {
  const follow = item.deluge_follow;
  const [open, setOpen] = useState(false);
  const [queues, setQueues] = useState<S["MovieEndpoint"][]>();
  const [matchDates, setMatchDates] = useState(false);
  const [matchLooseTitles, setMatchLooseTitles] = useState(false);
  const [matchTitles, setMatchTitles] = useState(false);
  const [binding, setBinding] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!open || follow?.binding) return;
    const controller = new AbortController();
    const { signal } = controller;
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        const { data } = await api.GET("/api/v1/movie-automation", { signal, cache: "no-store" });
        if (signal.aborted) return;
        if (!data?.endpoints_available) throw new Error();
        const available = data.endpoints.deluge_queues ?? [];
        setQueues(available);
        if (!data.can_import || !available.length) { setQueues([]); setError("Configure library imports and enable a Deluge queue in Sources & clients."); }
        else if (available.length === 1) setBinding(available[0].binding);
      } catch {
        if (!signal.aborted) setError("Could not load Deluge queues.");
      }
    })();
    return () => controller.abort();
  }, [open, follow?.binding]);

  async function save(action: S["DelugeFollowWrite"]["action"]) {
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = await api.PUT("/api/v1/monitors/deluge-imports/follow", {
        body: { action, match_loose_titles: action === "start" && matchLooseTitles || undefined, match_dates: action === "start" && matchDates || undefined, match_titles: action === "start" && matchTitles || undefined, request_id: item.id, revision: follow?.revision ?? 0, binding: action === "start" ? binding : undefined },
      });
      if (!data) return setError(error?.detail ?? "Could not change the watch.");
      setOpen(false);
      refresh();
    } catch { setError("Could not reach Requests."); }
    finally { setBusy(false); }
  }

  return <>
    <Button variant="secondary" onClick={() => { setMatchDates(false); setMatchTitles(false); setMatchLooseTitles(false); setBinding(""); setQueues(undefined); setError(""); setOpen(true); }}>
      {follow?.binding ? "Manage Deluge watch" : "Watch Deluge"}
    </Button>
    {open && <Review title="Watch Deluge" busy={busy} error={error} close={() => setOpen(false)}
      disabled={!follow?.binding && !binding} commit={follow?.binding ? "Stop watching" : "Start watching"}
      apply={() => void save(follow?.binding ? "stop" : "start")}>
      <p><strong>{item.media.title}</strong> {item.season !== undefined && (item.season === 0 ? "Specials" : "Season " + item.season)}</p>
      {follow?.binding ? <>
        <p>Watching {follow.client}. {follow.message || "Check pending."}</p>
        {follow.match_dates && <p>Matching episodes by air date.</p>}
        {follow.match_loose_titles && <p>Matching episode titles unique across regular seasons.</p>}
        {follow.match_titles && <p>Matching unique episode titles in season folders.</p>}
        <p>Stopping leaves queued imports, files and torrents in place.</p>
        <Button variant="secondary" disabled={busy} onClick={() => void save("check")}>Check queue now</Button>
      </> : <>
        <p>Every 15 minutes, automatically import {item.media.kind === "movie" ? "one matching completed movie, then stop" : "matching aired episodes as they arrive"} from this queue into your library. Cask leaves the originals in Deluge and never starts downloads from this watch.</p>
        {item.media.kind === "series" && <p>For larger packs, Cask queues up to 12 videos at a time and checks again shortly for remaining episodes.</p>}
        <p>Matches use filenames and measured resolution. {item.media.kind === "movie" && "Split movies must list the total on every part. "}Review uncertain matches in Find in Deluge.</p>
        {item.media.kind === "series" && item.season !== 0 && <>
          <label className="monitor-check">
            <input type="checkbox" checked={matchTitles} onChange={e => setMatchTitles(e.target.checked)} />
            Match episode titles in season folders
          </label>
          <p>Also accept a filename like Departure.mkv when its folder identifies the series and season and only one episode has that title.</p>
          <label className="monitor-check">
            <input type="checkbox" checked={matchLooseTitles} onChange={e => setMatchLooseTitles(e.target.checked)} />
            Match episode titles without season folders
          </label>
          <p>Use Show (2020)/Departure.mkv or Show.2020.02 - Departure.mkv. The title must be unique across regular seasons and any episode number must match. Supports up to 12 seasons.</p>
          <label className="monitor-check">
            <input type="checkbox" checked={matchDates} onChange={e => setMatchDates(e.target.checked)} />
            Match episodes by air date
          </label>
          <p>Accept files like Show.2025.01.08.mkv. When episodes share a date, include the matching title or part number. For series over 12 seasons, use a season folder or a season request.</p>
        </>}
        {!queues && !error && <p>Loading queues...</p>}
        {!!queues?.length && <><p>Deluge queue</p><SelectField aria-label="Deluge queue" value={binding} onValueChange={setBinding}>
          {queues.length > 1 && <SelectItem value="" disabled>Choose a queue</SelectItem>}
          {queues.map(q => <SelectItem key={q.binding} value={q.binding}>{q.name}</SelectItem>)}
        </SelectField></>}
      </>}
    </Review>}
  </>;
}

function coveredIDs(option: Option) {
  return [option.id, ...(option.additional_episodes ?? [])];
}

export function FindInDeluge({ disabled, refresh }: { disabled: boolean; refresh: () => void }) {
  const [open, setOpen] = useState(false);
  return <>
    <Button variant="secondary" disabled={disabled} onClick={() => setOpen(true)}>Find in Deluge</Button>
    {open && <ImportReview close={() => setOpen(false)} refresh={refresh} />}
  </>;
}

export function DelugeImport({ transfer }: { transfer: Transfer }) {
  const [open, setOpen] = useState(false);
  return <>
    <Button size="sm" variant="secondary" onClick={() => setOpen(true)}>Import to Wanted</Button>
    {open && <ImportReview transfer={transfer} close={() => setOpen(false)} />}
  </>;
}

type DirectTitle = { label: string; title: S["DelugeTitle"] };

export function TitlePicker({ select, local = false, series = false }: { select: (target: DirectTitle) => void; local?: boolean; series?: boolean }) {
  const [kind, setKind] = useState<"movie" | "series">(series ? "series" : "movie");
  const [query, setQuery] = useState("");
  const [edition, setEdition] = useState("");
  const [hits, setHits] = useState<S["Media"][]>();
  const [error, setError] = useState("");
  const [page, setPage] = useState(1);
  const [pages, setPages] = useState(0);

  useEffect(() => {
    if (!query.trim()) return;
    const controller = new AbortController();
    const signal = controller.signal;
    const timer = setTimeout(async () => {
      try {
        const result = await searchMedia(kind, query.trim(), signal, page);
        if (signal.aborted) return;
        setHits(result.items ?? []);
        setPages(Math.min(500, result.totalPages));
      } catch (e) {
        if (!signal.aborted) setError(e instanceof Error ? e.message : "Search failed.");
      }
    }, 350);
    return () => { clearTimeout(timer); controller.abort(); };
  }, [kind, query, page]);

  function reset(next = 1) {
    setHits(undefined);
    setError("");
    setPages(0);
    setPage(next);
  }

  return <div className="grid gap-2">
    {!local && <p>Choose a title for this transfer. Only files you confirm will be added to Wanted. No indexer or download rule is needed.</p>}
    <div className="actions">
      {(["movie", "series"] as const).map(v => <Button key={v} size="sm" type="button"
        variant={kind === v ? "default" : "secondary"} aria-pressed={kind === v}
        onClick={() => { if (kind !== v) { reset(); setKind(v); setQuery(""); setEdition(""); } }}>
        {v === "movie" ? "Movie" : "Series"}
      </Button>)}
    </div>
    {kind === "movie" && <SelectField aria-label="Movie edition" value={edition} onValueChange={setEdition}>
      <SelectItem value="">No specific edition</SelectItem>
      {Object.entries(editions).map(([key, label]) => <SelectItem value={key} key={key}>{label}</SelectItem>)}
    </SelectField>}
    <Input aria-label="Find a title" placeholder="Title or #TMDB ID" maxLength={200}
      value={query} onChange={e => { reset(); setQuery(e.target.value); }} />
    {error && <p role="alert">{error}</p>}
    {query.trim() && !error && !hits && <p role="status">Searching...</p>}
    {hits?.length === 0 && <p>No results. Try a title or #TMDB ID.</p>}
    {hits?.map(m => {
      const label = m.title + (m.year ? " (" + m.year + ")" : "") + " / TMDB " + m.tmdbId;
      return <Button key={m.tmdbId} type="button" variant="secondary" disabled={!m.year}
        className="h-auto whitespace-normal text-left justify-start" onClick={() => select({
          label, title: { kind, tmdb_id: m.tmdbId, movie_edition: edition || undefined },
        })}>{label}</Button>;
    })}
    {pages > 1 && <div className="actions">
      <Button variant="secondary" disabled={page <= 1} onClick={() => reset(page - 1)}>Previous</Button>
      <Button variant="secondary" disabled={page >= pages} onClick={() => reset(page + 1)}>Next</Button>
    </div>}
  </div>;
}

function ImportReview({ transfer, close, refresh }: { transfer?: Transfer; close: () => void; refresh?: () => void }) {
  const [direct, setDirect] = useState<DirectTitle>();
  const [finding, setFinding] = useState(false);
  const [page, setPage] = useState<S["WantedDelugePage"]>();
  const [after, setAfter] = useState<string>();
  const [reading, setReading] = useState(true);
  const [attempt, setAttempt] = useState(0);
  const [options, setOptions] = useState<Option[]>();
  const [matchFilter, setMatchFilter] = useState("");
  const [chosen, setChosen] = useState<(Option & { assignment?: string })[]>([]);
  const [groups, setGroups] = useState<S["DelugeAssignmentGroup"][]>([]);
  const [editing, setEditing] = useState("");
  const [filter, setFilter] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [count, setCount] = useState(0);
  const client_id = transfer?.connection_id;
  const transfer_id = transfer?.id;

  useEffect(() => {
    const controller = new AbortController();
    const signal = controller.signal;
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        if (!client_id || !transfer_id) {
          const { data, error } = await api.POST("/api/v1/monitors/deluge-imports/scan", {
            body: { after }, signal,
          });
          if (signal.aborted) return;
          if (!data) return setError(error?.detail ?? "Could not scan Deluge.");
          setPage(data);
          setOptions(old => [...(old ?? []), ...data.options.filter(v => !old?.some(o => o.key === v.key))]);
          return;
        }
        const { data, error } = await api.POST("/api/v1/monitors/deluge-imports/review", {
          body: { client_id, transfer_id, title: direct?.title }, signal,
        });
        if (signal.aborted) return;
        if (data) {
          setOptions(data.options);
          setGroups(data.assignments ?? []);
        }
        else setError(error?.detail ?? "Check the completed files and download mapping.");
      } catch {
        if (!signal.aborted) setError("Could not inspect Deluge.");
      } finally {
        if (!signal.aborted) setReading(false);
      }
    })();
    return () => controller.abort();
  }, [client_id, transfer_id, after, attempt, direct]);

  function changeTitle(target?: DirectTitle) {
    setChosen([]);
    setGroups([]);
    setOptions(undefined);
    setMatchFilter("");
    setError("");
    setEditing("");
    setConfirmed(false);
    setFinding(false);
    setDirect(target);
    setReading(true);
  }

  const query = matchFilter.trim().toLowerCase();
  const filtered = (options ?? []).filter(v => !query || [
    v.title, v.name, v.episode_title, v.air_date, v.quality, ...(v.parts ?? []),
    ...("transfer_title" in v ? [v.client, v.transfer_title] : []),
  ].some(text => text?.toLowerCase().includes(query)));
  // Keep checked files visible through filter changes so confirmation
  // always shows every import, including choices from another season.
  const pinned = query ? (options ?? []).filter(v => chosen.includes(v) && !filtered.includes(v)) : [];
  const visible = [...pinned, ...filtered];

  async function queue() {
    if (count) return close();
    if (!chosen.length || !confirmed || busy || reading || finding) return;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = client_id && transfer_id
        ? await api.PUT("/api/v1/monitors/deluge-imports", {
            body: {
              client_id, transfer_id, title: direct?.title, confirm: true,
              choices: chosen.map(({ id, key, revision, assignment }) => ({ id, key, revision, assignment })),
            },
          })
        : await api.PUT("/api/v1/monitors/deluge-imports/scan", {
            body: {
              confirm: true,
              choices: chosen.map(v => {
                if (!("transfer_id" in v)) throw new Error("Missing transfer");
                const { id, key, revision, client_id, transfer_id } = v;
                return { id, key, revision, client_id, transfer_id };
              }),
            },
          });
      if (!data) setError(error?.detail ?? "Review the transfer again before importing.");
      else {
        setCount(data.count);
        refresh?.();
      }
    } catch {
      setError("Could not confirm the import. Check Wanted before retrying.");
    } finally {
      setBusy(false);
    }
  }

  return <Review title="Import from Deluge" close={close} busy={busy} error={finding ? "" : error}
    disabled={!count && (finding || !chosen.length || !confirmed || reading)} apply={queue}
    commit={count ? "Done" : "Queue imports (" + chosen.length + ")"}>
    {transfer && <strong>{transfer.title}</strong>}
    {count ? (
      <p role="status">Queued {count} for import. {chosen.some(v=>v.approved_request) && <a href="#requests" onClick={close}>Open Requests</a>}{" "}{transfer && chosen.some(v=>!v.approved_request) && <a href="#wanted" onClick={close}>Open Wanted</a>}</p>
    ) : <>
      {transfer && !reading && <>
        {direct && <strong>{direct.label} {direct.title.movie_edition && editions[direct.title.movie_edition as keyof typeof editions]}</strong>}
        <div className="actions">
          <Button variant="secondary" disabled={busy} onClick={() => {
            setConfirmed(false); setFinding(!finding);
          }}>{finding ? "Back to matches" : direct ? "Change title" : "Import a new title"}</Button>
          {direct && <Button variant="ghost" disabled={busy} onClick={() => changeTitle()}>Check existing requests and Wanted</Button>}
        </div>
        {finding && <TitlePicker select={changeTitle} />}
      </>}
      {!finding && <>
      {!transfer && <p>Scanning approved movies, seasons and series without a download job and eligible Wanted monitors, including paused ones. Requests can match any enabled Deluge queue. Monitors use their configured client. For missing episode numbers or movie editions, open Activity &gt; Transfers and choose Import to Wanted.</p>}
      {page && <>
        <p role="status">{page.complete} completed transfers observed. {options?.length} possible matches so far.</p>
        {page.skipped > 0 && <p>{page.skipped} similar titles on this page had no verifiable match.</p>}
        {page.unavailable > 0 && <p role="alert">Could not reach {page.unavailable} Deluge clients. Check connections.</p>}
        {page.truncated && <p role="alert">A client exceeded the queue limit. Some transfers could not be checked.</p>}
      </>}
      {options?.length === 0 && !groups.length && !page?.next && (direct ? <p>No eligible files. Check the title, release year, episode labels and air dates. For tracked or requested titles, check existing matches.</p> : <p>No matching monitors or approved requests. {transfer && "Choose Import a new title to add files directly. "}You can also approve a request or select a movie or episode in Wanted
        with library imports enabled and this Deluge client. Check the title, year or episode number,
        resolution, download mapping and release date. Files already in the library are ineligible.</p>)}
      {options && (options.length > 0 || groups.length > 0) && <>
        <p>Choose up to 12 matches. A movie set counts as one match. A combined video covers every episode in its range. {direct ? "Each match creates a one-time Wanted entry." : "Selected episodes from approved requests will appear in Wanted."} Cask will verify library ownership, then
          hardlink or copy the selected files. Deluge keeps the original files and seeding settings.</p>
        {options.length > 12 && <>
          <Input type="search" aria-label="Filter Deluge matches" placeholder="Filter by title, episode, date or filename"
            value={matchFilter} onChange={e => setMatchFilter(e.target.value)} />
          <small role="status">{filtered.length} of {options.length} matches. {chosen.length} selected. Selected files stay visible.</small>
        </>}
        {!transfer && <div className="actions">
          <Button variant="secondary" size="sm" disabled={busy || reading || !filtered.length}
            onClick={() => {
              const counts = new Map<string, number>();
              for (const v of options) for (const id of coveredIDs(v)) counts.set(id, (counts.get(id) ?? 0) + 1);
              const unique = filtered.filter(v => !chosen.includes(v) && coveredIDs(v).every(id => counts.get(id) === 1));
              setChosen([...chosen, ...unique].slice(0,12));
              setConfirmed(false);
            }}>Select unique matches</Button>
          <Button variant="secondary" size="sm" disabled={busy || !chosen.length}
            onClick={() => { setChosen([]); setConfirmed(false); }}>Clear selection</Button>
        </div>}
        {visible.map((option) => {
          const checked = chosen.includes(option);
          return <label key={option.key} className="monitor-check">
            <input type="checkbox" checked={checked}
              disabled={busy || (!checked && (chosen.length >= 12 || chosen.some(v => coveredIDs(v).some(id => coveredIDs(option).includes(id)))))}
              onChange={() => {
                setConfirmed(false);
                setChosen(checked ? chosen.filter((v) => v !== option) : [...chosen, option]);
              }}/>
            <span style={{minWidth:0,overflowWrap:"anywhere"}}><strong>{option.title}</strong>{option.requested_episode ? " (requested episode)" : option.approved_request && " (approved movie request)"}<br/>{option.air_date && <>Matched by air date &middot; {option.air_date}<br/></>}{option.episode_title && <>Matched by episode title &middot; {option.episode_title}<br/></>}{option.name}<br/>
              {option.parts?.map((name, i) => <span key={i} style={{display:"block"}}>Part {i+1} - <bdi>{name}</bdi></span>)}
              {option.parts?.length && <small>Check the order and final disc before importing the entire set.<br/></small>}
              {"transfer_title" in option && <small>{option.client} / {option.transfer_title}<br/></small>}
              <small>{option.quality} / {videoSize(option.size)}</small></span>
          </label>;
        })}
        {groups.length > 0 && <>
          <strong>Assign videos without labels</strong>
          <p>Check each file against the release listing. Only assign a video if you can verify its episode or movie edition. Unassigned videos stay in Deluge.</p>
          {groups.map(group => group.files.map(file => {
            const picked = chosen.find(v => v.assignment && v.key === file.key);
            const open = editing === file.key;
            const candidates = open ? group.targets.filter(t =>
              t.title.toLowerCase().includes(filter.trim().toLowerCase()) &&
              !chosen.some(v => v !== picked && coveredIDs(v).includes(t.id))) : [];
            return <div className="grid min-w-0 gap-2" key={file.key}>
              <span className="break-all">{file.name}</span>
              <small>{group.quality} / {videoSize(file.size)}</small>
              {picked && <strong>{picked.title} ({direct ? "new" : picked.approved_request ? "approved request" : "Wanted"})</strong>}
              <div className="actions">
                <Button type="button" size="sm" variant="secondary"
                  aria-label={(open ? "Close assignment for " : "Assign ") + file.name}
                  disabled={busy || (!picked && chosen.length >= 12)}
                  onClick={() => { setEditing(open ? "" : file.key); setFilter(""); setConfirmed(false); }}>
                  {open ? "Close" : picked ? "Change assignment" : "Assign video"}
                </Button>
                {picked && <Button type="button" size="sm" variant="ghost" disabled={busy}
                  onClick={() => {setChosen(chosen.filter(v => v !== picked)); setConfirmed(false); setEditing("");}}>
                  Clear assignment
                </Button>}
              </div>
              {open && <>
                {group.targets.length > 30 && <input aria-label="Filter assignments" placeholder="Search by episode number or title"
                  value={filter} onChange={e => setFilter(e.target.value)} />}
                {candidates.length ? <SelectField aria-label={"Target for " + file.name} value={picked?.assignment ?? ""}
                  disabled={busy} onValueChange={value => {
                    const target = candidates.find(t => t.assignment === value);
                    if (!target) return;
                    setChosen([...chosen.filter(v => v !== picked), {...file, ...target, quality:group.quality}]);
                    setConfirmed(false);
                    setEditing("");
                  }}>
                  <SelectItem value="">Choose the verified match</SelectItem>
                  {candidates.slice(0, 100).map(t => <SelectItem key={t.assignment} value={t.assignment}>
                    {t.title} ({direct ? "new" : t.approved_request ? "approved request" : "Wanted"})
                  </SelectItem>)}
                </SelectField> : <small>No unused matches. Check your selections and filter.</small>}
                {candidates.length > 100 && <small>Showing the first 100 matches. Filter to narrow the list.</small>}
              </>}
            </div>;
          }))}
        </>}
        <label className="monitor-check version-confirm">
          <input type="checkbox" checked={confirmed} disabled={!chosen.length || busy}
            onChange={(e) => setConfirmed(e.target.checked)} />
          I verified these matches. Import these files without an indexer search.
          {!direct && "Existing upgrade rules may continue searching after import."}
        </label>
      </>}
      {reading && <p role="status">Checking completed videos...</p>}
      {page?.next && !reading && <Button variant="secondary" disabled={busy}
        onClick={() => { setConfirmed(false); setError(""); setReading(true); setAfter(page.next); setAttempt(n => n + 1); }}>
        Check more transfers
      </Button>}
      </>}
    </>}
  </Review>;
}
