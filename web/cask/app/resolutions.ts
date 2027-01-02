export const resolutions = ["720p", "1080p", "2160p", "480p", "576p"] as const;

// SD formats are peers. Keep the intermediate 1080p route exclusive to 720p.
export function upgradeResolutions(current: string) {
  switch (current) {
    case "480p":
    case "576p":
      return ["720p", "1080p", "2160p"];
    case "720p":
      return ["1080p", "2160p"];
    case "1080p":
      return ["2160p"];
    default:
      return [];
  }
}
