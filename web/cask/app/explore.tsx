"use client";
import { FeedTop } from "./feed-top";
import { revealShelfCard } from "./shelf-focus";
import { pageLinks, type PageLinks } from "@/lib/api-client";
import { SelectField, SelectItem } from "@/components/ui/select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useWatchAccount, MoreAccountTitles } from "./account-watchlist";
import { WatchlistImport } from "./watchlist-import";
import { SavedSearches, useSavedSearches, type Saved } from "./saved-searches";
import { Streaming } from "./streaming";
import { WatchlistError, type WatchlistState } from "./watchlist";
import { Covers } from "./skeletons";

import { WatchSession, StreamMode } from "./watch-session";
import { Play as StreamIcon } from "lucide-react";
import { useContext, useMemo, useCallback, useEffect, useState, useRef, type CSSProperties } from "react";
import {
  Film,
  Tv,
  Star,
  Search,
  X,
  Check,
  Plus,
  ArrowRight,
  ChevronLeft,
  ChevronRight,
  SlidersHorizontal,
  Info,
  Clock3,
} from "lucide-react";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import type { RequestMode } from "./permissions";

type Media = components["schemas"]["Media"];
type Result = components["schemas"]["SearchResult"];
type WatchProvider = components["schemas"]["WatchProvider"];
type Kind = Media["kind"];
type Sort = "popular" | "newest" | "rating";
type Release = "released" | "upcoming" | "all";
type Actions = {
  onOpen: (m: Media) => void;
  requested: Record<string, string>;
  policy?: RequestMode;
};
const mediaKey = (m: Media) => m.kind + ":" + m.tmdbId;
const genres = {
  common: {
    16: "Animation",
    35: "Comedy",
    80: "Crime",
    99: "Documentary",
    18: "Drama",
    10751: "Family",
    9648: "Mystery",
    37: "Western",
  },
  movie: {
    28: "Action",
    12: "Adventure",
    14: "Fantasy",
    36: "History",
    27: "Horror",
    10402: "Music",
    10749: "Romance",
    878: "Science fiction",
    10770: "TV movie",
    53: "Thriller",
    10752: "War",
  },
  series: {
    10759: "Action & Adventure",
    10762: "Kids",
    10763: "News",
    10764: "Reality",
    10765: "Sci-Fi & Fantasy",
    10766: "Soap",
    10767: "Talk",
    10768: "War & Politics",
  },
};
const sortNames = {
  popular: "Popular",
  newest: "New releases",
  rating: "Top rated",
};
const releaseNames = {
  released: "Released",
  upcoming: "Upcoming",
  all: "All dates",
};
function dateLabel(m: Media) {
  if (!m.release_date) return m.year ?? "Date unknown";
  if (m.release_date <= new Date().toISOString().slice(0, 10)) return m.year;
  return new Date(m.release_date).toLocaleDateString(undefined, {
    month: "short",
    day: "numeric",
    year: "numeric",
    timeZone: "UTC",
  });
}
export function Poster({ media }: { media: Media }) {
  const [failed, setFailed] = useState("");
  return (
    <div className="poster">
      {media.posterUrl && failed !== media.posterUrl ? (
        <img
          src={media.posterUrl}
          alt=""
          loading="lazy"
          referrerPolicy="no-referrer"
          onError={() => setFailed(media.posterUrl!)}
        />
      ) : (
        <span
          className="print-cover"
          aria-hidden="true"
          style={
            {
              "--tone": (media.tmdbId * 137) % 360,
              "--shift": (media.tmdbId % 4) * 18 + "%",
            } as CSSProperties
          }
        >
          {media.kind === "movie" ? <Film /> : <Tv />}
          <span data-title={media.title} />
        </span>
      )}
    </div>
  );
}

