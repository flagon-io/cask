"use client";

import { useContext, useEffect, useState } from "react";
import { Play } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { WatchSession, buffered as ready } from "./watch-session";

type BufferState = components["schemas"]["TransferBuffer"];

export function TransferPreview({ id, title, initial }: {
  id: string;
  title: string;
  initial?: BufferState;
}) {
  const play = useContext(WatchSession);
  const allowed = !!play;
  const [buffer, setBuffer] = useState(initial);
  const [restricted,deny]=useState(false);
  const [failed, setFailed] = useState(false);
  const [attempt, retry] = useState(0);
  useEffect(() => {
    if (!allowed) return;
    const controller = new AbortController();
    const { signal } = controller;
    let timer: ReturnType<typeof setTimeout>;
    async function check() {
      try {
        const client = await authenticatedApiClient();
        const { data,response } = await client.GET("/api/v1/playback/transfers/{id}", {
          params: { path: { id } }, cache: "no-store", signal,
        });
        if (signal.aborted) return;
        if(response.status===403)return deny(true);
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
  if(restricted)return <small>Early playback restricted · Check Discover for stream access.</small>;
  if (failed) return <Button size="sm" variant="secondary" onClick={() => {
    setFailed(false);
    setBuffer(undefined);
    retry(n => n + 1);
  }}>Recheck preview</Button>;
  if (!buffer) return <small>Checking video buffer…</small>;
  return <div className="watch-buffer">
    {!ready(buffer) && <>
      <small>Buffering start and index ? {buffer.verified}/{buffer.required} pieces</small>
      <Progress value={buffer.required ? 100 * buffer.verified / buffer.required : 0} aria-label={"Playback buffer for " + title}/>
    </>}
    <Button size="sm" variant="secondary" onClick={() => play?.({transfer:id,title})}>
      <Play size={15}/>{buffer.complete ? "Play download" : ready(buffer) ? "Watch while downloading" : "Watch when ready"}
    </Button>
    {ready(buffer) && <Button size="sm" variant="ghost" onClick={()=>play?.({transfer:id,title,privateView:true})}>Watch privately</Button>}
  </div>;
}
