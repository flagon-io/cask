"use client";

import { useEffect, useState } from "react";
import { ArrowUp } from "lucide-react";
import { Button } from "@/components/ui/button";

export function FeedTop({ back }: { back: () => void }) {
  const [deep, setDeep] = useState(false);
  useEffect(() => {
    function position() {
      setDeep(window.scrollY > window.innerHeight * 1.5);
    }
    position();
    window.addEventListener("scroll", position, { passive: true });
    window.addEventListener("resize", position);
    return () => {
      window.removeEventListener("scroll", position);
      window.removeEventListener("resize", position);
    };
  }, []);

  return deep ? (
    <Button
      variant="secondary"
      className="feed-top"
      aria-label="Back to top"
      onClick={back}
    >
      <ArrowUp size={18} />
    </Button>
  ) : null;
}
