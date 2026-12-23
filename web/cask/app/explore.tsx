"use client";
import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Covers } from "./skeletons";

import { useEffect, useState, useRef, type CSSProperties } from "react";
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
  Globe,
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

function Shelf({
  items,
  heading,
  expand,
  requested,
  policy,
  onOpen,
  mixed,
}: {
  items: Media[];
  heading: string;
  expand?: () => void;
  mixed?: boolean;
} & Actions) {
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
      <div ref={rail} className={expand ? "covers rail" : "covers"}>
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

export function Explore({
  notice,
  onRequests,
  ...actions
}: Actions & { notice: string; onRequests: () => void }) {
  const [kind, setKind] = useState<Kind>("movie");
  const [scope, setScope] = useState<Kind | "all">("all");
  const [draft, setDraft] = useState("");
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(1);
  const [region, setRegion] = useState("US");
  const [regionDraft, setRegionDraft] = useState("US");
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
  const count = [year, rating, genre, provider].filter(Boolean).length;
  const home =
    !searching &&
    !count &&
    release === "released" &&
    !expanded &&
    sort === "popular";
  const choices = Object.entries({
    ...genres.common,
    ...(type === "all" ? {} : genres[type]),
  }).sort((a, b) => a[1].localeCompare(b[1]));
  function search(text: string) {
    setQuery(text.trim());
    setPage(1);
    expand(false);
    if (text.trim()) setProvider(0);
  }
  function clear() {
    setDraft("");
    search("");
    input.current?.focus();
  }
  function reset() {
    setPage(1);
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
    setPage(1);
    expand(false);
  }
  useEffect(() => {
    function shortcut(e: KeyboardEvent) {
      if (
        e.key !== "/" ||
        e.ctrlKey ||
        e.metaKey ||
        e.altKey ||
        document.querySelector("dialog[open]") ||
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
        if (data) setProviders(data.items ?? []);
        else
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
  }, [kind, region]);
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
                page,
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
        const { data, error } = await load(sort);
        if (signal.aborted) return;
        if (!data) {
          setError(error?.detail ?? "Could not load titles.");
          return;
        }
        setResult(data);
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
    page,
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
    setPage(1);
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
                setProvider(0);
                setPage(1);
                expand(false);
              }}
            >
              {k === "movie" ? "Movies" : k === "series" ? "Series" : "All"}
            </Button>
          ))}
        </div>
        <NativeSelect
          aria-label="Release status"
          value={release}
          onChange={(e) => {
            setRelease(e.target.value as Release);
            setPage(1);
            expand(false);
          }}
        >
          {Object.entries(releaseNames).map(([k, v]) => (
            <NativeSelectOption key={k} value={k}>
              {v}
            </NativeSelectOption>
          ))}
        </NativeSelect>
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
          <NativeSelect
            aria-label="Sort by"
            value={sort}
            onChange={(e) => {
              setSort(e.target.value as Sort);
              setPage(1);
              expand(false);
            }}
          >
            {Object.entries(sortNames).map(([k, v]) => (
              <NativeSelectOption key={k} value={k}>
                {v}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        )}
        {!home &&
        (count ||
          expanded ||
          release !== "released" ||
          sort !== "popular" ||
          scope !== "all") ? (
          <Button className="reset" onClick={reset}>
            {expanded && !count && sort === "popular"
              ? "Back to Discover"
              : "Reset"}
          </Button>
        ) : null}
      </div>
      {filters && (
        <div className="filter-panel surface">
          <Label>
            Genre
            <NativeSelect
              value={genre}
              onChange={(e) => {
                setGenre(+e.target.value);
                setPage(1);
              }}
            >
              <NativeSelectOption value={0}>All genres</NativeSelectOption>
              {choices.map(([k, v]) => (
                <NativeSelectOption value={k} key={k}>
                  {v}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </Label>
          <Label>
            Premiere year
            <NativeSelect
              value={year}
              onChange={(e) => {
                setYear(+e.target.value);
                setPage(1);
              }}
            >
              <NativeSelectOption value={0}>Any year</NativeSelectOption>
              {Array.from(
                { length: new Date().getUTCFullYear() - 1869 },
                (_, i) => new Date().getUTCFullYear() + 5 - i,
              ).map((y) => (
                <NativeSelectOption key={y}>{y}</NativeSelectOption>
              ))}
            </NativeSelect>
          </Label>
          <Label>
            TMDB rating
            <NativeSelect
              value={rating}
              onChange={(e) => {
                setRating(+e.target.value);
                setPage(1);
              }}
            >
              <NativeSelectOption value={0}>Any rating</NativeSelectOption>
              {[5, 6, 7, 8, 9].map((r) => (
                <NativeSelectOption key={r} value={r}>
                  {r}+ / 10
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </Label>
          {!searching && (
            <Label>
              Streaming service
              <NativeSelect
                value={provider}
                onChange={(e) => chooseProvider(+e.target.value)}
              >
                <NativeSelectOption value={0}>Any service</NativeSelectOption>
                {providers.map((p) => (
                  <NativeSelectOption key={p.id} value={p.id}>
                    {p.name}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            </Label>
          )}
        </div>
      )}
      {notice && (
        <p role="status" className="notice">
          {notice}
        </p>
      )}
      {actions.policy === "disabled" && (
        <p className="notice">Requests are disabled for your account.</p>
      )}
      {error ? (
        <section className="surface access" role="alert">
          <p>{error}</p>
          <Button onClick={() => setRevision((v) => v + 1)}>Try again</Button>
        </section>
      ) : disabled ? (
        <Covers home={home} />
      ) : (
        <>
          {home && <Spotlight items={items} onOpen={actions.onOpen} />}
          <div aria-live="polite">
            {items.length ? (
              <Shelf
                {...actions}
                items={items}
                mixed={type === "all"}
                heading={heading}
                expand={home ? () => browse("popular") : undefined}
              />
            ) : (
              <div className="empty surface">
                <h2>
                  No matching titles
                  {(result?.totalPages ?? 0) > 1 ? " on this page" : ""}
                </h2>
                <p className="muted">
                  {release === "released"
                    ? "Upcoming and undated titles are hidden."
                    : "Try a different title or fewer filters."}
                </p>
                {release === "released" ? (
                  <Button
                    variant="secondary"
                    onClick={() => {
                      setRelease("all");
                      setPage(1);
                    }}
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
          </div>
          {!home && result && (result.totalPages > 1 || page > 1) && (
            <div className="pagination">
              <span className="muted">
                Page {page} of {Math.max(result.totalPages, 1)}
              </span>
              <div>
                {[-1, 1].map((d) => (
                  <Button
                    key={d}
                    variant="secondary"
                    disabled={d < 0 ? page === 1 : page >= result.totalPages}
                    onClick={() => {
                      setPage(page + d);
                      root.current?.scrollIntoView();
                    }}
                  >
                    {d < 0 ? "Previous" : "Next"}
                  </Button>
                ))}
              </div>
            </div>
          )}
        </>
      )}
      {!searching && (
        <section className="discover-streaming" aria-label="Streaming catalogs">
          <div className="streaming-header">
            <h2>Streaming services</h2>
            <details className="region-details">
              <summary>
                <Globe size={15} aria-hidden="true" />
                {region}
              </summary>
              <form
                className="region-form"
                onSubmit={(e) => {
                  e.preventDefault();
                  setProvider(0);
                  setPage(1);
                  setRegion(regionDraft.toUpperCase());
                  e.currentTarget.closest("details")?.removeAttribute("open");
                }}
              >
                <Label>
                  Region{" "}
                  <Input
                    aria-label="Streaming region"
                    value={regionDraft}
                    maxLength={2}
                    pattern="[A-Za-z]{2}"
                    required
                    onChange={(e) =>
                      setRegionDraft(e.target.value.toUpperCase())
                    }
                  />
                </Label>
                <Button variant="secondary">Apply region</Button>
              </form>
            </details>
          </div>
          <div className="provider-strip">
            <Button
              className="provider-option"
              aria-pressed={provider === 0}
              onClick={() => chooseProvider(0)}
            >
              All services
            </Button>
            {loadingProviders &&
              Array.from({ length: 8 }, (_, i) => (
                <Skeleton
                  key={i}
                  aria-hidden
                  style={{ height: 36, flex: "0 0 110px" }}
                />
              ))}
            {providers.slice(0, 10).map((p) => (
              <Button
                className="provider-option"
                key={p.id}
                aria-pressed={provider === p.id}
                onClick={() => chooseProvider(p.id)}
              >
                {p.logo_url && (
                  <img
                    src={p.logo_url}
                    alt=""
                    loading="lazy"
                    referrerPolicy="no-referrer"
                  />
                )}
                {p.name}
              </Button>
            ))}
            {providers.length > 10 && (
              <NativeSelect
                className="more-providers"
                aria-label="More streaming services"
                value={
                  providers.slice(10).some((p) => p.id === provider)
                    ? provider
                    : 0
                }
                onChange={(e) => chooseProvider(Number(e.target.value))}
              >
                <NativeSelectOption value={0}>More services</NativeSelectOption>
                {providers.slice(10).map((p) => (
                  <NativeSelectOption key={p.id} value={p.id}>
                    {p.name}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            )}
          </div>
          <small className="streaming-credit">
            Availability in {region} ·{" "}
            <a
              href="https://www.justwatch.com"
              target="_blank"
              rel="noreferrer"
            >
              JustWatch
            </a>
          </small>
          {providerError && (
            <p className="notice error" role="status">
              {providerError}
            </p>
          )}
        </section>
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
    </div>
  );
}
