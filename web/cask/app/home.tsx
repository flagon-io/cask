"use client";
import { SelectField, SelectItem } from "@/components/ui/select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Badge } from "@/components/ui/badge";
import { Card } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableHeader,
  TableRow,
  TableBody,
  TableCell,
  TableHead,
} from "@/components/ui/table";
import { ExploreSkeleton, Rows, SignInSkeleton } from "./skeletons";
import { LibraryRules } from "./library-rules";
import { ContinueWatching, ViewingHistory } from "./continue-watching";
import { WatchProvider } from "./watch-session";
import { PlaybackAccess } from "./playback";
import { MediaSignIn } from "./media-sign-in";
import { PlexButton } from "./plex-button";

import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { authClient } from "@/lib/auth-client";
import { MIN_PASSWORD_LENGTH } from "@/lib/password-policy";
import {
  apiClient,
  authenticatedApiClient,
  pageLinks,
} from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import Connections from "./connections";
import Members from "./members";
import Permissions from "./permissions";
import { Blocklist } from "./blocklist";
import { ProfileSettings } from "./quality-fields";
import Notifications from "./notifications";
import Automation from "./automation";
import Acquisition from "./acquisition";
import VPN from "./vpn";
import Setup from "./setup";
import Discovery, { Requests } from "./discovery";
import { SystemHealth } from "./system-health";
import { CompareLibraries } from "./compare-libraries";
import { Wanted } from "./monitors";
import { LibrarySkeleton, PosterGrid } from "./library-art";
import {
  useLibraryNavigation,
  type LibrarySort,
} from "./library-navigation";
import { LibraryScroll, refreshWindow, type LibraryWindow } from "./library-scroll";
import { LibraryMatches } from "./library-matches";
import { LibraryUpgrades } from "./library-upgrades";
import { RestrictedLibrary } from "./restricted-library";
import { MediaFolders } from "./media-folders";
import { VideoIndex } from "./video-index";
import { LocalImports } from "./local-imports";
import { LocalCollections } from "./local-collections";
import { SubtitleQueue } from "./subtitle-queue";
import { LibraryDetails, Players } from "./library-details";
import { Brand, Sidebar, SettingsHome, isSettings, type View } from "./shell";
import {
  ScanSearch,
  Film,
  RefreshCw,
  Search,
  AlertCircle,
  LayoutGrid,
  List,
  X,
} from "lucide-react";

const pageSize = 36;

const views: View[] = [
  "discover",
  "library",
  "requests",
  "blocklist",
  "wanted",
  "activity",
  "settings",
  "health",
  "comparison",
  "connections",
  "acquisition",
  "vpn",
  "members",
  "permissions",
  "automation",
  "profiles",
  "notifications",
  "setup",
];
function linkedTransfer() {
  return typeof window === "undefined" ? "" : /^#activity\/([a-f0-9]{64})$/.exec(window.location.hash)?.[1] ?? "";
}
function currentView(admin: boolean) {
  if (typeof window === "undefined") return "discover";
  if (admin && linkedTransfer()) return "activity";
  const candidate = window.location.hash.slice(1) as View;
  if (!views.includes(candidate)) return "discover";
  return admin ||
    (!isSettings(candidate) &&
      candidate !== "activity" &&
      candidate !== "blocklist" && candidate !== "wanted")
    ? candidate
    : "discover";
}
function WorkspaceSkeleton() {
  // The server cannot see the URL fragment. Keep the first render neutral
  // until the browser resolves the requested workspace.
  const [view, setView] = useState<View>();
  const [compact, setCompact] = useState(false);
  useLayoutEffect(() => {
    setView(currentView(true));
    try {
      setCompact(localStorage.getItem("cask.sidebar") === "compact");
    } catch {}
  }, []);

  return (
    <div className="workspace">
      <aside className="sidebar" aria-hidden data-compact={compact}>
        <div className="sidebar-head">
          <Brand />
        </div>
        <div className="loading-rail">
          {[92, 75, 88, 67, 84, 78].map((w) => (
            <Skeleton key={w} style={{ width: w + "%", height: 15 }} />
          ))}
        </div>
      </aside>
      <main className="library discovery-page">
        {view === "discover" ? (
          <ExploreSkeleton />
        ) : view === "library" ? (
          <LibrarySkeleton />
        ) : (
          <>
            <div className="heading-row" aria-hidden>
              <div>
                <Skeleton style={{ width: 130, height: 26 }} />
                <Skeleton style={{ width: 160, height: 12, marginTop: 12 }} />
              </div>
            </div>
            <Rows
              label="Loading page"
              count={6}

              posters={view === "requests" || view === "wanted"}
            />
          </>
        )}
      </main>
    </div>
  );
}

const accessDelays = [350, 1300, 3600];

function accessDelay(attempt: number) {
  return accessDelays[attempt] + Math.floor(Math.random() * 250);
}

