"use client";

import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import type { components } from "@/lib/generated/api";

type Item = components["schemas"]["Item"];
export type LibrarySort =
  "" | "added" | "recent" | "year_asc" | "year_desc" | "title_desc";
export type Browse = {
  query: string;
  player: string;
  kind: "" | "movie" | "series";
  genre: string;
  sort: LibrarySort;
  page?: string;
};
const initial: Browse = {
  query: "",
  player: "",
  kind: "",
  genre: "",
  sort: "",
};
type Visit = { browse: Browse; titles: Item[]; scroll: number };

// Keep private searches, player links and signed cursors out of URLs and
// persistent browser history. The workspace remounts on account changes.
export function useLibraryNavigation(active: boolean, rendered?: Browse) {
  const entries = useRef(new Map<string, Visit>());
  const [visit, setVisit] = useState<Visit>({
    browse: initial,
    titles: [],
    scroll: 0,
  });
  const [draft, setDraft] = useState("");
  const [resumeTrack, setResumeTrack] = useState<string>();
  const { browse, titles } = visit;
  const selectedItem = titles.at(-1);
  const current = useRef(visit);
  const restore = useRef<number | undefined>(undefined);
  const typing = useRef(false);

  const write = useCallback((next: Visit, replace: boolean) => {
    const map = entries.current;
    const key =
      replace && map.has(history.state?.caskVisit)
        ? history.state.caskVisit
        : Array.from(crypto.getRandomValues(new Uint32Array(3))).join("-");
    map.set(key, next);
    if (map.size > 64) map.delete(map.keys().next().value!);
    if (replace) history.replaceState({ caskVisit: key }, "");
    else history.pushState({ caskVisit: key }, "");
    current.current = next;
    setVisit(next);
  }, []);

  useLayoutEffect(() => {
    if (!active) return;
    const mode = history.scrollRestoration;
    history.scrollRestoration = "manual";
    function sync() {
      if (location.hash !== "#library") return;
      typing.current = false;
      const entry = entries.current.get(history.state?.caskVisit);
      const next = entry ?? {
        browse: current.current.browse,
        titles: [],
        scroll: 0,
      };
      if (!entry) write(next, true);
      else {
        current.current = next;
        setVisit(next);
      }
      restore.current = next.scroll;
      setDraft(next.browse.query);
      // History can reopen a title. Only a fresh Play gesture starts video.
      setResumeTrack(undefined);
    }
    function remember() {
      if (
        restore.current === undefined &&
        !current.current.titles.length &&
        entries.current.get(history.state?.caskVisit) === current.current
      )
        current.current.scroll = window.scrollY;
    }
    sync();
    window.addEventListener("popstate", sync);
    window.addEventListener("scroll", remember, { passive: true });
    return () => {
      history.scrollRestoration = mode;
      window.removeEventListener("popstate", sync);
      window.removeEventListener("scroll", remember);
    };
  }, [active, write]);

  useLayoutEffect(() => {
    if (active && rendered === browse && restore.current !== undefined) {
      window.scrollTo({ top: restore.current, behavior: "instant" });
      restore.current = undefined;
    }
  }, [active, visit, rendered, browse]);

  const change = useCallback(
    (patch: Partial<Browse>, mode: "push" | "replace" | "type" = "push") => {
      const old = current.current;
      const next = { ...old.browse, page: undefined, ...patch };
      const replace =
        mode === "replace" ||
        (mode === "type" && typing.current) ||
        !!old.titles.length;
      typing.current = mode === "type";
      if (mode !== "type") setDraft(next.query);
      if (
        !old.titles.length &&
        (Object.keys(next) as (keyof Browse)[]).every(
          (k) => next[k] === old.browse[k],
        )
      )
        return;
      if (!old.titles.length) old.scroll = window.scrollY;
      setResumeTrack(undefined);
      restore.current = undefined;
      write({ browse: next, titles: [], scroll: 0 }, replace);
      window.scrollTo({ top: 0, behavior: "instant" });
    },
    [write],
  );

  useEffect(() => {
    if (!active || selectedItem || draft.trim() === browse.query) return;
    const timer = setTimeout(
      () => change({ query: draft.trim() }, "type"),
      260,
    );
    return () => clearTimeout(timer);
  }, [active, draft, browse, selectedItem, change]);

  function open(item: Item, track?: string) {
    typing.current = false;
    const old = current.current;
    if (!old.titles.length) old.scroll = window.scrollY;
    setResumeTrack(track);
    write({ ...old, titles: [item] }, !!old.titles.length);
  }
  function related(item: Item) {
    setResumeTrack(undefined);
    write({ ...visit, titles: [...titles.slice(-9), item] }, true);
  }
  function back() {
    setResumeTrack(undefined);
    write({ ...visit, titles: titles.slice(0, -1) }, true);
  }
  function close() {
    if (entries.current.get(history.state?.caskVisit) === visit) history.back();
    else write({ ...visit, titles: [] }, true);
  }
  return {
    browse,
    draft,
    setDraft,
    change,
    selectedItem,
    resumeTrack,
    open,
    related,
    close,
    parent: titles.at(-2),
    back,
  };
}
