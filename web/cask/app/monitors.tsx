"use client";
import { IndexerPreferences, validSources, type Preferences } from "./indexer-preferences";

import { pageLinks, type PageLinks } from "@/lib/api-client";
import { Panel } from "@/components/ui/panel";
import { SelectField, SelectItem } from "@/components/ui/select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Badge } from "@/components/ui/badge";
import { MonitorFolder, RestoreSummary, StreamSummary, FileSchedule, FollowRoute, FollowProfile, followScope, useMonitorBatch } from "./monitor-maintenance";
import { FindInDeluge } from "./deluge-import";
import { FulfillmentHistory } from "./fulfillment-history";
import { Rows } from "./skeletons";
import { useEffect, useRef, useState } from "react";
import {
  FileCheck2,
  CalendarDays,
  ChevronLeft,
  ChevronRight,
  RefreshCw,
  X,
} from "lucide-react";
import { authenticatedApiClient } from "@/lib/api-client";
import { FileInspections } from "./file-inspections";
import { MoviePartRepair } from "./movie-part-repair";
import { TorrentVideos } from "./torrent-videos";
import { FollowTorrent } from "./follow-torrent";
import type { components, operations } from "@/lib/generated/api";
import {
  defaultLimits,
  QualityFields,
  validLimits,
  validUpgradeScore,
  order,
  snapshot,
} from "./quality-fields";
import { hasLowerQuality, upgradeTarget, groupName } from "./source-order";
import { FeedSubscription } from "./feed-subscription";
import { PackEpisodes } from "./pack-episodes";
import { ImportStreams, MonitorVersions } from "./monitor-versions";
import { FilenameField, LibraryPreview, validFilename } from "./library-preview";
import { MonitorPreview } from "./release-preview";
import { MovieSchedule, windowLabels, type WindowType } from "./movie-dates";
import { Poster } from "./explore";

import { editions, type Edition } from "./movie-editions";

type Schema = components["schemas"];
type Media = Schema["Media"];
type Monitor = Schema["Monitor"];
type Action = Schema["MonitorAction"]["action"];
const two = (n: number) => String(n).padStart(2, "0");
const today = () => new Date().toISOString().slice(0, 10);

function hasAired(item: Monitor) {
  const eligibleAt = item.airs_at ?? item.search_after;
  return eligibleAt
    ? Date.parse(eligibleAt) <= Date.now()
    : !item.media.tvmaze_id && !!item.media.release_date && item.media.release_date <= today();
}

function broadcastZone() {
  return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
}

function AirTimeFields({clock, zone, onTime, onZone}: {
  clock: string; zone: string; onTime: (v:string) => void; onZone: (v:string) => void;
}) {
  const [zones] = useState(() =>
    Array.from(new Set(["UTC", zone, ...Intl.supportedValuesOf("timeZone")])));
  return (
    <div className="air-settings">
      <Label>Air time
        <Input type="time" aria-label="Air time" value={clock} required
          onChange={e => onTime(e.target.value)}/>
      </Label>
      <Label>Broadcast time zone
        <SelectField aria-label="Broadcast time zone" value={zone} onValueChange={onZone}>
          {zones.map(z => <SelectItem key={z} value={z}>{z.replaceAll("_", " ")}</SelectItem>)}
        </SelectField>
      </Label>
      <small className="muted">Cask waits until this time on each episode’s listed date. New episodes inherit it. Use individual files for timed searches.</small>
    </div>
  );
}

export type MovieSelection = {
  sample: Media;
  source: "collection" | "list";
  source_id: number;
  name: string;
  items: Media[];
};

