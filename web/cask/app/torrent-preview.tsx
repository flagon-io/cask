"use client";

import { useContext, useEffect, useState } from "react";
import { Play } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { Progress } from "@/components/ui/progress";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { PlaybackAccess } from "./playback";

type BufferState = components["schemas"]["TransferBuffer"];

function ready(b: BufferState) {
  return b.required > 0 && b.verified === b.required;
}

export function TransferPreview({ id, title, initial }: {
  id: string;
  title: string;
  initial?: BufferState;
}) {
  const { allowed } = useContext(PlaybackAccess);
  const [buffer, setBuffer] = useState(initial);
  const [failed, setFailed] = useState(false);
  const [attempt, retry] = useState(0);
  const [open, setOpen] = useState(false);
  const [message, setMessage] = useState("");
  useEffect(() => {
    if (!allowed) return;
    const controller = new AbortController();
    const { signal } = controller;
    let timer: ReturnType<typeof setTimeout>;
    async function check() {
      try {
        const client = await authenticatedApiClient();
        const { data } = await client.GET("/api/v1/playback/transfers/{id}", {
          params: { path: { id } }, cache: "no-store", signal,
        });
        if (signal.aborted) return;
        if (!data) return setFailed(true);
        setBuffer(data);
        if (!ready(data)) timer = setTimeout(check, 4000);
      } catch {
        if (!signal.aborted) setFailed(true);
      }
    }
    void check();
    return () => { controller.abort(); clearTimeout(timer); };
  }, [allowed, id, attempt]);
  if (!allowed) return null;
  if (failed) return <Button size="sm" variant="secondary" onClick={() => {
    setFailed(false);
    setBuffer(undefined);
    retry(n => n + 1);
  }}>Recheck preview</Button>;
  if (!buffer) return <small>Checking video buffer…</small>;
  if (!ready(buffer)) return <div>
    <small>Buffering start and index · {buffer.verified}/{buffer.required} pieces</small>
    <Progress value={100 * buffer.verified / buffer.required} aria-label={"Playback buffer for " + title}/>
  </div>;
  return <Dialog open={open} onOpenChange={setOpen}>
    <Button size="sm" variant="secondary" onClick={() => {
      setMessage("Waiting for verified pieces…");
      setOpen(true);
    }}><Play size={15}/>{buffer.complete ? "Preview download" : "Watch while downloading"}</Button>
    {open && <DialogContent aria-describedby={undefined} style={{ width:"92vw", maxWidth:"64rem" }}>
      <DialogTitle>{title}</DialogTitle>
      <video controls playsInline preload="auto"
        onLoadedMetadata={e => {
          // Native autoplay may wait for a complete download estimate.
          void e.currentTarget.play().catch(() => setMessage("Press play to start the preview."));
        }}
        style={{ width:"100%", maxHeight:"65vh", background:"black" }}
        src={`/api/v1/playback/transfers/${id}/stream`}
        onWaiting={() => setMessage("Waiting for verified pieces…")}
        onPlaying={() => setMessage("Preview · Watch progress is saved only after import.")}
        onError={() => setMessage("Preview unavailable. Wait for import to try server conversion.")}/>
      <small role="status">{message}</small>
    </DialogContent>}
  </Dialog>;
}
