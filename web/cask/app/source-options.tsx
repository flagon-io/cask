"use client";

import { useId } from "react";
import type { components } from "@/lib/generated/api";

type Schema = components["schemas"];
type Config = Schema["AcquisitionConnectionConfig"];

export function SourceOptions({
  adapter,
  config,
  categories,
  update,
}: {
  adapter: Schema["AcquisitionAdapter"];
  config: Config;
  categories: Schema["AcquisitionCategory"][];
  update: (config: Config) => void;
}) {
  const list = useId();
  const proxy = config.flaresolverr_url !== undefined;
  const canFilter = adapter.capabilities.includes("media_categories");
  if (!adapter.capabilities.includes("flaresolverr")) return null;

  return (
    <div className="source-options span-two">
      <label>
        Connection method
        <select
          value={proxy ? "proxy" : "direct"}
          onChange={(e) =>
            update({
              ...config,
              flaresolverr_url: e.target.value === "proxy" ? "" : undefined,
            })
          }
        >
          <option value="direct">Direct</option>
          <option value="proxy">FlareSolverr</option>
        </select>
      </label>
      {proxy && (
        <label>
          FlareSolverr URL
          <input
            type="url"
            aria-label="FlareSolverr URL"
            placeholder="http://flaresolverr:8191"
            value={config.flaresolverr_url}
            required
            maxLength={2048}
            autoComplete="off"
            onChange={(e) =>
              update({ ...config, flaresolverr_url: e.target.value })
            }
          />
          <small>
            Use a trusted private service. FlareSolverr can log this source’s
            search terms and API key. Protect its logs.
          </small>
        </label>
      )}
      {canFilter && (
        <details open={!!config.movie_category || !!config.series_category}>
          <summary>Movie and TV categories</summary>
          <small>
            Leave blank to search all categories.{" "}
            {categories.length
              ? "Choose an advertised category or enter an ID."
              : "Test this source, then edit it to see suggested IDs."}
          </small>
          <datalist id={list}>
            {categories.map((category) => (
              <option key={category.id} value={category.id}>
                {category.name}
              </option>
            ))}
          </datalist>
          <div className="form-grid">
            {(["movie_category", "series_category"] as const).map((field) => (
              <label key={field}>
                {field === "movie_category" ? "Movie category" : "TV category"}
                <input
                  type="number"
                  inputMode="numeric"
                  list={list}
                  min={1}
                  max={9999999}
                  placeholder="All categories"
                  value={config[field] ?? ""}
                  onChange={(e) =>
                    update({
                      ...config,
                      [field]:
                        e.target.value === ""
                          ? undefined
                          : Number(e.target.value),
                    })
                  }
                />
              </label>
            ))}
          </div>
        </details>
      )}
    </div>
  );
}

export function ClientPaths({
  config,
  update,
}: {
  config: Config;
  update: (config: Config) => void;
}) {
  const remote = config.remote_download_root ?? "";
  const folder = config.download_subfolder ?? "";
  const folderID = useId();
  const example = folder ? `${folder}/Film.mkv` : "Film.mkv";
  return (
    <div className="source-options span-two">
      <details>
        <summary>Import paths{remote && " · Custom"}</summary>
        <small>
          Leave these blank to use the installation default. Map a folder only
          if this client sees completed downloads at a different path.
        </small>
        <div className="form-grid">
          <label>
            Client folder
            <input
              value={remote}
              placeholder="/data/complete"
              maxLength={1024}
              required={!!folder}
              onChange={(e) => update({ ...config, remote_download_root: e.target.value })}
            />
          </label>
          <label>
            Cask subfolder
            <input
              value={folder}
              placeholder="Optional, e.g. torrents"
              maxLength={1024}
              aria-describedby={folderID}
              onChange={(e) => update({ ...config, download_subfolder: e.target.value })}
            />
          </label>
        </div>
        <small id={folderID} className="mapping-example" aria-live="polite">
          {remote ? (
            <>Cask reads <code>{remote}/Film.mkv</code> from <code>{example}</code> inside the downloads folder.</>
          ) : (
            "Use a relative subfolder inside the downloads folder."
          )}
        </small>
        <small>
          Enable imports in Compose or Unraid first. Saving a change requires
          reviewing existing rules and monitors.
        </small>
      </details>
    </div>
  );
}