export function MonitorDialog({
  selection,
  requestedSeason,
  approveRequestId,
  media,
  existing,
  onClose,
  onSaved,
  onSources,
}: {
  media: Media;
  selection?: MovieSelection;
  requestedSeason?: number;
  approveRequestId?: string;
  existing?: Monitor;
  onClose: () => void;
  onSaved: () => void;
  onSources: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const series = media.kind === "series";
  const [edition, setEdition] = useState<Edition | "">(existing?.media.movie_edition ?? "");
  const [futureRoute, setFutureRoute] = useState<Schema["FutureRoute"]>();
  const [followMovies, setFollowMovies] = useState(selection?.items.length === 0);
  const [alias, setAlias] = useState(existing?.media.search_title ?? "");
  const searchTitle = alias.trim();
  const validName = !searchTitle || (/[\p{L}\p{Nd}]/u.test(searchTitle) && !/[\u0000-\u001f\u007f-\u009f]/.test(searchTitle));
  const [allowDateOnly, setAllowDateOnly] = useState(!!existing?.media.allow_date_only);
  const [useSchedule, setSchedule] = useState(!!existing?.media.tvmaze_id);
  const [timed, setTimed] = useState(!!existing?.media.air_time);
  const [clock, setClock] = useState(existing?.media.air_time?.local_time ?? "20:00");
  const [zone, setZone] = useState(() => existing?.media.air_time?.time_zone ?? broadcastZone());
  const airTime = timed ? {local_time: clock, time_zone: zone} : undefined;
  const [windowType,selectWindow]=useState<WindowType|"">(media.movie_window?.type??"");
  const [limits, setLimits] = useState(() =>
    existing?.rule ? snapshot(existing.rule) : defaultLimits(series),
  );
  const [settings, setSettings] = useState<Schema["MovieAutomationSettings"]>();
  const [season, setSeason] = useState(
    existing ? existing.media.season_number ?? 0 : requestedSeason ?? media.season_numbers?.[0] ?? 1,
  );
  const [episodes, setEpisodes] = useState<Schema["Episode"][] | undefined>(
    existing && series
      ? [
          {
            number: media.episode_number!,
            name: existing.episode_name ?? "",
            air_date: media.release_date,
          },
        ]
      : undefined,
  );
  const coverageRequest = useRef<AbortController | null>(null);
  const [checkingLibrary, setCheckingLibrary] = useState(false);
  const [coverageError, setCoverageError] = useState("");
  const checkedLibrary = !!episodes?.length && episodes.every(ep => !!ep.availability);
  const missingEpisodes = (episodes ?? []).filter(ep =>
    !ep.tracked && ep.availability === "no_match" && ep.air_date && ep.air_date <= today(),
  );
  async function checkLibrary() {
    if (!episodes?.length) return;
    coverageRequest.current?.abort();
    const controller = new AbortController();
    coverageRequest.current = controller;
    setCheckingLibrary(true);
    setCoverageError("");
    try {
      const api = await authenticatedApiClient();
      const { data } = await api.GET("/api/v1/discovery/series/{id}/seasons/{season}", {
        params: { path: { id: media.tmdbId, season }, query: { coverage: true } },
        signal: controller.signal, cache: "no-store",
      });
      if (controller.signal.aborted) return;
      if (!data || !data.episodes.every(ep => ep.availability)) {
        setCoverageError("Could not check the library. Check catalog access and try again.");
        return;
      }
      if (data.number !== season || data.episodes.length !== episodes.length ||
          data.episodes.some((ep, i) => ep.number !== episodes[i].number ||
            ep.name !== episodes[i].name || ep.air_date !== episodes[i].air_date)) {
        setCoverageError("The season changed. Reopen the monitor to review the new lineup.");
        return;
      }
      setEpisodes(data.episodes);
    } catch {
      if (!controller.signal.aborted) setCoverageError("Could not reach the library. Try again.");
    } finally {
      if (!controller.signal.aborted) setCheckingLibrary(false);
    }
  }
  const [chosen, choose] = useState<number[]>(
    existing && series ? [media.episode_number!] : [],
  );
  const [copy, setCopy] = useState(!!existing?.rule?.copy_to_library);
  const [template,setTemplate] = useState(existing?.media.filename_template ?? "");
  const [linked,setLinked] = useState(!!existing?.media.use_linked_series);
  const useLinked = series && copy && linked;
  const templateOK = !copy || (validFilename(template,series) && !(useLinked && template.includes("{id}")));
  const [preferPacks, setPreferPacks] = useState(false);
  const [upgrade, setUpgrade] = useState(false);
  const [score, setScore] = useState("");
  const [fromSeason,setFromSeason] = useState(1);
  const regularSeasons = media.season_numbers?.length ? media.season_numbers
    : Array.from({length:Math.min(media.seasonCount || 0,999)},(_,i)=>i+1);
  const nextSeason = (regularSeasons.at(-1) ?? 0) + 1;
  const [scope, setScope] = useState<"all" | "from" | "pick">(
    series && !existing && requestedSeason === undefined ? "all" : "pick",
  );
  const whole = scope !== "pick";
  const automaticTime = series && (whole || season > 0) && useSchedule;
  const continuing = scope === "from";
  const [first, setFirst] = useState(0);
  const startAt = continuing && first ? { season, episode: first } : undefined;
  const seriesLabel = startAt ? "From S" + two(season) + "E" + two(first)
    : continuing ? "Choose an episode" : fromSeason > 1 ? "Season " + fromSeason + " onward" : "Entire series";
  function changeScope(mode: typeof scope) {
    if (mode === scope) return;
    setScope(mode);
    setEpisodes(undefined);
    setFirst(0);
    setAbsolute(false);
    setStart("");
    setGroup(undefined);
    setPositions(undefined);
    if (mode === "from" && season === 0) setSeason(media.season_numbers?.[0] ?? 1);
  }
  const [byDate, setByDate] = useState(!!existing?.media.daily);
  const dailyAllowed = series && (whole || season > 0) && !existing?.media.episode_end;
  const daily = dailyAllowed && byDate;
  const [useAbsolute, setAbsolute] = useState(!!existing?.media.absolute_start);
  const [positions, setPositions] = useState<number[]>();
  const [group, setGroup] = useState(existing?.media.absolute_group);
  const [start, setStart] = useState(String(existing?.media.absolute_start ?? ""));
  const absolute = dailyAllowed && !whole && !daily && useAbsolute;
  const baseNumber = absolute ? Number(start) : 0;
  const [following, setFollowing] = useState(false);
  const [combined, setCombined] = useState(false);
  const sorted = chosen.toSorted((a, b) => a - b);
  const selectedDates = new Set(episodes?.filter(ep => chosen.includes(ep.number)).map(ep => ep.air_date));
  const sharedDate = selectedDates.size === 1 && !selectedDates.has(undefined);
  const canCombine =
    !absolute && (!daily || sharedDate) && !timed && !automaticTime && !existing &&
    !whole &&
    series &&
    season > 0 &&
    sorted.length >= 2 &&
    sorted.length <= 8 &&
    sorted.every(
      (n, i) =>
        n === sorted[0] + i &&
        episodes?.some(
          (ep) => ep.number === n && ep.air_date && ep.air_date <= today(),
        ),
    );
  const useCombined = !!canCombine && combined;
  const [assignment, assign] = useState<{review:string; parts:Record<number,string>}>();
  const ambiguous = daily && !useCombined && !whole && !existing
    ? episodes?.find(ep => chosen.includes(ep.number) && ep.daily_review)?.daily_review : undefined;
  const day = ambiguous ? (episodes ?? []).filter(ep => ep.daily_review === ambiguous) : [];
  const parts = assignment?.review === ambiguous ? assignment?.parts ?? {} : {};
  const ordered = day.toSorted((a,b) => Number(parts[a.number])-Number(parts[b.number]));
  const oneDay = chosen.every(n => day.some(ep => ep.number === n));
  const assigning = !!ambiguous && oneDay && !following && Object.values(parts).some(Boolean);
  const mappingReady = !assigning || ordered.every((ep,index) => parts[ep.number] === String(index+1));
  const dailyMapping = ambiguous && assigning && mappingReady
    ? {review:ambiguous, order:ordered.map(ep => ep.number)}
    : daily ? existing?.media.daily_mapping : undefined;
  const [pack, setPack] = useState(false);
  const [more, setMore] = useState<{season:number; rows:Schema["Episode"][]; selected:number[]}[]>([]);
  const [pendingSeason, setPendingSeason] = useState(0);
  const loadingSeason = pendingSeason > 0;
  const [inspectBoxes, setInspectBoxes] = useState(false);
  const [matchBoxTitles, setMatchBoxTitles] = useState(false);
  const [listed, setListed] = useState(false);
  const [partial, setPartial] = useState(false);
  const [batchFrom, setBatchFrom] = useState("");
  const [batchTo, setBatchTo] = useState("");
  const fullSeason = !!episodes && episodes.length <= 250 &&
    episodes.every((ep) => ep.air_date && ep.air_date <= today());
  const episodeBase = episodes?.length ? Math.min(...episodes.map(ep=>ep.number)) : 1;
  const canPack =
    !daily && !timed && !automaticTime && season > 0 &&
    !!series &&
    !existing &&
    !!episodes &&
    episodes.length > 0 &&
    chosen.length > 0 && (absolute || fullSeason);
  const usePack = !whole && canPack && pack;
  const extra = usePack && !absolute ? more : [];
  const lastSeason = extra.at(-1)?.season ?? season;
  const [seasonInput, setSeasonInput] = useState("");
  const nextListed = Number(seasonInput);
  const canInclude = /^[1-9][0-9]{0,2}$/.test(seasonInput) && nextListed > lastSeason;
  const packLabel = listed ? [season,...extra.map(p => p.season)].map(n => "S"+two(n)).join("+") :
    "S"+two(season)+"-S"+two(lastSeason);
  const multi = extra.length > 0;
  const extraPicks = extra.filter(p => p.selected.length).map(({season,selected}) => ({season, episodes:selected}));
  const selectedTotal = chosen.length + extra.reduce((sum,p) => sum+p.selected.length,0);
  const packReady = !usePack || (!loadingSeason && (!listed || !seasonInput) && selectedTotal <= 250 &&
    (listed ? multi && extra.every(p => p.selected.length > 0) :
      multi ? !!extra.at(-1)?.selected.length : (episodes?.length ?? 0) > 1));
  useEffect(() => {
    if (!usePack || absolute) { setMore([]); setPendingSeason(0); setListed(false); setInspectBoxes(false); setMatchBoxTitles(false); setSeasonInput(""); }
  }, [usePack,absolute,season]);
  useEffect(() => {
    if (!loadingSeason || !usePack || absolute) return;
    const controller = new AbortController();
    const n = pendingSeason;
    authenticatedApiClient().then(c => c.GET("/api/v1/discovery/series/{id}/seasons/{season}", {
      params:{path:{id:media.tmdbId,season:n}}, signal:controller.signal, cache:"no-store",
    })).then(({data}) => {
      if (controller.signal.aborted) return;
      if (!data || data.number !== n || !data.episodes.length ||
        data.episodes.some(ep => !ep.air_date || ep.air_date > today())) {
        setError("Season "+n+" must have a complete, fully aired episode list.");
        return;
      }
      setSeasonInput("");
      setMore(old => [...old, {season:n,rows:data.episodes,selected:[]}]);
    }).catch(() => {
      if (!controller.signal.aborted) setError("Could not load season "+n+".");
    }).finally(() => {
      if (!controller.signal.aborted) setPendingSeason(0);
    });
    return () => controller.abort();
  },[loadingSeason,pendingSeason,usePack,absolute,media.tmdbId]);
  const range = absolute && usePack && (partial || !fullSeason);
  const mapped = absolute && usePack ? positions : undefined;
  const from = range ? Number(batchFrom) : episodeBase;
  const to = range ? Number(batchTo) : episodeBase + (episodes?.length ?? 0) - 1;
  const firstRelease = mapped ? (range ? from : Math.min(...mapped)) : baseNumber + from - 1;
  const absolutePackStart = range || (absolute && usePack && !mapped && episodeBase > 1) ? firstRelease : 0;
  const absoluteEnd = absolute && usePack
    ? mapped ? (range ? to : Math.max(...mapped)) : baseNumber + to - 1
    : 0;
  const inBatch = (episode: number) => {
    const n = mapped ? mapped[episode - episodeBase] : episode;
    return mapped ? n >= firstRelease && n <= absoluteEnd : n >= from && n <= to;
  };
  const packSize = mapped ? mapped.filter(n => n >= firstRelease && n <= absoluteEnd).length : to - from + 1;
  const releaseCount = absolute && usePack ? absoluteEnd - firstRelease + 1 : packSize;
  const rangeOK = Number.isSafeInteger(from) && Number.isSafeInteger(to) &&
    from >= 1 && to > from && releaseCount <= 250 && packSize >= 2 &&
    (!mapped || mapped.includes(firstRelease) && mapped.includes(absoluteEnd)) &&
    chosen.every(inBatch) &&
    episodes?.filter(ep => inBatch(ep.number) &&
      ep.air_date && ep.air_date <= today()).length === packSize;
  function setBatchBounds(numbers?: number[]) {
    const values = numbers ? chosen.map(n => numbers[n - episodeBase]) : chosen;
    setBatchFrom(values.length ? String(Math.min(...values)) : "");
    setBatchTo(values.length ? String(Math.max(...values)) : "");
  }
  const numberingOK = !absolute || (/^[1-9]\d{0,3}$/.test(start) &&
    (usePack
      ? absoluteEnd <= 9999 && rangeOK
      : !!positions || !!existing?.media.absolute_position || baseNumber + (chosen.length ? Math.max(...chosen) : 1) <= 10000));
  const needsImport = !copy && (!!limits.required_audio_languages || usePack && (multi || chosen.length !== packSize || !!positions && absolute));
  const subscription = whole || (series && season > 0 && following && !usePack && !useCombined);
  const canManageImports = !existing && settings?.can_import && copy && !usePack;
  const prefer = !absolute && !daily && !timed && !automaticTime && !!canManageImports && !!subscription && preferPacks;
  const canUpgrade = !existing && settings?.can_import && copy;
  const target = Number(score);
  const enabled = !!canUpgrade && upgrade;
  const validTarget =
    !enabled ||
    (target === 0
      ? hasLowerQuality(limits)
      : validUpgradeScore(limits, target));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    const node = ref.current;
    node?.showModal();
    const controller = new AbortController();
    authenticatedApiClient()
      .then((c) =>
        c.GET("/api/v1/movie-automation", {
          signal: controller.signal,
          cache: "no-store",
        }),
      )
      .then(({ data }) => {
        if (!controller.signal.aborted) {
          if (data) setSettings(data);
          else setError("Could not load sources and clients.");
        }
      })
      .catch(() => {
        if (!controller.signal.aborted)
          setError(
            "Could not load monitoring settings. Reopen this dialog to retry.",
          );
      });
    return () => {
      controller.abort();
      node?.close();
    };
  }, []);
  useEffect(() => {
    coverageRequest.current?.abort();
    setCheckingLibrary(false);
    setCoverageError("");
    if (!series || existing || (whole && !continuing)) return;
    const controller = new AbortController();
    setEpisodes(undefined);
    choose([]);
    setCombined(false);
    setPack(false);
    setFollowing(false);
    setError("");
    authenticatedApiClient()
      .then((c) =>
        c.GET("/api/v1/discovery/series/{id}/seasons/{season}", {
          params: { path: { id: media.tmdbId, season } },
          signal: controller.signal,
          cache: "no-store",
        }),
      )
      .then(({ data, error }) => {
        if (!controller.signal.aborted) {
          setEpisodes(data?.episodes ?? []);
          if (!data) setError(error?.detail ?? "Could not load episodes.");
        }
      })
      .catch(() => {
        if (!controller.signal.aborted) {
          setError("Could not load this season.");
          setEpisodes([]);
        }
      });
    return () => {
      controller.abort();
      coverageRequest.current?.abort();
    };
  }, [season, series, media.tmdbId, existing, whole, continuing]);
  const [alternate, setAlternate] = useState(existing?.rule?.alternate_client);
  const [extras, setExtras] = useState<Preferences>(existing?.rule?.additional_sources ?? []);
  const [sourceID, setSourceID] = useState(existing?.rule?.source_binding);
  const [clientID, setClientID] = useState(existing?.rule?.client_binding);
  const currentSource = settings?.endpoints.sources.find(
    (x) => x.binding === (sourceID ?? settings?.endpoints.sources[0]?.binding),
  );
  const compatible =
    settings?.endpoints.clients.filter(
      (c) => c.protocol === currentSource?.protocol,
    ) ?? [];
  const sourcesOK = validSources(settings?.endpoints.sources ?? [],currentSource,extras,settings?.endpoints.clients ?? [],alternate);
  const currentClient = compatible.find((c) => c.binding === (clientID ?? compatible[0]?.binding));
  const ready =
    settings?.endpoints_available &&
    settings.endpoints.sources.length &&
    settings.endpoints.clients.length;
  const [reviewGroup, setReviewGroup] = useState(existing?.media.absolute_group ?? "");
  const [choices, setChoices] = useState<Schema["AbsoluteGroupOption"][]>([]);
  const [suggestions, setSuggestions] = useState<Schema["SeriesSearchOptions"] | null>();
  useEffect(() => {
    if (!series || !ready) return;
    const controller = new AbortController();
    setSuggestions(undefined);
    authenticatedApiClient()
      .then((client) => client.GET("/api/v1/discovery/series/{id}/search-options", {
        params: { path: { id: media.tmdbId }, query: { group_id: reviewGroup || undefined } },
        signal: controller.signal,
        cache: "no-store",
      }))
      .then(({ data }) => {
        if (controller.signal.aborted) return;
        if (data?.tmdb_id !== media.tmdbId) {
          setSuggestions(null);
          return;
        }
        setChoices(data.absolute_groups ?? []);
        setSuggestions(data);
      })
      .catch(() => {
        if (!controller.signal.aborted) setSuggestions(null);
      });
    return () => controller.abort();
  }, [media.tmdbId, ready, series, reviewGroup]);
  const order = !reviewGroup || suggestions?.absolute_order?.group_id === reviewGroup
    ? suggestions?.absolute_order : undefined;
  const sequences = suggestions?.absolute_blocks ?? [];
  const selectedGroup = [...choices, ...sequences].find(option => option.group_id === group);
  const parentOrder = reviewGroup.split(":")[0];
  const sequenceChoice = reviewGroup.includes(":") ? reviewGroup : "";
  const irregularOrder = order?.irregular?.find(n => n.season === season &&
    (existing || (n.positions.length === episodes?.length && (n.first_episode ?? 1) === episodeBase)));
  const irregular = irregularOrder?.positions;
  const positionBase = irregularOrder?.first_episode ?? 1;
  const previewPositions = existing?.media.absolute_position && order?.group_id === group &&
    irregular?.[media.episode_number! - positionBase] === media.absolute_position ? irregular : positions;
  const releaseNumber = (episode: number) =>
    media.absolute_position ?? positions?.[episode - episodeBase] ?? (baseNumber + episode - 1);
  const mapping = order?.seasons.find(n => n.season === season &&
    episodes?.length === n.episodes && episodes.every(ep =>
      ep.number >= (n.first_episode ?? 1) && ep.number < (n.first_episode ?? 1) + n.episodes));
  const estimate = suggestions?.numbering.find((n) =>
    n.season === season && (existing
      ? (media.episode_number ?? 0) <= n.episodes
      : episodes?.length === n.episodes && episodes.every(ep => ep.number <= n.episodes)),
  );
  const [connectionRevision, resetPreview] = useState(0);
  // A broadcast date can already be tomorrow in the selected zone.
  // Discovery verifies the exact instant before it contacts the indexer.
  const broadcastDate = timed
    ? new Intl.DateTimeFormat("sv-SE", { timeZone: zone, year: "numeric", month: "2-digit",
        day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).format(new Date())
    : today();
  const sample = episodes?.find(
    (ep) => chosen.includes(ep.number) && ep.air_date &&
      (timed ? clock && ep.air_date + " " + clock <= broadcastDate : ep.air_date <= broadcastDate),
  );
  function monitorInput(form: HTMLFormElement): Schema["MonitorInput"] {
    const f = new FormData(form);
    return {
      tmdb_id: media.tmdbId,
      air_time: airTime,
      automatic_air_time: automaticTime || undefined,
      allow_date_only: (automaticTime && allowDateOnly) || undefined,
      search_title: searchTitle || undefined,
      daily: daily || undefined,
      daily_mapping: dailyMapping,
      use_linked_series: useLinked || undefined,
      filename_template: f.has("copy") && template ? template : undefined,
      absolute_group: absolute ? group : undefined,
      absolute_positions: absolute ? previewPositions : undefined,
      absolute_start: baseNumber || undefined,
      absolute_pack_start: absolutePackStart || undefined,
      absolute_pack_end: absoluteEnd || undefined,
      kind: media.kind,
      movie_window: existing ? media.movie_window : windowType && media.date_region
        ? {type:windowType,region:media.date_region} : undefined,
      future_route: subscription ? futureRoute : undefined,
      movie_edition: edition || undefined,
      follow_series: whole,
      from_season: scope === "all" && fromSeason>1 ? fromSeason : undefined,
      start_at: startAt,
      season: series && !whole ? season : undefined,
      specials: series && !whole && season === 0,
      episodes: series && !whole ? chosen : undefined,
      combined: useCombined,
      follow_season: series && !usePack && !useCombined && f.has("follow"),
      season_pack: usePack,
      inspect_box_sets: multi && inspectBoxes || undefined,
      match_box_titles: multi && inspectBoxes && matchBoxTitles || undefined,
      listed_pack: multi && listed || undefined,
      additional_seasons: multi ? extraPicks : undefined,
      prefer_packs: prefer && (whole || f.has("follow")),
      start_paused: f.has("start_paused") || undefined,
      auto_replace: f.has("auto_replace"),
      upgrade: enabled,
      auto_extension: enabled && f.has("auto_extension"),
      upgrade_score: enabled ? target : 0,
      rule: {
        source_binding: String(f.get("source")),
        alternate_client: alternate,
        additional_sources: extras.length ? extras : undefined,
        client_binding: String(f.get("client")),
        ...limits,
        copy_to_library: f.has("copy"),
      },
    };
  }
  async function save(form: HTMLFormElement) {
    if (!mappingReady || continuing && !startAt) return;
    const body = monitorInput(form);
    if (approveRequestId) body.approve_request_id = approveRequestId;
    setBusy(true);
    setError("");
    try {
      const c = await authenticatedApiClient();
      if (selection) {
        const {rule, filename_template, movie_window, auto_replace, upgrade, upgrade_score} = body;
        const {data, error} = await c.POST("/api/v1/monitors/movie-selection", {
          body: {
            source: selection.source, source_id: selection.source_id,
            movie_edition: body.movie_edition,
            follow: followMovies,
            future_route: followMovies ? futureRoute : undefined,
            movie_ids: selection.items.map(m => m.tmdbId),
            auto_extension: body.auto_extension,
            rule, filename_template, movie_window, auto_replace, upgrade, upgrade_score,
          },
        });
        if (data) onSaved();
        else setError(error?.detail ?? "Could not monitor these movies.");
        return;
      }
      const { data, error } = existing
        ? await c.PUT("/api/v1/monitors/{id}/rule", {
            params: {
              path: { id: existing.id },
              header: {
                "If-Match": '"rev-' + existing.fulfillment.revision + '"',
              },
            },
            body: { rule: body.rule, absolute_start: dailyAllowed ? baseNumber : undefined, daily: dailyAllowed ? daily : undefined, search_title: series ? searchTitle : undefined },
          })
        : await c.POST("/api/v1/monitors", {
            body,
          });
      if (data) onSaved();
      else setError(error?.detail ?? "Could not start monitoring.");
    } catch {
      setError("Could not reach the monitoring service.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Panel
      ref={ref}
      className="title-dialog monitor-dialog"
      aria-labelledby="monitor-title"
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) onClose();
      }}
    >
      <div className="dialog-top">
        <div>
          <small>
            {selection ? "Monitor movie " + selection.source : <>
            {existing
              ? series
                ? "Edit S" + two(season) + "E" + two(media.episode_number!)
                : "Edit movie"
              : series
                ? "Monitor series"
                : "Monitor movie"}{" "}
            · {media.year}
            </>}
          </small>
          <h2 id="monitor-title">{selection?.name ?? media.title}</h2>
          {approveRequestId && <small>This request stays pending until you approve and monitor it.</small>}
        </div>
        <Button
          className="icon-button"
          aria-label="Close monitor"
          disabled={busy}
          onClick={onClose}
        >
          <X size={19} />
        </Button>
      </div>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void save(e.currentTarget);
        }}
      >
        <div className="panel-body">
        <fieldset disabled={busy}>
          {selection && <div className="movie-selection">
            <strong>{selection.items.length} {selection.items.length === 1 ? "movie" : "movies"} selected</strong>
            {selection.items.length > 0 && <>
              <ul>{selection.items.map(m => <li key={m.tmdbId}>{m.title} ({m.year})</li>)}</ul>
              <small>Each new monitor can download independently. Existing rules stay unchanged.</small>
            </>}
            <Label className="monitor-check">
              <input type="checkbox" checked={followMovies} disabled={!selection.items.length}
                onChange={e=>setFollowMovies(e.target.checked)}/>
              Monitor future movies daily
            </Label>
            {followMovies && <small>New movies added to this {selection.source} can download automatically using this rule. Current movies left out of the selection stay excluded. Stop following in Wanted.</small>}
          </div>}
          {!series && !existing && media.date_region &&
            <MovieSchedule batch={!!selection} media={media} value={windowType} onChange={selectWindow}/>}
          {series && !existing && requestedSeason === undefined && (
            <div className="series-scope">
              <div role="group" aria-label="Monitoring scope">
                <Button
                  type="button"
                  aria-pressed={whole && !continuing}
                  onClick={() => changeScope("all")}
                >
                  Entire series
                </Button>
                <Button
                  type="button"
                  aria-pressed={continuing}
                  onClick={() => changeScope("from")}
                >
                  Start from
                </Button>
                {!approveRequestId && <Button
                  type="button"
                  aria-pressed={!whole}
                  onClick={() => changeScope("pick")}
                >
                  Select episodes
                </Button>}
              </div>
              {continuing && (
                <p>Choose the first episode to monitor. Cask follows it, later episodes in this season and all later regular seasons. Existing monitors keep their settings.</p>
              )}
              {whole && !continuing && (
                <div className="season-tools">
                  <SelectField aria-label="Start at season" value={fromSeason} onValueChange={v=>setFromSeason(Number(v))}>
                    <SelectItem value={1}>All regular seasons</SelectItem>
                    {regularSeasons.filter(n=>n>1).map(n=>
                      <SelectItem key={n} value={n}>Season {n} onward</SelectItem>)}
                    {nextSeason>1 && nextSeason<=999 &&
                      <SelectItem value={nextSeason}>Next season ({nextSeason}) onward</SelectItem>}
                  </SelectField>
                  <small>{fromSeason===1 ? "Monitor missing episodes and follow new seasons." :
                    "Follow season "+fromSeason+" and later. Earlier seasons stay untouched."} Specials are excluded.</small>
                </div>
              )}
            </div>
          )}
          {series && !existing && (!whole || continuing) && (
            <>
              <div className="season-tools">
                {requestedSeason !== undefined ? (
                  <strong>{requestedSeason === 0 ? "Specials" : "Season " + requestedSeason}</strong>
                ) : <SelectField
                  aria-label="Season"
                  value={season}
                  onValueChange={(next) => {
                    if (+next === season) return;
                    setFirst(0);
                    setEpisodes(undefined);
                    setSeason(+next);
                    setAbsolute(false);
                    setStart("");
                    setGroup(undefined);
                    setPositions(undefined);
                  }}
                >
                  {(regularSeasons.length ? regularSeasons : [1]).map((n) => (
                    <SelectItem value={n} key={n}>
                      Season {n}
                    </SelectItem>
                  ))}
                  {!continuing && media.has_specials && (
                    <SelectItem value={0}>Specials</SelectItem>
                  )}
                </SelectField>}
                {!continuing && <>
                <Button
                  type="button"
                  variant="secondary"
                  onClick={() => {
                    setCombined(false);
                    if (!multi) setPack(false);
                    choose(
                      (episodes ?? []).slice(0, 250).map((ep) => ep.number),
                    );
                  }}
                >
                  Select all
                </Button>
                <Button
                  type="button"
                  variant="secondary"
                  onClick={() => {
                    choose([]);
                    setCombined(false);
                    setPack(false);
                    setFollowing(false);
                  }}
                >
                  Clear
                </Button>
                </>}
              </div>
              {!continuing && !!episodes?.length && <div className="episode-coverage-tools">
                <Button type="button" variant="secondary" disabled={checkingLibrary} onClick={() => void checkLibrary()}>
                  {checkingLibrary ? "Checking library..." : checkedLibrary ? "Recheck library" : "Check library"}
                </Button>
                {checkedLibrary && !coverageError && <Button type="button" variant="secondary"
                  disabled={checkingLibrary || !missingEpisodes.length}
                  onClick={() => {
                    setCombined(false);
                    setPack(false);
                    setFollowing(false);
                    setMore([]);
                    setPartial(false);
                    choose(missingEpisodes.slice(0,250).map(ep => ep.number));
                  }}>
                  Select missing ({Math.min(missingEpisodes.length,250)})
                </Button>}
                {coverageError && <small role="alert">{coverageError}</small>}
                {checkedLibrary && !coverageError && <small role="status">
                  {missingEpisodes.length > 250 && "First 250 of " + missingEpisodes.length + " eligible episodes. "}
                  Select only untracked episodes dated today or earlier with no library or manager match. Check unrecognized files before starting.
                </small>}
              </div>}
              <div className="episode-list">
                {!episodes ? (
                  <Rows label="Loading episodes" count={3}/>
                ) : !episodes.length ? (
                  <p>No episodes announced.</p>
                ) : (
                  episodes.map((ep) => (
                    <Label key={ep.number}>
                      <input
                        type={continuing ? "radio" : "checkbox"}
                        name={continuing ? "first_episode" : undefined}
                        checked={continuing ? first === ep.number : chosen.includes(ep.number)}
                        onChange={(e) => {
                          if (continuing) { setFirst(ep.number); return; }
                          setCombined(false);
                          if (!multi) setPack(false);
                          setFollowing(false);
                          choose(
                            e.target.checked
                              ? [...chosen, ep.number]
                              : chosen.filter((n) => n !== ep.number),
                          );
                        }}
                      />
                      <span>E{two(ep.number)}</span>
                      <strong>{ep.name || "Untitled episode"}{absolute && positions && " · Release " + two(releaseNumber(ep.number))}</strong>
                      <small>{ep.air_date ?? "Unscheduled"}
                        {ep.availability && !coverageError && <span className="episode-availability">
                          {ep.tracked ? "Tracked" : ({on_server:"In library",managed:"Managed",no_match:"No match",unknown:"Unknown"})[ep.availability]}
                        </span>}
                      </small>
                    </Label>
                  ))
                )}
              </div>
              {continuing ? (
                <small>{first ? "First episode included. Later seasons are followed automatically." : "Select a starting episode."}</small>
              ) : <>
              <small>{chosen.length} selected · Maximum 250 at a time</small>
              {canCombine && (
                <div>
                  <Label className="automation-check">
                    <input
                      type="checkbox"
                      checked={useCombined}
                      onChange={(e) => {
                        setCombined(e.target.checked);
                        setPack(false);
                        setFollowing(false);
                      }}
                    />
                    Search for one combined file
                  </Label>
                  {useCombined && (
                    <small>
                      Only S{two(season)}E{two(sorted[0])}–E
                      {two(sorted.at(-1)!)} in one video. Size limits apply to
                      the whole file. If part is already available, the search
                      stops.
                    </small>
                  )}
                </div>
              )}
              {canPack && (
                <>
                  <Label className="monitor-check">
                    <input
                      type="checkbox"
                      checked={pack}
                      onChange={(e) => {
                        setCombined(false);
                        setPack(e.target.checked);
                        setPartial(false);
                        setBatchBounds(absolute ? positions : undefined);
                        setFollowing(false);
                        setUpgrade(false);
                      }}
                    />
                    Search for a season pack
                  </Label>
                  {usePack && !absolute && !approveRequestId && <>
                    <Label className="monitor-check">
                      <input type="checkbox" checked={listed} disabled={loadingSeason || multi}
                        onChange={e => setListed(e.target.checked)} />
                      Match an exact season list
                    </Label>
                    {listed && <small>Choose up to ten seasons in order. For S02+S04, add season 4 directly. Select at least one episode in each listed season.</small>}
                    {extra.map(({season:n,rows,selected}) => {
                      const update = (numbers:number[]) => setMore(old => old.map(p =>
                        p.season === n ? {...p,selected:numbers} : p));
                      return <div key={n}>
                        <div className="season-tools">
                          <strong>Season {n}</strong>
                          <Button type="button" variant="secondary" onClick={() => update(rows.map(ep => ep.number))}>Select all in season {n}</Button>
                          <Button type="button" variant="secondary" onClick={() => update([])}>Clear season {n}</Button>
                        </div>
                        <div className="episode-list">
                          {rows.map(ep => <Label key={ep.number}>
                            <input type="checkbox" checked={selected.includes(ep.number)}
                              onChange={e => update(e.target.checked ? [...selected,ep.number] : selected.filter(v => v!==ep.number))}/>
                            <span>S{two(n)}E{two(ep.number)}</span>
                            <strong>{ep.name || "Untitled episode"}</strong>
                            <small>{ep.air_date}</small>
                          </Label>)}
                        </div>
                      </div>;
                    })}
                    <div className="season-tools">
                      {listed && extra.length < 9 && lastSeason < 999 && <>
                        <Label>Season to add
                          <Input inputMode="numeric" maxLength={3} placeholder={String(lastSeason+1)}
                            value={seasonInput} disabled={loadingSeason}
                            onChange={e => setSeasonInput(e.target.value)}
                            onKeyDown={e => {
                              if (e.key !== "Enter") return;
                              e.preventDefault();
                              if (canInclude) {setError("");setPendingSeason(nextListed);}
                            }} />
                        </Label>
                        <Button type="button" variant="secondary" disabled={loadingSeason || !canInclude}
                          onClick={() => {setError("");setPendingSeason(nextListed);}}>
                          {loadingSeason ? "Loading episodes…" : "Add listed season"}
                        </Button>
                        {seasonInput && !canInclude && <small>Enter a season from {lastSeason+1} to 999.</small>}
                      </>}
                      {!listed && extra.length < 9 && lastSeason < 999 && (!media.season_numbers?.length || media.season_numbers.includes(lastSeason+1)) &&
                        <Button type="button" variant="secondary" disabled={loadingSeason}
                          onClick={() => {setError("");setPendingSeason(lastSeason+1);}}>
                          {loadingSeason ? "Loading episodes…" : "Include season "+(lastSeason+1)}
                        </Button>}
                      {multi && <Button type="button" variant="secondary" disabled={loadingSeason}
                        onClick={() => setMore(old => old.slice(0,-1))}>Remove season {lastSeason}</Button>}
                    </div>
                    {multi && <Label className="monitor-check">
                      <input type="checkbox" checked={inspectBoxes}
                        onChange={e => {setInspectBoxes(e.target.checked); if (!e.target.checked) setMatchBoxTitles(false);}} />
                      Include box sets without season labels
                    </Label>}
                    {multi && inspectBoxes && <small>Previews and automatic searches may fetch torrent files and count against tracker limits. Requires a matching TMDB ID and one video for every episode in {packLabel}, including episodes you skip.</small>}
                    {multi && inspectBoxes && <>
                      <Label className="monitor-check">
                        <input type="checkbox" checked={matchBoxTitles} onChange={e => setMatchBoxTitles(e.target.checked)} />
                        Match episode titles in season folders
                      </Label>
                      <small>For files like Season 02/Departure.mkv, require a unique TMDB title in that season. This checks every file in every candidate torrent, including numbered packs. Up to 500 episodes. Magnets and Usenet are excluded.</small>
                    </>}
                    {multi && <small>Download {packLabel} together. {!listed && 'Select an episode in the last season or remove it. Leave intervening seasons empty to skip importing them. '} {selectedTotal} of 250 selected.</small>}
                    {!multi && episodes?.length === 1 && <small>Include another season or turn off pack search for a single episode.</small>}
                  </>}
                  {usePack && absolute && fullSeason && (
                    <Label className="monitor-check">
                      <input type="checkbox" checked={partial} onChange={e => setPartial(e.target.checked)} />
                      Use part of this season
                    </Label>
                  )}
                  {range && (
                    <div className="air-options">
                      <small>{mapped ? "Enter the lowest and highest release numbers. Both must be regular episodes." : "Use season episode numbers here."} Include all selected episodes and only aired episodes.</small>
                      <Label>{mapped ? "First release in batch" : "First episode in batch"}
                        <Input type="number" min={1} required value={batchFrom} onChange={e => setBatchFrom(e.target.value)} />
                      </Label>
                      <Label>{mapped ? "Last release in batch" : "Last episode in batch"}
                        <Input type="number" min={1} required value={batchTo} onChange={e => setBatchTo(e.target.value)} />
                      </Label>
                    </div>
                  )}
                  {usePack && (!range || rangeOK) && (
                    <p className="muted">
                      Download all {releaseCount + extra.reduce((sum,p) => sum+p.rows.length,0)} files once.{" "}
                      {releaseCount > packSize && <>Cask checks the air date of each special and leaves it out of the library. </>}
                      Cask checks only your selection for import and skips existing episodes.
                      Size limits apply to the whole pack.
                      {needsImport && <strong> Enable library imports below to continue.</strong>}
                    </p>
                  )}
                </>
              )}
              {season > 0 && !usePack &&
                !useCombined &&
                (episodes?.length &&
                chosen.length === episodes.length &&
                chosen.length <= 250 ? (
                  <Label className="monitor-check" key={season}>
                    <input
                      type="checkbox"
                      name="follow"
                      checked={following}
                      onChange={(e) => {
                        setFollowing(e.target.checked);
                      }}
                    />
                    Follow new episodes announced for season {season}
                  </Label>
                ) : (
                  <small> · Select all to follow new episodes</small>
                ))}
              </>}
            </>
          )}
          {!settings ? (
            error ? null : (
              <p>Checking connections…</p>
            )
          ) : !ready ? (
            <div className="notice">
              <p>
                Connect Torznab or Torrent RSS and a torrent client, or Newznab and SABnzbd or NZBGet.
                Allow new downloads in the client settings.
              </p>
              <Button type="button" variant="secondary" onClick={onSources}>
                Set up sources & clients
              </Button>
            </div>
          ) : (
            <>
              {dailyAllowed && !whole && !multi && !daily && !useCombined && !prefer && (
                <div className="air-options">
                  <Label className="monitor-check">
                    <input type="checkbox" checked={absolute} disabled={!!existing?.media.absolute_group} onChange={e=>{ setAbsolute(e.target.checked); if (e.target.checked && positions) setBatchBounds(positions); if (range) setPack(false); }}/>
                    Match absolute episode numbers
                  </Label>
                  {absolute && <>
                    {!existing && !group && (choices.length > 1 || reviewGroup || sequences.length > 0) && <>
                      {choices.length > 1 && <SelectField aria-label="TMDB absolute order" value={parentOrder}
                        onValueChange={value => { setSuggestions(undefined); setReviewGroup(value); }}>
                        <SelectItem value="">Choose an order to preview</SelectItem>
                        {choices.map(option => <SelectItem key={option.group_id} value={option.group_id}>
                          {option.name} · {option.group_id.slice(-6)}
                        </SelectItem>)}
                      </SelectField>}
                      {sequences.length > 0 && <>
                        <small>TMDB lists multiple sequences in this order. Choose the one that matches your release.</small>
                        <SelectField aria-label="TMDB numbering sequence" value={sequenceChoice}
                          onValueChange={value => { setSuggestions(undefined); setReviewGroup(value || parentOrder); }}>
                          <SelectItem value="">Choose a sequence to preview</SelectItem>
                          {sequences.map(option => <SelectItem key={option.group_id} value={option.group_id}>
                            {option.name} ({option.group_id.slice(-6)})
                          </SelectItem>)}
                        </SelectField>
                      </>}
                      {reviewGroup && (!sequences.length || sequenceChoice) && (suggestions === undefined
                        ? <small role="status">Checking episode numbers…</small>
                        : !irregular && !mapping && <small role="status">This order could not be verified for season {season}. Choose another order or enter numbers manually.</small>)}
                    </>}
                    {group ? (
                      <div className="numbering-estimate">
                        <small>TMDB absolute order selected{selectedGroup && <> · {selectedGroup.name} · {group.slice(-6)}</>}. Cask checks the episode IDs and numbers before searching and downloading.</small>
                        {!existing && <Button type="button" variant="secondary" onClick={() => {setGroup(undefined); setPositions(undefined); setBatchBounds(); setStart("");}}>Use manual numbering</Button>}
                      </div>
                    ) : !existing && order && irregular ? (
                      <div className="numbering-estimate">
                        <small>
                          TMDB lists a different order for this season. {irregular.slice(0, 4).map(
                            (number, i) => "E" + two(i + positionBase) + " → " + two(number),
                          ).join(", ")}{irregular.length > 4 && "…"}.
                          {" "}Cask matches files by release number and keeps season order in the library.
                        </small>
                        <Button type="button" variant="secondary"
                          onClick={() => {
                            setGroup(order.group_id);
                            setPositions(irregular);
                            setBatchBounds(irregular);
                            setStart(String(irregular[0]));
                          }}>Use TMDB episode numbers</Button>
                      </div>
                    ) : !existing && order && mapping ? (
                      <div className="numbering-estimate">
                        <small>
                          TMDB lists season {season}{mapping.first_episode ? " starting at episode " + mapping.first_episode : ""} as {mapping.first}–{mapping.first + mapping.episodes - 1} in absolute order.
                          {estimate && estimate.first !== mapping.first && " Counting regular seasons alone gives " + estimate.first + " for episode 1."}
                        </small>
                        <Button type="button" variant="secondary" onClick={() => {
                          setGroup(order.group_id);
                          setStart(String(mapping.first - (mapping.first_episode ?? 1) + 1));
                        }}>Use TMDB order</Button>
                      </div>
                    ) : estimate ? (
                      <div className="numbering-estimate">
                        <small>
                          Counting regular seasons only, season {season} runs from {estimate.first} to {estimate.first + estimate.episodes - 1}.
                          Check the release order before applying.
                        </small>
                        <Button type="button" variant="secondary"
                          disabled={baseNumber === estimate.first}
                          onClick={() => setStart(String(estimate.first))}>
                          Use {estimate.first}
                        </Button>
                      </div>
                    ) : suggestions !== undefined && (
                      <small>Continuous numbering could not be verified. Enter the release number manually.</small>
                    )}
                    <Label>{positions && episodeBase > 1 ? 'First reviewed release number' : 'Release number for episode 1'}
                      <Input type="number" min={1} max={9999} required value={start} readOnly={!!group} placeholder="13"
                        aria-invalid={!!start && !numberingOK} onChange={e=>setStart(e.target.value)}/>
                    </Label>
                    <small>{numberingOK
                      ? !usePack && (positions || existing?.media.absolute_position)
                        ? "Each episode uses its own TMDB release number. Library names stay season-based."
                        : usePack
                        ? (range ? "Partial batch “" : "Full batch “")+(searchTitle || media.title)+" - "+two(firstRelease)+"-"+two(absoluteEnd)+"”. Each selected video must carry the series name and its own absolute number. Library names stay season-based."
                        : "S"+two(season)+"E"+two(episodeBase)+" matches “"+(searchTitle || media.title)+" - "+two(releaseNumber(episodeBase))+"”. Each episode adds one. Library names stay season-based."
                      : usePack ? "Choose a range of 2–250 aired releases covering your selection. Release numbers must fit between 1 and 9999." : "Enter the first release number for this season. All mapped numbers must be between 1 and 9999."}</small>
                  </>}
                </div>
              )}
              {dailyAllowed && !absolute && !usePack && (!useCombined || sharedDate) && !prefer && (
                <div className="air-options">
                  <Label className="monitor-check">
                    <input type="checkbox" checked={daily} onChange={e => setByDate(e.target.checked)}/>
                    Match daily shows by air date
                  </Label>
                  {daily && useCombined && <small>The release and video must show the date followed by the exact episode range. A part range such as Parts.1-2 also works when TMDB confirms the same order.</small>}
                  {ambiguous && <fieldset>
                    <legend>Shared broadcast date · {day[0].air_date}</legend>
                    {!assigning && <small>Cask will match by season and episode number because these broadcasts share a date without distinct titles or parts. Both the release and video must include the exact episode number.</small>}
                    {oneDay && !following && <small>For dated releases with parts, enter each part from 1 to {day.length} once. Leave all fields empty to use episode numbers.</small>}
                    {oneDay && !following && <small>Only checked episodes will download.</small>}
                    {oneDay && !following && day.map(ep => <Label key={ep.number}>
                      S{two(season)}E{two(ep.number)} · {ep.name || "Untitled"}
                      <Input aria-label={"Release part for episode "+ep.number} inputMode="numeric" maxLength={2}
                        value={parts[ep.number] ?? ""} placeholder="Part"
                        onChange={e => assign({review:ambiguous,parts:{...parts,[ep.number]:e.target.value}})} />
                    </Label>)}
                    {!oneDay && <small>To assign parts manually, select episodes from this date only.</small>}
                    {following && <small>Turn off season following to assign parts.</small>}
                    {oneDay && !following && !mappingReady && <small role="status">Assign every part once, including unchecked episodes.</small>}
                    {assigning && mappingReady && <small>Both the release and filename must show the assigned part after the date. {ordered.map((ep,i) => "Part "+(i+1)+" → E"+two(ep.number)).join(", ")}</small>}
                  </fieldset>}
                  {daily && existing?.media.daily_mapping && <small>Manually assigned part {existing.media.daily_part}. Turning off date matching clears this assignment.</small>}
                  {daily && !useCombined && !ambiguous && !existing?.media.daily_mapping && <small>Search by YYYY.MM.DD. Shared dates require explicit parts or distinct episode titles after the date. If neither is available, Cask uses exact season and episode numbers when TMDB confirms distinct identities.</small>}
                </div>
              )}
              {series && !existing && !usePack && !useCombined && !prefer && (
                <div className="air-options">
                  {(whole || season > 0) && !timed && <Label className="monitor-check">
                    <input type="checkbox" checked={automaticTime} onChange={e => setSchedule(e.target.checked)}/>
                    Use TVmaze broadcast times
                  </Label>}
                  {automaticTime ? <><small>Check each episode against <a href="https://www.tvmaze.com/" target="_blank" rel="noreferrer">TVmaze</a> using the show’s TVDB ID. Cask waits for a matching title, date and time. New episodes inherit these settings.</small>
                  <Label className="monitor-check">
                    <input type="checkbox" checked={allowDateOnly} onChange={e => setAllowDateOnly(e.target.checked)}/>
                    Search after the air date if the time is missing
                  </Label>
                  {allowDateOnly && <small>When both providers agree on the date but TVmaze omits the time, wait until noon UTC the next day. This lets the air date finish in every time zone.</small>}
                  </> :
                  <Label className="monitor-check">
                    <input type="checkbox" checked={timed} onChange={e => setTimed(e.target.checked)}/>
                    Set broadcast time
                  </Label>}
                  {timed && <AirTimeFields clock={clock} zone={zone} onTime={setClock} onZone={setZone}/>}
                </div>
              )}
              {series && <div className="series-search-title">
                {!!suggestions?.titles.length && (
                  <SelectField aria-label="Suggested indexer titles"
                    value={suggestions.titles.includes(alias) ? alias : ""}
                    onValueChange={setAlias}>
                    <SelectItem value="">Choose a TMDB title</SelectItem>
                    {suggestions.titles.map(name => <SelectItem key={name} value={name}>{name}</SelectItem>)}
                  </SelectField>
                )}
                <Label className="series-search-title">
                  Indexer title (optional)
                  <Input aria-label="Indexer title" placeholder={media.title} value={alias}
                    maxLength={150} onChange={e => setAlias(e.target.value)}
                    aria-invalid={!validName}/>
                  <small className={validName ? "muted" : "error"}>
                    {!validName ? "Use a series name with at least one letter or number."
                      : searchTitle ? "Only releases with the same TMDB ID qualify. Library naming stays unchanged."
                      : "Use a regional or translated series name for searches."}
                  </small>
                </Label>
                {suggestions === null && <small>TMDB suggestions unavailable. You can still enter a title.</small>}
              </div>}
              {existing?.media.tvmaze_id && <small>Automatic broadcast times from TVmaze</small>}
              {existing?.media.air_time && <small>Broadcast time · {clock} {zone}</small>}
              <div className="rule-fields">
                <Label>
                  Search source
                  <SelectField
                    name="source"
                    value={currentSource?.binding ?? ""}
                    required
                    onValueChange={(next) => {
                      setSourceID(next);
                      setExtras([]); setAlternate(undefined);
                      setClientID(undefined);
                      resetPreview((v) => v + 1);
                    }}
                  >
                    {existing?.rule &&
                      !settings.endpoints.sources.some(
                        (x) => x.binding === existing.rule?.source_binding,
                      ) && <SelectItem value="">Select a source</SelectItem>}
                    {settings.endpoints.sources.map((x) => (
                      <SelectItem key={x.binding} value={x.binding}>
                        {x.name}
                      </SelectItem>
                    ))}
                  </SelectField>
                </Label>
                <Label>
                  Download client
                  <SelectField
                    name="client"
                    key={currentSource?.binding}
                    value={currentClient?.binding ?? ""}
                    required
                    onValueChange={(next) => { setClientID(next); resetPreview((v) => v + 1); }}
                  >
                    {existing?.rule &&
                      !compatible.some(
                        (x) => x.binding === existing.rule?.client_binding,
                      ) && <SelectItem value="">Select a client</SelectItem>}
                    {compatible.length === 0 && !existing?.rule && (
                      <SelectItem value="">No compatible client</SelectItem>
                    )}
                    {compatible.map((x) => (
                      <SelectItem key={x.binding} value={x.binding}>
                        {x.name}
                      </SelectItem>
                    ))}
                  </SelectField>
                </Label>
              </div>
              <IndexerPreferences clients={settings.endpoints.clients} alternate={alternate} sources={settings.endpoints.sources} primary={currentSource} values={extras}
                change={(v,client) => { setExtras(v); setAlternate(client); resetPreview(n=>n+1); }}/>
              {!series && (
                <div className="air-options">
                  <Label>Movie edition
                    <SelectField aria-label="Movie edition" value={edition} disabled={!!existing}
                      onValueChange={v => setEdition(v as Edition | "")}>
                      <SelectItem value="">Any edition</SelectItem>
                      {Object.entries(editions).map(([id, name]) =>
                        <SelectItem key={id} value={id}>{name}</SelectItem>)}
                    </SelectField>
                  </Label>
                  {edition && <small>Require this cut in the release name and one video filename with the movie title and year. Cask checks labels only. You can monitor different cuts separately when every local copy has an edition label. An unlabelled copy or another server’s match blocks a new download.</small>}
                </div>
              )}
              <QualityFields
                future={!existing && (subscription || (selection && followMovies))
                  ? {choice: futureRoute, change: setFutureRoute, whole} : undefined}
                usenet={currentSource?.protocol === "usenet" && !alternate}
                value={limits}
                change={setLimits}
                series={series}
              />
              {!!limits.required_audio_languages && !copy && <small role="alert">Enable library imports to verify audio languages.</small>}
              {settings.can_import || existing?.rule?.copy_to_library ? (
                <Label className="monitor-check">
                  <input
                    type="checkbox"
                    name="copy"
                    checked={copy}
                    onChange={(e) => {
                      setCopy(e.target.checked);
                      if (!existing) setLinked(false);
                      setPreferPacks(false);
                      setUpgrade(false);
                    }}
                  />
                  {settings.hardlink_imports ? "Hardlink" : "Copy"} completed
                  videos into the library
                  {!settings.can_import && " (configure folders or turn off)"}
                </Label>
              ) : (
                <small>
                  Downloads stay in your client. Configure the completed
                  download path to enable imports.
                </small>
              )}
              {canManageImports && !subscription && !selection && !approveRequestId && !multi && (
                <Label className="monitor-check">
                  <input name="start_paused" type="checkbox" />
                  Start paused for an existing Deluge import from Activity
                </Label>
              )}
              {copy && series && !existing && (
                <Label className="monitor-check">
                  <input type="checkbox" checked={linked} onChange={e=>setLinked(e.target.checked)} />
                  Import into the linked series folder
                </Label>
              )}
              {useLinked && <small>Use the existing title-and-year folder matched in Library. Cask checks the link before downloading and importing. New episodes use numbered filenames without TMDB tags. Existing files are kept.</small>}
              {copy && !existing && <FilenameField linked={useLinked} series={series} value={template} change={setTemplate}/>}
              {copy && existing && template && <small>Saved filename template · <code>{template}</code></small>}
              {copy && !whole && templateOK && (
                <LibraryPreview media={{...media, use_linked_series:useLinked || undefined, movie_edition: edition || undefined}} template={template} season={series ? season : undefined}
                  episodes={series ? chosen : undefined} combined={useCombined}/>
              )}
              {!absolute && !daily && !timed && !automaticTime && canManageImports && subscription && (
                <>
                  <Label className="monitor-check">
                    <input
                      type="checkbox"
                      checked={prefer}
                      onChange={e => setPreferPacks(e.target.checked)}
                    />
                    Prefer season packs
                  </Label>
                  {prefer && (
                    <p className="muted">
                      For a newly monitored, fully aired season with at least two missing episodes,
                      try one pack first. Size limits apply to the entire pack. If none matches,
                      search episode by episode. Automatic upgrades look for individual episodes after the pack imports. If you enable retries, a pack is replaced only when the client reports failure for every attached episode.
                    </p>
                  )}
                </>
              )}
              {canUpgrade && subscription && (
                <p className="muted">
                  These settings apply to each new episode, including future
                  releases. Existing monitors keep their own settings.
                </p>
              )}
              {usePack && copy && settings?.can_import && (
                <Label className="monitor-check" key="pack-recovery">
                  <input name="auto_replace" type="checkbox" />
                  {enabled ? "Try up to two other packs or individual upgrades on confirmed download failure" : "Try up to two other packs if the client reports failure for every selected episode"}
                </Label>
              )}
              {canManageImports && (
                <Label className="monitor-check" key={prefer ? "preferred-recovery" : "individual-recovery"}>
                  <input name="auto_replace" type="checkbox" />
                  {prefer ? "Try up to two other packs or individual releases on confirmed download failure" : "Try up to two other releases if the client reports failure"}
                </Label>
              )}
              {canUpgrade && (
                <>
                  <Label className="monitor-check">
                    <input
                      type="checkbox"
                      checked={upgrade}
                      onChange={(e) => setUpgrade(e.target.checked)}
                    />
                    {subscription || usePack
                      ? "Automatically upgrade each episode’s imports"
                      : "Automatically upgrade this monitor’s imports"}
                  </Label>
                  {enabled && (
                    <div className="upgrade-options">
                      <Label>
                        <input type="checkbox" name="auto_extension" />
                        Allow verified upgrades to change the file extension
                      </Label>
                      {usePack && <small>After the pack imports, Wanted searches for better releases of each selected episode separately. Select all the episodes you want now. Add from pack ends when individual upgrades start.</small>}
                      <small>Applies to these monitors and future additions. Each upgrade keeps a backup. Missing-file replacements still need approval for an extension change.</small>
                      <div className="quality-grid">
                        <Label>
                          Stop at <strong>{upgradeTarget(limits)}</strong>
                        </Label>
                        <Label>
                          Target score
                          <Input
                            type="number"
                            min={0}
                            max={10000}
                            value={score}
                            onChange={(e) => setScore(e.target.value)}
                            placeholder="Quality only"
                          />
                        </Label>
                      </div>
                      {!validTarget && (
                        <small role="alert">
                          {target === 0
                            ? "Add a lower quality below the cutoff or set a target score."
                            : "Choose a target above the minimum and within your release weights."}
                        </small>
                      )}
                      <small>
                        Cask verifies the video resolution on import and checks for upgrades every 30 minutes.
                        A replacement must match the selected resolution and include non-commentary audio if the original had audio.
                        Previous versions stay in the same folder as hidden backups.
                      </small>
                    </div>
                  )}
                </>
              )}
              {whole || selection ? null : !series || sample ? (
                <MonitorPreview
                  key={JSON.stringify([
                    media.tmdbId,
                    windowType,
                    airTime, automaticTime,
                    searchTitle,
                    edition, daily, dailyMapping, group, previewPositions, baseNumber, absolutePackStart, absoluteEnd, template, copy, useLinked,
                    season,
                    sample?.number,
                    usePack, listed, inspectBoxes, matchBoxTitles, extraPicks,
                    useCombined,
                    (useCombined || usePack) && chosen,
                    enabled,
                    score,
                    limits,
                    connectionRevision,
                  ])}
                  valid={sourcesOK && mappingReady && packReady && (!existing?.media.absolute_position || !!previewPositions) && templateOK && numberingOK && validName && validLimits(limits) && validTarget && !needsImport}
                  label={
                    multi ? "Preview "+packLabel :
                    absolute && usePack && numberingOK ? "Preview batch " + two(firstRelease) + "–" + two(absoluteEnd) :
                    absolute && sample && numberingOK ? "Preview absolute " + two(releaseNumber(sample.number)) : daily && sample && (dailyMapping || !sample.daily_review) ? "Preview " + sample.air_date : useCombined
                      ? "Preview combined file"
                      : usePack
                        ? "Preview season pack"
                        : series && sample
                          ? "Preview S" +
                            two(season) +
                            "E" +
                            two(sample.number)
                          : "Preview releases"
                  }
                  input={(form) => ({
                    ...monitorInput(form),
                    episodes: usePack || useCombined
                      ? chosen
                      : series && sample
                        ? [sample.number]
                        : undefined,
                    follow_season: false,
                  })}
                />
              ) : (
                <p className="muted">
                  {existing
                    ? "Preview available after the air date."
                    : "Select an aired episode to preview matching releases."}
                </p>
              )}
              <p className="muted">
                {existing
                  ? existing.fulfillment.status === "monitoring"
                    ? "Saving restarts the search for this title after date and library checks."
                    : "This monitor stays stopped until you resume or retry it."
                  : "Cask will send matching releases to your client after the release date and library check. Existing monitors keep their settings."}
              </p>
            </>
          )}
        </fieldset>
        </div>
        <div className="panel-foot">
          {error && <p className="notice error" role="alert">{error}</p>}
          {!!ready && (
              <div className="monitor-submit">
                <small>
                  {limits.quality}
                  {series && (
                    <span>
                      {" "}
                      ·{" "}
                      {whole
                        ? seriesLabel
                        : useCombined
                          ? "Combined file"
                          : usePack
                            ? "Season pack"
                            : chosen.length + " selected"}
                    </span>
                  )}
                </small>
                <Button
                  type="submit"
                  disabled={
                    busy || !mappingReady || !packReady || !currentSource || !sourcesOK || !currentClient || !templateOK || !numberingOK || !validName || needsImport ||
                    !validLimits(limits) ||
                    !validTarget || (continuing && !startAt) ||
                    (series &&
                      !whole &&
                      (!chosen.length || chosen.length > 250))
                  }
                >
                  {busy
                    ? "Saving…"
                    : existing
                      ? "Save monitor"
                      : approveRequestId ? "Approve and monitor" : "Start monitoring"}
                </Button>
              </div>
          )}
        </div>
      </form>
    </Panel>
  );
}

