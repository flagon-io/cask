"use client";

import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { authenticatedApiClient, pageLinks, type PageLinks } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";

type SkipGroup = components["schemas"]["SkipGroup"];

export function SkippedReleases() {
  const [items, setItems] = useState<SkipGroup[]>([]);
  const [query, setQuery] = useState("");
  const [page, setPage] = useState<string>();
  const [links, setLinks] = useState<PageLinks>({});
  const [revision, reload] = useState(0);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [confirm, setConfirm] = useState("");
  const [saving, setSaving] = useState(false);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    const controller = new AbortController();
    const signal = controller.signal;
    setConfirm("");
    setLoading(true);
    setError("");
    const timer = window.setTimeout(async () => {
      try {
        const client = await authenticatedApiClient(page);
        const { data, error, response } = await client.GET("/api/v1/skipped-releases", {
          params: { query: { query: query.trim() || undefined, limit: 10 } },
          signal, cache: "no-store",
        });
        if (signal.aborted) return;
        if (!data) {
          setError(error?.detail ?? "Could not load skipped releases.");
          return;
        }
        setItems(data.items ?? []);
        setLinks(pageLinks(response));
      } catch {
        if (!signal.aborted) setError("Could not reach monitoring.");
      } finally {
        if (!signal.aborted) setLoading(false);
      }
    }, 200);
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [page, query, revision]);

  async function allow(m: SkipGroup, position: number) {
    setSaving(true);
    setNotice("");
    try {
      const client = await authenticatedApiClient();
      const params = { path: { id: m.id }, header: { "If-Match": '"rev-' + m.revision + '"' } };
      const { error } = m.removed || m.season_pack
        ? await client.PUT("/api/v1/skipped-releases/{id}/allow", { params, body: { position } })
        : await client.PUT("/api/v1/monitors/{id}", { params, body: { action: "allow_release", position } });
      if (error) {
        setError(error.detail ?? "Refresh to review this release again.");
        return;
      }
      setNotice("Release allowed for future searches. Existing transfers are unchanged.");
      setPage(undefined);
      reload(v => v + 1);
    } catch {
      setError("Could not confirm the change. Refresh before retrying.");
    } finally {
      setSaving(false);
      setConfirm("");
    }
  }

  return <>
    <div className="block-find">
      <Input type="search" aria-label="Filter skipped releases" maxLength={120}
        placeholder="Filter by title, episode or quality" value={query} disabled={saving}
        onChange={e=>{setQuery(e.target.value);setPage(undefined);setNotice("");}}/>
      <Button variant="secondary" disabled={saving} onClick={()=>reload(v=>v+1)}>Refresh releases</Button>
    </div>
    <p className="muted">Skips follow the same movie or exact episode range across sources. Pack skips apply only to season searches. Cask keeps history for the last 512 removed monitors with skips. Allowing a release keeps the automatic retry limit.</p>
    {notice&&<p role="status" className="notice success">{notice}</p>}
    {error?<p role="alert" className="notice error">{error}</p>:loading?<p role="status">Checking monitors…</p>:<>
      {!items.length&&<div className="empty"><strong>{query?"No matching monitors":"No skipped releases"}</strong></div>}
      {items.map(m=><section key={m.id} className="surface table-section">
        <div className="table-toolbar">
          <h2>{m.media.title}{m.media.episode_number?` · S${m.media.season_number??0}E${m.media.episode_number}${m.media.episode_end?"–E"+m.media.episode_end:""}`:m.media.year?" · "+m.media.year:""}</h2>
          {m.removed&&<small>Monitor removed</small>}
          {m.season_pack&&<small>Season {m.media.season_number} · Season pack</small>}
          {!m.can_allow&&<small>Review while searching, paused or blocked.</small>}
        </div>
        {m.skipped?.map((release,i)=>{
          const id=m.id+"-"+m.revision+"-"+i;
          return <article key={id} className="request-row">
            <div className="block-confirm">
              <strong className="block-note">{release.title||"Skipped release "+(i+1)}</strong>
              <small>{release.when?[release.automatic?"Automatic":"Manual",release.quality,release.size?Math.round(release.size/1048576)+" MiB":"",new Date(release.when).toLocaleString()].filter(Boolean).join(" · "):"Details unavailable for this earlier exclusion"}</small>
            </div>
            {m.can_allow&&(confirm===id?<div className="actions">
              <Button disabled={saving} onClick={()=>void allow(m,i+1)}>Confirm allow</Button>
              <Button variant="secondary" disabled={saving} onClick={()=>setConfirm("")}>Cancel</Button>
            </div>:<Button variant="secondary" disabled={saving} onClick={()=>setConfirm(id)}>Allow again</Button>)}
          </article>;
        })}
      </section>)}
      {(links.prev||links.next)&&<div className="actions">
        <Button disabled={saving||!links.prev} onClick={()=>setPage(links.prev)}>Previous</Button>
        <Button disabled={saving||!links.next} onClick={()=>setPage(links.next)}>Next</Button>
      </div>}
    </>}
  </>;
}