function Spotlight({
  items,
  onOpen,
}: {
  items: Media[];
  onOpen: Actions["onOpen"];
}) {
  const [index, choose] = useState(0);
  const [failed, fail] = useState<string[]>([]);
  const slides = items
    .filter((m) => m.backdropUrl && !failed.includes(m.backdropUrl))
    .slice(0, 5);
  const media = slides[index] ?? slides[0] ?? items[0];
  if (!media) return null;
  return (
    <section className="featured-title" aria-label="Featured titles">
      {slides.length > 0 && (
        <img
          className="featured-image"
          key={media.backdropUrl}
          src={media.backdropUrl}
          alt=""
          referrerPolicy="no-referrer"
          onError={() => fail((v) => [...v, media.backdropUrl!])}
        />
      )}
      <div className="featured-shade" />
      <div className="featured-content">
        <p className="featured-meta">
          {media.kind === "movie" ? "Movie" : "Series"} · {dateLabel(media)}
          {media.rating ? (
            <>
              <Star size={15} aria-hidden />
              {media.rating.toFixed(1)}
            </>
          ) : null}
        </p>
        <p className="spotlight-name">{media.title}</p>
        {media.overview && (
          <p className="featured-overview">{media.overview}</p>
        )}
        <Button onClick={() => onOpen(media)}>
          View details <ArrowRight size={16} />
        </Button>
      </div>
      {slides.length > 1 && (
        <div className="slides">
          {slides.map((m, i) => (
            <Button
              key={mediaKey(m)}
              aria-label={"Show " + m.title}
              aria-pressed={m === media}
              onClick={() => choose(i)}
            />
          ))}
        </div>
      )}
    </section>
  );
}

export function Shelf({
  items,
  heading,
  controls,
  toolbar,
  expand,
  requested,
  policy,
  onOpen,
  mixed,
}: {
  items: Media[];
  heading: string;
  controls?: React.ReactNode;
  toolbar?: React.ReactNode;
  expand?: () => void;
  mixed?: boolean;
} & Actions) {
  const streamMode=useContext(StreamMode);
  const watch=useContext(WatchSession);
  const rail = useRef<HTMLDivElement>(null);
  function scroll(direction: number) {
    const el = rail.current;
    if (el)
      el.scrollBy({
        left: direction * el.clientWidth * 0.9,
        behavior: matchMedia("(prefers-reduced-motion: reduce)").matches
          ? "instant"
          : "smooth",
      });
  }
  return (
    <section className="shelf" aria-label={heading}>
      <div className="shelf-head">
        <h2>{heading}</h2>
        {controls}
        {expand && (
          <>
            <Button className="browse-all" onClick={expand}>
              View all <ChevronRight size={15} />
            </Button>
            {items.length > 4 && (
              <div className="rail-arrows">
                <Button
                  aria-label={"Scroll " + heading + " left"}
                  onClick={() => scroll(-1)}
                >
                  <ChevronLeft size={17} />
                </Button>
                <Button
                  aria-label={"Scroll " + heading + " right"}
                  onClick={() => scroll(1)}
                >
                  <ChevronRight size={17} />
                </Button>
              </div>
            )}
          </>
        )}
      </div>
      {toolbar}
      <div ref={rail} className={expand ? "covers rail" : "covers"} onFocus={revealShelfCard}>
        {items.map((m) => {
          const status = requested[mediaKey(m)] ?? m.requestStatus;
          const label =
            m.availability === "on_server"
              ? m.kind === "series"
                ? "In library"
                : "Available"
              : status === "approved"
                ? "Approved"
                : status === "pending"
                  ? "Requested"
                  : m.availability === "managed"
                    ? "Tracked"
                    : policy === "disabled"
                      ? "Details"
                      : "Request";
          const Icon =
            label === "Request"
              ? Plus
              : label === "Details"
                ? Info
                : label === "Requested" || label === "Tracked"
                  ? Clock3
                  : Check;
          return (
            <article className="cover" key={mediaKey(m)}>
              <Button
                className="open-title"
                onClick={() => onOpen(m)}
                aria-label={"Details for " + m.title}
              >
                <Poster media={m} />
              </Button>
              <Button
                className={
                  "cover-action" +
                  (label === "Request" || label === "Details" ? "" : " marked")
                }
                title={label}
                aria-label={label}
                onClick={() => onOpen(m)}
              >
                <Icon size={16} />
              </Button>
              {watch && streamMode==="auto_approve" && m.kind==="movie" && !m.request_blocked && m.availability!=="on_server" &&
                <Button className="cover-action stream-action" title="Stream now · No library copy"
                  aria-label={"Stream "+m.title+" now"} onClick={()=>watch({title:m.title,stream:{kind:"movie",tmdb_id:m.tmdbId}})}>
                  <StreamIcon size={15} fill="currentColor"/>
                </Button>}
              <h3 title={m.title}>{m.title}</h3>
              <small>
                {mixed && (m.kind === "movie" ? "Movie · " : "Series · ")}
                {dateLabel(m)}
                {m.rating ? (
                  <span>
                    <Star size={12} />
                    {m.rating.toFixed(1)}
                  </span>
                ) : null}
              </small>
            </article>
          );
        })}
      </div>
    </section>
  );
}

