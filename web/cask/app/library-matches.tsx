"use client";
import { editionLabels } from "./movie-editions";
import { useEffect, useRef, useState } from "react";
import {
  ArrowLeft,
  Check,
  ChevronRight,
  Film,
  Link2Off,
  Search,
  Tv,
  X,
} from "lucide-react";
import { Panel } from "@/components/ui/panel";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import {
  authenticatedApiClient,
  pageLinks,
  type PageLinks,
} from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import "./library-matches.css";

type Item = components["schemas"]["Item"];
type Media = components["schemas"]["Media"];
type Choice = { item: Item; media: Media | null; restore?: boolean };
const label = (m: Item | Media) =>
  m.title + (m.year ? " (" + m.year + ")" : "");
const normalize = (s: string) =>
  s
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, " ")
    .trim();
const guess = (item: Item) =>
  item.title.replace(/[._]+/g, " ").trim().slice(0, 200);

async function search(
  item: Item,
  query: string,
  signal: AbortSignal,
  page = 1,
) {
  const api = await authenticatedApiClient();
  if (/^#\d+$/.test(query)) {
    const { data, error } = await api.GET(
      "/api/v1/discovery/media/{kind}/{id}",
      {
        params: { path: { kind: item.kind, id: Number(query.slice(1)) } },
        signal,
        cache: "no-store",
      },
    );
    if (!data) throw Error(error?.detail || "Could not find that ID.");
    return { items: [data], totalPages: 1 };
  }
  const { data, error } = await api.GET("/api/v1/discovery/search", {
    params: { query: { kind: item.kind, query, page, release: "all" } },
    signal,
    cache: "no-store",
  });
  if (!data)
    throw Error(error?.detail || "Check the TMDB connection and try again.");
  return data;
}

function Finder({
  item,
  choose,
}: {
  item: Item;
  choose: (media: Media | null) => void;
}) {
  const [q, setQ] = useState(guess(item));
  const [page, setPage] = useState(1);
  const [hits, setHits] = useState<Media[]>();
  const [pages, setPages] = useState(0);
  const [problem, setProblem] = useState("");
  useEffect(() => {
    const c = new AbortController();
    setHits(undefined);
    setProblem("");
    setPages(0);
    const id = setTimeout(async () => {
      if (!q.trim()) return;
      try {
        const found = await search(item, q.trim(), c.signal, page);
        if (!c.signal.aborted) {
          setHits(found.items ?? []);
          setPages(Math.min(500, found.totalPages));
        }
      } catch (e) {
        if (!c.signal.aborted)
          setProblem(e instanceof Error ? e.message : "Search failed.");
      }
    }, 350);
    return () => {
      clearTimeout(id);
      c.abort();
    };
  }, [item, q, page]);
  return (
    <>
      <div className="match-origin">
        <strong>{item.local_title || label(item)}</strong>
        <small>
          {item.kind === "movie" ? "Movie" : "Series"} · {item.fileCount}{" "}
          {item.fileCount === 1 ? "file" : "files"}
          {editionLabels(item.movie_editions) && <> · {editionLabels(item.movie_editions)}</>}
        </small>
        {item.local_title && (
          <>
            <span>
              Linked to {label(item)} · TMDB {item.tmdbId}
            </span>
            <Button variant="secondary" onClick={() => choose(null)}>
              <Link2Off size={14} />
              Remove match
            </Button>
          </>
        )}
      </div>
      <label htmlFor="find-match">Search TMDB by title or #ID</label>
      <Input
        id="find-match"
        type="search"
        value={q}
        maxLength={200}
        onChange={(e) => {
          setQ(e.target.value);
          setPage(1);
        }}
      />
      {problem ? (
        <p className="notice error" role="alert">
          {problem}
        </p>
      ) : !q.trim() ? null : !hits ? (
        <Loading />
      ) : !hits.length ? (
        <p role="status">
          No matches. Try a shorter title or enter the TMDB ID with a #.
        </p>
      ) : (
        hits.map((m) => (
          <Button
            className="match-choice"
            variant="ghost"
            key={m.tmdbId}
            disabled={m.tmdbId === item.tmdbId}
            onClick={() => choose(m)}
          >
            {m.posterUrl ? (
              <img src={m.posterUrl} referrerPolicy="no-referrer" alt="" />
            ) : (
              <span className="match-icon">
                {m.kind === "movie" ? <Film size={16} /> : <Tv size={16} />}
              </span>
            )}
            <span>
              <strong>{label(m)}</strong>
              <small>
                TMDB {m.tmdbId}
                {m.tmdbId === item.tmdbId ? " · Current" : ""}
              </small>
              {m.overview && (
                <small className="match-overview">{m.overview}</small>
              )}
            </span>
            <ChevronRight size={16} />
          </Button>
        ))
      )}
      {pages > 1 && (
        <div className="actions">
          <Button
            variant="secondary"
            disabled={page <= 1}
            onClick={() => setPage(page - 1)}
          >
            Previous
          </Button>
          <Button
            variant="secondary"
            disabled={page >= pages}
            onClick={() => setPage(page + 1)}
          >
            Next
          </Button>
        </div>
      )}
    </>
  );
}
function Loading() {
  return (
    <div aria-label="Loading matches" role="status">
      {[0, 1, 2].map((i) => (
        <Skeleton className="match-loading" key={i} />
      ))}
    </div>
  );
}

