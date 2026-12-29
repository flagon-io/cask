"use client";

import { useEffect, useRef, useState } from "react";
import { ArrowUpCircle, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Panel } from "@/components/ui/panel";
import { SelectField, SelectItem } from "@/components/ui/select";
import {
  authenticatedApiClient,
  pageLinks,
  type PageLinks,
} from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { EmbeddedTracks } from "./embedded-tracks";
import { UpgradeFilename, versionDetails } from "./monitor-maintenance";
import { editionLabels } from "./movie-editions";
import { defaultLimits, QualityFields, validLimits, UpgradeScore, validUpgradeScore } from "./quality-fields";
import "./library-matches.css";

type S = components["schemas"];
type Target = S["LibraryUpgradeChoice"]["target"];
const title = "Upgrade library movies";

export function LibraryUpgrades() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button
        variant="secondary"
        aria-label={title}
        title={title}
        onClick={() => setOpen(true)}
      >
        <ArrowUpCircle size={17} /> Upgrade movies
      </Button>
      {open && <UpgradePanel close={() => setOpen(false)} />}
    </>
  );
}

function UpgradePanel({ close }: { close: () => void }) {
  const panel = useRef<HTMLDialogElement>(null);
  const [query, setQuery] = useState("");
  const [page, setPage] = useState<string>();
  const [links, setLinks] = useState<PageLinks>({});
  const [items, setItems] = useState<S["Item"][]>();
  const [picked, setPicked] = useState<S["LibraryMovie"][]>([]);
  const [review, setReview] = useState<S["LibraryUpgradeCandidate"][]>();
  const [targets, setTargets] = useState<Record<string, Target | undefined>>(
    {},
  );
  const [settings, setSettings] = useState<S["MovieAutomationSettings"]>();
  const [source, setSource] = useState("");
  const [client, setClient] = useState("");
  const [limits, setLimits] = useState(() => defaultLimits());
  const [score, setScore] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [added, setAdded] = useState(0);

  useEffect(() => {
    panel.current?.showModal();
  }, []);
  useEffect(() => {
    if (review) return;
    const controller = new AbortController();
    const signal = controller.signal;
    const timer = setTimeout(
      async () => {
        try {
          const api = await authenticatedApiClient(page);
          const { data, response } = await api.GET(
            "/api/v1/catalog/inventory",
            {
              params: {
                query: {
                  kind: "movie",
                  match_state: "metadata",
                  query,
                  limit: 12,
                },
              },
              signal,
              cache: "no-store",
            },
          );
          if (signal.aborted) return;
          if (
            !data?.sources?.some(
              (s) => s.kind === "local" && s.status === "connected",
            )
          )
            throw Error();
          setItems(data.items ?? []);
          setLinks(pageLinks(response));
        } catch {
          if (!signal.aborted)
            setError(
              "Cannot read local movies. Refresh Library and try again.",
            );
        }
      },
      query ? 250 : 0,
    );
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [query, page, review]);

  function browse(q: string, link?: string) {
    setItems(undefined);
    setLinks({});
    setError("");
    setQuery(q);
    setPage(link);
  }

  async function inspect() {
    setError("");
    setBusy(true);
    try {
      const api = await authenticatedApiClient();
      const [{ data, error }, { data: setup }] = await Promise.all([
        api.POST("/api/v1/monitors/library-upgrades/review", {
          body: { targets: picked },
        }),
        api.GET("/api/v1/movie-automation", { cache: "no-store" }),
      ]);
      if (!data) {
        setError(error?.detail ?? "Could not inspect the selected movies.");
        return;
      }
      if (!setup?.endpoints_available || !setup.can_import) {
        setError("Check download connections and import folders in Settings.");
        return;
      }
      const first = setup.endpoints.sources?.[0];
      setSource(first?.binding ?? "");
      setClient(
        setup.endpoints.clients?.find((c) => c.protocol === first?.protocol)
          ?.binding ?? "",
      );
      setSettings(setup);
      setTargets({});
      setConfirmed(false);
      setReview(data.items);
    } catch {
      setError(
        "Could not inspect the selected movies. Check your connections.",
      );
    } finally {
      setBusy(false);
    }
  }

  const sources = settings?.endpoints.sources ?? [];
  const current = sources.find((s) => s.binding === source);
  const clients = (settings?.endpoints.clients ?? []).filter(
    (c) => current && c.protocol === current.protocol,
  );
  const choices: S["LibraryUpgradeChoice"][] = [];
  for (const row of review ?? []) {
    const { item_id, tmdb_id, movie_edition, file, problem } = row;
    const target = targets[item_id];
    if (target && file && !problem)
      choices.push({
        item_id,
        tmdb_id,
        movie_edition,
        target,
        upgrade_score: Number(score) || undefined,
        version_id: file.id,
      });
  }
  const ready =
    confirmed &&
    choices.length > 0 &&
    clients.some((c) => c.binding === client) &&
    validUpgradeScore(limits, Number(score)) &&
    validLimits(limits);
  async function save() {
    if (!ready || busy) return;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const { data, error } = await api.PUT(
        "/api/v1/monitors/library-upgrades",
        {
          body: {
            targets: choices,
            confirm: confirmed,
            rule: {
              ...limits,
              copy_to_library: true,
              source_binding: source,
              client_binding: client,
            },
          },
        },
      );
      if (!data) {
        setError(
          error?.detail ?? "Review these files again before starting upgrades.",
        );
        return;
      }
      setAdded(data.count);
    } catch {
      setError("Could not confirm the change. Check Wanted before retrying.");
    } finally {
      setBusy(false);
      setConfirmed(false);
    }
  }

  return (
    <Panel
      ref={panel}
      aria-labelledby="library-upgrade-title"
      className="title-dialog monitor-dialog match-panel"
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) close();
      }}
    >
      <div className="dialog-top">
        <h2 id="library-upgrade-title">{title}</h2>
        <Button
          aria-label="Close"
          variant="ghost"
          size="icon"
          disabled={busy}
          onClick={close}
        >
          <X size={16} />
        </Button>
      </div>
      <div
        className="panel-body"
        key={added ? "done" : review ? "review" : "pick"}
      >
        {added ? (
          <p role="status">
            Monitoring {added} {added === 1 ? "movie" : "movies"} for upgrades.{" "}
            <a href="#wanted" onClick={close}>
              Open Wanted
            </a>
          </p>
        ) : !review ? (
          <>
            <p>
              Choose up to 12 local movies. Match untagged titles in Library
              first. Inspection checks files and connected managers without
              starting downloads.
            </p>
            <Input
              type="search"
              aria-label="Search local movies"
              placeholder="Search local movies"
              maxLength={200}
              value={query}
              disabled={busy}
              onChange={(e) => browse(e.target.value)}
            />
            {!items && !error && <p role="status">Loading movies...</p>}
            {items?.length === 0 && <p>No matched movies found.</p>}
            {items?.map((item) =>
              (item.movie_editions?.length ? item.movie_editions : [""]).map(
                (cut) => {
                  const choice = {
                    item_id: item.id,
                    tmdb_id: item.tmdbId!,
                    movie_edition: cut || undefined,
                  };
                  const selected = picked.find(
                    (p) => p.tmdb_id === item.tmdbId,
                  );
                  const checked =
                    selected?.item_id === item.id &&
                    selected.movie_edition === choice.movie_edition;
                  return (
                    <label key={item.id + cut} className="monitor-check">
                      <input
                        type="checkbox"
                        checked={checked}
                        disabled={
                          busy ||
                          !item.tmdbId ||
                          (!checked && (picked.length >= 12 || !!selected))
                        }
                        onChange={() =>
                          setPicked(
                            checked
                              ? picked.filter((p) => p !== selected)
                              : [...picked, choice],
                          )
                        }
                      />
                      {item.title} ({item.year}) {cut && editionLabels([cut])}
                    </label>
                  );
                },
              ),
            )}
            <div className="match-tabs">
              {links.prev && (
                <Button
                  variant="secondary"
                  disabled={busy}
                  onClick={() => browse(query, links.prev)}
                >
                  Previous
                </Button>
              )}
              {links.next && (
                <Button
                  variant="secondary"
                  disabled={busy}
                  onClick={() => browse(query, links.next)}
                >
                  Next
                </Button>
              )}
              <Button disabled={busy || !picked.length} onClick={inspect}>
                {busy
                  ? "Inspecting..."
                  : "Inspect selected (" + picked.length + ")"}
              </Button>
            </div>
          </>
        ) : (
          <>
            <p>
              Choose a higher resolution for each movie you want Cask to manage.
              Skipped files stay unchanged.
            </p>
            {review.map((row) => (
              <div key={row.item_id} className="match-origin">
                <strong>
                  {row.title} ({row.year}){" "}
                  {row.movie_edition && editionLabels([row.movie_edition])}
                </strong>
                {row.file && (
                  <>
                    <span>{versionDetails(row.file)}</span>
                    <UpgradeFilename file={row.file} />
                    <EmbeddedTracks file={row.file} />
                  </>
                )}
                {row.problem ? (
                  <span>{row.problem}</span>
                ) : (
                  row.file && (
                    <SelectField
                      aria-label={"Upgrade target for " + row.title}
                      disabled={busy}
                      value={targets[row.item_id] ?? "skip"}
                      onValueChange={(v) => {
                        setConfirmed(false);
                        setTargets({
                          ...targets,
                          [row.item_id]:
                            v === "skip" ? undefined : (v as Target),
                        });
                      }}
                    >
                      <SelectItem value="skip">Skip</SelectItem>
                      {row.file.quality === "720p" && (
                        <SelectItem value="1080p">1080p</SelectItem>
                      )}
                      <SelectItem value="2160p">2160p</SelectItem>
                    {row.file.quality === "720p" && (
                      <SelectItem value="2160p_via_1080p">2160p, accept 1080p while waiting</SelectItem>
                    )}
                    </SelectField>
                  )
                )}
              </div>
            ))}
            {choices.length > 0 && (
              <fieldset
                disabled={busy}
                className="match-origin"
                onChange={() => setConfirmed(false)}
              >
                <legend>Upgrade settings</legend>
                <SelectField
                  aria-label="Upgrade source"
                  value={source}
                  onValueChange={(v) => {
                    setConfirmed(false);
                    setSource(v);
                    const protocol = sources.find(
                      (s) => s.binding === v,
                    )?.protocol;
                    setClient(
                      settings?.endpoints.clients?.find(
                        (c) => c.protocol === protocol,
                      )?.binding ?? "",
                    );
                  }}
                >
                  {sources.map((s) => (
                    <SelectItem key={s.binding} value={s.binding}>
                      {s.name}
                    </SelectItem>
                  ))}
                </SelectField>
                <SelectField
                  aria-label="Upgrade client"
                  value={client}
                  onValueChange={(v) => {
                    setConfirmed(false);
                    setClient(v);
                  }}
                >
                  {clients.map((c) => (
                    <SelectItem key={c.binding} value={c.binding}>
                      {c.name}
                    </SelectItem>
                  ))}
                </SelectField>
                {!clients.length && (
                  <p>
                    Configure a compatible source and download client in
                    Settings.
                  </p>
                )}
                <details>
                  <summary>Release filters and profiles</summary>
                  <QualityFields
                    value={limits}
                    change={(v) => {
                      setConfirmed(false);
                      setLimits(v);
                    }}
                    perFileResolution
                    usenet={current?.protocol === "usenet"}
                  />
                </details>
                <UpgradeScore limits={limits} value={score} disabled={busy}
                  change={(value) => { setConfirmed(false); setScore(value); }} />
                {!validLimits(limits) && <p>Check your release filters.</p>}
              </fieldset>
            )}
            {choices.length > 0 && (
              <label className="monitor-check">
                <input
                  type="checkbox"
                  disabled={busy}
                  checked={confirmed}
                  onChange={(e) => setConfirmed(e.target.checked)}
                />
                Allow Cask to download upgrades and replace the selected files
                automatically. Keep originals for rollback in Wanted.
              </label>
            )}
            <div className="match-tabs">
              <Button
                variant="secondary"
                disabled={busy}
                onClick={() => {
                  setReview(undefined);
                  setError("");
                  setItems(undefined);
                }}
              >
                Change selection
              </Button>
              <Button disabled={busy || !ready} onClick={save}>
                Start upgrades ({choices.length})
              </Button>
            </div>
          </>
        )}
        {error && <p role="alert">{error}</p>}
      </div>
    </Panel>
  );
}