import { HomeActivity, type ActivityProps } from "./home-activity";

// The provider can repeat titles as rankings change. Keep the first occurrence
// so an open detail dialog always returns to the same card.
function uniqueTitles(items: Media[], previous: Media[] = []) {
  const seen = new Set(previous.map(mediaKey));
  return items.filter(item => {
    const key = mediaKey(item);
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
}

function TitleFeed({
  first, next, excluded, heading, mixed, empty, back, ...actions
}: Actions & {
  first: Result;
  next?: string;
  excluded?: Media[];
  heading: string;
  mixed: boolean;
  empty: React.ReactNode;
  back: () => void;
}) {
  const [feed, setFeed] = useState(() => ({
    items: excluded ? [] : first.items ?? [],
    page: first.page,
    next,
    gaps: first.items?.length ? 0 : 1,
  }));
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const footer = useRef<HTMLDivElement>(null);
  const grid = useRef<HTMLDivElement>(null);
  const pending = useRef<AbortController | null>(null);
  const focusIndex = useRef<number | null>(null);
  const items = useMemo(() => excluded ? uniqueTitles(feed.items, excluded) : feed.items, [feed.items, excluded]);

  useEffect(() => () => pending.current?.abort(), []);

  useEffect(() => {
    if (focusIndex.current !== null && !loading) {
      grid.current?.querySelectorAll<HTMLButtonElement>(".open-title")[focusIndex.current]?.focus();
      focusIndex.current = null;
    }
  }, [loading]);

  const append = useCallback(async (keyboard = false) => {
    if (!feed.next || pending.current) return;
    const controller = new AbortController();
    const {signal} = controller;
    pending.current = controller;
    setError("");
    setLoading(true);
    try {
      const client = await authenticatedApiClient(feed.next);
      if (signal.aborted) return;
      const {data, response} = await client.GET("/api/v1/discovery/search", {
        signal, cache: "no-store",
      });
      if (signal.aborted) return;
      if (!data || data.page !== feed.page + 1) throw new Error();
      const fresh = uniqueTitles(data.items ?? [], excluded ? [...excluded, ...feed.items] : feed.items);
      if (keyboard && fresh.length) focusIndex.current = items.length;
      setFeed({
        items: [...feed.items, ...fresh],
        page: data.page,
        next: pageLinks(response).next,
        gaps: fresh.length ? 0 : feed.gaps + 1,
      });
    } catch {
      if (!signal.aborted) setError("Couldn’t load more titles.");
    } finally {
      if (!signal.aborted) {
        pending.current = null;
        setLoading(false);
      }
    }
  }, [feed, excluded, items.length]);

  // Filters can hide every title on a page. Avoid walking hundreds of
  // empty pages without another explicit gesture.
  const paused = feed.gaps >= 3;
  useEffect(() => {
    const node = footer.current;
    if (!node || !feed.next || loading || error || paused || !window.IntersectionObserver) return;
    let active = true;
    const observer = new IntersectionObserver(entries => {
      if (active && entries.some(entry => entry.isIntersecting)) void append();
    }, {rootMargin: "0px 0px 480px"});
    observer.observe(node);
    return () => { active = false; observer.disconnect(); };
  }, [append, feed.next, loading, error, paused]);

  return <div ref={grid} className="title-feed">
    {items.length ? <Shelf {...actions} items={items} mixed={mixed} heading={heading}/> :
      !feed.next ? empty : null}
    {(feed.next || feed.page > 1 && items.length > 0) && (
      <div className="feed-footer" ref={footer}>
        <small role="status">
          {error || (loading ? "Loading more titles…" :
            !feed.next ? "End of results" : paused ? "No new matches on recent pages." :
            items.length === 1 ? "1 title" : items.length + " titles")}
        </small>
        {feed.next && <Button variant="secondary" aria-disabled={loading}
          onClick={e => { if (!loading) void append(e.detail === 0); }}>
          {error ? "Retry" : "Load more"}
        </Button>}
      </div>
    )}
    <FeedTop back={back} />
  </div>;
}

export function Explore({
  onMonitorMovies,
  region, setRegion,
  watch,
  viewer,
  onLibrary,
  notice,
  onRequests,
  ...actions
}: Actions & ActivityProps & { onMonitorMovies?:(selection:import("./monitors").MovieSelection)=>void; region:string; setRegion:(v:string)=>void; watch:WatchlistState; notice: string; onRequests: () => void }) {
  const account=useWatchAccount();
  const [accountExpanded,expandAccount]=useState(false);
  const saved = useSavedSearches();
  const [kind, setKind] = useState<Kind>("movie");
  const [scope, setScope] = useState<Kind | "all">("all");
  const [draft, setDraft] = useState("");
  const [query, setQuery] = useState("");
  const [links, setLinks] = useState<PageLinks>({});
  const [providerRetry, retry] = useState(0);
  const [provider, setProvider] = useState(0);
  const [loadingProviders, setLoadingProviders] = useState(true);
  const [providers, setProviders] = useState<WatchProvider[]>([]);
  const [providerError, setProviderError] = useState("");
  const [result, setResult] = useState<Result>();
  const [extra, setExtra] = useState<Partial<Record<Sort, Media[]>>>({});
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(0);
  const [expanded, expand] = useState(false);
  const [release, setRelease] = useState<Release>("released");
  const [sort, setSort] = useState<Sort>("popular");
  const [year, setYear] = useState(0);
  const [rating, setRating] = useState(0);
  const [genre, setGenre] = useState(0);
  const [filters, toggle] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const root = useRef<HTMLDivElement>(null);
  const searching = !!query;
  const type = searching ? scope : kind;
  const count = [year, rating, genre].filter(Boolean).length;
  const home =
    !searching &&
    !provider &&
    !count &&
    release === "released" &&
    !expanded &&
    sort === "popular";
  const choices = Object.entries({
    ...genres.common,
    ...(type === "all" ? {} : genres[type]),
  }).sort((a, b) => a[1].localeCompare(b[1]));
  function restore(item: Saved) {
    setKind(item.kind === "series" ? "series" : "movie");
    setScope(item.kind);
    setDraft(item.query);
    setQuery(item.query);
    setRegion(item.region);
    setProvider(item.provider_id);
    setRelease(item.release);
    setSort(item.sort);
    setYear(item.year);
    setGenre(item.genre);
    setRating(item.min_rating);
    toggle(false);
    expand(true);
    root.current?.scrollIntoView();
  }
  function search(text: string) {
    setQuery(text.trim());
    expand(false);
    if (text.trim()) setProvider(0);
  }
  function clear() {
    setDraft("");
    search("");
    input.current?.focus();
  }
  function reset() {
    expand(false);
    setYear(0);
    setGenre(0);
    setRating(0);
    setProvider(0);
    setRelease("released");
    setSort("popular");
    setScope("all");
  }
  function chooseProvider(id: number) {
    setProvider(id);
    expand(false);
  }
  useEffect(() => {
    function shortcut(e: KeyboardEvent) {
      if (
        e.key !== "/" ||
        e.ctrlKey ||
        e.metaKey ||
        e.altKey ||
        document.querySelector(
          'dialog[open], [role="dialog"][data-state="open"]',
        ) ||
        (e.target instanceof HTMLElement &&
          e.target.matches("input,textarea,select,[contenteditable]"))
      )
        return;
      e.preventDefault();
      input.current?.focus();
      input.current?.select();
    }
    window.addEventListener("keydown", shortcut);
    return () => window.removeEventListener("keydown", shortcut);
  }, []);
  useEffect(() => {
    if (query === draft.trim()) return;
    const timer = setTimeout(() => search(draft), 300);
    return () => clearTimeout(timer);
  }, [draft, query]);
  useEffect(() => {
    const controller = new AbortController();
    setLoadingProviders(true);
    setProviders([]);
    setProviderError("");
    void (async () => {
      try {
        const c = await authenticatedApiClient();
        const { data, error } = await c.GET(
          "/api/v1/discovery/watch-providers",
          {
            params: { query: { kind, region } },
            cache: "no-store",
            signal: controller.signal,
          },
        );
        if (controller.signal.aborted) return;
        if (data) {
          const items = data.items ?? [];
          setProviders(items);
        } else
          setProviderError(
            error?.detail ?? "Could not load streaming providers.",
          );
      } catch {
        if (!controller.signal.aborted)
          setProviderError("Could not load streaming providers.");
      } finally {
        if (!controller.signal.aborted) setLoadingProviders(false);
      }
    })();
    return () => controller.abort();
  }, [kind, region, providerRetry]);
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    setResult(undefined);
    setError("");
    setExtra({});
    void (async () => {
      try {
        const c = await authenticatedApiClient();
        if (signal.aborted) return;
        const load = (order: Sort) =>
          c.GET("/api/v1/discovery/search", {
            params: {
              query: {
                kind: type,
                query,
                region: provider ? region : undefined,
                provider_id: provider || undefined,
                release,
                year: year || undefined,
                genre: genre || undefined,
                min_rating: rating || undefined,
                sort: query ? "popular" : order,
              },
            },
            cache: "no-store",
            signal,
          });
        const { data, error, response } = await load(sort);
        if (signal.aborted) return;
        if (!data) {
          setError(error?.detail ?? "Could not load titles.");
          return;
        }
        setLinks(pageLinks(response));
        setResult({...data, items: uniqueTitles(data.items ?? [])});
        if (home) {
          for (const order of ["newest", "rating"] as const) {
            void load(order)
              .then(({ data }) => {
                if (!signal.aborted && data)
                  setExtra((prev) => ({ ...prev, [order]: data.items }));
              })
              .catch(() => {
                /* Secondary shelves are optional. */
              });
          }
        }
      } catch {
        if (!signal.aborted) setError("Could not reach the metadata provider.");
      }
    })();
    return () => controller.abort();
  }, [
    type,
    query,
    revision,
    provider,
    region,
    release,
    year,
    genre,
    rating,
    sort,
    home,
  ]);
  const items = result?.items ?? [];
  const activeKind = type === "movie" ? "movies" : "series";
  const service = providers.find((p) => p.id === provider)?.name;
  const heading = query
    ? "Results for “" + query + "”"
    : (release === "upcoming" && sort === "popular"
        ? "Upcoming"
        : sortNames[sort]) +
      (provider
        ? " on " + (service ?? "selected service")
        : sort === "newest"
          ? ""
          : " " + activeKind);
  const disabled = !result || draft.trim() !== query;
  const browse = (order: Sort) => {
    setSort(order);
    expand(true);
    root.current?.scrollIntoView();
  };
  const sections = (["newest", "rating"] as const).map((order, i) => {
    const seen = new Set(
      [...items, ...(i ? (extra.newest ?? []) : [])].map(mediaKey),
    );
    return {
      order,
      titles: extra[order]?.filter((m) => !seen.has(mediaKey(m))) ?? [],
    };
  });
  return (
    <div className="explore" ref={root}>
      <div className="explore-head">
        <h1>Discover</h1>
        <form
          role="search"
          onSubmit={(e) => {
            e.preventDefault();
            search(draft);
          }}
        >
          <Button aria-label="Search">
            <Search size={19} />
          </Button>
          <Input
            ref={input}
            aria-label="Find movies and series"
            placeholder="Search movies and series"
            maxLength={200}
            autoComplete="off"
            value={draft}
            onChange={(e) => {
              setDraft(e.target.value);
              if (!query && genre) setScope(kind);
            }}
            onKeyDown={(e) => {
              if (e.key === "Escape") {
                clear();
                return;
              }
              if (e.key === "ArrowDown" && !disabled) {
                e.preventDefault();
                root.current
                  ?.querySelector<HTMLButtonElement>(".open-title")
                  ?.focus();
              }
            }}
          />
          {draft ? (
            <Button type="button" aria-label="Clear search" onClick={clear}>
              <X size={17} />
            </Button>
          ) : (
            <kbd>/</kbd>
          )}
          <WatchlistImport account={account} onOpen={actions.onOpen} onMonitorMovies={onMonitorMovies} watch={watch}/>
          <SavedSearches store={saved} apply={restore} pending={draft.trim() !== query}
            label={item => {
              const options: Record<number,string> = {...genres.common,...genres.movie,...genres.series};
              const providerName = region === item.region && kind === item.kind
                ? providers.find(p => p.id === item.provider_id)?.name : undefined;
              return [item.genre && (options[item.genre] ?? "Genre " + item.genre),
                item.provider_id && (providerName ?? "Service " + item.provider_id) + " · " + item.region].filter(Boolean).join(" · ");
            }}
            current={{kind:type,query,release,sort:query ? "popular" : sort,region,provider_id:provider,year,genre,min_rating:rating}} />
        </form>
        <Button className="my-requests" onClick={onRequests}>
          View requests <ArrowRight size={15} />
        </Button>
      </div>
      <div className="browse-tools">
        <div className="tabs">
          {(searching
            ? (["all", "movie", "series"] as const)
            : (["movie", "series"] as const)
          ).map((k) => (
            <Button
              key={k}
              className={type === k ? "selected" : ""}
              aria-pressed={type === k}
              onClick={() => {
                if (searching) setScope(k);
                else if (k !== "all") setKind(k);
                setGenre(0);
                expand(false);
              }}
            >
              {k === "movie" ? "Movies" : k === "series" ? "Series" : "All"}
            </Button>
          ))}
        </div>
        <SelectField
          aria-label="Release status"
          value={release}
          onValueChange={(next) => {
            setRelease(next as Release);
            expand(false);
          }}
        >
          {Object.entries(releaseNames).map(([k, v]) => (
            <SelectItem key={k} value={k}>
              {v}
            </SelectItem>
          ))}
        </SelectField>
        <Button
          variant="secondary"
          className="filter-trigger"
          aria-expanded={filters}
          onClick={() => toggle(!filters)}
        >
          <SlidersHorizontal size={16} />
          Filters{count ? " (" + count + ")" : ""}
        </Button>
        {!searching && (
          <SelectField
            aria-label="Sort by"
            value={sort}
            onValueChange={(next) => {
              setSort(next as Sort);
              expand(false);
            }}
          >
            {Object.entries(sortNames).map(([k, v]) => (
              <SelectItem key={k} value={k}>
                {v}
              </SelectItem>
            ))}
          </SelectField>
        )}
        {!home &&
        (count ||
          expanded ||
          release !== "released" ||
          sort !== "popular" ||
          scope !== "all") ? (
          <Button className="reset" onClick={reset}>
            {expanded && !provider && !count && sort === "popular"
              ? "Back to Discover"
              : "Reset"}
          </Button>
        ) : null}
      </div>
      {filters && (
        <div className="filter-panel surface">
          <Label>
            Genre
            <SelectField
              value={genre}
              onValueChange={(next) => {
                setGenre(+next);
              }}
            >
              <SelectItem value={0}>All genres</SelectItem>
              {choices.map(([k, v]) => (
                <SelectItem value={k} key={k}>
                  {v}
                </SelectItem>
              ))}
            </SelectField>
          </Label>
          <Label>
            Premiere year
            <SelectField
              value={year}
              onValueChange={(next) => {
                setYear(+next);
              }}
            >
              <SelectItem value={0}>Any year</SelectItem>
              {Array.from(
                { length: new Date().getUTCFullYear() - 1869 },
                (_, i) => new Date().getUTCFullYear() + 5 - i,
              ).map((y) => (
                <SelectItem key={y} value={y}>
                  {y}
                </SelectItem>
              ))}
            </SelectField>
          </Label>
          <Label>
            TMDB rating
            <SelectField
              value={rating}
              onValueChange={(next) => {
                setRating(+next);
              }}
            >
              <SelectItem value={0}>Any rating</SelectItem>
              {[5, 6, 7, 8, 9].map((r) => (
                <SelectItem key={r} value={r}>
                  {r}+ / 10
                </SelectItem>
              ))}
            </SelectField>
          </Label>
        </div>
      )}
      {!searching && (
        <Streaming
          services={providers}
          selected={provider}
          onSelect={chooseProvider}
          loading={loadingProviders}
          error={providerError}
          retry={() => retry((n) => n + 1)}
          region={region}
          onRegion={(code) => {
            if (code !== region) {
              chooseProvider(0);
              setRegion(code);
              try {
                localStorage.setItem("cask.streaming.region", code);
              } catch {}
            }
          }}
        />
      )}
      {!!provider && !service && !loadingProviders && !providerError && (
        <p className="notice" role="status">This service is no longer listed in {region}. The search still uses this filter.{" "}
          <Button variant="secondary" onClick={() => chooseProvider(0)}>Clear service</Button>
        </p>
      )}
      {notice && (
        <p role="status" className="notice">
          {notice}
        </p>
      )}
      {actions.policy === "disabled" && (
        <p className="notice">Requests are disabled for your account.</p>
      )}
      {home && <HomeActivity onTitle={actions.onOpen} onFind={item=>{
        reset();setScope(item.kind);setRelease("all");setDraft(item.title.slice(0,200));search(item.title.slice(0,200));
        root.current?.scrollIntoView();
      }} viewer={viewer} onLibrary={onLibrary} onRequests={onRequests} notice={notice}/>}
      {error ? (
        <section className="surface access" role="alert">
          <p>{error}</p>
          <Button onClick={() => setRevision((v) => v + 1)}>Try again</Button>
        </section>
      ) : disabled ? (
        <Covers home={home} />
      ) : (
        <>
          {home && <PersonalTitles watch={watch} {...actions}/>}
          {home && account.page?.link_id && <>
            {account.page.problem && <p role="status" className="notice">{account.page.problem} Open Import TMDB list to manage the connection.</p>}
            {account.page.items.length>0?<Shelf {...actions} heading="Your TMDB Watchlist" mixed items={account.page.items}
              expand={accountExpanded?undefined:()=>expandAccount(true)}
              controls={accountExpanded&&<Button className="browse-all" onClick={()=>expandAccount(false)}>Collapse</Button>}/>:
              <p className="muted">Your private TMDB watchlist has no titles to show.</p>}
            {accountExpanded&&account.page.items.length<account.page.total&&<MoreAccountTitles account={account}/>}
          </>}
          {home && <Spotlight items={items} onOpen={actions.onOpen} />}
          {home && <Trending {...actions}/>}
          {home && saved.list?.items.filter(v => v.pinned).map(item =>
            <PersonalShelf key={item.id} item={item} {...actions} expand={() => restore(item)} />
          )}
          {home && items.length > 0 && (
            <Shelf {...actions} items={items} heading={heading} expand={() => browse("popular")}/>
          )}
        </>
      )}
      {home &&
        sections.map(({ order, titles }) =>
          titles.length ? (
            <Shelf
              key={order}
              {...actions}
              items={titles}
              heading={sortNames[order]}
              expand={() => browse(order)}
            />
          ) : null,
        )}
      {!error && !disabled && result && (
        <TitleFeed
          {...actions}
          first={result}
          next={links.next}
          excluded={home ? [...items, ...sections.flatMap(section => section.titles)] : undefined}
          heading={home ? "More " + activeKind : heading}
          mixed={type === "all"}
          back={() => {
            root.current?.scrollIntoView();
            root.current?.querySelector<HTMLButtonElement>(".tabs .selected")?.focus({preventScroll:true});
          }}
          empty={home && items.length ? null : (
            <div className="empty surface">
              <h2>No matching titles</h2>
              <p className="muted">
                {release === "released"
                  ? "Upcoming and undated titles are hidden."
                  : "Try a different title or fewer filters."}
              </p>
              {release === "released" ? (
                <Button
                  variant="secondary"
                  onClick={() => setRelease("all")}
                >
                  Include all dates
                </Button>
              ) : (
                <Button variant="secondary" onClick={reset}>
                  Reset filters
                </Button>
              )}
            </div>
          )}
        />
      )}
      {!searching && (
        <small className="streaming-credit">
          Streaming availability in {region} by{" "}
          <a href="https://www.justwatch.com" target="_blank" rel="noreferrer">
            JustWatch
          </a>
        </small>
      )}
    </div>
  );
}


