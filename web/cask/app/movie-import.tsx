"use client";
import { FilenameField, LibraryPreview, validFilename } from "./library-preview";
import { ReleasePicker } from "./release-picker";
import { Review } from "./monitor-maintenance";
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

export function RequestFileCheck({item, onQueued}: {item: Request; onQueued: () => void}) {
  const [open, setOpen] = useState(false);
  const [picking, setPicking] = useState(false);
  const [review, setReview] = useState<components["schemas"]["RequestFile"]>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function check() {
    setBusy(true);
    setOpen(true);
    setReview(undefined);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const result = await api.GET("/api/v1/requests/{id}/file", {
        params: {path: {id: item.id}}, cache: "no-store",
      });
      if (!result.data) setError(result.error?.detail ?? "Could not check this import.");
      else if (result.data.revision !== (review?.revision ?? item.fulfillment?.revision)) setError("Request changed. Refresh and check again.");
      else setReview(result.data);
    } catch {
      setError("Could not reach the library.");
    } finally {
      setBusy(false);
    }
  }
  async function repairFolder() {
    if (!review?.folder_token || busy) return;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const result = await api.PUT("/api/v1/requests/{id}/repair-folder", {
        params: {path: {id: item.id}, header: {"If-Match": '"rev-' + review.revision + '"'}},
        body: {token: review.folder_token},
      });
      if (result.data) setReview(result.data);
      else {
        setReview(undefined);
        setError(result.error?.detail ?? "Check the folder again.");
      }
    } catch {
      setReview(undefined);
      setError("Refresh Requests and check the movie folder again.");
    } finally {
      setBusy(false);
    }
  }
  async function restore() {
    if (!review || (!review.can_restore && !review.can_retry && !review.extension_change) || busy) return;
    setBusy(true);
    setError("");
    try {
      const api = await authenticatedApiClient();
      const result = await api.PUT(review.extension_change ? "/api/v1/requests/{id}/approve-extension" : "/api/v1/requests/{id}/restore-file", {
        params: {path: {id: item.id}, header: {"If-Match": '"rev-' + review.revision + '"'}},
      });
      if (result.data) {
        setOpen(false);
        onQueued();
      } else setError(result.error?.detail ?? "Check the files again before restoring.");
    } catch {
      setError("Refresh Requests to check whether the restore was queued.");
    } finally {
      setBusy(false);
    }
  }
  const config = review?.processing;
  const folderAction = review?.folder_action;
  const folderButton = folderAction === "create" ? "Recreate movie folder" : "Use empty folder";
  return <>
    <Button variant="secondary" onClick={check} disabled={busy}>Check movie file</Button>
    {picking && review && <ReleasePicker item={item} replacement={review} close={() => {setPicking(false); onQueued();}}/>}
    {open && <Review title="Movie file check" busy={busy} error={error}
      commit={folderAction ? folderButton : review?.extension_change ? `Approve .${review.extension_change} import` : review?.can_restore ? "Restore movie" : review?.can_retry ? "Retry import" : "Check again"}
      apply={folderAction ? repairFolder : review?.extension_change || review?.can_restore || review?.can_retry ? restore : check} close={() => {setOpen(false); onQueued();}}>
      <strong>{item.media.title} · {item.media.year}</strong>
      {review && config ? <>
        <p>Library video · {review.library}</p>
        {review.library_extension && <p>Recorded format · .{review.library_extension}</p>}
        <p>Original download · {review.download}</p>
        <p>{config.mode === "copy" ? "Original format" : <>
          {config.mode === "selective" ? "Selective MKV" : "H.264 and AAC MKV"}
          {" · "}{config.keep_subtitles ? "Keep embedded subtitles" : "Drop embedded subtitles"}
          {" · "}{config.max_output_gib ? config.max_output_gib + " GiB maximum" : "No size limit"}
        </>}</p>
        {folderAction ? <p className="notice">
          {folderAction === "create" ? "The original title folder is missing. Recreate it in the same movie library?" : "A different, empty folder is at the original location. Use it for this movie?"}
          {" "}Check the storage mount first. This step only prepares the folder. You choose whether to restore or download afterward.
        </p> : review.extension_change ? <p className="notice">This transfer uses .{review.extension_change} instead of .{review.library_extension}. Approve the new extension for this file only? Cask will keep the same folder and filename stem, recheck the video and import without another download.</p> : review.can_restore
          ? <p>Restore the missing video from the original transfer using these settings? Cask will recheck the client and library. No new download will start.</p>
          : review.can_retry ? <p>Retry the replacement transfer with these settings. No new download will start.</p>
          : !review.can_reacquire && review.library !== "verified" && <p>Check storage and the original files. Restoration needs a verified download and a vacant path in the original folder.</p>}
        {review.can_reacquire && <>
          <p>{review.extension_change || review.can_retry ? "You can also choose a different release." : "Both originals are missing. Choose a release to download and import with these settings."} Any existing transfer stays in your client.</p>
          <Button variant="secondary" disabled={busy} onClick={() => {setOpen(false); setPicking(true);}}>Find replacement</Button>
        </>}
      </> : busy && <p role="status">Checking the movie and download…</p>}
    </Review>}
  </>;
}