function stateLabel(item: Monitor) {
  if (item.fulfillment.space_hold) return "Low space";
  if (item.staging) return "Preparing copy";
  if (item.switching) return "Switching";
  if (item.fulfillment.transfer_checks_failed) return "Reconnecting";
  if (item.stream_state === "no_audio") return "Check audio";
  if (item.stream_state === "unknown") return "Check format";
  if (item.file_state === "missing") return "File missing";
  if (item.file_state === "changed") return "File changed";
  if (item.file_state === "unavailable") return "Check storage";
  const discs = item.fulfillment.inspections?.files;
  if (discs?.some(d=>d.stream_state==="no_audio")) return "Check audio";
  if (discs?.some(d=>d.stream_state==="unknown")) return "Check format";
  if (item.stalled) return "Stalled";
  const s = item.fulfillment.status;
  if (s === "monitoring" && item.installed_quality) return "Watching";
  if (s === "monitoring")
    return !hasAired(item)
      ? "Scheduled"
      : "Searching";
  return (
    (
      {
        cancelled: "Paused",
        available: "Available",
        submitted: "Submitted",
        waiting: "Downloading",
        importing: "Importing",
        imported: "Imported",
        import_failed: "Import failed",
        needs_review: "Needs review",
        blocked: "Blocked",
        queued: "Queued",
        dispatching: "Submitting",
      } as Record<string, string>
    )[s] ?? s
  );
}
function controls(item: Monitor): Action[] {
  if (item.fulfillment.space_hold) return item.fulfillment.status==="queued" ? ["space","pause"] : ["space"];
  if (item.switching) return [];
  if (item.can_restore && item.fulfillment.status === "monitoring") return ["restore", "pause"];
  if (item.can_restore && item.fulfillment.status === "blocked") return ["restore", "remove"];
  switch (item.fulfillment.status) {
    case "monitoring":
      if (item.media.kind === "movie" && (item.fulfillment.release_hold || !hasAired(item)) &&
          item.fulfillment.next_search_at && Date.parse(item.fulfillment.next_search_at) > Date.now()) {
        return ["check_release", "pause"];
      }
      return hasAired(item) &&
        item.fulfillment.next_search_at &&
        Date.parse(item.fulfillment.next_search_at) > Date.now()
        ? ["search", "pause"]
        : ["pause"];
    case "queued":
      return ["pause"];
    case "cancelled":
      return ["resume", "remove"];
    case "available":
      if (item.recovery_only) return ["remove"];
      // fall through
    case "blocked":
    case "import_failed":
      if (item.fulfillment.movie_parts) return ["remove"];
      if (item.can_split_pack) return ["retry", "split_pack", "remove"];
      return item.can_replace ? ["retry", "replace", "remove"] : ["retry", "remove"];
    case "waiting":
      if(item.fulfillment.transfer_checks_failed && item.fulfillment.next_poll) return ["poll"];
      return item.can_replace ? ["replace"] : [];
    case "submitted":
    case "needs_review":
    case "imported":
      return item.can_restore ? ["restore", "remove"] : ["remove"];
    default:
      return [];
  }
}
type WantedQuery = NonNullable<
  operations["list-monitors"]["parameters"]["query"]
