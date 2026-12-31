"use client";

import { useRef, useState, type ChangeEvent } from "react";
import { Button } from "@/components/ui/button";
import type { components } from "@/lib/generated/api";

type Watch = components["schemas"]["PublicationWatch"];
type Entry = components["schemas"]["CollectionEntry"];
type Fields = Record<string, unknown>;
const fields = (v: unknown): Fields => v && typeof v === "object" && !Array.isArray(v) ? v as Fields : {};
const list = (v: unknown): unknown[] => Array.isArray(v) ? v : [v];
const label = (v: unknown): string => {
  const s = typeof v === "string" ? v : fields(v).name;
  return typeof s === "string" && s.length <= 160 && !/[\x00-\x1f\x7f]/.test(s) ? s.trim() : "";
};
const normalize = (s: string) => s.toLowerCase().replace(/\s+/g, " ").trim();
function isbn(v: unknown) {
  const id = label(v).replace(/^urn:isbn:/i, "").replace(/[ -]/g, "").toUpperCase();
  if (!/^(?:97[89]\d{10}|\d{9}[\dX])$/.test(id)) return "";
  const sum = [...id].reduce((n,c,i) => n + (c === "X" ? 10 : Number(c)) *
    (id.length === 10 ? 10-i : i%2 ? 3 : 1), 0);
  return sum % (id.length === 10 ? 11 : 10) ? "" : id;
}

// Parse only metadata in the selected file. Never resolve links, contexts,
// acquisition URLs or provider credentials from a document.
async function read(event: ChangeEvent<HTMLInputElement>) {
  const file = event.target.files?.[0];
  event.target.value = "";
  if (!file || file.size > 2*1024*1024) throw Error();
  return fields(JSON.parse(await file.text()));
}

type Proposal = { watch: Watch; detail: string };
function proposals(doc: Fields, watches: Watch[]): Proposal[] {
  if (!Array.isArray(doc.publications) || doc.publications.length > 2000) throw Error();
  const creators = new Set(watches.filter(w => !w.identifier).map(w => normalize(w.author ?? "")));
  const known = new Set(watches.map(w => isbn(w.identifier)));
  const matches = new Map<string, Proposal>();
  for (const row of doc.publications) {
    const m = fields(fields(row).metadata);
    const author = list(m.author).map(label).find(a => a && creators.has(normalize(a)));
    const title = label(m.title);
    const identifier = isbn(m.identifier);
    const date = label(m.published).split("T")[0];
    if (!author || !title || !identifier || !/^\d{4}-\d{2}-\d{2}$/.test(date) || known.has(identifier)) continue;
    const parsed = new Date(date);
    if (!Number.isFinite(parsed.valueOf()) || parsed.toISOString().slice(0,10) !== date) continue;
    if (matches.has(identifier)) {
      matches.delete(identifier);
      known.add(identifier);
      continue;
    }
    const narrator = list(m.narrator).map(label).filter(Boolean).join(", ");
    const detail = [list(m.language).map(label).filter(Boolean).join(", "), narrator && "Read by "+narrator,
      list(m.publisher).map(label).filter(Boolean).join(", ")].filter(Boolean).join(" / ");
    matches.set(identifier,{watch:{author,title,identifier,first_date:date},detail});
  }
  return [...matches.values()];
}

export function AuthorCatalog({watches, disabled, add}: {watches: Watch[]; disabled:boolean; add:(w:Watch)=>void}) {
  const [rows,setRows] = useState<Proposal[]>();
  const [error,setError] = useState(false);
  const generation = useRef(0);
  if (!watches.some(w=>!w.identifier)) return null;
  async function load(event: ChangeEvent<HTMLInputElement>) {
    const current=++generation.current;
    setError(false);
    setRows(undefined);
    try {
      const next=proposals(await read(event),watches);
      if (current===generation.current) setRows(next);
    } catch {if (current===generation.current) setError(true)}
  }
  const pending=rows?.filter(p => watches.some(w=>!w.identifier && normalize(w.author ?? "")===normalize(p.watch.author ?? "")) &&
    !watches.some(w=>isbn(w.identifier)===p.watch.identifier));
  const alternate=(edition: Watch)=>watches.some(w=> w.identifier && normalize(w.author ?? "")===normalize(edition.author ?? "") &&
    normalize(w.title ?? "")===normalize(edition.title ?? ""));
  return <details>
    <summary>Find editions by author</summary>
    <p>Choose a local OPDS 2 catalog. Only dated ISBN editions by followed authors are listed. Check the format for this shelf before adding a watch.</p>
    <label>OPDS catalog file<input type="file" accept=".json,application/opds+json" onChange={load} disabled={disabled}/></label>
    {error && <small role="alert">Use a JSON catalog up to 2 MiB with up to 2,000 publications.</small>}
    {pending && <small role="status">{pending.length} new {pending.length===1?"edition":"editions"} for followed authors</small>}
    {pending?.slice(0,100).map(({watch,detail}) => <div key={watch.identifier}>
      <strong>{watch.title}</strong>
      <small>{watch.author} / {watch.first_date} / ISBN {watch.identifier}</small>
      {detail && <small>{detail}</small>}
      {alternate(watch) && <small>Another ISBN is watched for this title. Both editions will be kept.</small>}
      <Button variant="secondary" disabled={disabled || watches.length>=100} onClick={()=>add(watch)}>Watch edition</Button>
    </div>)}
  </details>;
}

function compareAlbum(doc: Fields, item: Entry) {
  const id = item.provider_id?.slice(5);
  const rows = Array.isArray(doc.releases) ? doc.releases : [doc];
  const match = rows.map(fields).filter(row => label(row.id).toLowerCase() === id);
  if (match.length !== 1) return "Expected one release with the same MusicBrainz ID.";
  const album=match[0];
  const tags=item.metadata;
  const mismatches:string[]=[];
  const artists=(tags?.album_artist_ids ?? (tags?.album_artist_id ? [tags.album_artist_id] : [])).slice().sort();
  const credits = [...new Set(list(album["artist-credit"]).map(c => label(fields(fields(c).artist).id).toLowerCase()))].sort();
  if (!artists.length || artists.join() !== credits.join()) mismatches.push("album artists");
  if (!tags?.release_group || label(fields(album["release-group"]).id).toLowerCase() !== tags.release_group) mismatches.push("release group");
  if (!tags?.title || normalize(label(album.title)) !== normalize(tags.title)) mismatches.push("album title");
  const count=album["track-count"];
  const media=list(album.media).map(m=>fields(m)["track-count"]);
  const total = typeof count === "number" ? count : media.reduce<number>((sum,n)=>sum+(typeof n==="number"?n:NaN),0);
  if (item.state!=="complete" || item.files!==total || tags?.pending || tags?.unreadable) mismatches.push("track coverage");
  return mismatches.length ? "Check missing or conflicting "+mismatches.join(", ")+"." :
    "Release ID, group, album artists, title and track count match.";
}

export function AlbumComparison({item}: {item:Entry}) {
  const [message,setMessage]=useState("");
  if (!item.provider_id?.startsWith("mbid:")) return null;
  async function check(event:ChangeEvent<HTMLInputElement>) {
    try {setMessage(compareAlbum(await read(event), item))}
    catch {setMessage("Choose a MusicBrainz release JSON file up to 2 MiB.")}
  }
  return <details>
    <summary>Check MusicBrainz tags</summary>
    <label>Release JSON file<input type="file" accept=".json" onChange={check}/></label>
    {message && <small role="status">{message}</small>}
  </details>;
}
