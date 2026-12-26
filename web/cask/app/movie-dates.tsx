import { useMemo } from "react";
import { codes } from "./streaming";
import type { components } from "@/lib/generated/api";
import { SelectField, SelectItem } from "@/components/ui/select";
import { Label } from "@/components/ui/label";

type Schema = components["schemas"];
type Media = Schema["Media"];
export type WindowType = Schema["MovieWindow"]["type"];
export const windowLabels = {
  premiere:"Premiere", limited:"Limited theatrical", theatrical:"Theatrical",
  digital:"Digital", physical:"Physical", tv:"TV",
} satisfies Record<WindowType,string>;

function format(date:string) {
  return new Date(date).toLocaleDateString(undefined,{month:"short",day:"numeric",year:"numeric",timeZone:"UTC"});
}

export function MovieDates({media}:{media:Media}) {
  if (!media.date_region) return null;
  const today=new Date().toISOString().slice(0,10);
  const next=media.movie_dates?.find(row=>row.date>today);
  return <details className="movie-dates">
    <summary>Release dates · {media.date_region}
      {next&&<small>Next · {windowLabels[next.type]} on {format(next.date)}</small>}
    </summary>
    {media.movie_dates?.length?<dl>
      {media.movie_dates.map(row=><div key={row.type}>
        <dt>{windowLabels[row.type]}</dt>
        <dd><time dateTime={row.date}>{format(row.date)}</time></dd>
      </div>)}
    </dl>:<p>No regional dates announced.</p>}
    <small>First announced dates from TMDB. Change your region in Streaming services.</small>
  </details>;
}

export function MovieSchedule({media,batch,value,onChange}:{
  media:Media; batch?:boolean; value:WindowType|""; onChange:(v:WindowType|"")=>void;
}) {
  const date=value?media.movie_dates?.find(row=>row.type===value)?.date:media.release_date;
  return <div className="movie-schedule">
    <Label>Start searching
      <SelectField aria-label="Start searching" value={value} onValueChange={v=>onChange(v as WindowType|"")}>
        <SelectItem value="">Original release</SelectItem>
        {Object.entries(windowLabels).map(([key,label])=>
          <SelectItem value={key} key={key}>{label} · {media.date_region}</SelectItem>)}
      </SelectField>
    </Label>
    <small className="muted">{batch?"Cask verifies each movie’s date separately before searching.":!date?"No date announced. Cask will check daily before searching.":
      date>new Date().toISOString().slice(0,10)?"Scheduled for "+format(date)+" UTC. Cask will verify the date before searching.":
      "Eligible since "+format(date)+". Cask checks the library before searching."}</small>
  </div>;
}

export function ReleaseRegion({value,onChange}: {
  value: string;
  onChange: (region: string) => void;
}) {
  const countries=useMemo(()=>{
    const names=new Intl.DisplayNames(["en"],{type:"region"});
    return codes.map(code=>({code,name:names.of(code)??code})).sort((a,b)=>a.name.localeCompare(b.name,"en"));
  },[]);
  return (
    <Label>Release region
      <SelectField aria-label="Release region" value={value} onValueChange={onChange}>
        {!value && <SelectItem value="">Select a region</SelectItem>}
        {countries.map(({code,name})=><SelectItem key={code} value={code}>{name}</SelectItem>)}
      </SelectField>
    </Label>
  );
}
