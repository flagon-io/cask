"use client";

import { revealShelfCard } from "./shelf-focus";
import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
} from "react";
import {
  Check,
  ChevronLeft,
  ChevronRight,
  Globe,
  LayoutGrid,
  Pin,
  Search,
  X,
  ArrowLeft,
  Ellipsis,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogTitle,
  DialogContent,
  DialogDescription,
  DialogTrigger,
  DialogClose,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { authClient } from "@/lib/auth-client";
import type { components } from "@/lib/generated/api";
import { ServiceSkeleton } from "./skeletons";

type Service = components["schemas"]["WatchProvider"];
type Props = {
  services: Service[];
  selected: number;
  onSelect: (id: number) => void;
  loading: boolean;
  error: string;
  retry: () => void;
  region: string;
  onRegion: (code: string) => void;
};

// ISO 3166-1 alpha-2. Display names come from the browser.
export const codes =
  "AW AF AO AI AX AL AD AE AR AM AS AQ TF AG AU AT AZ BI BE BJ BQ BF BD BG BH BS BA BL BY BZ BM BO BR BB BN BT BV BW CF CA CC CH CL CN CI CM CD CG CK CO KM CV CR CU CW CX KY CY CZ DE DJ DM DK DO DZ EC EG ER EH ES EE ET FI FJ FK FR FO FM GA GB GE GG GH GI GN GP GM GW GQ GR GD GL GT GF GU GY HK HM HN HR HT HU ID IM IN IO IE IR IQ IS IL IT JM JE JO JP KZ KE KG KH KI KN KR KW LA LB LR LY LC LI LK LS LT LU LV MO MF MA MC MD MG MV MX MH MK ML MT MM ME MN MP MZ MR MS MQ MU MW MY YT NA NC NE NF NG NI NU NL NO NP NR NZ OM PK PA PN PE PH PW PG PL PR KP PT PY PS PF QA RE RO RU RW SA SD SN SG GS SH SJ SB SL SV SM SO PM RS SS ST SR SK SI SE SZ SX SC SY TC TD TG TH TJ TK TM TL TO TT TN TR TV TW TZ UG UA UM UY US UZ VA VC VE VG VI VN VU WF WS YE ZA ZM ZW".split(
    " ",
  );
const all = { id: 0, name: "All services" };

function Logo({ service }: { service: Service }) {
  const [failed, setFailed] = useState("");
  const logo = service.logo_url;
  const hue = (service.id * 137) % 360;
  const initials = service.name
    .trim()
    .split(/\s+/)
    .slice(0, 2)
    .map((word) => Array.from(word)[0])
    .join("")
    .toUpperCase();
  return (
    <span
      className="stream-logo"
      aria-hidden
      style={{ "--hue": hue } as CSSProperties}
    >
      {!service.id ? (
        <LayoutGrid size={21} />
      ) : logo && failed !== logo ? (
        <img
          loading="lazy"
          alt=""
          src={logo}
          referrerPolicy="no-referrer"
          onError={() => setFailed(logo)}
        />
      ) : (
        <span className="stream-initials">{initials}</span>
      )}
    </span>
  );
}

function readPins(key: string) {
  try {
    const saved: unknown = JSON.parse(localStorage.getItem(key) ?? "[]");
    if (Array.isArray(saved))
      return saved.filter((v): v is number => Number.isSafeInteger(v) && v > 0);
  } catch {}
  return [];
}

function matches(label: string, query: string) {
  const fold = (s: string) =>
    s
      .normalize("NFKD")
      .replace(/\p{M}/gu, "")
      .toLowerCase()
      .replace(/[^\p{L}\p{N}+]/gu, "");
  return fold(label).includes(fold(query));
}

export function Streaming({
  services,
  selected,
  onSelect,
  loading,
  error,
  retry,
  region,
  onRegion,
}: Props) {
  const { data: session } = authClient.useSession();
  const key = "cask.services." + session?.user.id;
  const [pins, setPins] = useState<number[]>(() => readPins(key));
  const [open, setOpen] = useState(false);
  const [regions, setRegions] = useState(false);
  const [term, setTerm] = useState("");
  const [edges, setEdges] = useState({ left: false, right: false });
  const rail = useRef<HTMLDivElement>(null);
  const search = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const names = useMemo(
    () => new Intl.DisplayNames(["en"], { type: "region" }),
    [],
  );
  const countries = useMemo(
    () =>
      codes
        .map((code) => ({ code, name: names.of(code) ?? code }))
        .sort((a, b) => a.name.localeCompare(b.name, "en")),
    [names],
  );
  const ordered = useMemo(() => {
    const byId = new Map(services.map((p) => [p.id, p]));
    const preferred = pins.flatMap((id) => byId.get(id) ?? []);
    const others = services.filter((p) => !pins.includes(p.id));
    const shown = [...preferred, ...others].slice(0, 18);
    if (selected && byId.has(selected) && !shown.some((p) => p.id === selected))
      shown.unshift(byId.get(selected)!);
    return [all, ...shown];
  }, [services, pins, selected]);
  useEffect(() => {
    const el = rail.current;
    if (!el) return;
    function measure() {
      const node = rail.current;
      if (node)
        setEdges({
          left: node.scrollLeft > 2,
          right: node.scrollWidth - node.clientWidth - node.scrollLeft > 2,
        });
    }
    const active = el.querySelector<HTMLElement>('[aria-pressed="true"]');
    if (active) {
      const x =
        active.getBoundingClientRect().left - el.getBoundingClientRect().left;
      const inset = parseFloat(getComputedStyle(el).scrollPaddingLeft);
      if (x < inset || x + active.offsetWidth > el.clientWidth - inset)
        el.scrollLeft += x - (el.clientWidth - active.offsetWidth) / 2;
    }
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(el);
    el.addEventListener("scroll", measure, { passive: true });
    return () => {
      observer.disconnect();
      el.removeEventListener("scroll", measure);
    };
  }, [ordered, loading]);
  function move(d: number) {
    const el = rail.current;
    if (el)
      el.scrollBy({
        left: d * el.clientWidth * 0.8,
        behavior: matchMedia("(prefers-reduced-motion: reduce)").matches
          ? "instant"
          : "smooth",
      });
  }
  function pin(id: number) {
    const changed = pins.includes(id)
      ? pins.filter((v) => v !== id)
      : [id, ...pins];
    setPins(changed);
    try {
      localStorage.setItem(key, JSON.stringify(changed));
    } catch {}
  }
  function switchList(showRegions: boolean) {
    setTerm("");
    setRegions(showRegions);
    list.current?.scrollTo(0, 0);
    search.current?.focus();
  }
  function pick(id: number) {
    onSelect(id);
    setOpen(false);
  }
  const results =
    open && !regions ? services.filter((p) => matches(p.name, term)) : [];
  const codeQuery = term.trim().toUpperCase();
  const countriesShown = regions
    ? countries
        .filter((c) => matches(c.name, term) || c.code === codeQuery)
        .sort(
          (a, b) => Number(b.code === codeQuery) - Number(a.code === codeQuery),
        )
    : [];
  return (
    <section className="streaming" aria-label="Streaming catalogs">
      {loading ? (
        <ServiceSkeleton />
      ) : (
        <div
          className="stream-window"
          data-left={edges.left}
          data-right={edges.right}
        >
          <div className="stream-rail" ref={rail} onFocus={revealShelfCard}>
            {ordered.map((p) => (
              <Button
                key={p.id}
                className="stream-tile"
                variant="ghost"
                title={p.name}
                aria-label={p.name}
                aria-pressed={selected === p.id}
                onClick={() => onSelect(p.id === selected ? 0 : p.id)}
              >
                <Logo service={p} />
                <span className="stream-label">{p.id ? p.name : "All"}</span>
              </Button>
            ))}
            {(error || !services.length) && (
              <div role="status" className="stream-empty">
                {error ? "Services unavailable" : "No services for " + region}
                {error && (
                  <Button variant="link" onClick={retry}>
                    Retry
                  </Button>
                )}
              </div>
            )}
          </div>
          {edges.left && (
            <Button
              className="stream-scroll prev"
              aria-label="Previous services"
              onClick={() => move(-1)}
            >
              <ChevronLeft />
            </Button>
          )}
          {edges.right && (
            <Button
              className="stream-scroll next"
              aria-label="Next services"
              onClick={() => move(1)}
            >
              <ChevronRight />
            </Button>
          )}
        </div>
      )}
      <Dialog
        open={open}
        onOpenChange={(value) => {
          if (value) switchList(false);
          setOpen(value);
        }}
      >
        <DialogTrigger asChild>
          <Button
            variant="ghost"
            className="stream-tile stream-browse"
            aria-label="Browse streaming services"
          >
            <span className="stream-logo">
              <Ellipsis size={22} />
            </span>
            <span className="stream-label">Browse</span>
          </Button>
        </DialogTrigger>
        <DialogContent
          className="stream-picker"
          showCloseButton={false}
          onOpenAutoFocus={(e) => {
            e.preventDefault();
            if (matchMedia("(pointer: coarse)").matches) list.current?.focus();
            else search.current?.focus();
          }}
        >
          <div className="stream-top">
            {regions && (
              <Button
                variant="ghost"
                className="icon-button"
                aria-label="Back to services"
                onClick={() => switchList(false)}
              >
                <ArrowLeft size={18} />
              </Button>
            )}
            <DialogTitle>
              {regions ? "Streaming region" : "Streaming services"}
            </DialogTitle>
            {!regions && (
              <Button
                variant="ghost"
                aria-label="Change streaming region"
                className="stream-country"
                onClick={() => switchList(true)}
              >
                <Globe size={15} />
                {region}
              </Button>
            )}
            <DialogClose asChild>
              <Button
                variant="ghost"
                className="icon-button"
                aria-label="Close service picker"
              >
                <X size={18} />
              </Button>
            </DialogClose>
          </div>
          <DialogDescription className="sr-only">
            {regions
              ? "Choose your country or region."
              : "Select a service to browse its catalog or pin it to the front of the row."}
          </DialogDescription>
          <div className="stream-search">
            <Search size={17} aria-hidden />
            <Input
              ref={search}
              type="search"
              autoComplete="off"
              aria-label={regions ? "Find a region" : "Find a service"}
              placeholder={regions ? "Country or region" : "Search services"}
              value={term}
              onChange={(e) => {
                setTerm(e.target.value);
                list.current?.scrollTo(0, 0);
              }}
              onKeyDown={(e) => {
                if (e.key === "ArrowDown") {
                  e.preventDefault();
                  list.current?.querySelector("button")?.focus();
                }
                if (e.key === "Enter" && term.trim()) {
                  e.preventDefault();
                  if (
                    regions &&
                    (countriesShown.length === 1 ||
                      countriesShown[0]?.code === codeQuery)
                  ) {
                    onRegion(countriesShown[0].code);
                    switchList(false);
                  }
                  if (!regions && results.length === 1) pick(results[0].id);
                }
              }}
            />
          </div>
          <div className="stream-list" ref={list} tabIndex={-1}>
            {regions ? (
              countriesShown.map((c) => (
                <Button
                  key={c.code}
                  variant="ghost"
                  className="stream-row"
                  aria-pressed={region === c.code}
                  onClick={() => {
                    onRegion(c.code);
                    switchList(false);
                  }}
                >
                  <span className="country-code">{c.code}</span>
                  {c.name}
                  {c.code === region && <Check size={16} />}
                </Button>
              ))
            ) : loading ? (
              <p role="status">Loading services…</p>
            ) : (
              <>
                {!term && (
                  <Button
                    variant="ghost"
                    className="stream-row"
                    onClick={() => pick(0)}
                    aria-pressed={!selected}
                  >
                    <Logo service={all} />
                    {all.name}
                    {!selected && <Check size={16} />}
                  </Button>
                )}
                {results.map((p) => (
                  <div className="service-entry" key={p.id}>
                    <Button
                      variant="ghost"
                      className="stream-row"
                      aria-pressed={selected === p.id}
                      onClick={() => pick(p.id)}
                    >
                      <Logo service={p} />
                      <span>{p.name}</span>
                      {selected === p.id && <Check size={16} />}
                    </Button>
                    <Button
                      variant="ghost"
                      className="service-pin"
                      aria-label={
                        (pins.includes(p.id) ? "Unpin " : "Pin ") + p.name
                      }
                      aria-pressed={pins.includes(p.id)}
                      onClick={() => pin(p.id)}
                    >
                      <Pin
                        size={16}
                        fill={pins.includes(p.id) ? "currentColor" : "none"}
                      />
                    </Button>
                  </div>
                ))}
              </>
            )}
            {(regions
              ? !countriesShown.length
              : !loading && !results.length) && (
              <p role="status">
                {regions
                  ? "No matching regions"
                  : error
                    ? "Services unavailable. Try again later."
                    : term
                      ? "No matching services"
                      : "No services for " + region}
              </p>
            )}
          </div>
          <div className="stream-footer">
            {regions
              ? "Availability varies by region."
              : "Pin services to show them first."}
            <a
              href="https://www.justwatch.com"
              target="_blank"
              rel="noreferrer"
            >
              JustWatch
            </a>
          </div>
        </DialogContent>
      </Dialog>
    </section>
  );
}