function PersonalShelf({ item, expand, ...actions }: Actions & { item: Saved; expand: () => void }) {
  const [items, setItems] = useState<Media[]>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    const { kind, query, sort, release, region, provider_id, year, genre, min_rating } = item;
    void (async () => {
      try {
        const api = await authenticatedApiClient();
        const { data } = await api.GET("/api/v1/discovery/search", {
          params: { query: { kind, query, sort, release, region, provider_id, year, genre, min_rating } },
          signal, cache: "no-store",
        });
        if (signal.aborted) return;
        setFailed(!data);
        setItems(data?.items ?? []);
      } catch {
        if (!signal.aborted) { setFailed(true); setItems([]); }
      }
    })();
    return () => controller.abort();
  }, [item]);
  if (!items) return null;
  if (!items.length) return <section className="shelf">
    <div className="shelf-head"><h2>{item.name}</h2><Button onClick={expand}>Open search</Button></div>
    <p className="muted">{failed ? "Could not refresh this shelf." : "No matches on the first page."}</p>
  </section>;
  return <Shelf heading={item.name} items={items} mixed={item.kind === "all"} {...actions} expand={expand} />;
}

function PersonalTitles({watch,...actions}:Actions & {watch:WatchlistState}) {
  const [expanded,setExpanded]=useState(false);
  const [filter,setFilter]=useState("all");
  const all=watch.list?.items??[];
  const today=new Date().toISOString().slice(0,10);
  const items=all.filter(m=>filter==="all"||m.kind===filter||
    (filter==="available"&&m.availability==="on_server")||
    (filter==="upcoming"&&m.release_date&&m.release_date>today));
  if (!all.length) return <WatchlistError watch={watch}/>;
  return <>
    <WatchlistError watch={watch}/>
    <Shelf {...actions} heading="Your Watchlist" mixed items={items}
      expand={expanded?undefined:()=>setExpanded(true)}
      controls={expanded&&<Button className="browse-all" onClick={()=>{setExpanded(false);setFilter("all");}}>Collapse</Button>}
      toolbar={expanded&&<div className="watch-tools">
      <SelectField aria-label="Filter watchlist" value={filter} onValueChange={setFilter}>
        <SelectItem value="all">All titles</SelectItem>
        <SelectItem value="movie">Movies</SelectItem>
        <SelectItem value="series">Series</SelectItem>
        <SelectItem value="available">In library</SelectItem>
        <SelectItem value="upcoming">Upcoming</SelectItem>
      </SelectField>
      <small>{items.length} of {all.length} saved</small>
      <Button variant="secondary" disabled={watch.busy} onClick={watch.refresh}>Refresh</Button>
    </div>}/>
  </>;
}

