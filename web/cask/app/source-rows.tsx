"use client";

import { useEffect, useRef, useState, type ReactNode } from "react";
import { Button } from "@/components/ui/button";

const pageSize = 50;

// Selection and filtering stay with the parent, across all source pages.
// Reset the rendered window by keying this component on the source and filter.
export function SourceRows<T>({ items, children }: {
  items: T[];
  children: (item: T) => ReactNode;
}) {
  const [limit, setLimit] = useState(pageSize);
  const more = useRef<HTMLButtonElement>(null);
  const hasMore = limit < items.length;
  useEffect(() => {
    const node = more.current;
    if (!node || !hasMore || !window.IntersectionObserver) return;
    const observer = new IntersectionObserver(entries => {
      if (entries.some(entry => entry.isIntersecting)) setLimit(limit + pageSize);
    }, { rootMargin: "240px" });
    observer.observe(node);
    return () => observer.disconnect();
  }, [limit, hasMore]);

  return <>
    {items.slice(0, limit).map(children)}
    {hasMore && <Button ref={more} type="button" variant="secondary" onClick={() => setLimit(limit + pageSize)}>
      Show more titles ({limit} of {items.length})
    </Button>}
  </>;
}
