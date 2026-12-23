"use client";

import { useRef, type ReactNode, type FormEventHandler } from "react";
import { Bell, Download, Search, Server, X } from "lucide-react";
import { Dialog, DialogContent, DialogTitle } from "./dialog";
import { Button } from "./button";

const icons = { source: Search, client: Download, server: Server, notifications: Bell };

export function EditorSheet({
  kind, title, children, actions, busy, onSubmit, onDismiss, error,
}: {
  kind: keyof typeof icons;
  title: string;
  children: ReactNode;
  actions: ReactNode;
  busy: boolean;
  onSubmit: FormEventHandler<HTMLFormElement>;
  onDismiss: () => void;
  error?: string;
}) {
  const opener = useRef<HTMLElement | null>(null);
  const Icon = icons[kind];
  return (
    <Dialog open onOpenChange={(open) => { if (!open && !busy) onDismiss(); }}>
      <DialogContent
        className="editor-sheet"
        showCloseButton={false}
        aria-describedby={undefined}
        onOpenAutoFocus={(e) => {
          opener.current = document.activeElement as HTMLElement;
          e.preventDefault();
          // Focus the heading so opening on a phone doesn't raise the keyboard.
          (e.target as HTMLElement).querySelector<HTMLElement>("h2")?.focus();
        }}
        onCloseAutoFocus={(e) => {
          e.preventDefault();
          if (opener.current?.isConnected) opener.current.focus({ preventScroll: true });
        }}
      >
        <header className="panel-heading">
          <span className="panel-icon"><Icon size={18} /></span>
          <DialogTitle tabIndex={-1}>{title}</DialogTitle>
          <Button type="button" className="icon-button" aria-label="Close editor" disabled={busy} onClick={onDismiss}>
            <X size={18} />
          </Button>
        </header>
        <form onSubmit={onSubmit} aria-busy={busy}>
          <div className="panel-body">
            <fieldset disabled={busy}>{children}</fieldset>
          </div>
          <div className="panel-foot">
            {error && <p className="notice error" role="alert">{error}</p>}
            <div className="actions">
              <Button type="button" variant="secondary" disabled={busy} onClick={onDismiss}>Cancel</Button>
              {actions}
            </div>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
