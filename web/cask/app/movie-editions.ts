import type { components } from "@/lib/generated/api";

export type Edition = NonNullable<components["schemas"]["Media"]["movie_edition"]>;
export const editions: Record<Edition, string> = {
  theatrical: "Theatrical",
  extended: "Extended",
  directors_cut: "Director's Cut",
  final_cut: "Final Cut",
  unrated: "Unrated",
};

export function editionLabels(ids?: string[] | null) {
  return ids?.filter((id): id is Edition => Object.hasOwn(editions, id))
    .map(id => editions[id]).join(", ");
}