>;
const statuses: Record<NonNullable<WantedQuery["status"]>, string> = {
  skipped: "Skipped releases",
  searching: "Searching",
  upcoming: "Upcoming",
  active: "In progress",
  submitted: "Submitted",
  available: "In library",
  attention: "Needs attention",
  import_failed: "Failed imports",
  stalled: "Stalled downloads",
  client_unavailable: "Transfer check failed",
  space_hold: "Low space",
  paused: "Paused",
  manager_paused: "Paused from Radarr or Sonarr",
  missing: "File missing",
  changed: "File changed",
  inaccessible: "Inaccessible",
  stream_issues: "Stream warnings",
  video_conversion: "Video outside H.264",
  audio_conversion: "Audio outside AAC",
  embedded_subtitles: "Embedded subtitles",
};

export function Wanted({
  initialAttention,
  onDiscover,
  onSources,
}: {
  initialAttention?: boolean;
  onDiscover: () => void;
  onSources: () => void;
}) {
  const [editing, setEditing] = useState<Monitor>();
  const [items, setItems] = useState<Monitor[]>();
  const [feeds, setFeeds] = useState<Schema["FeedStatus"][]>([]);
  const [movieFollowing, setMovieFollowing] = useState<Schema["MovieFollow"][]>([]);
  const [following, setFollowing] = useState<Schema["SeasonFollow"][]>([]);
  const [tags, setTags] = useState<string[]>([]);
  const [tag, setTag] = useState("");
  const [kind, setKind] = useState<WantedQuery["kind"]>();
  const [status, setStatus] = useState<WantedQuery["status"]>(initialAttention ? "attention" : undefined);
  const [count, setCount] = useState<number>();
  const [loadError, setLoadError] = useState("");

  const [query, setQuery] = useState("");
  const [revision, reload] = useState(0);
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const [loadedRevision, setLoadedRevision] = useState(0);
  // A successful write invalidates every action built from the previous list.
  const busy = saving || loadedRevision !== revision;
  const [replace, setReplace] = useState("");
  const [restore, setRestore] = useState("");
  const [showReport, setShowReport] = useState(false);
  const [remove, setRemove] = useState("");
  const [page, setPage] = useState<string>();
  const [links, setLinks] = useState<PageLinks>({});
  const [total, setTotal] = useState(0);
  const [checks, setChecks] = useState<Schema["FileChecks"]>();
  const report = showReport ? checks?.report : undefined;
  const refresh = () => reload((v) => v + 1);
  const bulk = useMonitorBatch(items ?? [], busy, controls, refresh, tags);
  const limit = 50;
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    let timer: ReturnType<typeof setTimeout>;
    async function fetchPage() {
      let wait = 8000;
      try {
        const c = await authenticatedApiClient(page);
        const { data, error, response } = await c.GET("/api/v1/monitors", {
          params: {
            query: {
              limit,
              kind,
              status,
              tag: tag || undefined,
              query: query.trim() || undefined,
            },
          },
          signal,
          cache: "no-store",
        });
        if (signal.aborted) return;
        if (data) {
          setLoadError("");
          setLoadedRevision(revision);
          setCount(data.monitor_count);
          setTags(data.tags ?? []);
          setChecks(data.file_checks);
          setItems(data.items ?? []);
          setTotal(data.total);
          setFeeds(data.feeds ?? []);
          setFollowing(data.following ?? []);
          setMovieFollowing(data.movie_following ?? []);
          if (data.movie_following?.some(f=>Date.parse(f.next_check)<=Date.now())) wait=2500;
          if (data.following?.some((f) => !f.paused && (f.remaining || Date.parse(f.next_check)<=Date.now()))) wait = 2500;
          const navigation = pageLinks(response);
          setLinks(navigation);
          if (!data.items?.length && page) setPage(navigation.prev);
        } else if (page && response.status === 422) setPage(undefined);
        else setLoadError(error?.detail ?? "Could not load monitors.");
      } catch {
        if (!signal.aborted) setLoadError("Could not load monitors.");
      } finally {
        if (!signal.aborted) timer = setTimeout(fetchPage, wait);
      }
    }
    timer = setTimeout(fetchPage, query.trim() ? 200 : 0);
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [revision, page, query, kind, status, tag]);
  function resetPage() {
    bulk.reset();
    setRestore("");
    setItems(undefined);
    setTotal(0);
    setPage(undefined);
    setLinks({});
    setReplace("");
    setRemove("");
    setLoadError("");
    setError("");
  }
  function clearFilters() {
    setTag("");
    setQuery("");
    setKind(undefined);
    setStatus(undefined);
    resetPage();
  }
  const filtered = !!(query.trim() || kind || status || tag);

  async function verifyFiles(streams=false) {
    setSaving(true);
    setError("");
    setShowReport(false);
    try {
      const c = await authenticatedApiClient();
      const { data, error } = await c.POST(streams ? "/api/v1/monitors/check-streams" : "/api/v1/monitors/check-files", {
        signal: AbortSignal.timeout(30000),
      });
      if (!data) setError(error?.detail ?? "Could not verify imports.");
      else setShowReport(true);
    } catch {
      setError(
        "Could not finish checking imports. Check storage and try again.",
      );
    } finally {
      reload((v) => v + 1);
      setSaving(false);
    }
  }

  async function change(m: Monitor | Schema["SeasonFollow"] | Schema["MovieFollow"], action: Action) {
    if ((action === "reacquire" || action === "reacquire_episode") && "fulfillment" in m) {
      const key = "new/" + m.id + "/" + m.fulfillment.revision;
      if (replace !== key) {
        setReplace(key);
        return;
      }
    }
    if (action === "replace_stall" && "fulfillment" in m) {
      const key = "stall/" + m.id + "/" + m.fulfillment.revision;
      if (replace !== key) {
        setReplace(key);
        return;
      }
    }
    if (action === "restore" && restore !== m.id) {
      setRestore(m.id);
      return;
    }
    if ((action === "replace" || action === "split_pack" || action === "change_extension") && "fulfillment" in m) {
      const key = (action === "change_extension" ? "ext/" : "") + m.id + "/" + m.fulfillment.revision;
      if (replace !== key) {
        setReplace(key);
        return;
      }
    }
    if (action === "remove" && remove !== m.id) {
      setRemove(m.id);
      return;
    }
    setError("");
    setSaving(true);
    try {
      const c = await authenticatedApiClient();
      const { error } = await c.PUT("/api/v1/monitors/{id}", {
        params: {
          path: { id: m.id },
          header: {
            "If-Match":
              '"rev-' +
              ("fulfillment" in m ? m.fulfillment.revision : m.revision) +
              '"',
          },
        },
        body: { action },
      });
      if (error) setError(error.detail ?? "Could not change this monitor.");
    } catch {
      setError("Could not reach monitoring.");
    } finally {
      reload((v) => v + 1);
      setSaving(false);
      setReplace("");
      setRemove("");
      setRestore("");
      setShowReport(false);
    }
  }

  return (
    <main className="library wanted">
      {editing && (
        <MonitorDialog
          existing={editing}
          media={editing.media}
          onClose={() => setEditing(undefined)}
          onSaved={() => {
            setEditing(undefined);
            reload((v) => v + 1);
          }}
          onSources={onSources}
        />
      )}
      <div className="heading-row">
        <div>
          <h1>Wanted</h1>
          <p className="muted" aria-live="polite">
            {count === undefined ? (
              "Monitored movies and episodes"
            ) : (
              <>
                {filtered && items ? total + " of " : null}
                {count} {count === 1 ? "monitor" : "monitors"}
              </>
            )}
          </p>
        </div>
        <div className="actions">
          <Button
            variant="secondary"
            disabled={busy || !count || checks?.running || bulk.active}
            onClick={()=>void verifyFiles()}
            title="Check completed monitor imports on disk"
          >
            <FileCheck2 size={16} />
            Check files
          </Button>
          <Button variant="secondary" disabled={busy || checks?.running || bulk.active}
            onClick={()=>void verifyFiles(true)}
            title="Inspect monitored files and approved movie imports without starting repairs or downloads">
            Check streams now
          </Button>
          <FindInDeluge disabled={busy || bulk.active} refresh={refresh} />
          <FileSchedule checks={checks} busy={busy} refresh={refresh} />
          <FulfillmentHistory />
          <Button
            variant="secondary"
            aria-label="Refresh monitors"
            onClick={() => {
              setError("");
              reload((v) => v + 1);
            }}
          >
            <RefreshCw size={16} />
          </Button>
          <Button onClick={onDiscover}>Discover titles</Button>
        </div>
      </div>
      {checks?.problem && <p className="notice error" role="alert">{checks.problem}</p>}
      {checks && (checks.running || checks.next || checks.last) && (
        <div className="maintenance-summary">
          {checks.running ? "Checking files…" : checks.last && (
            <Button variant="link" onClick={() => setShowReport(true)}>
              Last check · {new Date(checks.last).toLocaleString()}
            </Button>
          )}
          {checks.next && <span>Next file check · {new Date(checks.next).toLocaleString()}</span>}
        </div>
      )}
      {report && (
        <section className="surface file-report" aria-label="Last import check">
          <div role="status">
            <strong>{report.stream_check ? "File and stream check" : "Completed imports"}</strong>
            <span>
              {report.verified} verified · {report.missing} missing ·{" "}
              {report.changed} changed · {report.unavailable} inaccessible
            </span>
            <RestoreSummary report={report} />
            <StreamSummary report={report} />
            {!!report.request_problems && <a className="link-button" href="#requests">
              Review requested movies with issues ({report.request_problems})
            </a>}
            {!!report.untracked && (
              <small>
                {report.untracked} older imports have no file record.
              </small>
            )}
            {!!report.skipped && (
              <small>
                {report.skipped} jobs skipped after changes during this check.
              </small>
            )}
          </div>
          {!!(report.missing + report.changed + report.unavailable + (report.streams_silent ?? 0) + (report.streams_unknown ?? 0)) && (
            <Button
              variant="secondary"
              onClick={() => {
                clearFilters();
                setStatus("attention");
              }}
            >
              Review issues
            </Button>
          )}
          <Button
            variant="ghost"
            size="icon"
            aria-label="Dismiss file report"
            onClick={() => setShowReport(false)}
          >
            <X />
          </Button>
        </section>
      )}
      {feeds.length > 0 && (
        <details className="following release-feeds">
          <summary>
            Release feeds
            <span className="muted">
              {feeds.some((feed) => feed.problem)
                ? " · Needs attention"
                : " · " + feeds.filter((f) => !f.policy?.paused).length + " active"}
            </span>
          </summary>
          {feeds.map((feed) => (
            <div className="follow-row" key={feed.source_binding + "/" + feed.kind}>
              <div className="monitor-info">
                <strong>
                  {feed.source || "Source unavailable"} ·{" "}
                  {feed.kind === "movie" ? "Movies" : "Series"}
                </strong>
                {feed.policy?.paused ? <small>Feed paused</small> : <small>
                  Checked {new Date(feed.checked_at).toLocaleString()} · Next{" "}
                  {new Date(feed.next_check).toLocaleTimeString()}
                </small>}
                {!!feed.policy?.delay_minutes && <small>Search delay {feed.policy.delay_minutes} min</small>}
                {(feed.policy?.include_any || feed.policy?.exclude_any || feed.policy?.require_tmdb) && <small>Announcement filters enabled</small>}
                {!!feed.policy?.rules?.length && <small>{feed.policy.rules.length} announcement rules</small>}
                {!!feed.alerts && <small>{feed.alerts} match alerts queued</small>}
                {feed.policy?.irc_channel && <small>IRC {feed.policy.irc_channel} / {feed.policy.paused ? "paused" :
                  feed.channels?.find(c => c.id === feed.policy.irc_channel)?.status ?? "unavailable"}</small>}
                {feed.irc_checked_at && <small>Last IRC batch {new Date(feed.irc_checked_at).toLocaleString()} / {feed.irc_releases} new / {feed.irc_filtered ?? 0} filtered / {feed.irc_searches ?? 0} searches / {feed.irc_alerts ?? 0} alerts</small>}
                {!!feed.filtered && <small>{feed.filtered} filtered on last check</small>}
                {!!feed.resume_page && <small>Backfill in progress · Resuming at page {feed.resume_page} on the next check</small>}
                {!!feed.pages && <small>Last successful check · {feed.pages} of {feed.page_limit} pages read</small>}
                {feed.problem && <small role="status">{feed.problem}</small>}
              </div>
              <small>
                {feed.new_releases} new · {feed.searches}{" "}
                {feed.searches === 1 ? "search" : "searches"} triggered
              </small>
              <FeedSubscription feed={feed} refresh={refresh} />
            </div>
          ))}
        </details>
      )}
      {movieFollowing.length > 0 && (
        <details className="following movie-following" open>
          <summary>Movie lists and collections ({movieFollowing.length})</summary>
          {movieFollowing.map(f => (
            <div key={f.id} className="follow-row">
              <div className="monitor-info">
                <strong>{f.name || "TMDB list"} · {f.source} #{f.source_id}</strong>
                <small>{f.future_route && "Fixed quality · "}{f.quality} · {f.import ? "Import to library" : "Download only"}
                  {f.movie_edition && " · " + editions[f.movie_edition]}
                  {f.movie_window && " · "+windowLabels[f.movie_window.type]+" in "+f.movie_window.region}</small>
                {f.auto_extension && <small>Automatic extension changes enabled</small>}
                <RouteStatus route={f.future_route} />
                <small>Checked {new Date(f.checked_at).toLocaleString()} · Next {new Date(f.next_check).toLocaleString()}</small>
                {f.problem ? <small role="alert">{f.problem}</small> :
                  <small>Last check · {f.added} added · {f.skipped} already covered or blocked · {f.waiting} awaiting a year</small>}
              </div>
              <div className="follow-actions">
                <FollowRoute follow={f} busy={busy} refresh={refresh} />
                <Button variant="secondary" disabled={busy || Date.parse(f.next_check)<=Date.now()}
                  onClick={()=>void change(f,"check_source")}>Check now</Button>
                <Button variant="secondary" disabled={busy} onClick={()=>void change(f,"unfollow")}>Stop following</Button>
              </div>
            </div>
          ))}
          <small>Stopping keeps existing monitors and downloads.</small>
        </details>
      )}
      {following.length > 0 && (
        <details
          className="following"
          open={following.some((f) => f.follow_series)}
        >
          <summary>
            Following {following.length}{" "}
            {following.some((f) => f.follow_series)
              ? following.length === 1
                ? "series"
                : "subscriptions"
              : following.length === 1
                ? "season"
                : "seasons"}
          </summary>
          {following.map((f) => (
            <div key={f.id} className="follow-row">
              <div className="monitor-info">
                <strong>
                  {f.title} ·{" "}
                  {f.from_manager && "Staged from Sonarr / "}
                  {f.from_approval && "Created by series approval / "}
                  {followScope(f)} ·{" "}
                  {f.future_route && "Fixed quality · "}{f.quality}
                </strong>
                <RouteStatus route={f.future_route} />
                {f.use_linked_series && <small>Import into linked series folder</small>}
                {f.filename_template && <small>Filenames · {f.filename_template}</small>}
                {!!f.absolute_start && <small>Absolute starting value {f.absolute_start}{f.individual_positions ? " · Individual TMDB numbers" : f.absolute_group && " · TMDB order"}</small>}
                {f.daily && <small>Daily · Air-date matching</small>}
                {f.search_title && <small className="indexer-alias">Indexer title · {f.search_title}</small>}
                {!!f.tvmaze_id && <small>Broadcasts from <a href={"https://www.tvmaze.com/shows/" + f.tvmaze_id} target="_blank" rel="noreferrer">TVmaze</a>{f.allow_date_only && " (date fallback enabled)"}</small>}
                {f.air_time && <small>Broadcast time · {f.air_time.local_time} {f.air_time.time_zone}</small>}
                {(f.prefer_packs || f.upgrade || f.auto_replace) && (
                  <small>
                    {[
                      f.auto_extension && "Automatic extension changes enabled",
                      f.upgrade && f.future_route && "Auto-upgrade using routed quality",
                      f.upgrade && !f.future_route && (f.upgrade_score
                        ? "Auto-upgrade to " + (f.upgrade_group ? groupName(f.upgrade_group) : f.quality) + " · " + f.upgrade_score + " pts"
                        : "Auto-upgrade to " + (f.upgrade_group ? groupName(f.upgrade_group) : f.quality)),
                      f.prefer_packs && "Prefer season packs",
                      f.auto_replace && "Retry failed downloads",
                    ].filter(Boolean).join(" · ")}
                  </small>
                )}
                <small>
                  {f.follow_series &&
                    `${f.known_count ?? 0} ${f.known_count===1?"episode":"episodes"} identified · `}
                  {f.paused
                    ? "Discovery paused"
                    : f.remaining
                      ? `${f.remaining} ${f.remaining === 1 ? "season" : "seasons"} left to check`
                      : Date.parse(f.next_check)<=Date.now()
                        ? "Check queued"
                        : "Next check " + new Date(f.next_check).toLocaleString()}
                </small>
                {f.problem && <small className="error">{f.problem}</small>}
              </div>
              <div className="follow-actions">
              <FollowRoute follow={f} busy={busy} refresh={refresh} />
              <Button variant="secondary" disabled={busy}
                onClick={()=>void change(f,f.paused ? "resume_follow" : "pause_follow")}>
                {f.paused ? "Resume discovery" : "Pause discovery"}
              </Button>
              {!f.paused && <Button variant="secondary"
                disabled={busy || !!f.remaining || Date.parse(f.next_check)<=Date.now()}
                onClick={()=>void change(f,"check_follow")}>Check now</Button>}
              <FollowProfile follow={f} busy={busy} refresh={refresh} />
              <Button
                variant="secondary"
                disabled={busy}
                onClick={() => void change(f, "unfollow")}
              >
                Stop following
              </Button>
              </div>
            </div>
          ))}
          <small>
            Pause to stop adding episodes. Resume or check now to queue a metadata check. Existing monitors and transfers keep running even if you stop following.
          </small>
        </details>
      )}
      {following.some((f) => f.problem) && (
        <p role="status" className="notice">
          Review the subscriptions above for updates.
        </p>
      )}
      <div className="wanted-tools">
        <Input
          type="search"
          maxLength={120}
          aria-label="Filter monitored titles"
          placeholder="Search titles, episodes or S01E02"
          value={query}
          onChange={(e) => {
            resetPage();
            setQuery(e.target.value);
          }}
        />
        <SelectField
          aria-label="Media type"
          value={kind ?? ""}
          onValueChange={(next) => {
            resetPage();
            setKind((next || undefined) as WantedQuery["kind"]);
          }}
        >
          <SelectItem value="">All media</SelectItem>
          <SelectItem value="movie">Movies</SelectItem>
          <SelectItem value="series">Series</SelectItem>
        </SelectField>
        <SelectField
          aria-label="Monitor status"
          value={status ?? ""}
          onValueChange={(next) => {
            resetPage();
            setStatus((next || undefined) as WantedQuery["status"]);
          }}
        >
          <SelectItem value="">All statuses</SelectItem>
          {Object.entries(statuses).map(([value, name]) => (
            <SelectItem key={value} value={value}>
              {name}
            </SelectItem>
          ))}
        </SelectField>
        {(!!tags.length || !!tag) && (
          <SelectField aria-label="Monitor tag" value={tag}
            onValueChange={value => { resetPage(); setTag(value); }}>
            <SelectItem value="">All tags</SelectItem>
            <SelectItem value="-">Untagged</SelectItem>
            {tag && tag !== "-" && !tags.includes(tag) && <SelectItem value={tag}>{tag}</SelectItem>}
            {tags.map(name => <SelectItem key={name} value={name}>{name}</SelectItem>)}
          </SelectField>
        )}
        {bulk.trigger}
        {filtered && (
          <Button type="button" variant="secondary" onClick={clearFilters}>
            Clear filters
          </Button>
        )}
      </div>
      {bulk.toolbar}
      {loadError && (
        <p className="notice error" role="alert">
          {loadError}
        </p>
      )}
      {error && (
        <p className="notice error" role="alert">
          {error}
        </p>
      )}
      {!items && loadError ? null : !items ? (
        <Rows label="Loading monitors" posters />
      ) : items?.length ? (
        items.map((m, i) => (
          <div key={m.id}>
            {(i === 0 ||
              items[i - 1].media.release_date !== m.media.release_date) && (
              <h2 className="day-label">
                <CalendarDays size={17} />
                {m.media.release_date
                  ? new Date(m.media.release_date).toLocaleDateString(
                      undefined,
                      {
                        year: "numeric",
                        month: "long",
                        day: "numeric",
                        timeZone: "UTC",
                      },
                    )
                  : "Date to be announced"}
              </h2>
            )}
            <article className="monitor-row">
              {bulk.active ? bulk.checkbox(m) : <Poster media={m.media} />}
              <div className="monitor-info">
                <h3>{m.media.title}</h3>
                {m.from_manager && <small>Staged from {m.media.kind==="movie"?"Radarr":"Sonarr"}</small>}
                {m.media.search_title && <small className="indexer-alias">Indexer title · {m.media.search_title}</small>}
                {!!m.tags?.length && (
                  <div className="monitor-tags">
                    {m.tags.map(name => (
                      <Button key={name} variant="ghost" disabled={bulk.active || busy}
                        aria-label={"Filter by tag " + name} aria-pressed={tag === name}
                        onClick={() => { resetPage(); setTag(tag === name ? "" : name); }}>
                        {name}
                      </Button>
                    ))}
                  </div>
                )}
                <p>
                  {m.media.episode_number
                    ? "S" +
                      two(m.media.season_number ?? 0) +
                      "E" +
                      two(m.media.episode_number) +
                      (m.media.episode_end
                        ? "–E" + two(m.media.episode_end)
                        : "") +
                      " · " +
                      m.episode_name
                    : m.media.year}{" "}
                  · {m.rule ? order(m.rule) : m.quality}
                  {m.media.movie_edition && " · " + editions[m.media.movie_edition]}
                  {m.media.movie_window && " · "+windowLabels[m.media.movie_window.type]+" ("+m.media.movie_window.region+")"}
                  {!!m.media.absolute_pack_end && " · Batch " + (m.media.batch_episodes?.length ? m.media.absolute_pack_end - m.media.batch_episodes.length + 1 : m.media.absolute_pack_start || m.media.absolute_start) + "–" + m.media.absolute_pack_end}
                  {!!m.media.absolute_start && " · Absolute " + (m.media.absolute_position ?? (m.media.absolute_start + m.media.episode_number! - 1))}
                  {m.media.absolute_group && " · TMDB order"}
                  {m.media.use_linked_series && " · Linked folder"}
                  {m.recovery_only && !m.reacquiring && " / Watching for loss"}
                  {m.reacquiring && " · Replacement for missing video"}
                  {m.media.daily && " · Daily"}
                  {m.media.daily_title && " · Match by title"}
                  {!!m.media.daily_episode_id && !m.media.daily_title && " · Match by episode number"}
                  {m.media.daily_part && " · Part " + m.media.daily_part + (m.media.episode_end ? "–" + (m.media.daily_part + m.media.episode_end - m.media.episode_number!) : "")}
                  {m.media.daily_mapping && " · Manually assigned"}
                  {!!m.media.tvmaze_id && <> · <a href={"https://www.tvmaze.com/shows/" + m.media.tvmaze_id} target="_blank" rel="noreferrer">TVmaze</a> · {m.airs_at ? new Date(m.airs_at).toLocaleString() : m.search_after ? "Date only. Search after " + new Date(m.search_after).toLocaleString() : "Waiting for broadcast time"}</>}
                  {m.media.air_time && " · " + m.media.air_time.local_time + " " + m.media.air_time.time_zone}
                  {m.media.pack_span ? " · Pack "+(m.media.pack_span.listed?.map(n => "S"+two(n)).join("+") ?? "S"+two(m.media.pack_span.first)+"-S"+two(m.media.pack_span.last)) : m.season_pack && " · Season pack"}
                  {!!m.rule?.required_audio_languages && " · Required audio · "+m.rule.required_audio_languages}
                  {!!m.media.pack_span?.box_episode_counts?.length && " / Box set inspection enabled"}
                  {m.season_pack && m.auto_replace && " · Automatic pack retries enabled"}
                  {!!m.keep_backups && <small>{(m.backup_count ?? 0)>m.keep_backups ? "Backup limit exceeded. Review Versions." : "Backup limit " + m.keep_backups}</small>}
                  {m.auto_extension && <small>Automatic extension changes enabled</small>}
                  {m.upgrade && m.fulfillment.status !== "imported" && (
                    <>
                      {" "}
                      ·{" "}
                      {m.installed_quality && (
                        <>
                          {m.installed_quality} installed {m.installed_tier && m.rule?.quality_tiers && <>in group {m.installed_tier} ({groupName(m.rule.quality_tiers[m.installed_tier - 1])}) </>}(
                          {m.installed_score ?? 0} pts) ·{" "}
                        </>
                      )}
                      Target {m.rule ? upgradeTarget(m.rule) : m.quality}
                      {!!m.upgrade_score && " + " + m.upgrade_score + " pts"}
                    </>
                  )}
                </p>
                <small>
                  {m.file_state === "missing" && m.fulfillment.movie_parts
                    ? "Use Check movie parts to review the missing discs."
                    : m.file_state === "missing"
                    ? m.can_switch && m.backup_count
                      ? "Open Versions to review recorded backups for recovery."
                      : m.can_restore
                        ? "Check the original download before restoring."
                        : m.can_reacquire
                          ? "Use Find replacement to authorize a new download."
                          : "Check the library folder and recover the missing video before resuming."
                    : m.file_state === "changed"
                      ? "The file no longer matches the library record. Review it manually."
                      : m.file_state === "unavailable"
                        ? "Check the library mount and folder permissions."
                        : m.file_state === "verified"
                          ? "File identity verified at last check."
                          : m.fulfillment.message}
                  {m.file_state && m.fulfillment.status !== "imported" && m.fulfillment.message && (
                    <> · {m.fulfillment.message}</>
                  )}
                  {m.fulfillment.progress!==undefined && " · "+Math.floor(m.fulfillment.progress*100)+"%"}
                  {(!!m.fulfillment.transfer_checks_failed||m.fulfillment.space_hold) && m.fulfillment.next_poll && <> · Next check <time dateTime={m.fulfillment.next_poll}>{new Date(m.fulfillment.next_poll).toLocaleTimeString()}</time></>}
                  {m.fulfillment.next_search_at && (
                      <> · {m.media.kind === "movie" && (!m.media.release_date || m.media.release_date > today())
                        ? "Next date check" : "Next check"} <time dateTime={m.fulfillment.next_search_at}>
                        {new Date(m.fulfillment.next_search_at).toLocaleString(undefined, {dateStyle:"medium",timeStyle:"short"})}
                      </time></>
                    )}
                </small>
                {m.metadata_schedule && (
                  <p>
                    Metadata · {m.metadata_schedule.frequency}
                    {m.metadata_schedule.last && <> · Last checked <time dateTime={m.metadata_schedule.last}>{new Date(m.metadata_schedule.last).toLocaleString()}</time></>}
                    {" · "}Next <time dateTime={m.metadata_schedule.next}>{new Date(m.metadata_schedule.next).toLocaleString()}</time>
                    {m.metadata_schedule.problem && <small className="error">{m.metadata_schedule.problem}</small>}
                  </p>
                )}
                {m.fulfillment.inspections && <FileInspections results={m.fulfillment.inspections}/>}
                {m.streams_checked && (
                  <p>
                    {m.stream_state === "ok" ? "Video and audio recognized" :
                      m.stream_state === "no_audio" ? "No recognized main audio track" :
                      "Could not verify video format. Check the file and ffprobe"}
                    {" · "}<time dateTime={m.streams_checked}>{new Date(m.streams_checked).toLocaleString()}</time>
                  </p>
                )}
                {m.can_inspect && <ImportStreams key={m.id + ":" + m.fulfillment.revision} monitor={m} />}
                {m.pack_removal_blocked && (
                  <p>Keep this monitor until the other episodes join the pack or you remove their monitors. It holds the only record of the submission.</p>
                )}
                {m.pack_replacement_hold && <p>Pack replacement unavailable. {m.pack_replacement_hold}</p>}
                {!!m.blocked_releases && (
                  <small> · Skipped releases {m.blocked_releases}</small>
                )}
              </div>
              <Badge>{stateLabel(m)}</Badge>
              <div className="actions" hidden={bulk.active}>
                {m.can_reacquire_episode && replace === "new/" + m.id + "/" + m.fulfillment.revision ? (
                  <>
                    <small>
                      Leave the pack and start a new download for this episode only?
                      This monitor will lose access to the shared transfer. Other episodes
                      and the original download stay in place. Try Restore file first if
                      the pack is still available.
                    </small>
                    <Button disabled={busy} onClick={() => void change(m, "reacquire_episode")}>Confirm episode replacement</Button>
                    <Button variant="secondary" onClick={() => setReplace("")}>Cancel</Button>
                  </>
                ) : m.can_reacquire && replace === "new/" + m.id + "/" + m.fulfillment.revision ? (
                  <>
                    <small>
                      Start a new search and download using this monitor’s quality rules?
                      This replaces the previous transfer reference in Cask. Existing downloads
                      and backups stay on disk. Cask will check that the video is still missing.
                    </small>
                    <Button disabled={busy} onClick={() => void change(m, "reacquire")}>Confirm new search</Button>
                    <Button variant="secondary" onClick={() => setReplace("")}>Cancel</Button>
                  </>
                ) : m.extension_change && replace === "ext/" + m.id + "/" + m.fulfillment.revision ? (
                  <>
                    <small>Use .{m.extension_change} for this download only? {m.reacquiring
                      ? "The replacement will use the missing file’s name with this extension. Both paths must still be vacant."
                      : "Cask will keep the original as a backup. Both filenames may briefly be visible during the change."}</small>
                    <Button disabled={busy} onClick={() => void change(m, "change_extension")}>Confirm extension change</Button>
                    <Button variant="secondary" onClick={() => setReplace("")}>Cancel</Button>
                  </>
                ) : replace === "stall/" + m.id + "/" + m.fulfillment.revision && m.can_arm_stall ? (
                  <>
                    <small>Allow one automatic skip for this download after two hours of unchanged active progress starting now? Cask can download another release. Both downloads may use space and bandwidth. Pauses and outages restart the timer.</small>
                    <Button disabled={busy} onClick={() => void change(m, "replace_stall")}>Allow one automatic skip</Button>
                    <Button variant="secondary" onClick={() => setReplace("")}>Cancel</Button>
                  </>
                ) : restore === m.id && m.can_restore ? (
                  <>
                    <small>
                      Restore from the original download? Cask will recheck the
                      library and keep existing files.
                    </small>
                    <Button
                      disabled={busy}
                      onClick={() => void change(m, "restore")}
                    >
                      Confirm restore
                    </Button>
                    <Button
                      variant="secondary"
                      disabled={busy}
                      onClick={() => setRestore("")}
                    >
                      Cancel
                    </Button>
                  </>
                ) : replace === m.id + "/" + m.fulfillment.revision && (m.can_replace || m.can_split_pack) ? (
                  <>
                    <small>
                      {m.can_split_pack
                        ? "Search for this episode separately? This can start a new download. Other episodes and the original pack stay untouched."
                        : "Skip this release for future searches of this movie or episode? The original transfer stays in your client."}
                    </small>
                    <Button
                      disabled={busy}
                      onClick={() => void change(m, m.can_split_pack ? "split_pack" : "replace")}
                    >
                      {m.can_split_pack ? "Confirm episode search" : "Search for another"}
                    </Button>
                    <Button variant="secondary" onClick={() => setReplace("")}>
                      Cancel
                    </Button>
                  </>
                ) : remove === m.id && !m.pack_removal_blocked ? (
                  <>
                    <small>Remove tracking? Files and transfers stay in place.{!!m.blocked_releases&&" Skipped releases stay on the Blocklist."}</small>
                    <Button
                      disabled={busy}
                      onClick={() => void change(m, "remove")}
                    >
                      Remove monitor
                    </Button>
                    <Button variant="secondary" onClick={() => setRemove("")}>
                      Cancel
                    </Button>
                  </>
                ) : (
                  <>
                    {m.rule &&
                      !m.media.episode_end &&
                      !m.season_pack &&
                      !m.upgrade && !m.reacquiring &&
                      ["monitoring", "blocked", "cancelled"].includes(
                        m.fulfillment.status,
                      ) && (
                        <Button
                          variant="secondary"
                          disabled={busy}
                          onClick={() => setEditing(m)}
                        >
                          Edit
                        </Button>
                      )}
                    {m.replace_stall ? (
                      <>
                        <small>{m.season_pack ? "One pack replacement enabled after two hours without progress on all waiting episodes." : "Automatic skip enabled for this download after two hours without progress."}</small>
                        <Button variant="secondary" disabled={busy} onClick={() => void change(m, "review_stall")}>{m.season_pack ? "Cancel pack recovery" : "Cancel automatic skip"}</Button>
                      </>
                    ) : m.can_arm_stall && (
                      <Button variant="secondary" disabled={busy} onClick={() => void change(m, "replace_stall")}>Set stall recovery</Button>
                    )}
                    {m.can_set_extension_policy && (
                      <Button variant="secondary" disabled={busy} onClick={() => void change(m, m.auto_extension ? "review_extension" : "auto_extension")}>
                        {m.auto_extension ? "Require extension review" : "Allow automatic extension changes"}
                      </Button>
                    )}
                    <PackEpisodes monitor={m} busy={busy} refresh={refresh} />
                    {m.fulfillment.transfer_id&&<a className="link-button" href={"#activity/"+m.fulfillment.transfer_id}>View transfer</a>}
                    {m.fulfillment.can_follow_torrent && <FollowTorrent key={m.fulfillment.revision} job={m.fulfillment} title={m.media.kind === "series" ? m.media.title + " · S" + m.media.season_number + "E" + m.media.episode_number : m.media.title} refresh={refresh} disabled={busy} />}
                    {!!m.fulfillment.movie_parts && <MoviePartRepair key={m.fulfillment.revision} job={m.fulfillment} title={m.media.title} refresh={refresh} disabled={busy} />}
                    {m.fulfillment.can_choose_video && <TorrentVideos key={m.fulfillment.revision} job={m.fulfillment} title={m.media.kind === "series" ? m.media.title + " · S" + m.media.season_number + "E" + m.media.episode_number : m.media.title} refresh={refresh} disabled={busy} />}
                    {m.can_review_folder && <MonitorFolder monitor={m} busy={busy} refresh={refresh} />}
                    <MonitorVersions monitor={m} busy={busy} refresh={refresh} />
                    {m.can_reacquire && <Button variant="secondary" disabled={busy} onClick={() => void change(m, "reacquire")}>Find replacement</Button>}
                    {m.can_reacquire_episode && <Button variant="secondary" disabled={busy} onClick={() => void change(m, "reacquire_episode")}>Replace episode separately</Button>}
                    {m.extension_change && <Button disabled={busy} onClick={() => void change(m, "change_extension")}>Review extension change</Button>}
                    {controls(m).filter(a => !(a === "retry" && m.extension_change) && (a !== "remove" || !m.pack_removal_blocked)).map((a) => (
                      <Button
                        key={a}
                        variant="secondary"
                        disabled={busy}
                        onClick={() => void change(m, a)}
                      >
                        {a === "space" ? "Check space" : a === "restore"
                          ? "Restore file"
                          : a === "poll"
                            ? "Check transfer"
                            : a === "check_release" ? "Check release date"
                            : a === "search"
                              ? "Search now"
                              : a === "split_pack" ? "Search separately"
                              : a === "replace"
                                ? "Skip release"
                                : a === "retry" &&
                                    m.fulfillment.status === "available"
                                  ? "Check again"
                                  : a[0].toUpperCase() + a.slice(1)}
                      </Button>
                    ))}
                  </>
                )}
              </div>
            </article>
          </div>
        ))
      ) : (
        <section className="surface empty">
          <h2>{filtered ? "No matching monitors" : "Nothing monitored yet"}</h2>
          <p className="muted">
            {filtered
              ? "Try another search or clear the filters."
              : "Open a title in Discover to monitor a movie or choose episodes."}
          </p>
        </section>
      )}
      {(links.prev || links.next) && (
        <div className="pagination">
          <span>{total} matching</span>
          <div>
            <Button
              variant="secondary"
              disabled={!links.prev || busy}
              onClick={() => {
                setItems(undefined);
                setPage(links.prev);
                setLinks({});
                window.scrollTo(0, 0);
              }}
            >
              <ChevronLeft size={15} />
              Previous
            </Button>
            <Button
              variant="secondary"
              disabled={!links.next || busy}
              onClick={() => {
                setItems(undefined);
                setPage(links.next);
                setLinks({});
                window.scrollTo(0, 0);
              }}
            >
              Next
              <ChevronRight size={15} />
            </Button>
          </div>
        </div>
      )}
    </main>
  );
}

function RouteStatus({route}: {route?: Schema["FutureRouteStatus"]}) {
  if (!route) return null;
  return <small role={route.problem ? "alert" : undefined}>
    Automatic · {route.tag} → {route.problem || (route.profile + " · " + route.quality)}
  </small>;
}
