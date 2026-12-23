"use client";

import { useLayoutEffect, useRef, type ComponentProps } from "react";

// Keep the native top layer so fullscreen video, focus containment and
// nested playback work together. Only a complete backdrop press dismisses.
export function Panel({ ref, ...props }: ComponentProps<"dialog">) {
  const node = useRef<HTMLDialogElement>(null);
  const pressed = useRef(false);
  useLayoutEffect(() => {
    const dialog = node.current;
    return () => {
      if (dialog?.open) dialog.close();
    };
  }, []);
  function outside(event: React.PointerEvent<HTMLDialogElement>) {
    if (event.target !== event.currentTarget) return false;
    const rect = event.currentTarget.getBoundingClientRect();
    return event.clientX < rect.left || event.clientX > rect.right ||
      event.clientY < rect.top || event.clientY > rect.bottom;
  }
  return (
    <dialog
      {...props}
      ref={(el) => {
        node.current = el;
        if (typeof ref === "function") ref(el);
        else if (ref) ref.current = el;
      }}
      onPointerDown={(e) => { pressed.current = e.button === 0 && outside(e); }}
      onPointerUp={(e) => {
        if (pressed.current && outside(e)) {
          // Honor the same busy guards and back navigation as Escape.
          const el = e.currentTarget;
          if (el.dispatchEvent(new Event("cancel", { cancelable: true }))) el.close();
        }
        pressed.current = false;
      }}
      onPointerCancel={() => { pressed.current = false; }}
    />
  );
}
