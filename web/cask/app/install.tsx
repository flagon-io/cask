"use client";
import { Button } from "@/components/ui/button";
import {
  Collapsible,
  CollapsibleTrigger,
  CollapsibleContent,
} from "@/components/ui/collapsible";
import { useEffect, useState } from "react";
import { Smartphone } from "lucide-react";

type InstallPrompt = Event & {
  prompt(): Promise<{ outcome: "accepted" | "dismissed" }>;
};

export function useInstallAction() {
  const [prompt, setPrompt] = useState<InstallPrompt>();
  const [mode, setMode] = useState<"ios" | "browser" | "insecure">();
  useEffect(() => {
    const standalone = window.matchMedia("(display-mode: standalone)");
    const ios =
      /iPhone|iPad|iPod/.test(navigator.userAgent) ||
      (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
    const installed = () => {
      setMode(undefined);
      setPrompt(undefined);
    };
    function check() {
      if (
        standalone.matches ||
        (navigator as Navigator & { standalone?: boolean }).standalone
      )
        installed();
      else
        setMode(!window.isSecureContext ? "insecure" : ios ? "ios" : "browser");
    }
    function ready(e: Event) {
      e.preventDefault();
      setPrompt(e as InstallPrompt);
    }
    check();
    standalone.addEventListener("change", check);
    window.addEventListener("beforeinstallprompt", ready);
    window.addEventListener("appinstalled", installed);
    return () => {
      standalone.removeEventListener("change", check);
      window.removeEventListener("beforeinstallprompt", ready);
      window.removeEventListener("appinstalled", installed);
    };
  }, []);
  if (!mode) return null;
  if (prompt)
    return (
      <Button
        type="button"
        variant="secondary"
        className="install-action"
        onClick={async () => {
          setPrompt(undefined);
          try {
            if ((await prompt.prompt()).outcome === "accepted")
              setMode(undefined);
          } catch {
            /* Show manual instructions. */
          }
        }}
      >
        <Smartphone size={16} />
        Install Cask
      </Button>
    );
  return (
    <Collapsible className="install-help">
      <CollapsibleTrigger type="button">
        <Smartphone size={16} />
        Install Cask
      </CollapsibleTrigger>
      <CollapsibleContent className="muted">
        {mode === "insecure" ? (
          "Open Cask over HTTPS with a trusted certificate to install it on your phone."
        ) : mode === "ios" ? (
          <>
            In Safari, tap <b>Share</b>, then <b>Add to Home Screen</b>. Enable{" "}
            <b>Open as Web App</b> if shown, then tap <b>Add</b>.
          </>
        ) : (
          <>
            Open your browser menu and choose <b>Install app</b> or{" "}
            <b>Add to Home screen</b> if available.
          </>
        )}
      </CollapsibleContent>
    </Collapsible>
  );
}
