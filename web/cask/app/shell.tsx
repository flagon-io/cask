"use client";
import { Lettering } from "./wordmark";
import { Button } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import {
  Dialog,
  DialogDescription,
  DialogContent,
  DialogTitle,
  DialogClose,
  DialogTrigger,
} from "@/components/ui/dialog";
import {
  Tooltip,
  TooltipProvider,
  TooltipTrigger,
  TooltipContent,
} from "@/components/ui/tooltip";
import { useInstallAction } from "./install";
import { useLayoutEffect, useState } from "react";
import { SignInMethods } from "./sign-in-methods";

import {
  Ban,
  Search,
  CalendarDays,
  Activity,
  Bell,
  Compass,
  LibraryBig,
  Columns2,
  PanelLeftClose,
  PanelLeftOpen,
  ListVideo,
  LogOut,
  Settings2,
  SlidersHorizontal,
  ListChecks,
  Plug,
  ShieldCheck,
  Users,
  WandSparkles,
  ArrowUpRight,
  ChevronRight,
  Download,
  type LucideIcon,
} from "lucide-react";

export type View =
  | "discover"
  | "library"
  | "blocklist"
  | "wanted"
  | "requests"
  | "activity"
  | "health"
  | "comparison"
  | "settings"
  | "connections"
  | "acquisition"
  | "vpn"
  | "members"
  | "profiles"
  | "permissions"
  | "automation"
  | "notifications"
  | "setup";
const primary: { id: View; label: string; icon: LucideIcon }[] = [
  { id: "discover", label: "Discover", icon: Compass },
  { id: "library", label: "Library", icon: LibraryBig },
  { id: "requests", label: "Requests", icon: ListVideo },
  { id: "blocklist", label: "Blocklist", icon: Ban },
  { id: "wanted", label: "Wanted", icon: CalendarDays },
  { id: "activity", label: "Activity", icon: Activity },
];
export const settingsItems: {
  id: View;
  label: string;
  description: string;
  icon: LucideIcon;
}[] = [
  {
    id: "health",
    label: "System health",
    description: "Failed jobs, connections, release feeds and storage",
    icon: Activity,
  },
  {
    id: "setup",
    label: "Guided setup",
    description: "Review metadata, downloads and household access",
    icon: WandSparkles,
  },
  {
    id: "comparison",
    label: "Compare libraries",
    description: "Compare Radarr and Sonarr with local files and media servers",
    icon: Columns2,
  },
  {
    id: "connections",
    label: "Media connections",
    description: "Playback servers and existing media managers",
    icon: Plug,
  },
  {
    id: "acquisition",
    label: "Sources & clients",
    description: "External download clients and search sources",
    icon: Download,
  },
  {
    id: "vpn",
    label: "VPN & routing",
    description: "Provider, connection checks and protected traffic",
    icon: ShieldCheck,
  },
  {
    id: "members",
    label: "Members",
    description: "People, invitations and individual request access",
    icon: Users,
  },
  {
    id: "profiles",
    label: "Quality profiles",
    description: "Resolution, release scoring, format testing and portable presets",
    icon: ListChecks,
  },
  {
    id: "permissions",
    label: "Permissions",
    description: "Request approvals and account access",
    icon: ShieldCheck,
  },
  {
    id: "automation",
    label: "Automation",
    description: "Fulfillment preferences and optional delegation",
    icon: SlidersHorizontal,
  },
  {
    id: "notifications",
    label: "Notifications",
    description: "Email (SMTP), Discord, Slack, Telegram, ntfy.sh, Pushbullet, Pushover, Gotify and Webhook",
    icon: Bell,
  },
];
export const isSettings = (view: View) =>
  view === "settings" || settingsItems.some((item) => item.id === view);

export function Brand() {
  return (
    <span className="brand" role="img" aria-label="Cask">
      <img src="/icon.svg" width="28" height="28" alt="" />
      <span><Lettering height={23} /></span>
    </span>
  );
}

