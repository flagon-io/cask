"use client";

import * as Menu from "@radix-ui/react-dropdown-menu";
import { Check, Monitor, Moon, Sun } from "lucide-react";
import { useSyncExternalStore } from "react";

const key = "cask-theme";
const changed = "cask:theme";
const options = [
  { value: "light", label: "Light", icon: Sun },
  { value: "dark", label: "Dark", icon: Moon },
  { value: "system", label: "System", icon: Monitor },
];

// CSS follows the system unless <html data-theme> overrides it.
const restore = `try{var t=localStorage.getItem("${key}");if(t==="light"||t==="dark")document.documentElement.dataset.theme=t}catch(e){}`;

/** Applies a saved theme before first paint. React only needs it in the server HTML. */
export function ThemeScript() {
  return <script type={typeof window === "undefined" ? "text/javascript" : "text/plain"}
    dangerouslySetInnerHTML={{ __html: restore }} suppressHydrationWarning/>;
}

function apply(theme: string | null) {
  if (theme === "light" || theme === "dark") document.documentElement.dataset.theme = theme;
  else delete document.documentElement.dataset.theme;
  window.dispatchEvent(new Event(changed));
}

function subscribe(update: () => void) {
  const sync = (e: StorageEvent) => {
    if (e.key === key || e.key === null) apply(e.newValue);
  };
  window.addEventListener(changed, update);
  window.addEventListener("storage", sync);
  return () => {
    window.removeEventListener(changed, update);
    window.removeEventListener("storage", sync);
  };
}

function choose(theme: string) {
  try {
    localStorage.setItem(key, theme);
  } catch {
    // Storage can be blocked. The choice still applies to this page.
  }
  apply(theme);
}

export function ThemeMenu() {
  const theme = useSyncExternalStore(subscribe,
    () => document.documentElement.dataset.theme ?? "system", () => "system");
  const Current = options.find(o => o.value === theme)?.icon ?? Monitor;
  return (
    <Menu.Root modal={false}>
      <Menu.Trigger className="tool" aria-label={`Theme: ${theme}`}><Current size={18}/></Menu.Trigger>
      <Menu.Portal>
        <Menu.Content className="themes" align="end" sideOffset={8}>
          <Menu.RadioGroup value={theme} onValueChange={choose}>
            {options.map(({ value, label, icon: Icon }) => (
              <Menu.RadioItem key={value} value={value}>
                <Icon size={16}/>{label}
                <Menu.ItemIndicator><Check size={16}/></Menu.ItemIndicator>
              </Menu.RadioItem>
            ))}
          </Menu.RadioGroup>
        </Menu.Content>
      </Menu.Portal>
    </Menu.Root>
  );
}
