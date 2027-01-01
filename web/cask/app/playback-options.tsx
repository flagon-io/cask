"use client";

import { SelectField, SelectItem } from "@/components/ui/select";
import { languageName } from "./embedded-tracks";
import type { Conversion, OutputOptions } from "./compatibility";

export function PlaybackOptions({conversion, value, change, original}: {
  conversion: Conversion;
  value: OutputOptions;
  change: (next: OutputOptions) => void;
  original: boolean;
}) {
  return <div className="playback-options" role="group" aria-label="Playback settings">
    {conversion.tracks.length > 1 &&
      <SelectField aria-label="Audio track" value={value.audio ?? "auto"}
        onValueChange={choice=>change({...value,audio:choice==="auto"?undefined:Number(choice)})}>
        <SelectItem value="auto">{original?"Audio · Automatic":"Audio · First track"}</SelectItem>
        {conversion.tracks.map(t=>
          <SelectItem key={t.number} value={t.number}>
            {[t.number+" · "+languageName(t.language==="und"?undefined:t.language),
              t.codec.toUpperCase(),t.channels && t.channels+" ch",t.commentary && "Commentary",
              t.descriptive && "Audio description",t.default && "Default"].filter(Boolean).join(" · ")}
          </SelectItem>)}
      </SelectField>}
    <SelectField aria-label="Playback quality" value={value.quality??"auto"}
      onValueChange={q=>change({...value,quality:q==="auto"?undefined:q as OutputOptions["quality"]})}>
      <SelectItem value="auto">{original&&!value.audio?"Original quality":"Auto · up to 720p"}</SelectItem>
      <SelectItem value="720p">720p · 3 Mbps</SelectItem>
      <SelectItem value="480p">480p · 1.5 Mbps</SelectItem>
      <SelectItem value="360p">360p · 800 kbps</SelectItem>
    </SelectField>
  </div>;
}
