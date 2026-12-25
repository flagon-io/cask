"use client";

import { Captions, FileUp, Trash2, X } from "lucide-react";
import { useEffect, useId, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Panel } from "@/components/ui/panel";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import { subtitleLabel } from "./captions";

type Track = components["schemas"]["PlaybackSubtitle"];
type Upload = components["schemas"]["SubtitleUpload"];
type Props = {
  id: string;
  name: string;
  tracks: Track[];
  changed: (tracks: Track[]) => void;
};
export const languages = [
  "en",
  "es",
  "fr",
  "de",
  "pt",
  "pt-br",
  "it",
  "nl",
  "sv",
  "da",
  "no",
  "fi",
  "pl",
  "uk",
  "ru",
  "tr",
  "ar",
  "he",
  "hi",
  "ja",
  "ko",
  "zh",
  "zh-hans",
  "zh-hant",
];
const variants = ["forced", "sdh", "cc"] as const;
const validLanguage = /^[a-z]{2,3}(-[a-z0-9]{2,8}){0,2}$/;

export function SubtitleManager(props: Props) {
  const [open, show] = useState(false);
  return (
    <>
      <Button
        type="button"
        variant="secondary"
        aria-label="Manage subtitles"
        onClick={() => show(true)}
      >
        <Captions size={16} /> Subtitles
        {props.tracks.length > 0 ? " · " + props.tracks.length : ""}
      </Button>
      {open && <SubtitlePanel {...props} close={() => show(false)} />}
    </>
  );
}

