"use client";
import { FilenameField, LibraryPreview, validFilename } from "./library-preview";
import { X } from "lucide-react";
import { Panel } from "@/components/ui/panel";
import { SelectField, SelectItem } from "@/components/ui/select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

import { useEffect, useId, useRef, useState } from "react";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type Request = components["schemas"]["Request"];
type Mode = components["schemas"]["ImportConfig"]["mode"];

export function MovieImport({ item, onQueued }: { item: Request; onQueued: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const shared = item.fulfillment?.hardlink_imports;
  const [template,setTemplate] = useState(item.fulfillment?.filename_template ?? "");
  const templateOK = validFilename(template,false);
  const [mode, setMode] = useState<Mode>("copy");
  const [keep, setKeep] = useState(false);
  const limitId = useId();
  const [limit, setLimit] = useState("");
  const invalidLimit = mode !== "copy" && limit !== "" &&
    (!/^\d+$/.test(limit) || Number(limit) < 1 || Number(limit) > 1048576);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => { setError(""); }, [item.fulfillment?.revision]);

  async function submit() {
    if (busy || !templateOK || invalidLimit || !item.fulfillment) return;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const {data, error} = await api.PUT("/api/v1/requests/{id}/import", {
        params: {path: {id: item.id}, header: {"If-Match": `"rev-${item.fulfillment.revision}"`}},
        body: {mode, filename_template:template || undefined, keep_subtitles: mode !== "copy" && keep, max_output_gib: mode === "copy" || !limit ? undefined : Number(limit)},
      });
      if (data) {
        dialog.current?.close();
        onQueued();
      } else setError(error?.detail ?? "Could not queue the import.");
    } catch {
      setError("Refresh Requests to check whether the import was queued.");
    } finally {
      setBusy(false);
    }
  }

  return <>
    <Button onClick={() => dialog.current?.showModal()}>{item.fulfillment?.status === "import_failed" ? "Retry import" : "Import movie"}</Button>
    <Panel ref={dialog} aria-label="Import movie" className="title-dialog release-picker" onCancel={e => {if (busy) e.preventDefault();}}>
      <div className="dialog-top"><div><small className="muted">Import movie</small>
      <h2>{item.media.title} <span className="muted">{item.media.year}</span></h2></div>
        <Button className="icon-button" disabled={busy} onClick={() => dialog.current?.close()} aria-label="Close import"><X size={18}/></Button>
      </div>
      <div className="panel-body">
      <p>{shared && mode === "copy"
        ? "Cask will hardlink the completed video. Both names share one file. Editing the contents of either changes both."
        : "Cask will save a separate file in the movie library and leave the download available for seeding."}</p>
      <FilenameField series={false} value={template} change={setTemplate}/>
      {templateOK && <LibraryPreview media={item.media} template={template} converting={mode!=="copy"}/>}
      <Label>Video format
        <SelectField aria-label="Video format" value={mode} disabled={busy} onValueChange={next => setMode(next as Mode)}>
          <SelectItem value="copy">Keep original quality{shared ? " (hardlink)" : ""}</SelectItem>
          <SelectItem value="selective">Reuse H.264 and AAC (MKV)</SelectItem>
          <SelectItem value="transcode">Convert to H.264 and AAC (MKV)</SelectItem>
        </SelectField>
      </Label>
      {mode === "selective" && <p className="notice">Copies H.264 video and each AAC track without re-encoding. Other codecs are converted. Keeps one video and all audio tracks. Extra video is dropped. HDR fidelity can change during encoding.</p>}
      {mode === "transcode" && <p className="notice">Conversion can take hours. Configure the video encoder in Requests → Conversions. It keeps one video and audio tracks. Extra video is dropped and HDR fidelity can change.</p>}
      {mode !== "copy" && <>
        <Label className="automation-check"><input type="checkbox" checked={keep} disabled={busy} onChange={e => setKeep(e.target.checked)} />Keep embedded subtitles</Label>
        <p className="muted">{keep ? "Incompatible subtitle tracks stop conversion. Attached fonts are excluded." : "Embedded subtitles will be dropped."}</p>
        <Label htmlFor={limitId}>Maximum output size (GiB)</Label>
        <Input id={limitId} value={limit} inputMode="numeric" disabled={busy}
          placeholder="No limit" aria-invalid={invalidLimit}
          onChange={event => setLimit(event.target.value)} />
        {invalidLimit
          ? <p role="alert" className="notice error">Enter a whole number from 1 to 1,048,576 or leave blank.</p>
          : <small>Stops the conversion if the new file exceeds this size. The download stays intact.</small>}
      </>}
      {error && <p className="notice error" role="alert">{error}</p>}
      </div>
      <div className="actions panel-foot">
        <Button variant="secondary" disabled={busy} onClick={() => dialog.current?.close()}>Cancel</Button>
        <Button disabled={busy || !templateOK || invalidLimit} onClick={submit}>{busy ? "Queuing…" : "Queue import"}</Button>
      </div>
    </Panel>
  </>;
}