export function LibraryMatches({
  single,
  refreshOnly,
  close,
  saved,
}: {
  single?: Item;
  refreshOnly?: boolean;
  close: () => void;
  saved: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [mode, setMode] = useState<"unmatched" | "manual" | "metadata">(
    refreshOnly ? "metadata" : "unmatched",
  );
  type Frequency = NonNullable<components["schemas"]["LocalMatchChange"]["frequency"]>;
  const [frequency, setFrequency] = useState<Frequency | "">("");
  const metadata = mode === "metadata";
  const [links, setLinks] = useState<PageLinks>({});
  const [page, setPage] = useState<string>();
  const [revision, reload] = useState(0);
  const [rows, setRows] = useState<Item[]>();
  const [total, setTotal] = useState(0);
  const [active, setActive] = useState(refreshOnly ? undefined : single);
  const [choices, setChoices] = useState<Record<string, Choice>>(
    single && refreshOnly ? { [single.id]: { item: single, media: null } } : {},
  );
  const [review, setReview] = useState(!!refreshOnly);
  const [busy, setBusy] = useState(false);
  const [saving, setSaving] = useState(false);
  const [notice, setNotice] = useState("");
  const [problem, setProblem] = useState("");
  const abort = useRef<AbortController | null>(null);
  const selected = Object.values(choices);
  useEffect(() => {
    dialog.current?.showModal();
    return () => abort.current?.abort();
  }, []);
  useEffect(() => {
    if (single) return;
    const c = new AbortController();
    setRows(undefined);
    setProblem("");
    setLinks({});
    setChoices({});
    void (async () => {
      try {
        const api = await authenticatedApiClient(page);
        const { data, response } = await api.GET("/api/v1/catalog/inventory", {
          params: { query: { match_state: mode, limit: 12 } },
          signal: c.signal,
          cache: "no-store",
        });
        if (
          !data ||
          !data.sources?.some(
            (s) => s.kind === "local" && s.status === "connected",
          )
        )
          throw Error();
        if (c.signal.aborted) return;
        setRows(data.items ?? []);
        setTotal(data.total);
        setLinks(pageLinks(response));
      } catch {
        if (!c.signal.aborted)
          setProblem(
            "Could not read local titles. Check the library mount and refresh.",
          );
      }
    })();
    return () => c.abort();
  }, [mode, page, revision, single]);
  function back() {
    if (saving) return;
    if (refreshOnly) return close();
    if (active && !single) {
      setActive(undefined);
      return;
    }
    if (review) {
      setFrequency("");
      setReview(false);
      if (single) setActive(single);
      return;
    }
    close();
  }
  async function suggest() {
    if (!rows) return;
    const c = new AbortController();
    abort.current = c;
    setBusy(true);
    setNotice("");
    setProblem("");
    const next = { ...choices };
    let count = 0,
      failed = 0;
    const pending = rows.filter((r) => r.year && !next[r.id]);
    async function worker() {
      while (!c.signal.aborted && pending.length) {
        const item = pending.shift()!;
        try {
          const result = await search(item, guess(item), c.signal);
          const exact = (result.items ?? []).filter(
            (m) =>
              normalize(m.title) === normalize(item.title) &&
              Number(m.year) === item.year,
          );
          if (result.totalPages === 1 && exact.length === 1) {
            next[item.id] = { item, media: exact[0] };
            count++;
          }
        } catch {
          failed++;
        }
      }
    }
    await Promise.all([worker(), worker(), worker()]);
    if (c.signal.aborted) return;
    setBusy(false);
    setChoices(next);
    setNotice(
      count +
        " exact title and year " +
        (count === 1 ? "match" : "matches") +
        " added for review." +
        (failed ? " Some searches failed. Check TMDB settings." : ""),
    );
  }
  async function apply() {
    setSaving(true);
    setProblem("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = await api.PUT("/api/v1/catalog/matches", {
        body: {
          changes: selected.map(({ item, media, restore }) => ({
            item_id: item.id,
            kind: item.kind,
            token: metadata ? item.metadata_token! : item.match_token!,
            refresh: metadata || undefined,
            frequency: metadata && !restore && frequency ? frequency : undefined,
            tmdb_id: metadata
              ? restore
                ? 0
                : item.tmdbId!
              : (media?.tmdbId ?? 0),
          })),
        },
      });
      if (!data) {
        setProblem(error?.detail || "Could not save the matches.");
        return;
      }
      saved();
      if (single) {
        close();
        return;
      }
      setChoices({});
      setFrequency("");
      setReview(false);
      setPage(undefined);
      reload((n) => n + 1);
      setNotice(
        data.updated === 1
          ? "1 title updated."
          : data.updated + " titles updated.",
      );
    } catch {
      setProblem(
        "Save could not be confirmed. Refresh the library before retrying.",
      );
    } finally {
      setSaving(false);
    }
  }
  function move(link?: string) {
    setPage(link);
    setNotice("");
    setProblem("");
    reload((n) => n + 1);
  }
  const duplicate = selected.some(
    ({ media }, i) =>
      media &&
      selected
        .slice(0, i)
        .some(
          (v) =>
            v.media?.kind === media.kind && v.media.tmdbId === media.tmdbId,
        ),
  );
  return (
    <Panel
      ref={dialog}
      className="title-dialog monitor-dialog match-panel"
      aria-labelledby="match-heading"
      onCancel={(e) => {
        e.preventDefault();
        back();
      }}
    >
      <div className="dialog-top">
        {active && !single && (
          <Button
            aria-label="Back to titles"
            variant="ghost"
            size="icon"
            disabled={saving}
            onClick={back}
          >
            <ArrowLeft size={16} />
          </Button>
        )}
        <h2 id="match-heading">
          {active
            ? "Match title"
            : review
              ? "Review changes"
              : "Match local titles"}
        </h2>
        <Button
          variant="ghost"
          size="icon"
          disabled={saving}
          aria-label="Close matches"
          onClick={close}
        >
          <X size={17} />
        </Button>
      </div>
      <div
        className="panel-body"
        key={active?.id ?? (review ? "review" : page || mode)}
      >
        {active ? (
          <Finder
            item={active}
            choose={(media) => {
              setChoices({ ...choices, [active.id]: { item: active, media } });
              setActive(undefined);
              setNotice("");
              setProblem("");
              setReview(!!single);
            }}
          />
        ) : review ? (
          <>
            <p>
              {metadata
                ? "Update library details for everyone. Files, provider IDs and playback history stay in place."
                : "This changes availability and player links for everyone. Your files stay in place."}
            </p>
            {metadata && selected.some(({ restore }) => !restore) && (
              <div className="match-origin">
                <label>
                  Metadata schedule
                  <select className="cask-select" disabled={saving} value={frequency}
                    onChange={e => setFrequency(e.target.value as Frequency | "")}>
                    <option value="">Refresh now, keep current schedule</option>
                    <option value="daily">Refresh now and daily</option>
                    <option value="weekly">Refresh now and weekly</option>
                    {selected.every(({ item }) => item.refresh_plan) && (
                      <option value="manual">Stop scheduled checks</option>
                    )}
                  </select>
                </label>
                {frequency === "manual" && <small>Keep saved details without contacting TMDB.</small>}
              </div>
            )}
            {selected.map(({ item, media, restore }) => (
              <div key={item.id} className="match-origin">
                <small>
                  {item.kind === "movie" ? "Movie" : "Series"} ·{" "}
                  {item.fileCount} {item.fileCount === 1 ? "file" : "files"}
                  {editionLabels(item.movie_editions) && <> · {editionLabels(item.movie_editions)}</>}
                </small>
                <span>
                  {metadata ? label(item) : item.local_title || label(item)}
                </span>
                {item.local_title && media && (
                  <small>
                    Currently linked to {label(item)} · TMDB {item.tmdbId}
                  </small>
                )}
                <strong>
                  {metadata
                    ? restore
                      ? "Restore " +
                        item.local_title +
                        " · Remove saved details"
                      : frequency === "manual" ? "Stop scheduled checks for TMDB " + item.tmdbId
                      : "Refresh from TMDB " + item.tmdbId
                    : media
                      ? label(media) + " · TMDB " + media.tmdbId
                      : "Remove link to " + label(item)}
                </strong>
                {metadata && item.refresh_plan && (
                  <small>
                    {restore ? "Restoring also removes the schedule." : <>
                      Currently {item.refresh_plan.frequency} · Last refreshed {new Date(item.refresh_plan.last).toLocaleString()}
                      <br />
                      {item.refresh_plan.retrying ? "Refresh failed. Retrying " : "Next check "}
                      {new Date(item.refresh_plan.next).toLocaleString()}
                    </>}
                  </small>
                )}
                {metadata && item.metadata && !item.match_token && (
                  <Button
                    variant="secondary"
                    disabled={saving}
                    onClick={() =>
                      setChoices({
                        ...choices,
                        [item.id]: { item, media: null, restore: !restore },
                      })
                    }
                  >
                    {restore ? "Use TMDB" : "Restore filename title"}
                  </Button>
                )}
              </div>
            ))}
          </>
        ) : (
          <>
            <div className="match-tabs">
              <div className="tabs" role="group" aria-label="Match status">
                {(["unmatched", "manual", "metadata"] as const).map((v) => (
                  <Button
                    key={v}
                    className={mode === v ? "selected" : ""}
                    variant="ghost"
                    aria-pressed={mode === v}
                    disabled={busy || !!selected.length}
                    onClick={() => {
                      setMode(v);
                      move();
                    }}
                  >
                    {v === "metadata"
                      ? "Metadata"
                      : v === "manual"
                        ? "Linked"
                        : "Unmatched"}
                  </Button>
                ))}
              </div>
              {metadata && !!rows?.length && (
                <Button
                  variant="secondary"
                  onClick={() =>
                    setChoices(
                      Object.fromEntries(
                        rows.map((item) => [item.id, { item, media: null }]),
                      ),
                    )
                  }
                >
                  Select page
                </Button>
              )}
              {mode === "unmatched" && !!rows?.length && (
                <Button
                  variant="secondary"
                  disabled={busy}
                  onClick={() => void suggest()}
                >
                  <Search size={14} />
                  {busy ? "Searching…" : "Find suggestions"}
                </Button>
              )}
            </div>
            {notice && <p role="status">{notice}</p>}
            {!rows ? (
              !problem && <Loading />
            ) : !rows.length ? (
              <p>
                {metadata
                  ? "No local titles with a TMDB ID yet."
                  : mode === "manual"
                    ? "No manual matches yet."
                    : "No eligible untagged movies or series to match."}
              </p>
            ) : (
              <>
                <p>
                  {total} {total === 1 ? "title" : "titles"} ·{" "}
                  {metadata
                    ? "Select titles to refresh from TMDB."
                    : mode === "manual"
                      ? "Choose a title to change or remove its match."
                      : "Search individually or suggest exact title and year matches for this page."}
                </p>
                {rows.map((item) => (
                  <div className="match-row" key={item.id}>
                    <Button
                      className="match-choice"
                      variant="ghost"
                      disabled={busy}
                      aria-pressed={metadata ? !!choices[item.id] : undefined}
                      onClick={() => {
                        if (metadata) {
                          const next = { ...choices };
                          if (next[item.id]) delete next[item.id];
                          else next[item.id] = { item, media: null };
                          setChoices(next);
                          return;
                        }
                        setActive(item);
                        setProblem("");
                      }}
                    >
                      {choices[item.id] ? (
                        <Check size={16} />
                      ) : item.kind === "movie" ? (
                        <Film size={16} />
                      ) : (
                        <Tv size={16} />
                      )}
                      <span>
                        <strong>
                          {metadata
                            ? label(item)
                            : item.local_title || label(item)}
                        </strong>
                        <small>
                          {metadata
                            ? (item.kind === "movie" ? "Movie" : "Series") +
                              " · TMDB " +
                              item.tmdbId +
                              (item.metadata ? " · Saved" : "") +
                              (item.refresh_plan ? " · " + item.refresh_plan.frequency : "") +
                              (item.refresh_plan?.retrying ? " · Refresh failed" : "")
                            : choices[item.id]
                              ? choices[item.id].media
                                ? label(choices[item.id].media!)
                                : "Remove match"
                              : item.local_title
                                ? label(item)
                                : item.kind === "movie"
                                  ? "Movie"
                                  : "Series · " +
                                    item.fileCount +
                                    (item.fileCount === 1 ? " file" : " files")}
                        </small>
                      </span>
                      {!metadata && <ChevronRight size={16} />}
                    </Button>
                    {!metadata && choices[item.id] && (
                      <Button
                        variant="ghost"
                        size="icon"
                        disabled={busy}
                        aria-label={"Clear " + item.title}
                        onClick={() => {
                          const next = { ...choices };
                          delete next[item.id];
                          setChoices(next);
                        }}
                      >
                        <X size={14} />
                      </Button>
                    )}
                  </div>
                ))}
              </>
            )}
          </>
        )}
        {problem && (
          <p role="alert" className="notice error">
            {problem}
          </p>
        )}
        {duplicate && !active && (
          <p role="alert">
            Two local titles have the same match. Clear one before saving.
          </p>
        )}
      </div>
      {!active && (
        <div className="panel-foot">
          <div className="actions">
            {review ? (
              <>
                <Button variant="secondary" disabled={saving} onClick={back}>
                  {refreshOnly ? "Cancel" : "Back"}
                </Button>
                <Button
                  disabled={saving || duplicate}
                  onClick={() => void apply()}
                >
                  {saving ? "Saving…" : "Save changes"}
                </Button>
              </>
            ) : (
              <>
                {selected.length ? (
                  <>
                    <Button
                      variant="ghost"
                      disabled={busy}
                      onClick={() => {
                        setChoices({});
                        setNotice("");
                      }}
                    >
                      Clear all
                    </Button>
                    <Button
                      disabled={busy || duplicate}
                      onClick={() => {
                        setReview(true);
                        setProblem("");
                      }}
                    >
                      Review ({selected.length})
                    </Button>
                  </>
                ) : (
                  <>
                    {links.prev && (
                      <Button
                        variant="secondary"
                        disabled={busy}
                        onClick={() => move(links.prev)}
                      >
                        Previous
                      </Button>
                    )}
                    {links.next && (
                      <Button
                        variant="secondary"
                        disabled={busy}
                        onClick={() => move(links.next)}
                      >
                        Next
                      </Button>
                    )}
                    {problem && (
                      <Button variant="secondary" onClick={() => move()}>
                        Refresh
                      </Button>
                    )}
                    <Button variant="secondary" onClick={close}>
                      Done
                    </Button>
                  </>
                )}
              </>
            )}
          </div>
        </div>
      )}
    </Panel>
  );
}