function Trending(actions:Actions) {
  const [period,setPeriod]=useState<"day"|"week">("day");
  const [expanded,setExpanded]=useState(false);
  const [items,setItems]=useState<Media[]>();
  const [attempt,retry]=useState(0);
  const [failed,setFailed]=useState(false);
  useEffect(()=>{
    const controller=new AbortController();
    const signal=controller.signal;
    setFailed(false);
    void (async()=>{
      try {
        const api=await authenticatedApiClient();
        const {data}=await api.GET("/api/v1/discovery/trending",{params:{query:{window:period}},signal});
        if(signal.aborted)return;
        if(!data)throw new Error();
        setItems(data.items??[]);
      }catch{
        if(!signal.aborted)setFailed(true);
      }
    })();
    return ()=>controller.abort();
  },[period,attempt]);
  const controls=<>
    <div className="trend-switch" role="group" aria-label="Trending period">
      {(["day","week"] as const).map(p=><Button key={p} aria-pressed={p===period} onClick={()=>{
        if(p!==period){setItems(undefined);setPeriod(p);}
      }}>{p==="day"?"Today":"Week"}</Button>)}
    </div>
    {expanded&&<Button className="browse-all" onClick={()=>setExpanded(false)}>Collapse</Button>}
  </>;
  if(!items?.length)return <section className="shelf" aria-label="Trending">
    <div className="shelf-head"><h2>Trending</h2>{controls}</div>
    {failed?<Button variant="secondary" onClick={()=>retry(n=>n+1)}>Retry trending titles</Button>:
      <small className="muted">{items?"No trending titles found.":"Loading trending titles…"}</small>}
  </section>;
  return <Shelf key={period} {...actions} items={items} heading="Trending" mixed controls={controls}
    expand={expanded?undefined:()=>setExpanded(true)}/>;
}
