"use client";
import { useEffect, useRef, useState } from "react";
import { PlexButton } from "./plex-button";

import {
  CalendarDays,
  Activity,
  Bell,
  Compass,
  LibraryBig,
  PanelLeftClose,
  PanelLeftOpen,
  ListVideo,
  LogOut,
  Settings2,
  SlidersHorizontal,
  Plug,
  ShieldCheck,
  WandSparkles,
  ArrowUpRight,
  ChevronRight,
  Download,
  type LucideIcon,
} from "lucide-react";

export type View =
  | "discover"
  | "library"
  | "wanted"
  | "requests"
  | "activity"
  | "settings"
  | "connections"
  | "acquisition"
  | "permissions"
  | "automation"
  | "notifications"
  | "setup";
const primary: { id: View; label: string; icon: LucideIcon }[] = [
  { id: "discover", label: "Discover", icon: Compass },
  { id: "library", label: "Library", icon: LibraryBig },
  { id: "requests", label: "Requests", icon: ListVideo },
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
    id: "setup",
    label: "Setup",
    description: "Metadata and initial configuration",
    icon: WandSparkles,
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
    description: "Events and delivery destinations",
    icon: Bell,
  },
];
export const isSettings = (view: View) =>
  view === "settings" || settingsItems.some((item) => item.id === view);

export function Brand() {
  return (
    <span className="brand">
      <img src="/icon.svg" width="28" height="28" alt="" />
      <span>Cask</span>
    </span>
  );
}

export function Sidebar({
  view,
  admin,
  email,
  onNavigate,
  onSignOut,
}: {
  view: View;
  admin: boolean;
  email: string;
  onNavigate: (v: View) => void;
  onSignOut: () => void;
}) {
  const account = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);

  const [compact, setCompact] = useState(false);
  useEffect(() => {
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
  const nav = (id: View, label: string, Icon: LucideIcon) => (
    <button
      key={id}
      type="button"
      className={`nav-item ` + (view === id ? "current" : "")}
      title={label}
      aria-label={label}
      aria-current={view === id ? "page" : undefined}
      onClick={() => onNavigate(id)}
    >
      <Icon size={17} strokeWidth={1.75} aria-hidden="true" />
      <span>{label}</span>
    </button>
  );
  const toggleLabel = compact ? "Expand sidebar" : "Collapse sidebar";
  return (
    <aside className="sidebar" data-compact={compact}>
      <div className="sidebar-head">
        <button
          className="brand-link"
          aria-label="Cask home"
          onClick={() => onNavigate("discover")}
        >
          <Brand />
        </button>
        <button
          className="icon-button rail-toggle"
          type="button"
          aria-label={toggleLabel}
          title={toggleLabel}
          onClick={toggle}
        >
          {compact ? <PanelLeftOpen size={16} /> : <PanelLeftClose size={16} />}
        </button>
      </div>
      <nav className="sidebar-nav" aria-label="Main navigation">
        <span className="nav-caption">Browse</span>
        {primary.slice(0, 2).map(({ id, label, icon }) => nav(id, label, icon))}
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
                .filter((i) => !["acquisition", "automation"].includes(i.id))
                .map(({ id, label, icon }) => nav(id, label, icon))}
            </div>
          </>
        )}
      </nav>
      <div className="sidebar-account">
        <button
          type="button"
          className="account-avatar"
          aria-label="Account settings"
          title="Account settings"
          onClick={() => {
            setOpen(true);
            account.current?.showModal();
          }}
        >
          {email[0]?.toUpperCase() ?? "C"}
        </button>
        <dialog
          ref={account}
          className="title-dialog account-dialog"
          onClose={() => setOpen(false)}
          aria-labelledby="account-title"
        >
          <div className="dialog-top">
            <h2 id="account-title">Account</h2>
            <button
              className="secondary"
              type="button"
              onClick={() => account.current?.close()}
            >
              Close
            </button>
          </div>
          <p>{email}</p>
          <p className="muted">
            Link your own Plex identity to sign in to this account. Your Cask
            permissions stay the same.
          </p>
          {open && <PlexButton purpose="link" />}
        </dialog>
        <div className="account-info">
          <p className="account-email" title={email}>
            {email}
          </p>
          <small>{admin ? "Administrator" : "Member"}</small>
        </div>
        <button
          className="icon-button"
          aria-label="Sign out"
          title="Sign out"
          onClick={onSignOut}
        >
          <LogOut size={18} />
        </button>
      </div>
    </aside>
  );
}

export function SettingsHome({
  onNavigate,
}: {
  onNavigate: (v: View) => void;
}) {
  const sections = [
    {
      heading: "Media & downloads",
      ids: ["acquisition", "automation", "connections"],
    },
    { heading: "Household", ids: ["permissions", "notifications"] },
    { heading: "Installation", ids: ["setup"] },
  ];
  return (
    <main className="library preferences">
      <div className="heading-row">
        <h1>Settings</h1>
      </div>
      {sections.map(({ heading, ids }) => (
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
                <button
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
                </button>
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
