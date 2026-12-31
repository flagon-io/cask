# Playback and device access

[Quick start](../README.md#quick-start) · [Install on a phone](setup.md#install-on-a-phone) · [Subtitles](subtitles.md)

## Watch from the library

Open a local movie or series in **Library** and choose **Watch in Cask**. Choose a version or episode, seek, or resume on another device signed in as the same user. At the end of an episode you can cancel the countdown or skip ahead. The player offers direct play of compatible local files only. Codec support depends on the browser and device. Cask does not transcode during playback or proxy video from a media server. Links to Plex, Jellyfin and Emby appear only when a connected server has a matching playable item.

Open **My viewing history** in the unfiltered Library to see the most recently saved track for each of up to 50 local titles, including finished movies. Each entry shows its last update in your local time. Only the current viewer with playback access can read their positions. Replaced or missing videos drop out. This uses existing saved positions and does not record sessions or expose other viewers' activity.

To leave your saved position unchanged, select **Watch without saving progress** in playback options before starting. **Progress off** stays visible as episodes or parts advance. Resume still starts at your previous position. This setting prevents progress writes for this player session. Opening the title again or launching from Continue watching uses normal saving. Streaming requests and server access logs are unaffected.

**Continue watching** shows up to 12 recently watched local titles on the first page of **Library** when no filters are active. Select a card to resume or start the next consecutive episode or movie part. Each Cask account has its own history. Completed movies and files removed from the index disappear from the row.

Owners and configured admins can play local files. For a member, include their account ID in both `CASK_CATALOG_VIEWERS` and `CASK_PLAYBACK_VIEWERS` (comma-separated) and recreate the container. This grants access to all indexed local videos. Keep playback access empty if members should only see metadata.

See [storage and recovery](storage.md) for the SQLite databases, backup steps, Unraid appdata and future PostgreSQL options.

## Play a movie split across files

Keep the files together in one movie folder. Give each file the same name up to the part number, for example `Film (2024) - Disc 1 of 2.webm` and `Film (2024) - Disc 2 of 2.webm`. Use one label throughout the set, such as `CD1`, `Disc 1`, `Disk 1`, `Pt 1` or `Part 1`. For loose files directly under `movies/`, include a year in parentheses or a `{tmdb-42}` tag before the label so Cask can distinguish parts from sequels.

Cask orders parts numerically starting at 1. Include the total on each file to catch a missing final disc. With a complete sequence of 2 to 99 supported files, you can choose a part, cancel the countdown between parts or resume from **Continue watching**. Cask saves each viewer's position separately for each file. Use subtitles timed for each part. Whole-movie subtitle searches are disabled for these files.

If numbering conflicts, files repeat or a container is unsupported, you can select individual playable files. Check **Library > File history > Needs review** for numbering problems. Changing a file in a manually matched set requires reviewing the match again. For sets imported with recorded disc identities, an administrator can [restore a missing part](clients.md#restore-a-missing-movie-disc) from the complete torrent and keep each viewer's place. Automatic replacement and upgrades of a split movie are unavailable.

## Open a title in your player

In **Library**, choose a player from **All sources** to see titles that open on that server, or keep all sources visible. Use **Watch** or **Choose player** to open the movie or series in a new tab. Discover also shows player links to viewers with library access. Plex opens its hosted web app. For Jellyfin or Emby, edit the connection and set **Player URL** to the base address viewers can reach, including any reverse proxy prefix. Leave it blank to hide that player. Keep credentials out of this public address.

Each player checks the viewer’s own sign-in and permissions. Cask never forwards the library administrator’s token. Links across libraries require matching media type and TMDB ID. Local files alone do not create a player link.
