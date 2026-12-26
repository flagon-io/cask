"use client";

import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { FeedTop } from "./feed-top";
import { Button } from "@/components/ui/button";
import {
  authenticatedApiClient,
  pageLinks,
  type PageLinks,
} from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import type { Browse } from "./library-navigation";

export type LibraryWindow = {
  inventory: components["schemas"]["Inventory"];
  links: PageLinks;
  browse: Browse;
  revision: number;
};

// Closing a player refreshes Continue watching. Keep the reader's place
// only when the first page still describes the same run of titles.
export function refreshWindow(
  old: LibraryWindow | undefined,
  fresh: LibraryWindow,
): LibraryWindow {
  const head = fresh.inventory.items ?? [];
  const items = old?.inventory.items ?? [];
  if (
    !old ||
    old.browse !== fresh.browse ||
    old.revision !== fresh.revision ||
    old.inventory.total !== fresh.inventory.total ||
    !head.length ||
    head.length >= items.length ||
    !head.every((item, i) => item.id === items[i].id)
  )
    return fresh;
  return {
    ...fresh,
    links: old.links,
    inventory: {
      ...fresh.inventory,
      items: [...head, ...items.slice(head.length)],
    },
  };
}

export function LibraryScroll({
  feed,
  paused,
  append,
  forbidden,
  onPages,
  restart,
}: {
  feed: LibraryWindow;
  paused: boolean;
  append: (next: LibraryWindow) => void;
  forbidden: () => void;
  onPages: () => void;
  restart: () => void;
}) {
  const footer = useRef<HTMLElement>(null);
  const focusIndex = useRef<number | null>(null);
  const pending = useRef<AbortController | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<"retry" | "changed">();
  const {
    inventory,
    links: { next },
  } = feed;
  const count = inventory.items?.length ?? 0;

  useLayoutEffect(() => {
    if (!paused && focusIndex.current !== null) {
      footer.current
        ?.closest("section")
        ?.querySelectorAll<HTMLElement>(
          ".library-grid .library-tile, .title-link",
        )
        [focusIndex.current]?.focus();
    }
    focusIndex.current = null;
    setProblem(undefined);
    setBusy(false);
    return () => {
      pending.current?.abort();
      pending.current = null;
    };
  }, [feed, paused]);

  const more = useCallback(
    async (keyboard = false) => {
      if (!next || pending.current || paused) return;
      const controller = new AbortController();
      pending.current = controller;
      const { signal } = controller;
      setBusy(true);
      setProblem(undefined);
      try {
        const api = await authenticatedApiClient(next);
        if (signal.aborted) return;
        const { data, response } = await api.GET("/api/v1/catalog/inventory", {
          cache: "no-store",
          signal: AbortSignal.any([signal, AbortSignal.timeout(15000)]),
        });
        if (signal.aborted) return;
        if (response.status === 403) return forbidden();
        if (response.status === 422) return setProblem("changed");
        if (!data || !response.ok) throw Error();
        const links = pageLinks(response);
        const items = inventory.items ?? [];
        const seen = new Set(items.map((item) => item.id));
        if (
          data.offset !== items.length ||
          data.total !== inventory.total ||
          !data.items?.length ||
          links.next === next ||
          data.items.some((item) => seen.has(item.id))
        ) {
          setProblem("changed");
          return;
        }
        if (keyboard) focusIndex.current = items.length;
        append({
          ...feed,
          links: { next: links.next },
          inventory: { ...inventory, items: [...items, ...data.items] },
        });
      } catch {
        if (!signal.aborted) setProblem("retry");
      } finally {
        if (pending.current === controller) {
          pending.current = null;
          setBusy(false);
        }
      }
    },
    [next, paused, inventory, feed, append, forbidden],
  );

  useEffect(() => {
    const node = footer.current;
    if (
      !node ||
      !next ||
      paused ||
      problem ||
      busy ||
      !window.IntersectionObserver
    )
      return;
    let active = true;
    const observer = new IntersectionObserver(
      (entries) => {
        if (active && entries.some((e) => e.isIntersecting)) void more();
      },
      { rootMargin: "0px 0px 480px" },
    );
    observer.observe(node);
    return () => {
      active = false;
      observer.disconnect();
    };
  }, [next, paused, problem, busy, more]);

  if (!next && count <= inventory.limit) return null;
  return (
    <>
      <FeedTop
        back={() => {
          window.scrollTo({ top: 0, behavior: "instant" });
          footer.current
            ?.closest("section")
            ?.querySelector<HTMLElement>(".tabs .selected")
            ?.focus({ preventScroll: true });
        }}
      />
      <nav
        ref={footer}
        className="pagination library-scroll"
        aria-label="Library results"
      >
        <span className="muted" role="status">
          {problem === "changed"
            ? "Library changed. Refresh to see the new order."
            : problem
              ? "Couldn’t load more titles."
              : busy
                ? "Loading more titles…"
                : count.toLocaleString() +
                  " of " +
                  inventory.total.toLocaleString() +
                  " titles"}
        </span>
        <div>
          {problem === "changed" ? (
            <Button variant="secondary" onClick={restart}>
              Refresh results
            </Button>
          ) : (
            next && (
              <Button
                variant="secondary"
                aria-disabled={busy || paused}
                onClick={(e) => void more(e.detail === 0)}
              >
                {problem ? "Retry" : "Load more"}
              </Button>
            )
          )}
          <Button variant="ghost" onClick={onPages}>
            Use pages
          </Button>
        </div>
      </nav>
    </>
  );
}