function AccessUnavailable({retry}: {retry: () => void}) {
  return (
    <main className="login">
      <div className="login-layout">
        <div className="login-brand"><Brand /></div>
        <Card className="login-panel">
          <h1>Account check unavailable</h1>
          <p className="login-description" role="alert">
            Cask couldn’t verify your access. Retry to return to this page.
          </p>
          <Button className="full" onClick={retry}>Retry access check</Button>
          <Button className="full" variant="secondary" onClick={()=>void authClient.signOut()}>Sign out</Button>
        </Card>
      </div>
    </main>
  );
}

function Library({
  name,
  subject,
  email,
  firstRun,
  offerLink,
}: {
  name: string;
  subject: string;
  email: string;
  firstRun: boolean;
  offerLink: boolean;
}) {
  const [matching,setMatching]=useState<true | {item:components["schemas"]["Item"]; refresh?:boolean}>();
  const [openAccount] = useState(offerLink);
  const [attention,setAttention] = useState(false);
  const [feed, setFeed] = useState<LibraryWindow>();
  const rendered = feed?.browse;
  const inventory = feed?.inventory;
  const links = feed?.links ?? {};
  const [continuous, setContinuous] = useState(true);
  const [historyRevision, refreshHistory] = useState(0);
  const [error, setError] = useState("");
  const [forbidden, setForbidden] = useState(false);
  const [loading, setLoading] = useState(true);
  const [grid, setGrid] = useState(true);
  useLayoutEffect(() => {
    try {
      setContinuous(localStorage.getItem("cask.library.paging") !== "pages");
      setGrid(localStorage.getItem("cask.library.view") !== "list");
    } catch {}
  }, []);
  function changeView(poster: boolean) {
    setGrid(poster);
    try {
      localStorage.setItem("cask.library.view", poster ? "posters" : "list");
    } catch {}
  }
  const [revision, setRevision] = useState(0);
  const [copied, setCopied] = useState(false);
  const [catalog, allowCatalog] = useState(false);
  const [playback, allowPlayback] = useState(false);
  const [admin, setAdmin] = useState(false);
  const [view, setView] = useState<View>(() => currentView(true));
  const [transfer, setTransfer] = useState(linkedTransfer);
  const [onboarding, setOnboarding] = useState(firstRun);
  const [identityLoaded, setIdentityLoaded] = useState(false);
  const [identityFailed, setIdentityFailed] = useState(false);
  const [identityRevision, retryIdentity] = useState(0);
  const navigation = useLibraryNavigation(
    view === "library" && identityLoaded,
    rendered,
  );
  const { browse, draft, setDraft, change, selectedItem, resumeTrack, open } =
    navigation;
  const { query, player, kind, genre, sort, page } = browse;
  const stale = rendered !== browse;
  const hadDetails = useRef(false);
  useEffect(() => {
    if (hadDetails.current && !selectedItem && playback && view === "library")
      refreshHistory((value) => value + 1);
    hadDetails.current = !!selectedItem;
  }, [selectedItem, playback, view]);
  const [permissionSubject, setPermissionSubject] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    const {signal} = controller;
    let timer: ReturnType<typeof setTimeout>;
    let attempt = 0;
    let refreshedToken = false;
    async function verify() {
      let status = 0;
      try {
        const client = await authenticatedApiClient();
        if (signal.aborted) return;
        const {data, response} = await client.GET("/api/v1/me", {
          cache: "no-store",
          signal: AbortSignal.any([signal, AbortSignal.timeout(8000)]),
        });
        if (signal.aborted) return;
        if (data && data.subject === subject && typeof data.admin === "boolean") {
          setView(currentView(data.admin));
          setAdmin(data.admin);
          allowCatalog(data.catalogAccess === true);
          allowPlayback(data.playback_access === true);
          setIdentityLoaded(true);
          return;
        }
        status = response.status;
      } catch {
        if (signal.aborted) return;
      }
      // A failed identity read says nothing about the account's role.
      // A 401 invalidates the token lease. Allow the gateway's five-second
      // key refresh interval to pass before trying one fresh token.
      const refresh = status === 401 && !refreshedToken;
      if (attempt === accessDelays.length || !(refresh || !status || status === 408 || status >= 500)) {
        setIdentityFailed(true);
        return;
      }
      if (refresh) refreshedToken = true;
      const delay = refresh ? 5100 + Math.floor(Math.random() * 250) : accessDelay(attempt);
      attempt++;
      timer = setTimeout(verify, delay);
    }
    void verify();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [subject, identityRevision]);

  useEffect(() => {
    if (view !== "library" || !identityLoaded) return;
    const controller = new AbortController();
    setLoading(true);
    setError("");
    setForbidden(false);
    void (async () => {
      try {
        const client = await authenticatedApiClient(page);
        const { data, response } = await client.GET(
          "/api/v1/catalog/inventory",
          {
            params: {
              query: {
                continue_watching: true,
                viewing_history: true,
                group_titles: true,
                player: player || undefined,
                query: query || undefined,
                kind: kind || undefined,
                limit: pageSize,
                genre: genre || undefined,
                sort: sort || undefined,
              },
            },
            cache: "no-store",
            signal: controller.signal,
          },
        );
        if (controller.signal.aborted) return;
        if (response.status === 403) setForbidden(true);
        else if (page && response.status === 422) change({}, "replace");
        else if (!response.ok || !data)
          setError(
            "Could not load the inventory. Check the catalog service and try again.",
          );
        else {
          const navigation = pageLinks(response);
          setFeed(old => refreshWindow(old, { inventory:data, links:navigation, browse, revision }));
          if (page && !data.items?.length)
            change({ page: navigation.prev }, "replace");
        }
      } catch {
        if (!controller.signal.aborted)
          setError("The catalog could not be reached. Try again.");
      } finally {
        if (!controller.signal.aborted) setLoading(false);
      }
    })();
    return () => controller.abort();
  }, [view, browse, revision, historyRevision, change, identityLoaded]);

  useEffect(() => {
    if (!identityLoaded || onboarding) return;
    function sync() {
      setView(currentView(admin));
      const id = admin ? linkedTransfer() : "";
      setTransfer(id);
      if (id) window.scrollTo({ top: 0, behavior: "instant" });
    }
    sync();
    window.addEventListener("hashchange", sync);
    window.addEventListener("popstate", sync);
    return () => {
      window.removeEventListener("hashchange", sync);
      window.removeEventListener("popstate", sync);
    };
  }, [identityLoaded, admin, onboarding]);

  const sources = inventory?.sources ?? [];
  const localLibrary = inventory?.local_library || sources.some(s => s.kind === "local");
  const players = sources.filter((s) => s.has_player);
  const items = inventory?.items ?? [];
  const connected = sources.filter((s) => s.status === "connected");
  const sourceNames = new Map(sources.map((s) => [s.id, s.name]));
  const mediaServer = (sourceId: string) =>
    sources.some(
      (s) =>
        s.id === sourceId &&
        (s.kind === "plex" || s.kind === "jellyfin" || s.kind === "emby"),
    );
  const selectedIndex =
    selectedItem && !navigation.parent
      ? items.findIndex((entry) => entry.id === selectedItem.id)
      : -1;
  function browseGenre(genre: string) {
    change({ genre, kind: "", query: "", player: "" });
  }
  const reload = () => setRevision((value) => value + 1);

  function restartLibrary(scroll: boolean) {
    setContinuous(scroll);
    try {
      localStorage.setItem("cask.library.paging", scroll ? "scroll" : "pages");
    } catch {}
    if (page) change({}, "replace");
    else reload();
    window.scrollTo({ top: 0, behavior: "instant" });
  }

  function navigate(next: View, showAttention=false) {
    setAttention(next==="wanted" && showAttention);
    if (next === "permissions") setPermissionSubject("");
    setTransfer("");
    setView(next);
    if (window.location.hash !== `#${next}`)
      window.history.pushState(null, "", `#${next}`);
    window.scrollTo({ top: 0, behavior: "instant" });
  }
  if (identityFailed) return <AccessUnavailable retry={() => {
    setIdentityFailed(false);
    retryIdentity(v => v + 1);
  }}/>;
  if (onboarding && !identityLoaded)
    return (
      <main className="login">
        <div className="login-layout">
          <Brand />
          <p role="status" className="muted">
            Preparing your account…
          </p>
        </div>
      </main>
    );
  if (!identityLoaded) return <WorkspaceSkeleton />;
  if ((onboarding || view === "setup") && admin)
    return (
      <div className="onboarding-shell">
        <div className="onboarding-brand">
          <Brand />
        </div>
        <Setup
          subject={subject}
          onFinish={() => {
            setOnboarding(false);
            navigate(onboarding ? "discover" : "settings");
          }}
          onChanged={reload}
        />
      </div>
    );
  return (
    <PlaybackAccess.Provider value={{allowed: playback, admin}}>
      <WatchProvider>
      <div className="workspace">
        <Sidebar
          openAccount={openAccount}
          view={view}
          admin={admin}
          email={email}
          onNavigate={navigate}
          onSignOut={() => void authClient.signOut()}
        />
        {view === "settings" && admin ? (
          <SettingsHome onNavigate={navigate} />
        ) : view === "health" && admin ? (
          <SystemHealth navigate={navigate} />
        ) : view === "comparison" && admin ? (
          <CompareLibraries onConnections={() => navigate("connections")} />
        ) : view === "blocklist" && admin ? (
          <Blocklist />
        ) : view === "wanted" && admin ? (
          <Wanted initialAttention={attention}
            onSources={() => navigate("acquisition")}
            onDiscover={() => navigate("discover")}
          />
        ) : view === "discover" ? (
          <Discovery
            viewer={{subject,admin,catalog,name}}
            onLibrary={(item) => {
              navigate("library");
              change({sort:"added",query:"",kind:"",player:"",genre:""}, "replace");
              if (item) open(item);
            }}
            onWanted={() => navigate("wanted")}
            onSources={() => navigate("acquisition")}
            onRequests={() => navigate("requests")}
          />
        ) : view === "requests" ? (
          <Requests
            onWanted={() => navigate("wanted")}
            onSources={() => navigate("acquisition")}
            admin={admin}
            subject={subject}
            onManagePermissions={(id) => {
              setPermissionSubject(id);
              setView("permissions");
              window.history.pushState(null, "", "#permissions");
            }}
          />
        ) : view === "members" && admin ? (
          <Members subject={subject} onDefaults={() => navigate("permissions")} />
        ) : view === "permissions" && admin ? (
          <Permissions initialSubject={permissionSubject} />
        ) : view === "profiles" && admin ? (
          <ProfileSettings/>
        ) : view === "automation" && admin ? (
          <Automation
            onSources={() => navigate("acquisition")}
            onConnections={() => navigate("connections")}
            onRequests={() => navigate("requests")}
          />
        ) : view === "activity" && admin ? (
          <Acquisition
            key={transfer}
            transfer={transfer}
            mode="activity"
            onSettings={() => navigate("acquisition")}
          />
        ) : view === "vpn" && admin ? (
          <VPN />
        ) : view === "acquisition" && admin ? (
          <Acquisition mode="settings" />
        ) : view === "notifications" && admin ? (
          <Notifications />
        ) : view === "connections" && admin ? (
          <Connections onChanged={reload} />
        ) : (
          <main className="library library-page">
            <div className="heading-row">
              <div className="library-count">
                <h1>Library</h1>
                <span aria-live="polite">
                  {inventory && inventory.total.toLocaleString() + " matching"}
                </span>
              </div>
              <div
                className="layout-picker"
                role="group"
                aria-label="Library view"
              >
                {admin && !forbidden && <RestrictedLibrary key={subject}/>}
                {admin && sources.some((s)=>s.kind==="local") && (
                  <Button variant="ghost" aria-label="Match local titles" title="Match local titles" onClick={()=>setMatching(true)}>
                    <ScanSearch size={17}/>
                  </Button>
                )}
                <Button
                  variant="ghost"
                  aria-label="Refresh library"
                  title="Refresh"
                  onClick={reload}
                  disabled={loading}
                >
                  <RefreshCw size={16} />
                </Button>
                <Button
                  variant="ghost"
                  aria-label="Poster view"
                  title="Posters"
                  aria-pressed={grid}
                  onClick={() => changeView(true)}
                >
                  <LayoutGrid size={16} />
                </Button>
                <Button
                  variant="ghost"
                  aria-label="List view"
                  title="List"
                  aria-pressed={!grid}
                  onClick={() => changeView(false)}
                >
                  <List size={18} />
                </Button>
              </div>
            </div>
            {!forbidden && localLibrary && <MediaFolders key={subject+"-media"} admin={admin}
              lastScan={inventory?.video_scan} onScan={loading || stale || selectedItem ? undefined : reload} />}
            {admin && !forbidden && localLibrary && <LocalCollections key={subject} />}
            {forbidden ? (
              <section className="surface access">
                <h2>Catalog access required</h2>
                <p className="muted">
                  Ask your Cask administrator to add your account ID to{" "}
                  <code>CASK_CATALOG_VIEWERS</code> and recreate the API
                  container.
                </p>
                <div className="copy-row">
                  <code>{subject}</code>
                  <Button
                    variant="secondary"
                    onClick={async () => {
                      try {
                        await navigator.clipboard.writeText(subject);
                        setCopied(true);
                      } catch {
                        setCopied(false);
                      }
                    }}
                  >
                    {copied ? "Copied" : "Copy ID"}
                  </Button>
                </div>
                <Button onClick={reload}>Check access</Button>
              </section>
            ) : error ? (
              <section className="surface access" role="alert">
                <h2>Inventory unavailable</h2>
                <p>{error}</p>
                <Button onClick={reload}>Try again</Button>
              </section>
            ) : loading && !inventory ? (
              grid ? (
                <LibrarySkeleton />
              ) : (
                <Rows label="Loading inventory" count={7} toolbar />
              )
            ) : inventory ? (
              <>
                {sources.length > connected.length && (
                  <div className="library-warning">
                    <AlertCircle size={18} />
                    <span>
                      Some sources are unavailable. Titles may be missing from
                      your library.
                    </span>
                    {admin && (
                      <Button
                        variant="secondary"
                        onClick={() => navigate("connections")}
                      >
                        Review connections
                      </Button>
                    )}
                  </div>
                )}
                {playback && inventory.history_unavailable && (
                  <p className="library-warning" role="status">
                    Watch history is unavailable. Refresh to try again.
                  </p>
                )}
                {!stale &&
                  playback &&
                  !!inventory.continue_watching?.length && (
                    <ContinueWatching
                      entries={inventory.continue_watching}
                      onPlay={({ item, track }) => {
                        open(item, track.id);
                      }}
                    />
                  )}
                {!stale && playback && !!inventory.viewing_history?.length && (
                  <ViewingHistory key={subject} entries={inventory.viewing_history} />
                )}
                <section aria-label="Library titles" aria-busy={loading}>
                  <div className="library-tools">
                    {admin && !forbidden && sources.some(s=>s.kind==="local") && <><SubtitleQueue key={subject} subject={subject}/><LibraryUpgrades /></>}
                    {admin && !forbidden && localLibrary && <><LocalImports key={"imports-"+subject} /><VideoIndex key={"files-"+subject} /></>}
                    <div className="tabs" role="group" aria-label="Media type">
                      {(
                        [
                          ["", "All"],
                          ["movie", "Movies"],
                          ["series", "Series"],
                        ] as const
                      ).map(([value, name]) => (
                        <Button
                          key={name}
                          className={kind === value ? "selected" : ""}
                          aria-pressed={kind === value}
                          onClick={() => change({ kind: value })}
                        >
                          {name}
                        </Button>
                      ))}
                    </div>
                    <form
                      className="search"
                      onSubmit={(event) => {
                        event.preventDefault();
                        change({ query: draft.trim() });
                      }}
                    >
                      <div className="search-field">
                        <Button
                          type="submit"
                          aria-label="Search"
                          variant="ghost"
                        >
                          <Search size={16} />
                        </Button>
                        <Input
                          aria-label="Search titles"
                          placeholder="Search titles"
                          value={draft}
                          maxLength={200}
                          onChange={(e) => setDraft(e.target.value)}
                        />
                      </div>
                      {draft && (
                        <Button
                          type="button"
                          variant="ghost"
                          aria-label="Clear title search"
                          onClick={() => {
                            change({ query: "" });
                          }}
                        >
                          <X size={16} />
                        </Button>
                      )}
                    </form>
                    <div className="library-filters">
                      {(players.length > 0 || player) && (
                        <SelectField
                          aria-label="Filter by player"
                          value={player}
                          onValueChange={(next) => {
                            change({ player: next });
                          }}
                        >
                          <SelectItem value="">All sources</SelectItem>
                          {player && !players.some((v) => v.id === player) && (
                            <SelectItem value={player} disabled>
                              Player unavailable
                            </SelectItem>
                          )}
                          {players.map((v) => (
                            <SelectItem key={v.id} value={v.id}>
                              {v.name}
                            </SelectItem>
                          ))}
                        </SelectField>
                      )}
                      {(!!inventory.genres?.length || !!genre) && (
                        <SelectField
                          aria-label="Library genre"
                          value={genre}
                          onValueChange={(v) => {
                            change({ genre: v });
                          }}
                        >
                          <SelectItem value="">All genres</SelectItem>
                          {genre && !inventory.genres?.includes(genre) && (
                            <SelectItem value={genre}>{genre}</SelectItem>
                          )}
                          {inventory.genres?.map((g) => (
                            <SelectItem value={g} key={g}>
                              {g}
                            </SelectItem>
                          ))}
                        </SelectField>
                      )}
                      <SelectField
                        aria-label="Sort library"
                        value={sort}
                        onValueChange={(v) => {
                          change({ sort: v as LibrarySort });
                        }}
                      >
                        <SelectItem value="">Title A–Z</SelectItem>
                        <SelectItem value="title_desc">Title Z–A</SelectItem>
                        <SelectItem value="recent">Recent</SelectItem>
                        <SelectItem value="added">Recently added</SelectItem>
                        <SelectItem value="year_desc">Newest</SelectItem>
                        <SelectItem value="year_asc">Oldest</SelectItem>
                      </SelectField>
                    </div>
                  </div>
                  {!forbidden && <LibraryRules household admin={admin} key={"household-"+subject} browse={browse} apply={next => change(next)} pending={loading || stale || draft.trim() !== browse.query}/>}
                  {!forbidden && <LibraryRules key={subject} browse={browse} apply={next => change(next)} pending={loading || stale || draft.trim() !== browse.query}/>}
                  {stale ? (
                    grid ? (
                      <LibrarySkeleton tools={false} />
                    ) : (
                      <Rows label="Loading titles" count={7} />
                    )
                  ) : items.length ? (
                    grid ? (
                      <PosterGrid items={items} open={open} />
                    ) : (
                      <div className="surface table-section">
                        <Table>
                          <TableHeader>
                            <TableRow>
                              <TableHead>Title</TableHead>
                              <TableHead>Availability</TableHead>
                              <TableHead>Source</TableHead>
                            </TableRow>
                          </TableHeader>
                          <TableBody>
                            {items.map((item) => (
                              <TableRow key={item.id}>
                                <TableCell>
                                  <Button
                                    className="title-link"
                                    onClick={() => open(item)}
                                  >
                                    {item.title}
                                  </Button>
                                  <small>
                                    {item.kind === "movie" ? "Movie" : "Series"}
                                    {item.year ? ` · ${item.year}` : ""}
                                  </small>
                                  <Players
                                    links={
                                      player
                                        ? item.players?.filter(
                                            (v) => v.source_id === player,
                                          )
                                        : item.players
                                    }
                                    choose={() => open(item)}
                                  />
                                </TableCell>
                                <TableCell data-label="Availability">
                                  <Badge
                                    className={`${mediaServer(item.sourceId) || item.fileState === "has_files" ? "good" : item.fileState === "no_files" ? "warn" : ""}`}
                                  >
                                    {mediaServer(item.sourceId)
                                      ? "On server"
                                      : item.fileState === "has_files"
                                        ? item.kind === "series"
                                          ? `${item.fileCount ?? 0} ${item.sourceId === "cask:library" ? "files" : "episodes"}`
                                          : "Available"
                                        : item.fileState === "no_files"
                                          ? "Missing"
                                          : "Unknown"}
                                  </Badge>
                                </TableCell>
                                <TableCell data-label="Source">
                                  {item.other_sources?.length ? (
                                    <Button
                                      className="library-sources"
                                      variant="ghost"
                                      aria-label={`Show all sources for ${item.title}`}
                                      onClick={() => open(item)}
                                    >
                                      {sourceNames.get(item.sourceId) ??
                                        item.sourceId}
                                      <span>+{item.other_sources.length}</span>
                                    </Button>
                                  ) : (
                                    (sourceNames.get(item.sourceId) ??
                                    item.sourceId)
                                  )}
                                </TableCell>
                              </TableRow>
                            ))}
                          </TableBody>
                        </Table>
                      </div>
                    )
                  ) : (
                    <div className="empty">
                      <Film className="empty-icon" size={30} />
                      <strong>
                        {sources.length === 0
                          ? "No movies or series yet"
                          : connected.length === 0
                            ? "Library temporarily unavailable"
                            : "No matching titles"}
                      </strong>
                      <p className="muted">
                        {sources.length === 0
                          ? "Add movies to /library/Movies or series to /library/TV, or request something in Discover."
                          : connected.length === 0
                            ? "Check your media connections and refresh."
                            : "Try a different title or media type."}
                      </p>
                      <div className="actions empty-actions">
                        {(player || query || genre || kind) && (
                          <Button
                            variant="secondary"
                            onClick={() => browseGenre("")}
                          >
                            Reset filters
                          </Button>
                        )}
                        <Button onClick={() => navigate("discover")}>
                          Discover media
                        </Button>
                        {admin && (
                          <Button
                            variant="secondary"
                            onClick={() => navigate("connections")}
                          >
                            Manage connections
                          </Button>
                        )}
                      </div>
                    </div>
                  )}
                  {!stale && feed && continuous && !page ? (
                    <LibraryScroll
                      feed={feed}
                      paused={loading || !!selectedItem || !!matching}
                      forbidden={() => setForbidden(true)}
                      restart={() => restartLibrary(true)}
                      onPages={() => restartLibrary(false)}
                      append={next => setFeed(old => old === feed ? next : old)}
                    />
                  ) : !stale && (links.prev || links.next) && (
                    <nav className="pagination library-paging" aria-label="Library pages">
                      <span className="muted">
                        {inventory.offset + 1}–{inventory.offset + items.length}{" "}
                        of {inventory.total}
                      </span>
                      <div>
                        <Button
                          variant="secondary"
                          disabled={stale || loading || !links.prev}
                          onClick={() => change({ page: links.prev })}
                        >
                          Previous
                        </Button>
                        <Button
                          variant="secondary"
                          disabled={stale || loading || !links.next}
                          onClick={() => change({ page: links.next })}
                        >
                          Next
                        </Button>
                      </div>
                      <Button variant="ghost" onClick={() => restartLibrary(true)}>Continuous scroll</Button>
                    </nav>
                  )}
                </section>
              </>
            ) : null}
            {selectedItem && !forbidden && !error && (
              <LibraryDetails
                key={selectedItem.id}
                match={admin && selectedItem.match_token ? ()=>setMatching({item:selectedItem}) : undefined}
                refresh={admin && selectedItem.metadata_token ? ()=>setMatching({item:selectedItem,refresh:true}) : undefined}
                item={selectedItem}
                sourceNames={sourceNames}
                source={sources.find((s) => s.id === selectedItem.sourceId)}
                resumeTrack={resumeTrack}
                onSelect={navigation.related}
                onGenre={browseGenre}
                onClose={navigation.close}
                onBack={navigation.parent ? navigation.back : undefined}
                previous={
                  selectedIndex > 0
                    ? () => open(items[selectedIndex - 1])
                    : undefined
                }
                next={
                  selectedIndex >= 0 && selectedIndex + 1 < items.length
                    ? () => open(items[selectedIndex + 1])
                    : undefined
                }
              />
            )}
            {admin && matching && !forbidden && <LibraryMatches
              single={matching===true?undefined:matching.item}
              refreshOnly={matching!==true && matching.refresh}
              close={()=>setMatching(undefined)}
              saved={()=>{if(selectedItem)navigation.close();reload()}}
            />}
          </main>
        )}
      </div>
      </WatchProvider>
    </PlaybackAccess.Provider>
  );
}