export function Sidebar({
  openAccount,
  view,
  admin,
  email,
  onNavigate,
  onSignOut,
}: {
  openAccount: boolean;
  view: View;
  admin: boolean;
  email: string;
  onNavigate: (v: View) => void;
  onSignOut: () => void;
}) {
  const installAction = useInstallAction();
  const [compact, setCompact] = useState(false);
  useLayoutEffect(() => {
    try {
      setCompact(localStorage.getItem("cask.sidebar") === "compact");
    } catch {}
  }, []);
  function toggle() {
    setCompact(!compact);
    try {
      localStorage.setItem("cask.sidebar", compact ? "expanded" : "compact");
    } catch {}
  }
  // Expanded items must not accumulate hidden Radix hover/focus state.
  const nav = (id: View, label: string, Icon: LucideIcon) => {
    const button = (
      <Button
        key={id}
        type="button"
        className={`nav-item ` + (view === id ? "current" : "")}
        aria-label={label}
        aria-current={view === id ? "page" : undefined}
        onClick={() => onNavigate(id)}
      >
        <Icon size={17} strokeWidth={1.75} aria-hidden="true" />
        <span>{label}</span>
      </Button>
    );
    if (!compact) return button;
    return (
      <Tooltip key={id}>
        <TooltipTrigger asChild>{button}</TooltipTrigger>
        <TooltipContent side="right" sideOffset={12}>
          {label}
        </TooltipContent>
      </Tooltip>
    );
  };
  const toggleLabel = compact ? "Expand sidebar" : "Collapse sidebar";
  return (
    <TooltipProvider delayDuration={360} skipDelayDuration={0}>
      <aside className="sidebar" data-compact={compact}>
        <div className="sidebar-head">
          <Button
            className="brand-link"
            aria-label="Cask home"
            onClick={() => onNavigate("discover")}
          >
            <Brand />
          </Button>
          <Button
            className="icon-button rail-toggle"
            type="button"
            aria-label={toggleLabel}
            title={toggleLabel}
            onClick={toggle}
          >
            {compact ? (
              <PanelLeftOpen size={16} />
            ) : (
              <PanelLeftClose size={16} />
            )}
          </Button>
        </div>
        <nav className="sidebar-nav" aria-label="Main navigation">
          <span className="nav-caption">Browse</span>
          {primary
            .slice(0, 2)
            .map(({ id, label, icon }) => nav(id, label, icon))}
          <span className="nav-caption">Manage</span>
          {primary
            .slice(2)
            .filter(({ id }) => admin || id === "requests")
            .map(({ id, label, icon }) => nav(id, label, icon))}
          {admin && (
            <>
              <div className="settings-subnav">
                {settingsItems
                  .filter((i) => ["acquisition", "automation"].includes(i.id))
                  .map(({ id, label, icon }) => nav(id, label, icon))}
              </div>
              <span className="nav-caption">System</span>
              {nav("settings", "Settings", Settings2)}
              <div className="settings-subnav">
                {settingsItems
                  .filter((i) => !["acquisition", "automation", "setup"].includes(i.id))
                  .map(({ id, label, icon }) => nav(id, label, icon))}
              </div>
            </>
          )}
        </nav>
        <div className="sidebar-account">
          <Dialog defaultOpen={openAccount}>
            <DialogTrigger asChild>
              <Button
                type="button"
                className="account-avatar"
                aria-label="Account settings"
                title="Account settings"
              >
                {email[0]?.toUpperCase() ?? "C"}
              </Button>
            </DialogTrigger>
            <DialogContent
              className="title-dialog account-dialog"
              showCloseButton={false}
            >
              <div className="dialog-top">
                <DialogTitle>Account</DialogTitle>
                <DialogClose asChild>
                  <Button type="button" variant="secondary">
                    Close
                  </Button>
                </DialogClose>
              </div>
              <div className="panel-body">
                <DialogDescription>{email}</DialogDescription>
                <Separator />
                <SignInMethods />
                {installAction}
              </div>
            </DialogContent>
          </Dialog>
          <div className="account-info">
            <p className="account-email" title={email}>
              {email}
            </p>
            <small>{admin ? "Administrator" : "Member"}</small>
          </div>
          <Button
            className="icon-button"
            aria-label="Sign out"
            title="Sign out"
            onClick={onSignOut}
          >
            <LogOut size={18} />
          </Button>
        </div>
      </aside>
    </TooltipProvider>
  );
}

export function SettingsHome({
  onNavigate,
}: {
  onNavigate: (v: View) => void;
}) {
  const [query,setQuery]=useState("");
  const matches=settingsItems.filter(i=>(i.label+" "+i.description).toLowerCase().includes(query.trim().toLowerCase()));
  const sections = [
    {
      heading: "Media & downloads",
      ids: ["acquisition", "vpn", "profiles", "automation", "connections", "comparison"],
    },
    { heading: "Household", ids: ["members", "permissions", "notifications"] },
    { heading: "Installation", ids: ["health","setup"] },
  ];
  return (
    <main className="library preferences">
      <div className="heading-row">
        <div><h1>Settings</h1><p className="muted">Manage your library, integrations and household.</p></div>
        <label className="settings-search"><Search size={16}/><input type="search" aria-label="Find a setting" placeholder="Find a setting or integration" value={query} onChange={e=>setQuery(e.target.value)}/></label>
      </div>
      {!matches.length&&<div className="empty"><strong>No matching settings</strong><Button variant="secondary" onClick={()=>setQuery("")}>Clear search</Button></div>}
      {sections.map(section=>({...section,ids:section.ids.filter(id=>matches.some(item=>item.id===id))})).filter(section=>section.ids.length>0).map(({ heading, ids }) => (
        <section className="preference-group" key={heading}>
          <h2>{heading}</h2>
          <div className="surface">
            {ids.map((id) => {
              const {
                id: view,
                label,
                description,
                icon: Icon,
              } = settingsItems.find((i) => i.id === id)!;
              return (
                <Button
                  key={id}
                  className="settings-tile"
                  onClick={() => onNavigate(view)}
                >
                  <Icon size={17} />
                  <span>
                    <strong>{label}</strong>
                    <small>{description}</small>
                  </span>
                  <ChevronRight className="tile-arrow" size={15} />
                </Button>
              );
            })}
          </div>
        </section>
      ))}
      <footer className="settings-links">
        <a href="/api/v1/docs" target="_blank" rel="noreferrer">
          API reference <ArrowUpRight size={13} />
        </a>
        <a
          href="https://github.com/flagon-io/cask"
          target="_blank"
          rel="noreferrer"
        >
          GitHub <ArrowUpRight size={13} />
        </a>
      </footer>
    </main>
  );
}
