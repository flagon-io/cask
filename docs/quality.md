# Select and apply release quality

[Quick start](../README.md#quick-start) · [Wanted](wanted.md) · [Upgrades](upgrades.md)

- [Quality profiles](#quality-profiles)
- [Sync shared quality presets](#sync-shared-quality-presets)
- [Tags and subscription rules](#tags-and-subscription-rules)
- [Metadata and profile changes](#metadata-and-profile-changes)
- [Release filters and scoring](#release-filters-and-scoring)

## Quality profiles

Administrators can [copy a quality order from Radarr or Sonarr](coexistence.md#copy-a-quality-order-from-radarr-or-sonarr) into a search rule and save it for reuse. Preview the enabled sources and resolutions before applying them. You can also [review and copy custom format scores](coexistence.md#copy-custom-format-scores). Required audio tracks, plain label filters and hard size limits remain local. Cask also supports standalone source groups without a manager.

Under **Release labels**, set **Release language** to a specific language or **Original language** for the movie or series language reported by TMDB. This requirement applies before scoring and uses no custom format slots. **Any language** leaves the choice open. Plain label filters still apply. A release marked only `MULTI` cannot satisfy a specific language requirement.

Under **Audio verification**, enter `original, en` to require both the original language and English on import. If the title was originally in English, one tagged English track satisfies both requirements. This also works without a release language filter. Turn on library imports to use it. If Cask cannot determine the original language, it stops before downloading or importing with that requirement. Verification checks track tags and excludes recognized commentary. It cannot confirm spoken dialogue.

**Standard definition.** Choose 480p or 576p as a preferred resolution or fallback, including in source groups and custom format conditions. A profile allows up to three distinct resolutions. When reviewing a manager profile, Cask keeps the first three supported resolutions in preference order and reports omitted formats. Cask requires the explicit resolution label and rejects ambiguous, interlaced or mixed labels. Existing profiles keep their defaults. The **Standard** request permission still limits a request to 720p or 1080p. Use a direct monitor to explicitly choose SD.

**Choose sources by resolution** in the quality editor to build an order from scratch. Add the best release first. Use **Move up** to reorder groups and **Tie with group** to treat formats equally. For example, add Remux-1080p, WEBDL-1080p, WEBRip-1080p and HDTV-1080p. Tie WEBRip with WEB-DL. Set **Upgrade cutoff** to the WEB group. A new search still prefers Remux, but an HDTV import only needs WEB or better to finish. Enable automatic upgrades separately for new monitors or approval rules.

A group takes precedence over resolution and score. Placing 720p WEB above 1080p HDTV explicitly permits a switch to the smaller resolution. Cask infers the source from the release name and verifies the actual video resolution on import. **Use resolutions only** removes source restrictions and retains each resolution in first-seen order.

In **Settings → Automation** or the monitor dialog, set a preferred resolution and up to two different fallbacks. Choose **Save profile** to reuse these settings for movies and episodes. For example, choose 2160p first and 1080p as the fallback. Cask selects an eligible 1080p release immediately if no 2160p release qualifies. Leave both fallbacks empty for an exact match. Existing rules retain their original resolution.

Choose **Update** to compare each changed setting with the saved value before confirming. **Discard edits** restores the selected profile locally. Use **Save as** to keep both versions.

Open **Settings → Quality profiles** to edit defaults before configuring any source or client. **Starter profiles** offers HD movie and series settings, UHD movies and compact episodes. **Export JSON** saves the current profiles in Cask's versioned format, without credentials, connection bindings, history or import permissions. **Import JSON** reviews a Cask file up to 1 MiB. New profiles are preselected. Replacements require an explicit selection, preserve local name casing and enter profile history. Unselected settings, existing rules, active monitors and your draft stay unchanged.

## Sync shared quality presets

1. Export profiles from another Cask installation or maintain a `cask.quality.v1` file externally. Make it available as `/config/discovery/quality-presets.json` in the container. With a custom `CASK_DISCOVERY_FILE`, put the file beside that state file. Use a regular file up to 1 MiB with at most 16 profiles. A read-only file mount works.
2. In **Settings > Quality profiles**, choose **Review shared presets**. Select the profiles to sync. Review differences and check settings to keep locally, such as minimum seeders. The resolution order stays together, as do custom formats.
3. Choose **Sync selected**. Run the review again after updating the shared file. Checked fields keep their latest local values across restarts. Clear a check when you want to follow the shared value again.

Sync runs on demand. A change to the file or the saved profiles invalidates an outstanding review. Removing a preset from the file leaves its local copy in place. Deleting a saved profile clears its overrides. Tag routes, credentials, existing monitors and active rules stay local. Cask never writes to the preset file. Convert third-party configuration to Cask's JSON format before sharing.

**Profile history** retains the last 20 replaced or deleted profiles across the installation. Versions are labeled with the revision of the saved list before each change. Review the differences and confirm to restore one profile, including a deleted one. Restoring a previous version archives the one it replaces. The editor keeps its draft. Select the restored profile again or discard edits to use the saved settings. Existing monitors and download rules remain unchanged.

## Tags and subscription rules

**Organize Wanted with tags.** Choose **Bulk actions → Add tag** or **Remove tag** for up to 100 movie or episode monitors. Review the affected count before saving. Use up to eight tags per monitor and 128 distinct tags across Wanted. Names accept 1–32 lowercase letters, digits, hyphens and underscores, starting with a letter or digit. Click a tag to filter the calendar, or use **All tags → Untagged** to find unorganized titles. Tags combine with title, status and media filters. They stay on the selected monitors and leave downloads, rules and future episodes unchanged.

**Apply profiles by tag.** Open the quality settings in Automation or a monitor editor. Save a profile, expand **Wanted tag routes**, and map a tag such as `cinema` to the saved profile. Each tag can point to one profile. Multiple tags can point to the same profile. Routes stay local to this installation. Deleting a profile removes its routes.

In **Wanted → Bulk actions → Apply profiles by tag**, select up to 100 individual searches. Use the existing tags or add one mapped tag to all selected titles as part of the change. Review each title’s profile and quality changes. If any title has no matching profile, matches different profiles or changes during review, the entire batch stays unchanged.

Cask copies the reviewed quality settings once. Editing a tag or profile later won’t change searches until you apply the routes again. Paused and blocked searches keep their status. Sources, clients, import permissions and subscriptions stay unchanged. Transfers, pack searches and upgrades are excluded.

**Route new subscription additions automatically.** When following a movie list, collection, season or series, choose **Automatic tag route** after saving a mapping. For an existing subscription in Wanted, choose **Route by tag**. Each new monitor gets the tag and a copy of the quality profile mapped to it at that time. Changing the profile or mapping can affect future downloads. The subscription still controls the source, client, import permissions and upgrade target.

For a movie selection or a single season, the titles selected now use the fixed settings. Routing applies to later additions. Whole-series subscriptions add episodes in the background, so routing starts with the first batch, including when you start partway through a series.

If the route disappears, the profile cannot meet the upgrade target or Wanted has no space for another tag, the subscription shows a warning and holds additions. Restore the mapping or use **Change route** to select another tag or return to **Use fixed subscription settings**. Movie lists and collections also offer **Check now**. Existing monitors keep their settings and tags.

## Metadata and profile changes

**Schedule metadata refresh** in **Wanted → Bulk actions** to check up to 100 selected movie searches daily or weekly. The first check is due after a full interval. Choose **Manual** to disable the schedule. The default is manual. The row shows the next check, the last successful scheduled check and any retry notice. Cask checks one due movie every ten seconds, oldest first. If TMDB is unavailable, it keeps the current details and retries that movie in about an hour. Only active or paused individual searches qualify. Paused movies stay paused.

**Refresh movie metadata** from **Wanted → Bulk actions**. Select up to 12 active or paused movie searches and review the titles. Cask checks TMDB for title, year, release date, poster, runtime, rating and collection changes. Each movie keeps its selected release type and region. Title, year or date changes reschedule active searches with the usual date and library checks. Paused movies stay paused and skipped releases stay excluded. A failed lookup, missing premiere year or stale selection leaves the whole batch unchanged. Transfers, upgrades, files and household requests are outside this action.

**Apply a saved profile** from **Wanted → Bulk actions → Apply profile**. Select up to 100 searching, upcoming, paused or blocked monitors, choose a saved profile and review the current and proposed settings for each title. Cask lists changed fields and marks searches with no quality changes. It copies the quality limits when you confirm. Sources, clients, import permissions and release dates are preserved. Active transfers, season packs and automatic upgrade monitors are excluded. Changes to the profile or selected monitors invalidate a pending review.

For a season or series subscription using fixed settings, open **Following → Future episodes** instead. New episodes inherit the selected quality settings on the next refresh. Existing episodes keep their current profiles. Incompatible upgrade targets are rejected. Later profile edits and deletion do not change either copy.

## Release filters and scoring

Release matching accepts common differences in spelling. For example, `Renée’s Studio & Garden` can match `Renees.Studio.and.Garden`. Cask keeps the original release name and still checks the requested year or episode, the edition and any provider ID. A search only considers results returned by the configured source.

A resolution label alone cannot qualify HDTS, telecine, screeners or 3D releases. To allow stereoscopic video, include `3D` as a separate entry in the profile’s edition labels. All other profile requirements still apply.

**Runtime and delays** adds optional limits to a profile. Cask requires both the absolute size range and the configured MiB per minute range. A 100-minute movie at 5–20 MiB/min must be 500–2,000 MiB. Combined episodes use their summed runtime, and a pack uses the whole season. Missing applicable runtimes block the match. Set a minimum publication age for torrents and Usenet separately. Unknown or future dates cannot pass a delay. Eligible alternatives can win immediately. If nothing qualifies, a monitor can recheck when the first delay expires, subject to a one-minute minimum interval and normal worker scheduling. Blank or zero disables each limit. Manual searches without a profile are unchanged.

**Movie edition.** When monitoring a movie or selecting a list or collection, choose Theatrical, Extended, Director’s Cut, Final Cut or Unrated to require that edition. A followed list uses the same choice for future movies. **Any edition** preserves the existing behavior. A profile’s **Edition** text field remains a separate release label filter. Both filters apply when configured.

For an explicit cut, Cask requires one recognized edition after the movie title and year in the release name. For import, exactly one completed video must also identify the title, year and requested cut. For example, `Film.2025.Extended.1080p.mkv` qualifies for Extended. The parent folder can repeat the same cut. A folder alone cannot identify it, and a conflicting cut prevents automatic selection. Cask appends ` {edition-Extended}` to the library filename, including custom names. The folder keeps its usual TMDB identity. Playback displays recognized edition labels.

Labels cannot verify the actual scenes. Conflicting labels, opaque filenames and duplicate matching videos require review. To keep multiple cuts, open the movie in Discover and start a separate monitor for each cut. You can also follow the same list or collection once per cut. **Any edition** overlaps every cut and cannot coexist with a specific monitor for that movie or a specific subscription for that source. Cask adds a missing cut only when every existing copy has a distinct recognized local edition label, all relevant sources are healthy and no connected manager or playback server claims the movie. Use the edition selector before starting the monitor. Subsequent upgrades keep the same edition.

For connected servers, Cask recognizes Plex edition titles and Jellyfin or Emby media source names such as `Extended Edition` or `Director's Cut`. A resolution and common format labels can appear together before or after the cut, as in `1080p HEVC - Director's Cut` or `Extended [2160p]`. Cask ignores unrelated annotations and a version name that just repeats the movie title. Local playback and inventory also recognize versions that repeat the exact movie folder and year, followed by ` - ` and one of these labels. For example, `Film (2025)/Film (2025) - Extended [1080p].mkv` identifies Extended. Repeat the TMDB tag too if the folder includes it. These labels do not authorize replacement of an existing file. Open **Library details** to see the primary source’s reported editions. Player links show the cuts reported for each destination. When a server groups several versions under one link, choose the version on that server. A matching label can satisfy a monitor. If the server lists the movie without the requested label, Cask blocks the search for review. It never assumes a cut is missing from an external library.

**Test release labels** checks a sample such as `1080p.WEB-DL.HDR10` against your draft without contacting an indexer or starting a transfer. It shows the normalized suffix, matching formats, score breakdown and first failed label check. It cannot verify identity, age, size, seeders or actual stream metadata.

Select **Regular expression** to use a Go pattern like `web (dl|rip)` instead of the primary phrase list. Matching uses lowercase words separated by spaces. Patterns are case-insensitive by default, limited to 100 bytes and 256 compiled instructions, and must not match empty text. Extra conditions and exceptions still take literal phrases.

**Add alternative** lets one format accept several combinations. For example, match `WEB` with an extra condition of `HDR, HDR10`, or accept `BluRay, Remux` with `Atmos, TrueHD`. A WEB release with Atmos alone satisfies neither combination. Add up to three alternatives, each with up to three required groups. The primary rule and alternatives share one action. Each can have its own exception list alongside format-wide exclusions. **Test release labels** shows the first matching branch. Matching multiple branches earns points once.

**Custom formats** supports up to 64 named rules per profile. With more than eight rules, choose **Edit custom format** to switch between rules. The editor checks that the list fits within 48 KiB so it can travel with search requests. Select any or all comma-separated phrases. Use **Add condition** up to three times. Each extra condition needs at least one match. For example, start with any of `WEB, BluRay`, add `HDR, HDR10` and then `Atmos, TrueHD` as separate conditions, and exclude `DV`. A release must match all three groups without the exception to earn the points. Require, block, or score a matching format once. A required format with an exception present fails the requirement. Preview uses the same checks as automatic selection and submission. The optional **Minimum upgrade gain** applies to same-resolution replacements with a score target. Zero keeps the one-point default.

Choose **Add grouped format** to combine up to 16 conditions across title patterns, release groups, languages, sources, resolutions and size ranges in a single rule. Each type you include must match. Within a type, any match counts unless you mark conditions **Required**. Then only the required conditions count and every one must pass. **Invert** reverses an individual check. Use short Go regular expressions for titles.

For example, add WEB-DL and WEBRip as optional sources, 1080p as the resolution, and two required title patterns, `atmos` and an inverted `dubbed`. Test `1080p.WEB-DL.Atmos` and `1080p.WEB-DL.Atmos.Dubbed`. Only the first earns points. Missing or conflicting source or resolution labels cannot satisfy a check on that type, even with **Invert**. A bare WEB label passes only if both WEB-DL and WEBRip would pass. A Remux counts as Blu-ray for these conditions. You can still rank Remux separately in the quality order.

Choose **Language** to match a language named in a release. To require a bilingual release, mark **Original language** and **English** as required. This checks both labels when the original language differs from English. To require two distinct languages regardless of the title, use **Original language** twice and check **Match any language other than the selected one** on the second condition. Mark both required. Cask gets the original language from TMDB. For offline testing, choose a sample original language.

With Japanese as the original language, test `1080p.WEB.JPN.ENG`, `1080p.WEB.JPN` and `1080p.WEB.MULTI`. Only the first passes the two-language rule. Cask reads explicit labels and common abbreviations. A bare `MULTI` or an unlabelled release is **Unknown** and cannot establish another language. **Invert** reverses the result, so an inverted English check can pass an unknown release. Use **Reject** with **Unknown** to exclude those releases. Check the detected labels before saving. Use required audio languages to check the actual stream tags before import. During an existing file upgrade review, Cask uses recognized audio tags from the file in preference to typed language labels. Subtitles, commentary and invalid tracks do not count. With no recognized audio tags, review the filename labels manually.

Choose **Release group** to match a case-insensitive Go pattern against the group alone. For example, `^Example$` matches `1080p.WEB-DL-Example` and skips `1080p.WEB-DL.Example-Other`. Cask recognizes a trailing dash or bracket tag after the resolution, and a leading bracket tag on absolute-numbered episodes. Keep group punctuation when testing labels or reviewing an existing file. To test an absolute episode, enter `[Example] 1080p.WEB-DL`. Check the detected group before saving.

A missing or unrecognized group fails a positive pattern and passes an inverted one. Use a positive **Require** rule to restrict downloads to known groups. A group tag is a label supplied by the uploader and does not establish who made a release.

Choose **Release size** for a range in GiB. For example, set **Over** to `0.5` and **Up to and including** to `2`. Exactly 0.5 GiB fails and exactly 2 GiB passes. Enter the whole download size under **Test release labels**. Searches use the size reported by the indexer for the complete release, even for season packs. When you review an existing movie or episode for a score upgrade, Cask measures the local file. A high score cannot override the profile's hard size limits.

**Release scoring** is optional in movie and episode profiles. Within each resolution, add or subtract up to 10,000 points per matching label or custom format. Use the minimum score to exclude results. For example, giving WEB 30 points and Atmos 10 with a minimum of 30 accepts a WEB release and prefers one with Atmos. A rule with no weights keeps the previous order. Matching uses labels after the title and year or episode. Labels describe the release name and cannot guarantee the actual tracks. Preview a title to compare the leading four eligible releases. Manual movie picks remain independent of automation profiles.

Profiles include the resolution order, optional codec, seeder and size limits, and TMDB ID requirement. Codec matching uses release names. A strict codec skips missing or conflicting labels. **Any** accepts unlabeled releases. Cask does not inspect the video stream before download.

Administrators can save up to 16 profiles. Selecting one copies its values into the form. Check the source, client and library copy setting separately. Updating or deleting a profile leaves existing approvals, monitors and followed seasons unchanged.
