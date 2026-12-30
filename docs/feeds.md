# Release feeds and announcements

[Quick start](../README.md#quick-start) · [Sources](sources.md) · [Wanted](wanted.md)

## Recent releases

Cask automatically checks the Torznab, Newznab and direct torrent RSS feeds used by active movie and series searches, including approved movies and upgrade monitors. After a fallback import, an active upgrade monitor can respond to the next matching feed entry before its scheduled 30-minute search. Cask still runs the normal title search and quality checks before submitting a download. After the first title search, the reader checks each source and media type independently. It waits about 15 minutes normally, 5 minutes after a full page of new items or a gap, and 30 minutes after three quiet checks. A new release resets the quiet count. Title searches rotate among due indexers and transfer checks rotate among due download clients. Restarting resets the rotation position but keeps scheduled times. It uses your configured categories and connection method. Pause the monitors or stop the searches to stop checking an unused feed.

**Wanted → Release feeds** shows the last check, next check, new releases, triggered searches and connection problems. A matching title advances a normal search. Quality rules, skipped releases, exact identity checks and the final library check still apply. A feed entry alone cannot submit a download.

**Control release announcements.** Once the first check runs, open **Wanted > Release feeds > Edit subscription**. Each source has separate movie and series settings. Pause polling, require a matching TMDB ID, or enter up to 12 comma-separated phrases in each list. For example, require `2160p, WEB-DL` to accept either phrase and exclude `CAM, telesync` to suppress those announcements. Matching ignores case and punctuation and uses whole words. An exclusion wins. A filtered announcement stays in the feed history so changing a filter does not immediately replay it.

Set a search delay of 0 to 1440 minutes from detection. Cask uses the earlier of that time and the existing scheduled check. Pausing polling leaves queued and scheduled searches alone. These filters control which announcements can advance a search or send an alert. Use the monitor's release filters to prevent unwanted downloads. Settings follow the current source revision and media kind. Review subscriptions after editing or replacing a source.

The first check reads the latest 50 items. Later checks look back up to 200 entries by default. In **Settings → Sources & clients**, set **Feed page limit** to 1–20 pages of 50 releases per source. Each page counts toward the hourly query budget. Reads stop at the previous checkpoint, the end of the feed or the configured limit. The entire check has a 45-second deadline. If the indexer repeats a page or the limit leaves a gap, Wanted shows a warning. Review page usage under **Wanted → Release feeds** before raising the limit. Editing a source changes its revision and requires reviewing pinned rules. Cask saves opaque release IDs with any newly scheduled checks. Incomplete reads keep the previous checkpoint. During outages, feed retries back off to an hour and ordinary title searches continue. Busy or unsupported feeds may miss announcements, so keep the title searches enabled.

**Mirrored releases.** Two indexers can report the same release under different IDs. Each feed still counts its own listings. For a multi-indexer search, Cask remembers up to 32 matching releases for 35 minutes across restarts. It compares torrent info hashes or normalized Usenet names and keeps different source delays separate. A mirror alone won’t trigger another immediate search after a complete check. A new release can still bring the next search forward. Scheduled checks and failure backoff stay in effect.

Enable **Resume missed feed pages across up to five checks** to continue from the next page after a busy period. With a two-page limit, each check reads at most 100 entries and five checks cover at most 500. **Wanted → Release feeds** shows the next page. Completed batches survive restarts. Failed batches retry from the same page and consume the normal query budget. New arrivals at the top may wait until backfill finishes. Offset-based feeds can shift between reads, so Cask skips repeated IDs and keeps normal title searches running. The first check still reads only the newest page.

## Route release announcements

In **Wanted > Release feeds > Edit subscription**, add up to eight rules for indexer feeds, IRC or both. Common filters apply first. Each rule matches any of its comma-separated phrases. Leave the phrase field empty to match everything from the chosen input. The first match wins. With rules enabled, unmatched announcements are ignored. Removing every rule restores the default search behavior.

For example, choose **IRC** and **Notify only** for `1080p`, then **All inputs** and **Search and notify** for `2160p`. Choose **Ignore** to make an exception before a broader rule. Search actions bring forward an existing monitored search. They never submit a link from chat. The search still uses the monitor's sources, release rules and client.

Enable **Release announcement match** on an administrator notification destination to receive alerts. Alerts use the monitored title and arrive independently of the search delay. Multiple matches for one job in a batch generate one alert. Cask remembers up to 32 normalized release names per job for 35 minutes to suppress duplicate alerts across feeds and IRC.

## Listen for release announcements on IRC

IRC is optional. Place `irc.json` beside the discovery state file (default `/config/discovery/irc.json`). Limit read access to the discovery service, especially if the file contains credentials. This example accepts messages like `NEW Example.Movie.2160p TMDB=123` from a specific bot.

```json
[
  {
    "address": "irc.example.org:6697",
    "nick": "CaskListener",
    "channels": [
      {
        "id": "movies",
        "name": "#releases",
        "bot": "Announce",
        "host": "bot.example.org",
        "pattern": "^NEW (?P<title>.+) TMDB=(?P<tmdb>[0-9]+)$"
      }
    ]
  }
]
```

Use the network's TLS endpoint and a trusted certificate. Each network can specify a server `password` and a pair of `sasl_user` and `sasl_password` fields for SASL PLAIN (290 bytes combined). A channel can include a join `key`. The bot nickname is required. Set `host` to match its exact IRC host in addition to its nickname. Adapt the Go regular expression to the bot's format. Capture the release in `title` and optionally its numeric ID in `tmdb`. A subscription requiring TMDB ignores messages without an ID.

Restart discovery (or the single container), then choose the channel ID under **IRC announcements** in the subscription. Only aliases and connection states appear in the picker. Use unique lowercase IDs of up to 48 characters, with letters, digits, underscores or hyphens, starting with a letter or digit. The file supports eight networks and twelve channels per network, up to 64 KiB total. An invalid file disables IRC.

Pausing a subscription stops both inputs for that subscription. Cask remembers the last 1,000 distinct IRC announcements per source revision and media kind as hashes across restarts. It retries lost connections but cannot recover channel history during an outage. Leave scheduled searches enabled.
