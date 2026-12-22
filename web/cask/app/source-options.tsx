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
            Use a service you trust. It receives this source’s full search URL,
            including the API key if set. Other sources stay separate.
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
