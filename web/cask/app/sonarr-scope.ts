import type { components } from "@/lib/generated/api";

export function sonarrScope(scope: components["schemas"]["SonarrSubscription"]) {
  const labels:string[]=[];
  if(scope.seasons.includes(0))labels.push("Specials");
  const regular=scope.seasons.filter(n=>n>0);
  for(let i=0;i<regular.length;i++){
    const start=regular[i];
    while(regular[i+1]===regular[i]+1)i++;
    labels.push(start===regular[i]?"Season "+start:"Seasons "+start+" to "+regular[i]);
  }
  if(scope.new_seasons)labels.push(scope.through?"New seasons after "+scope.through:"New regular seasons");
  return labels.join(", ");
}
