# Subtitles

[Quick start](../README.md#quick-start) · [Playback](playback.md) · [Library](library.md)

- [Request and find tracks](#request-and-find-tracks)
- [Search and download subtitles](#search-and-download-subtitles)
- [Automatic library subtitles](#automatic-library-subtitles)
- [Renames and upgrades](#renames-and-upgrades)
- [Check and import tracks](#check-and-import-tracks)

## Request and find tracks

**Request subtitles.** In Discover, expand **Request subtitles** before submitting a title, season selection or movie collection. Choose up to five language and track type combinations, or reuse a profile saved in this browser. Each new request stores its own copy. You and your administrators can see those choices in **Requests**.

Once a local file is available, members with playback access can open **Requests → Playback** to check the selected version or episode. A forced track alone cannot satisfy a full dialogue request. For an accessibility request, Cask looks for SDH or CC labels. An administrator can add a missing track with **Manage subtitles**. Reopen Playback to check again. Requesting a track does not trigger a download or delay the video import.

After an import or version switch, Cask asks Catalog to refresh the library on the next lookup. If Catalog misses that notification, the file stays in the library. Reopen Playback after the 30-second cache expires.

Administrators with OpenSubtitles configured can also choose **Search OpenSubtitles** beside a missing requirement for a linked movie or single episode. Search sends the title ID, episode numbers where applicable and subtitle filters. With downloads enabled, review the release and confirm **Download and import** to use quota and share the track with viewers of that file.

**Local subtitles.** Open **Captions** in the Cask player to choose embedded text or an SRT or WebVTT file beside the video. For example, `Arrival.en.sdh.srt` and `Arrival.fr.vtt` both work with `Arrival.mkv`. Language is optional, as are `forced`, `sdh` and `cc` labels.

Cask remembers the language and caption type you choose in this menu for your account on this browser. Adjust timing by 0.25 seconds at a time, up to 15 seconds in either direction. Each correction stays with one track on one file. Neither setting modifies your media.

Cask extracts embedded text on demand with FFmpeg. Supported formats include SubRip, ASS, SSA, WebVTT and MP4 timed text. Styling is stripped. Image subtitles such as PGS and VobSub require a separate text file. Each video supports up to 32 embedded tracks and 16 adjacent UTF-8 files, with a 512 KiB limit per track. Direct play still requires a browser-compatible video.

## Search and download subtitles

**Library → Subtitle queue.** Administrators can check all local movies and episodes against up to five requirements at once. For example, choose English SDH and French full dialogue, then save a private browser profile or open **Shared profiles** to share the current requirements with other administrators. Up to 12 shared profiles persist on the server. Applying one changes only the current scan. Removing one leaves private profiles and subtitle files intact. Changing requirements updates the results without probing the videos again. The scan checks one video at a time while the dialog is open. Pause and resume in place, filter by title or retry unavailable files. Choose **Manage** to import a missing track. Opening the manager pauses an active scan.

**Optional OpenSubtitles search.** Set `CASK_OPENSUBTITLES_API_KEY` in the Compose environment or the advanced Unraid settings and recreate Cask (Catalog for split deployments). Use your own [OpenSubtitles API key](https://www.opensubtitles.com/en/consumers). Under a missing file, choose **Find subtitles → Search OpenSubtitles**. Search and download confirmation send the linked TMDB ID, season and episode when applicable, language and track filters. Cask ranks up to ten results from the returned page by normalized release name, edition, source and resolution, using download count to break ties. The comparison runs locally. Conflicting or ambiguous SxxExx labels are excluded. A match cannot guarantee timing. Unmatched titles and combined episodes require manual selection. Open a result on the provider site, then import the downloaded SRT or WebVTT through **Manage**. No provider account is needed for local scans or imports.

**Find exact matches** in the subtitle queue preselects the first missing requirement per searchable video on the filtered page. Pick any combination of missing languages and track types, up to ten searches. Use a requirement shortcut to focus the batch on a single language and track type. Review the proposed tracks and deselect any you want to skip. Only a single matching release name with one downloadable file qualifies. **Import** rechecks coverage before each download. It stops on a provider error and never retries a download automatically. Use **Rescan** after an interruption. Timing still needs a visual check.

**Download from the queue.** Downloads are off by default. To allow them, set `CASK_OPENSUBTITLES_DOWNLOADS=true` alongside the API key on Catalog, or enable downloads in Unraid. If your account requires authentication, set `CASK_OPENSUBTITLES_TOKEN` to the provider access token without a Bearer prefix. Replace it when it expires and recreate the container. Cask never sends the account token to the file host.

For a single-file release, choose **Review download**, check the exact video and release, then **Download and import**. Cask checks the release again and requests an SRT file. OpenSubtitles may count the request even if validation fails. Cask accepts UTF-8 subtitles up to 512 KiB. A successful retry for the same selection reuses the stored track. After a connection failure, rescan before retrying. Multipart releases remain available through the provider website.

**Schedule a missing track.** After searching, choose **Schedule exact match** and confirm **Allow one download** for that video, language and track type. Catalog checks in the background for up to seven days. It checks about once a day when no release matches and backs off after search failures. Only one exact normalized filename match on the returned page with one downloadable file qualifies. Renamed movies and episodes can miss matches. Check timing and translation after import.

Use **Library → Subtitle queue → Scheduled checks** to review results or cancel future checks. Cancellation cannot recall a download already requested. An uncertain download stops for review, even after restart. Check tracks and provider quota before authorizing another attempt. Disabling downloads pauses checks without extending the seven-day window. Catalog keeps up to 100 pending checks and 256 total records. Completed records stay at least through their original search window.

## Automatic library subtitles

**Automatic library subtitles.** With provider downloads enabled, open **Library → Subtitle queue**. Select a profile or choose up to five language and track requirements. Under **Automatic library subtitles**, select movies, episodes or both and set a daily limit from 1 to 100 searches. Review the scope and select **Allow automatic downloads**. The rule starts off. It stores a copy of your choices and applies to current and future TMDB-matched local movies and single episodes, including Deluge imports.

Two optional settings are off by default.

- **Upgrade provider tracks to exact release matches** lets a rule replace a previously downloaded OpenSubtitles track with a different file that matches the release name exactly. Cask requires a single exact result, the same language and caption type and a recorded non-exact score on the previous track. An administrator upload, matching sidecar or embedded track prevents replacement. A failed download leaves the existing cues in place.
- **Sync new dialogue tracks to local audio** estimates one timing adjustment of up to ten seconds for new rule downloads and upgrades. Catalog compares dialogue cue times with audio activity in the first eight minutes of the video using local FFmpeg. Forced captions, sparse dialogue, competing offsets and low-confidence matches keep provider timing. Check the result under **Refresh library checks**. Use the player controls for further adjustment. This cannot repair drift, missing scenes or a different cut.

## Renames and upgrades

**After renaming a video.** Cask can reconnect its stored captions to a linked movie or single episode on the next complete local library scan. The Linux device, inode, size, modification time, sampled content, TMDB identity and episode or edition must still match uniquely. Copies, cross-device moves and ambiguous hardlinks require review. For arbitrary renames, rename external sidecars alongside their video. Cask leaves sidecar files in place.

**Captions after a quality upgrade.** If an upgrade changes `Film (2025) [WEBDL-720p].mkv` to `Film (2025).mkv`, Cask can still play `Film (2025) [WEBDL-720p].fr.srt`. For a movie or episode matched to TMDB, Cask checks for one matching release name in the same folder. The edition or episode range must still match. Another video with the same base name or captions for multiple different releases disable this fallback. Captions named for the current video take priority for the same language and variant. The player labels these older SRT and WebVTT tracks **Release tag**. Check the timing and use the offset controls if needed. Other players may still require matching filenames.

Catalog adds subtitle identity, provider origin and download reservation tables to the existing playback database. Give existing videos a scan before renaming them. Each scan records up to 32 previously imported videos without identity records. Existing tracks without a recorded provider score stay ineligible for automatic upgrades.

Cask checks embedded, sidecar and imported tracks before searching. Every automatic search counts toward the daily limit, including failures. Each can use one provider download for a unique exact release match. The counter resets at midnight UTC and survives restarts and rule changes. Individual schedules and manual searches have separate permissions and can also consume provider quota.

Catalog checks up to twelve requirements every 30 seconds when no individual job is due. It sends at most one automatic search per tick. A completed pass waits 15 minutes unless the file count changes. Unmatched requirements become eligible again after 24 hours plus up to five minutes. An uncertain download stays reserved to prevent a second automatic charge. Check recent results under **Refresh library checks**. **Stop library rule** leaves imported tracks and individual schedules intact. Already requested downloads can finish.

## Check and import tracks

**Check subtitles.** On a local title with multiple episodes or versions, administrators can select **Check subtitles** and choose a language and track type. Each page checks up to 24 files. Full dialogue includes SDH and closed captions. Forced tracks count only when requested. Choose **Manage** on a missing file to import captions without changing the playback selection. Refresh to retry unavailable files. Coverage uses track labels and cannot verify timing or translation quality.

**Import episode files.** In **Check subtitles**, choose the exact language and track type, then select up to 24 files named like `Series.S01E02.en.srt`, `Series.1x02.en.srt` or `S01E03.en.sdh.vtt`. Review the show and episode before importing. Matching uses episode numbers within the open title. Cask skips duplicate matches, combined episodes and files outside the current page of missing tracks. Successful imports remain saved if another file fails.

**Import subtitles.** As an administrator, open a local title in **Library**, choose the exact episode or movie version, then select **Subtitles → Choose a subtitle file**. Review its language and type before importing. Cask accepts UTF-8 SRT and WebVTT files up to 512 KiB and stores the cleaned cues in the catalog database. Viewers with playback access can use the track immediately in Cask. This works on read-only shares and leaves Plex, Jellyfin, Emby and adjacent files alone.

A video can have up to 16 imported tracks, one per language and type. Repeating the same import is safe. To replace a track, upload a new file with the same language and type. Preview the text and confirm **Replace this shared track**. A failed validation or save keeps the old version. If someone changed it in the meantime, reopen the title to review the current track. Captions belong to the specific video file, so check the timing and import them again after replacing the video with a different cut.
