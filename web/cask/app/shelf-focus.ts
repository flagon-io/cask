import type { FocusEvent } from "react";

// Browsers can leave a partially visible button clipped when tabbing.
// Move only this horizontal shelf, and keep the whole card visible when
// focus moves from the poster to its secondary action.
export function revealShelfCard({ currentTarget: rail, target }: FocusEvent<HTMLDivElement>) {
  if (!target.matches(":focus-visible") || rail.scrollWidth <= rail.clientWidth) return;
  let card: HTMLElement = target;
  while (card.parentElement && card.parentElement !== rail) card = card.parentElement;
  if (card.parentElement !== rail) return;

  const viewport = rail.getBoundingClientRect();
  const rect = card.getBoundingClientRect();
  const style = getComputedStyle(rail);
  // Leave room for the edge fade and navigation buttons on service shelves.
  const inset = Math.max(parseFloat(style.paddingLeft), parseFloat(style.scrollPaddingLeft) || 0) - 0.5;
  if (rect.left >= viewport.left + inset && rect.right <= viewport.right - inset) return;

  rail.scrollBy({
    left: (rect.left + rect.right - viewport.left - viewport.right) / 2,
    behavior: "instant",
  });
}
