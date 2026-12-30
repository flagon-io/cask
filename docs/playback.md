# Playback and device access

[Quick start](../README.md#quick-start) · [Install on a phone](setup.md#install-on-a-phone) · [Subtitles](subtitles.md)

## Watch from the library

Open a local movie or series in **Library** and choose **Watch in Cask**. Choose a version or episode, seek, or resume on another device signed in as the same user. At the end of an episode you can cancel the countdown or skip ahead. The player offers direct play of compatible local files only. Codec support depends on the browser and device. Cask does not transcode during playback or proxy video from a media server. Links to Plex, Jellyfin and Emby appear only when a connected server has a matching playable item.

**Continue watching** shows up to 12 recently watched local titles on the first page of **Library** when no filters are active. Select a card to resume or start the next available consecutive episode. Each Cask account has its own history. Completed movies and files removed from the index disappear from the row.

Owners and configured admins can play local files. For a member, include their account ID in both `CASK_CATALOG_VIEWERS` and `CASK_PLAYBACK_VIEWERS` (comma-separated) and recreate the container. This grants access to all indexed local videos. Keep playback access empty if members should only see metadata.

See [storage and recovery](storage.md) for the SQLite databases, backup steps, Unraid appdata and future PostgreSQL options.

## Open a title in your player

In **Library**, choose a player from **All sources** to see titles that open on that server, or keep all sources visible. Use **Watch** or **Choose player** to open the movie or series in a new tab. Discover also shows player links to viewers with library access. Plex opens its hosted web app. For Jellyfin or Emby, edit the connection and set **Player URL** to the base address viewers can reach, including any reverse proxy prefix. Leave it blank to hide that player. Keep credentials out of this public address.

Each player checks the viewer’s own sign-in and permissions. Cask never forwards the library administrator’s token. Links across libraries require matching media type and TMDB ID. Local files alone do not create a player link.
