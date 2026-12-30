import { authenticatedApiClient } from "@/lib/api-client";

export async function searchMedia(
  kind: "movie" | "series",
  query: string,
  signal: AbortSignal,
  page = 1,
) {
  const api = await authenticatedApiClient();
  if (/^#\d+$/.test(query)) {
    const { data, error } = await api.GET(
      "/api/v1/discovery/media/{kind}/{id}",
      {
        params: { path: { kind, id: Number(query.slice(1)) } },
        signal,
        cache: "no-store",
      },
    );
    if (!data) throw Error(error?.detail || "Could not find that ID.");
    return { items: [data], totalPages: 1 };
  }
  const { data, error } = await api.GET("/api/v1/discovery/search", {
    params: { query: { kind, query, page, release: "all" } },
    signal,
    cache: "no-store",
  });
  if (!data)
    throw Error(error?.detail || "Check the TMDB connection and try again.");
  return data;
}