export default function Home({ returning }: { returning: boolean }) {
  const { data: session, isPending, error: sessionError, refetch } = authClient.useSession();
  const sessionAttempts = useRef(0);
  const unavailable = !session && !!sessionError && sessionError.status !== 401;
  useEffect(() => {
    if (isPending) return;
    if (!unavailable) {
      sessionAttempts.current = 0;
      return;
    }
    if (sessionAttempts.current >= accessDelays.length) return;
    const timer = setTimeout(() => {
      sessionAttempts.current++;
      void refetch();
    }, accessDelay(sessionAttempts.current));
    return () => clearTimeout(timer);
  }, [isPending, unavailable, sessionError, refetch]);
  const [apiStatus, setApiStatus] = useState("Checking");
  const [firstRun, setFirstRun] = useState(false);
  const [signUp, setSignUp] = useState(false);
  const [message, setMessage] = useState("");
  const [pending, setPending] = useState(false);
  const [setup, setSetup] = useState<{
    setupRequired: boolean;
    signInServers?: string[];
    registrationAllowed: boolean;
  }>();
  const [setupError, setSetupError] = useState(false);
  const [setupRevision, setSetupRevision] = useState(0);
  const initialSetup = setup?.setupRequired === true;
  const [invite, setInvite] = useState("");
  const [offerLink, setOfferLink] = useState(false);
  const [useEmail, setEmail] = useState(false);
  useEffect(() => {
    function acceptLink() {
      const match = location.hash.match(/^#join\/([a-zA-Z0-9_-]{43})$/);
      if (!match) return;
      history.replaceState(null, "", location.pathname + location.search);
      if (!session) {
        setInvite(match[1]);
        setEmail(false);
        setSignUp(false);
        setMessage("");
      }
    }
    if (session) {
      setOfferLink(false);
      setInvite("");
      setEmail(false);
    }
    acceptLink();
    window.addEventListener("hashchange", acceptLink);
    return () => window.removeEventListener("hashchange", acceptLink);
  }, [session?.user.id]);
  const joining = !initialSetup && !!invite;
  const choosing = initialSetup || joining;
  const creating = choosing || signUp;
  useEffect(() => {
    if (session || isPending || unavailable) return;
    const controller = new AbortController();
    setSetup(undefined);
    setSetupError(false);
    fetch("/api/auth/cask/setup", {
      cache: "no-store",
      signal: controller.signal,
    })
      .then(async (response) => {
        if (!response.ok) throw new Error("Setup status unavailable");
        return (await response.json()) as {
          setupRequired: boolean;
          registrationAllowed: boolean;
        };
      })
      .then((data) => {
        if (!controller.signal.aborted) {
          setSetup(data);
          setSignUp(false);
        }
      })
      .catch(() => {
        if (!controller.signal.aborted) setSetupError(true);
      });
    return () => controller.abort();
  }, [session?.user.id, setupRevision, isPending, unavailable]);

  useEffect(() => {
    apiClient
      .GET("/healthz", { cache: "no-store" })
      .then(({ data }) =>
        setApiStatus(data?.status === "ok" ? "Connected" : "Unavailable"),
      )
      .catch(() => setApiStatus("Unavailable"));
  }, []);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setPending(true);
    setMessage("");
    const data = new FormData(event.currentTarget);
    try {
      const email = String(data.get("email"));
      const password = String(data.get("password"));
      setFirstRun(initialSetup);
      const result = creating
        ? await authClient.signUp.email(
            { email, password, name: String(data.get("name")) },
            initialSetup
              ? {
                  headers: {
                    "x-cask-setup-token": String(data.get("setupCode")).trim(),
                  },
                }
              : joining
                ? { headers: { "x-cask-invitation": invite } }
                : undefined,
          )
        : await authClient.signIn.email({ email, password });
      if (result.error)
        setMessage(result.error.message ?? "Authentication failed.");
    } catch {
      setMessage("Authentication is unavailable.");
    } finally {
      setPending(false);
    }
  }

  if (unavailable && sessionAttempts.current >= accessDelays.length)
    return <AccessUnavailable retry={() => {
      sessionAttempts.current = 0;
      void refetch();
    }}/>;
  if (unavailable || (isPending && returning)) return <WorkspaceSkeleton />;
  if (session)
    return (
      <Library
        key={session.user.id}
        name={session.user.name}
        subject={session.user.id}
        email={session.user.email}
        firstRun={firstRun}
        offerLink={offerLink && !creating}
      />
    );

  return (
    <main className="login">
      <div className="login-layout">
        <div className="login-brand">
          <Brand />
        </div>
        <Card className="login-panel">
          {isPending || (!setup && !setupError) ? (
            <SignInSkeleton />
          ) : setupError ? (
            <>
              <p role="alert">Unable to check the setup status.</p>
              <Button onClick={() => setSetupRevision((v) => v + 1)}>
                Retry
              </Button>
            </>
          ) : (
            <>
            <form onSubmit={submit}>
              <h1>
                {initialSetup
                  ? "Set up Cask"
                  : joining
                    ? "Join Cask"
                    : signUp
                      ? "Create an account"
                      : "Sign in"}
              </h1>
              {initialSetup && (
                <p className="login-description">
                  Enter the setup code and sign in with Plex to become the
                  owner. You can add a password later.
                </p>
              )}
              {initialSetup && (
                <>
                  <Label>
                    Setup code
                    <Input
                      name="setupCode"
                      type="password"
                      autoComplete="off"
                      aria-describedby="setup-code-help"
                      required
                    />
                  </Label>
                  <details className="setup-help" id="setup-code-help">
                    <summary>Where do I find my setup code?</summary>
                    <p>Run in your Docker host terminal:</p>
                    <code>
                      docker exec cask sh -c &quot;cat /config/setup-token&quot;
                    </code>
                    <p>Or in the Unraid container console:</p>
                    <code>cat /config/setup-token</code>
                  </details>
                </>
              )}
              {joining && (
                <p className="login-description">
                  Sign in with Plex to accept your invitation. No password
                  required.
                </p>
              )}
              {!signUp && (
                <>
                  <PlexButton
                    purpose="login"
                    onLinkNeeded={choosing ? undefined : setOfferLink}
                    setup={initialSetup}
                    invitation={joining ? invite : undefined}
                    disabled={pending}
                    onDone={() => setFirstRun(initialSetup)}
                  />
                  {choosing ? (
                    <Button
                      type="button"
                      variant="secondary"
                      className="full"
                      aria-expanded={useEmail}
                      onClick={() => {
                        setEmail(!useEmail);
                        setMessage("");
                      }}
                    >
                      {useEmail ? "Hide email form" : "Use email and password"}
                    </Button>
                  ) : (
                    <div className="login-divider">or use email</div>
                  )}
                </>
              )}
              {(!choosing || useEmail) && (
                <>
                  {creating && (
                    <Label>
                      Name
                      <Input name="name" autoComplete="name" required />
                    </Label>
                  )}
                  <Label>
                    Email
                    <Input
                      name="email"
                      type="email"
                      autoComplete="email"
                      required
                    />
                  </Label>
                  <Label>
                    Password
                    <Input
                      name="password"
                      type="password"
                      autoComplete={
                        creating ? "new-password" : "current-password"
                      }
                      required
                      minLength={creating ? MIN_PASSWORD_LENGTH : undefined}
                      aria-describedby={creating ? "password-hint" : undefined}
                    />
                  </Label>
                  {creating && (
                    <small className="password-hint" id="password-hint">
                      At least {MIN_PASSWORD_LENGTH} characters.
                    </small>
                  )}
                  {message && (
                    <p role="alert" className="error">
                      {message}
                    </p>
                  )}
                  <Button className="full" disabled={pending}>
                    {pending
                      ? "Please wait…"
                      : initialSetup
                        ? "Create owner account"
                        : creating
                          ? "Create account"
                          : "Sign in"}
                  </Button>
                </>
              )}
              {joining && (
                <Button
                  type="button"
                  variant="secondary"
                  className="full"
                  onClick={() => {
                    setInvite("");
                    setMessage("");
                  }}
                >
                  Already a member? Sign in
                </Button>
              )}
              {!choosing && setup?.registrationAllowed && (
                <Button
                  type="button"
                  variant="secondary"
                  className="full"
                  onClick={() => {
                    setSignUp(!signUp);
                    setMessage("");
                  }}
                >
                  {signUp ? "Back to sign in" : "Create account"}
                </Button>
              )}
            </form>
            {!choosing && !signUp && !!setup?.signInServers?.length && <MediaSignIn servers={setup.signInServers}/>}
            </>
          )}
        </Card>
        <footer className="login-meta">
          <span>
            <span
              className={`dot ${apiStatus === "Connected" ? "online" : ""}`}
            />{" "}
            API · {apiStatus}
          </span>
          <a
            href="https://github.com/flagon-io/cask"
            target="_blank"
            rel="noreferrer"
          >
            GitHub
          </a>
        </footer>
      </div>
    </main>
  );
}
