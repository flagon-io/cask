# Configure indexers and search

[Quick start](../README.md#quick-start) · [Download clients](clients.md) · [Release feeds](feeds.md)

- [Acquisition sources and transfer observation](#acquisition-sources-and-transfer-observation)
- [Source routing and categories](#source-routing-and-categories)
- [Authenticated indexer downloads](#authenticated-indexer-downloads)
- [Connect a torrent RSS feed directly](#connect-a-torrent-rss-feed-directly)
- [Use Torznab torrent files](#use-torznab-torrent-files)
- [Private Torznab sources](#private-torznab-sources)

## Acquisition sources and transfer observation

**Settings → Sources & clients** shows the last successful check, last failure and consecutive failures for each indexer. Searches, recent feeds, release file reads and connection tests are tracked separately. A successful test confirms capabilities only. Check **Activity → Release search** to verify real searches. Results reflect actual requests, with no extra polling.

**Reserve for manual searches** protects part of an indexer's hourly budget for manual searches, rule previews and final checks on manually selected releases. With a limit of 100 and a reserve of 10, feeds and automation can spend up to 90 queries combined. Manual queries can use all remaining capacity. Reserving the full budget stops automation for that source. The default reserve is zero. Provider cooldowns apply to both groups.

**Hourly feed limit** caps scheduled feed pages across movies and TV on one indexer. With 100 hourly queries, 10 reserved for manual use and a feed limit of 20, feed scans can spend at most 20 queries. That leaves up to 70 for automatic title and pack searches even if the feed stays busy. Manual searches can still draw from the shared budget. Blank or zero keeps the previous shared behavior. A feed check reads at most the smaller of its page limit and hourly allowance. If a scan runs out of budget partway through, Cask keeps the previous checkpoint and retries after the UTC hour changes.

The source card breaks down queries by movie and episode searches, packs, feed pages and manual searches. Charges from before the update remain in the total until the hour changes. The [mixed traffic test](../services/acquisition/mixed_budget_test.go) runs 80 rounds per simulated hour with a local Torznab server, a restart and a settings edit. Each hour, all 80 pack and 80 title searches reached the server alongside 60 feed pages and 20 manual searches. The other 100 feed attempts stayed local.

**Indexer tags** group search sources without changing the indexers used by scheduled rules. In **Settings → Sources & clients**, edit each source and enter tags separated by commas, such as `cinema, uhd`. Use up to eight distinct tags per source, each up to 32 letters, digits, underscores or hyphens. Start with a letter or digit. The editor stores lowercase tags. Leave the field empty to clear them.

In **Activity → Release search**, choose **Tag · cinema** under **Indexer**. Only enabled sources with that exact tag receive the search. The selection stays in effect when changing pages. A missing group reports an error. Tags stay in Cask. Editing just the tags preserves pinned rules and RSS history.

**Indexer priority** ranks manual results from 1 (first) to 50 (last), default 25. Equal priorities retain the usual newest-first search and seeder-first torrent ordering. Duplicate swarms prefer a magnet, then source priority, then a stable listing ID. Scheduled searches keep their own ordered source bindings. Editing connection settings other than tags changes the binding, so review pinned rules before resuming automation. After testing an indexer, **Fill advertised categories** fills blank movie and TV filters only when standard categories 2000 and 5000 are present. Existing custom IDs stay in place.

**Give an indexer a head start.** In a movie approval rule, a movie or series monitor, or the Wanted connections review, select a primary source and a matching download client. Choose **Add another indexer** to include more sources. To mix torrents and Usenet, explicitly select an enabled client for each protocol. Cask submits only the winning release to its matching client. Set each minimum age in minutes, up to seven days. For example, if your primary accepts new releases immediately and a second source has a 30-minute minimum, Cask can use a listing from the second source once it is 30 minutes old. Time starts at publication, even if Cask only just found it. The longer of the indexer and protocol delays applies. Listings with missing or future dates cannot satisfy a positive delay.

**Wait from first match** gives other indexers a chance even when a fallback listing is already old. Set this on each additional indexer from 0 to 10,080 minutes. For example, set 10 minutes for a second source and 30 for a third. The first automatic search that finds a fallback passing the rule and minimum age starts one clock for that job. The second source can win after 10 minutes and the third after 30, both measured from the same start. A source with zero wait can win immediately. Cask keeps the clock through restarts and checks current listings before submission. Previewing a rule leaves the clock untouched.

Cask searches the selected sources together. The selected quality order and score come first. Ties favor the primary, then the additional sources in order, then more seeders and smaller size. Mirrored torrents share an info hash. Usenet results with the same normalized release title count once. An eligible result from a responding source can win during an outage. A missing or edited connection requires a fresh review. Cask rechecks the chosen listing before submission and never silently submits a different one. Changing the primary in the editor clears the additional choices. Batch connection reviews replace the whole source list for the selected targets. Quality profiles leave the source list unchanged.

**Search page limit** controls how far Cask looks for movies, episodes and packs on each source. Leave it blank for ten pages or choose 1–100. Each page requests up to 50 listings. A higher limit can reveal a better release, but preview, scheduled search and the final check before download each spend queries. The source timeout still applies. A separate title-only fallback for multi-season packs can spend another full set of pages. **Feed page limit** controls recent releases independently. Editing a source changes its revision, so review saved rules that use it.

**Hourly query limit** starts at 60 per source in the web setup, with 10 reserved for manual use. That leaves at most 50 automatic pages per UTC hour (1,200 per UTC day). Reduce the limit to suit your provider and leave room for other apps using the same account. Existing sources keep their settings. API clients that omit the limit still get unlimited queries. Each search page, RSS page and pre-submission search costs one query, including failed attempts. The counter persists through edits and restarts and resets at the next UTC hour. Zero or blank disables accounting. If a scheduled search or its final release check hits a query limit, Cask waits for the next UTC hour or the indexer’s retry deadline plus up to a minute of jitter. When a single-source scheduled search confirms a limit, other due single-source repeat searches on that same revision wait together. Rules with additional indexers retain their own schedule. This frees turns for other indexers. First searches still verify release dates and library status. Future deadlines and paused jobs stay unchanged. Pack searches stay grouped. Automatic submissions recheck the exact selection and library before retrying. Unconfirmed client submissions still require review. If Cask cannot verify a release, it does not submit it. Probes and downloading the selected torrent or NZB are outside this limit.

When an indexer responds directly with HTTP 429, Cask pauses that source across searches, recent feeds, tests and file reads. Other sources continue normally. Cask accepts a `Retry-After` duration in seconds or an HTTP date, bounded to one second through 24 hours. A missing or invalid value defaults to one minute. The pause survives restarts. Requests resume on the next scheduled or manual check after the deadline.

Health history resets when the connection changes. Cask stores timestamps, counts and failure categories beside the acquisition configuration in `state.json.health` by default. Repeated successes are saved at most once a minute after the first check. Failures and recoveries are saved immediately. Missing history does not block downloads.

## Source routing and categories

Direct access is the default. For an authorized Torznab or Newznab feed that needs a browser, select **Settings → Sources & clients → Edit → Connection method → FlareSolverr**. Enter the address of your existing [FlareSolverr](https://github.com/FlareSolverr/FlareSolverr) service, including any reverse proxy prefix. Both `http://flaresolverr:8191` and `http://flaresolverr:8191/v1` work on a shared Docker network with that service name. On Unraid use the address reachable from Cask. The source endpoint must also be reachable from FlareSolverr. Cask does not start a browser service by default.

**The browser service receives the full source URL, search terms and any indexer API key.** Its logs may contain those values. Only use a trusted private instance, protect its logs and restrict its network access. Re-enter or clear the key when changing the route. Cask requests only the selected feed, discards cookies, and rejects results from a different URL. It cannot prevent the external browser from following redirects. Configure the final feed URL directly.

1. Save the source and choose **Test connection** to read its categories. Verify the credentials with **Activity → Release search**.
2. For Torznab or Newznab, expand **Movie and TV categories**. On a new source, enter the endpoint, credentials and optional FlareSolverr URL, then choose **Detect categories**. This reads capabilities without saving a connection. It fills blank fields only when one top-level category has a recognized movie or TV name. Detection recognizes exact names in multiple languages, including Películas, Séries TV, Filme, Serien, 电影 and 電視劇. Narrow labels such as Filme UHD, conflicting translations and IDs shared with a child category stay blank. Enter an ID manually for other names. Changing the endpoint, credentials or connection method clears unsaved suggestions and keeps manually entered IDs. On a saved source, use **Test connection**, then **Edit → Fill advertised categories**. Review the IDs before saving. Use **Add Movie ID** or **Add TV ID** to include up to eight distinct categories per media type. Cask sends one comma-separated filter for each search or feed page. To search specific subcategories, enter one of those IDs first and omit any broader parent. Pick the source’s own IDs or leave them blank for unrestricted searches. The settings apply to movie previews, monitored titles and the final release check. Activity searches retain their own category filter.
3. For an indexer that expects `1x02` or `01x02`, set **Episode query format** on that source. Cask sends one query per single episode, including previews and the final release check. This changes only the search text. Matching still verifies the exact series and episode. Combined files, packs and season or episode numbers over 99 use the standard format.
4. For a source that supports `tvsearch`, choose **Structured TV search** instead. Check **Test connection → Capabilities and categories** for TV support. Cask sends the series title, season and episode separately, including season zero for specials. It omits the episode for season packs and queries the first episode of a combined file before checking the full range. There is no automatic retry with a different format. Movie searches, feed reads and free-text searches in Activity stay unchanged.
5. Set routing, categories and query format before creating monitors. Editing a source revises its connection identity. Review rules and monitors pinned to the old revision.

The browser route accepts XML feeds only. A login page, invalid response, timeout or unreachable service reports an unavailable source. Cask never silently retries that source directly. Each acquisition process permits two simultaneous browser reads with up to 30 seconds of browser time each. Download clients and metadata requests remain independent.

## Authenticated indexer downloads

For both Newznab and Torznab, Cask adds the saved indexer API key when a release points to the configured API endpoint with exactly `t=get` and one nonempty `id`. For example, a feed at `https://indexer.example/api` can return `/api?t=get&id=123`. Existing signed links keep their own query parameters. Other paths never receive the saved key from Cask. The download client receives file content only.

## Use a provider definition

In **Add search source**, open **Use a provider definition** and paste a trusted Cask v1 definition. Choose **Apply to draft**. Verify the endpoint, enter the provider key if required, then test categories or save. Applying a definition replaces the unsaved draft, clears credentials and makes no network request. Existing connections cannot be overwritten by a definition.

```json
{
  "version": 1,
  "kind": "torznab",
  "name": "Example indexer",
  "url": "https://example.org/api",
  "movies": [2000, 2040],
  "series": [5000],
  "episode_query": "tvsearch",
  "tags": ["cinema", "tv"]
}
```

The required fields are `version`, `kind`, `name` and `url`. Use `torznab`, `newznab` or `torrent_rss`. The endpoint must use HTTPS without embedded credentials, a query or a fragment. Do not share private paths. A definition can supply up to eight unique lowercase tags. Torznab and Newznab also accept up to eight positive category IDs per media type and an optional episode query of `tvsearch`, `1x02` or `01x02`. Other fields, including tokens, cookies and proxy settings, are rejected. Definitions are limited to 4,096 characters.

## Connect a torrent RSS feed directly

In **Settings → Sources & clients**, add a search source, select **Torrent RSS** and enter the feed URL. Choose no authentication for a public feed or enter a separate API key for feeds that accept `apikey`. Keep secrets out of the endpoint URL. Test the connection, then preview a movie or season before enabling downloads in Deluge.

For a provider that authenticates with cookies, choose **Session cookie** and enter the provider's cookie pairs in **Cookie value**. Separate multiple pairs with a semicolon. Use a dedicated provider credential and an HTTPS feed URL. Cask sends the cookie to that feed and same-origin torrent downloads. Redirects are refused. The private tracker origin still controls which announce URLs reach Deluge.

The saved cookie is write-only in the API and stored in the acquisition state under `/config`. Protect that volume and its backups. Leave the field blank to retain a saved cookie. If the provider expires it, replace it in the editor and review rules bound to the previous connection revision. Choosing **None** removes it.

Cask fetches up to 5,000 entries in one feed and matches titles locally. It sends no search terms to the provider. By default, manual searches and monitors can only find releases still in the feed. The default automation rule requires a TMDB ID. If your feed omits IDs, review the matching risk before clearing **Require an exact TMDB ID** on the relevant rule. Conflicting IDs remain ineligible.

**Search earlier listings.** In the Torrent RSS connection, set **Search history (days)** to 1 through 30 to include previously seen releases in manual searches, previews and automatic downloads. This starts with the next successful search or scheduled feed check. Cask saves normalized entries from the whole feed, including titles you have not requested yet. It cannot find releases that disappeared before it saw them.

Each search still needs a successful live refresh. Entries from the current feed supersede saved copies. Results marked **RSS history** show when Cask last saw the listing, to the minute. Their seeder counts can be out of date and download links may have expired. Normal matching, query budgets, library checks and torrent verification still apply. Only current listings trigger feed announcements.

History holds up to 10,000 listings or 12 MiB per source. Protect the private `.rss-<connection-id>` files beside your acquisition configuration and any backups. They include release names and potentially signed enclosure URLs. Expired listings are pruned on the next successful read. Changing or removing a connection clears its history. To turn history off, clear the field and save.

Eligible entries need a title, payload size (`size` or `torrent:contentLength`), positive seeder count (`torrent:seeds` or a seeders attribute) and a v1 magnet or same-origin v1 torrent download. A torrent file's enclosure length alone cannot establish the payload size. Private sources require a dedicated tracker origin and verified private torrent files. Magnet-only entries cannot carry private tracker credentials.

Public feeds can omit `torrent:infoHash` for same-origin `.torrent` enclosures. Feed polling and connection tests read only the RSS document. Movie and series searches, including previews, can fetch metainfo for up to eight matching enclosures per source per search, charging each read against the hourly query budget. The torrent name must match the listing title (ignoring case and a recognized single-file video extension), and its payload size must match. Cask pins the resulting v1 hash to the selection and checks it again before sending the file to Deluge.

Private feeds require a listed v1 hash or a matching magnet by default. For a dedicated Torrent RSS connection, set **Private tracker origin** and enable **Inspect private torrents without a listed hash** to use the same checks on private enclosures. Cask also verifies the private flag and the primary HTTPS tracker on every file read. A tracker may count each preview, search or submission as a download. Leave inspection off if the tracker limits these reads.

## Use Torznab torrent files

By default a result without a magnet needs an `infohash` attribute, the total payload size and a same-origin enclosure or link. Cask normally fetches the selected file at submission and never follows redirects. It checks the original v1 info hash, size, piece count and file paths before uploading to Deluge, qBittorrent or Transmission. For public sources the client receives only the validated info dictionary. Trackers, web seeds and source URLs stay out of the upload.

If a Torznab provider omits hashes, enable **Inspect Torznab torrents without a listed hash** on that source. Use this only if you accept that the tracker may count each read as a download. Searches and previews may inspect up to eight matching files per source, charging one query each. Feed polling and connection tests never inspect them. Cask accepts a same-origin torrent enclosure identified by its MIME type or `.torrent` extension, or a standard `t=get&id=…` link to the configured endpoint. A details page is insufficient. The file must match the listed title and payload size. A changed hash invalidates the selection before submission.

Use standard v1 files up to 8 MiB. Cask rejects v2, hybrid files and unsupported info extensions. A failed check leaves the client queue unchanged.

## Private Torznab sources

Use a separate Torznab or Torrent RSS connection for each private tracker. Under **Settings → Sources & clients**, edit the source and set **Private tracker origin** to the HTTPS scheme and host of its announce URL, including the port if specified. For example, enter `https://tracker.example`. Leave out paths, queries and passkeys. Leave the field blank for a public source.

Private mode requires a same-origin torrent download from the indexer and a total size. The source must provide the v1 hash or a matching magnet unless you explicitly enable inspection for the source. Cask uses the file even when both are available. It requires the private flag and a primary announce URL matching the configured tracker. A magnet alone cannot supply that URL.

Cask sends the selected client the verified info dictionary and up to 16 distinct HTTPS announce URLs on the configured origin, including the primary. These URLs may contain passkeys. Use a trusted client and connection. Deluge handles announces and peer discovery. Cask preserves tracker tiers on the same origin and drops other origins, web seeds and comments. If the list omits the primary URL, Cask adds it as the first tier. Review existing automation rules after changing the source. The Deluge checks use generated media and a local HTTPS tracker. Live trackers remain unverified.