export function SubtitlePanel({
  id,
  name,
  tracks,
  changed,
  close,
}: Props & { close: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const title = useId();
  const [busy, setBusy] = useState(false);
  const [file, setFile] = useState<{ name: string; text: string }>();
  const [language, choose] = useState("en");
  const [custom, setCustom] = useState("");
  const [variant, setVariant] = useState<Upload["variant"]>();
  const [removing, remove] = useState<Track>();
  const [error, fail] = useState("");
  const [notice, notify] = useState("");
  const tag = language === "other" ? custom : language;
  const existing =
    file &&
    tracks.find(
      (t) =>
        t.imported &&
        t.language === tag &&
        (t.variant ?? "") === (variant ?? ""),
    );
  const [confirmed, confirmTrack] = useState<string>();
  const editing = !!file || !!removing;
  useEffect(() => {
    ref.current?.showModal();
  }, []);
  function clear() {
    fail("");
    notify("");
    confirmTrack(undefined);
    setFile(undefined);
    remove(undefined);
  }
  function back() {
    if (busy) return;
    if (editing) clear();
    else close();
  }
  async function load(input: HTMLInputElement) {
    const local = input.files?.[0];
    input.value = "";
    if (!local) return;
    clear();
    if (
      !/\.(srt|vtt)$/i.test(local.name) ||
      !local.size ||
      local.size > 512 * 1024
    ) {
      fail("Choose an SRT or VTT file up to 512 KiB.");
      return;
    }
    setBusy(true);
    try {
      const text = new TextDecoder("utf-8", { fatal: true }).decode(
        await local.arrayBuffer(),
      );
      const parts = local.name.toLowerCase().split(".");
      parts.pop();
      const kind = variants.find((v) => v === parts.at(-1));
      if (kind) parts.pop();
      const suffix = parts.length > 1 ? parts.at(-1) : undefined;
      const code = suffix && validLanguage.test(suffix) ? suffix : "und";
      choose(languages.includes(code) || code === "und" ? code : "other");
      setCustom(code === "und" ? "" : code);
      setVariant(kind);
      setFile({ name: local.name, text });
    } catch {
      fail("Save this subtitle as UTF-8 and try again.");
    } finally {
      setBusy(false);
    }
  }
  async function submit() {
    if (busy || (existing && confirmed !== existing.id)) return;
    setBusy(true);
    fail("");
    try {
      const api = await authenticatedApiClient();
      if (removing) {
        const { data, error } = await api.DELETE(
          "/api/v1/playback/files/{id}/subtitles/{track}",
          { params: { path: { id, track: removing.id } } },
        );
        if (!data) {
          fail(error?.detail ?? "Could not remove this subtitle.");
          return;
        }
        changed(tracks.filter((t) => t.id !== removing.id));
        clear();
        notify("Subtitle removed.");
      } else if (file) {
        const { data, error } = await api.POST(
          "/api/v1/playback/files/{id}/subtitles",
          {
            params: { path: { id } },
            body: {
              text: file.text,
              language: tag,
              variant,
              replace_id: existing?.id,
            },
          },
        );
        if (!data) {
          fail(error?.detail ?? "Could not import this subtitle.");
          return;
        }
        const exists = tracks.some((t) => t.id === data.id);
        if (!exists)
          changed(
            existing
              ? tracks.map((t) => (t.id === existing.id ? data : t))
              : [...tracks, data],
          );
        clear();
        notify(
          exists
            ? "Already imported."
            : existing
              ? "Subtitle replaced."
              : "Subtitle added.",
        );
      }
      ref.current?.querySelector(".panel-body")?.scrollTo(0, 0);
    } catch {
      fail("Could not reach Cask. You can retry this change.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Panel
      ref={ref}
      className="title-dialog monitor-dialog maintenance-dialog subtitle-manager"
      aria-labelledby={title}
      onCancel={(e) => {
        e.preventDefault();
        e.stopPropagation();
        back();
      }}
    >
      <div className="dialog-top">
        <h2 id={title}>
          {removing
            ? "Remove subtitle?"
            : file
              ? "Import subtitle"
              : "Subtitles"}
        </h2>
        <Button
          size="icon"
          type="button"
          variant="ghost"
          disabled={busy}
          aria-label="Close subtitles"
          onClick={close}
        >
          <X size={18} />
        </Button>
      </div>
      <div className="panel-body">
        <p>{name}</p>
        {removing ? (
          <>
            <strong>{subtitleLabel(removing)}</strong>
            <p>
              Removing this track affects everyone watching this video in Cask.
              The original media stays untouched.
            </p>
          </>
        ) : file ? (
          <>
            <strong>{file.name}</strong>
            <label>
              Language
              <SelectField
                aria-label="Subtitle language"
                disabled={busy}
                value={language}
                onValueChange={(v) => {
                  confirmTrack(undefined);
                  choose(v);
                }}
              >
                {languages.map((c) => (
                  <SelectItem key={c} value={c}>
                    {new Intl.DisplayNames(navigator.languages, {
                      type: "language",
                    }).of(c) ?? c}
                  </SelectItem>
                ))}
                <SelectItem value="und">Untagged</SelectItem>
                <SelectItem value="other">Other language…</SelectItem>
              </SelectField>
            </label>
            {language === "other" && (
              <label>
                Language code
                <Input
                  placeholder="e.g. ca"
                  value={custom}
                  disabled={busy}
                  maxLength={21}
                  onChange={(e) => {
                    confirmTrack(undefined);
                    setCustom(e.currentTarget.value.trim().toLowerCase());
                  }}
                />
              </label>
            )}
            <label>
              Track type
              <SelectField
                aria-label="Subtitle type"
                disabled={busy}
                value={variant ?? ""}
                onValueChange={(v) => {
                  confirmTrack(undefined);
                  setVariant(variants.find((t) => t === v));
                }}
              >
                <SelectItem value="">Standard</SelectItem>
                <SelectItem value="forced">Forced</SelectItem>
                <SelectItem value="sdh">
                  Deaf or hard of hearing (SDH)
                </SelectItem>
                <SelectItem value="cc">Closed captions (CC)</SelectItem>
              </SelectField>
            </label>
            {existing && (
              <div className="subtitle-replace">
                <strong>{subtitleLabel(existing)}</strong>
                <p>
                  Everyone will see the new version. The previous Cask copy will
                  be removed after validation.
                </p>
                <details>
                  <summary>Preview new file</summary>
                  <pre>
                    {file.text.slice(0, 500)}
                    {file.text.length > 500 ? "…" : ""}
                  </pre>
                </details>
                <label>
                  <input
                    type="checkbox"
                    checked={confirmed === existing.id}
                    disabled={busy}
                    onChange={(e) =>
                      confirmTrack(e.target.checked ? existing.id : undefined)
                    }
                  />
                  Replace this shared track
                </label>
              </div>
            )}
            {!existing && (
              <p>
                Everyone with playback access can use this track. Cask stores
                plain text separately from your media.
              </p>
            )}
          </>
        ) : (
          <>
            {notice && <p role="status">{notice}</p>}
            {tracks.length ? (
              <ul>
                {tracks.map((t) => (
                  <li key={t.id}>
                    <span>{subtitleLabel(t)}</span>
                    {t.imported && (
                      <Button
                        type="button"
                        size="icon"
                        variant="ghost"
                        aria-label={"Remove " + subtitleLabel(t)}
                        disabled={busy}
                        onClick={() => {
                          clear();
                          remove(t);
                        }}
                      >
                        <Trash2 size={15} />
                      </Button>
                    )}
                  </li>
                ))}
              </ul>
            ) : (
              <p>No subtitles available for this video.</p>
            )}
            <label className="subtitle-upload">
              <FileUp size={19} />
              Choose a subtitle file
              <small>UTF-8 · SRT or VTT · Up to 512 KiB</small>
              <input
                type="file"
                aria-label="Choose a subtitle file"
                accept=".srt,.vtt"
                disabled={busy}
                onChange={(e) => void load(e.currentTarget)}
              />
            </label>
          </>
        )}
      </div>
      <div className="panel-foot">
        {error && (
          <p role="alert" className="notice error">
            {error}
          </p>
        )}
        <div className="actions">
          <Button
            type="button"
            variant="secondary"
            disabled={busy}
            onClick={back}
          >
            {editing ? "Cancel" : "Done"}
          </Button>
          {editing && (
            <Button
              type="button"
              variant={removing ? "destructive" : "default"}
              disabled={
                busy ||
                (!removing && !validLanguage.test(tag)) ||
                (!!existing && confirmed !== existing.id)
              }
              onClick={() => void submit()}
            >
              {busy
                ? "Saving…"
                : removing
                  ? "Remove subtitle"
                  : existing
                    ? "Replace subtitle"
                    : "Import subtitle"}
            </Button>
          )}
        </div>
      </div>
    </Panel>
  );
}
