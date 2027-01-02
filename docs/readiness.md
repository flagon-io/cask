# Can I retire my media stack?

**Keep the existing stack running during a parallel trial.** Cask can serve its own indexed movies and episodes to a browser with a local account. A working Plex server is optional for this path. A title found only in a connected server's inventory still needs that server or a local file.

The [workflow audit](replacement.md#capability-audit) lists 24 reference workflows with a named CI example and a separate household trial status. Each row below describes a separate reason a household might still depend on its current tools. A passing container test covers the fixture and configuration used in that test. It cannot establish provider uptime, throughput or data safety on an unfamiliar mount.

Run `node tools/readiness.mjs` from the repository root to check the documented totals and local evidence links. Run `node tools/readiness.mjs --report` to print a Markdown worksheet for the checked-out commit. Save it in a new file under `.private/` for a trial. Every independent result starts unverified. Fill in the result, supporting observation and remaining gap for each task. A link check does not execute the tests. The Go CI job checks that each named example has a passing result in the Linux race suite. Skipped tests do not count. One example covers only part of each workflow.

## Prove the viewing experience first

| Viewer task | Evidence in the repository | What to check before switching |
| --- | --- | --- |
| Open an existing movie or the right cut | [Folder discovery](../tools/browser/media-folders.mjs), [library compatibility](../tools/browser/compatibility.mjs) | Compare a sample of ambiguous titles, alternate editions and split films against the originals. Require correct identities and playable media after restart. |
| Choose between Cask and Plex | [Shared player test](../tools/browser/plex-playback.mjs), [Plex notifications](../services/notifications/plex_health_test.go) | Check the exact episode on a partial season, a missing remote copy, different mount roots, two users and fallback during a Plex outage. Expect one named outage and one recovery at the subscribed test destination. Keep watch histories separate. |
| Request a movie or season and start early | [Requested movies](../tools/browser/engine.mjs), [requested and temporary episodes](../tools/browser/engine-instant.mjs) | Test an authorized, well-seeded single-video release. Record time to approval, search, first peer, verified start and first moving frame separately. Check that one requested episode starts from its own transfer. |
| Watch without a permanent download | [Temporary cache and permissions](../tools/browser/engine-instant.mjs) | Confirm no permanent request or retained torrent, revoked access blocks new reads and stale cache space is reclaimed. An idle or unavailable swarm can stall indefinitely. External clients and season packs still need import. |
| Lose the only peer during a seek | [Episode disconnect and reconnect](../tools/browser/engine-instant.mjs), [delayed local segment](../tools/browser/compatibility.mjs) | Seek past the verified opening and pause. A missing frame must not advance saved progress. Restore the peer and confirm the same session recovers without a second submission. Try an outage longer than the read timeout separately and check manual retry. |
| Seek or change language on an incoming MKV | [Partial HEVC and E-AC-3 playback](../tools/browser/engine-mkv.mjs) | Try a real long file with cues, multiple tracks and slow seeks. Measure missing-piece wait separately from conversion time. Check that no unverified range is served. |
| Play on every device in the house | [Browser controls](playback.md), [host benchmark](playback.md#measure-conversion-on-your-docker-host) | Try the actual phone, TV browser, tablet and desktop with captions, audio description and a second simultaneous viewer. Browser support, stereo conversion, CPU capacity, bitmap subtitles, HDR and native TV apps remain decision points. |
| Resume after import and protect private history | [Transfer handoff](../tools/browser/engine.mjs), [local history](playback.md#resume-and-permissions) | Check independent accounts, a second device, pause, finish, private mode, episode advance and recovery after an interrupted connection. External player history does not automatically become local progress. |
| Require VPN protection | [Routing checks](../tools/browser/vpn.mjs), [offline firewall startup](../tests/vpn-startup.sh) | On an isolated test installation verify the chosen provider, exit address, DNS and peer paths. Interrupt the tunnel, verify protected work stops, then verify recovery. Test external download clients and tracker proxies independently. |

For a meaningful speed comparison, time the same title on the same device and network. Record cold and warm starts, first picture with sound, seek latency, stalls and server load. Repeat with a second viewer. Compare with your current player. The lower bitrate controls limit converted video output. They cannot accelerate a missing source piece.

## Audit the automation behind playback

| Workflow | Remaining dependency or risk | Acceptance check |
| --- | --- | --- |
| Radarr movies | Live release dates, duplicate titles and editions | Compare regional eligibility, edition mapping and a missing-file recovery using [movie automation](automation.md). |
| Radarr quality and upgrades | Imported scoring rules and target filesystem semantics | Compare real release rankings, language requirements and cutoffs. Recover a previous copy after a rejected [upgrade](upgrades.md). |
| Sonarr television | Rescheduled episodes, specials, combined files and packs | Compare aired gaps with the existing manager, then verify the correct season, episode and subtitles after a restart. |
| Seerr discovery | Regional metadata and provider list bounds | Check a sample of watchlists and upcoming titles, including unavailable results and duplicates. |
| Seerr household | Real identity providers and effective per-user policies | Use separate owner and member accounts. Test manual streams with automatic downloads, the reverse combination and revocation. |
| Prowlarr | Unsupported site parsers, mirror identity and provider limits | Compare searches, RSS, rejection reasons and release retrieval on each [source](sources.md). |
| Huntarr | Sustained backlog latency and fairness | Run a mixed backlog. Confirm open players, newly aired episodes and older titles all make progress without bypassing retry times. |
| autobrr | Live bot formats, disconnects and bounded replay | Replay duplicate announcements against a test feed. Check a scheduled search can recover a missed announcement. |
| Transfer orchestration | External downloader settings and interrupted replies | Confirm each [client](clients.md) independently, including labels, mappings and restart recovery without duplicate submission. |
| Unpackerr | Archive size, solid sets, damaged payloads and scratch space | On disposable storage try a broken set and an oversized set. Require a visible failure and unchanged originals. |
| Cleanuparr | Incomplete observations and renamed jobs | Verify unrelated jobs survive stalled-transfer handling, manual renames and restart. |
| cross-seed | Limited to the documented private v1 Deluge workflow | Confirm tracker policy, complete file identity, linking and continued seeding. Keep other clients on their current workflow. |
| Library management | Watcher behavior and hardlinks across mounts | Compare disk paths, rescan after missed changes and confirm original files and links with [read-only mounts](companion.md). |
| Bazarr | Live subtitle results, edition mismatch and timing drift | Check forced, accessible and full captions near both ends of an episode. Review alternate cuts before applying offsets. |
| Tdarr | Hardware scheduling, worker capacity and storage pressure | Measure conversion on the target host. Interrupt it and verify the previous file remains usable. |
| Lidarr | Recording identity and uneven tags | Compare credited artists, album versions and track counts. Keep tag repair and audio fingerprinting separate. |
| Readarr | Work identity, provider exports and format support | Check author aliases and editions. Keep existing readers for unsupported and protected formats. |
| LazyLibrarian | Export freshness and irregular publications | Reconcile a current catalog export and calendar before relying on missing-issue results. |
| Mylar3 and Kapowarr | Numbering and long or cross-series reading orders | Verify decimal issues, volume boundaries and ordering beyond the preview. |
| Whisparr | Local catalog isolation only | Verify storage aliases and backups cannot expose private content. Acquisition and playback remain outside this workflow. |
| Recyclarr | Cask JSON policy support | Compare imported settings with the source policy. Review unsupported YAML and any upstream sync separately. |
| Kometa, Tautulli and Maintainerr | Collection differences, aggregate viewing data and deletion scope | Compare collection membership and totals. [Preview retention](retention.md) with pinned, exempt, hardlinked and unwatched examples. Automatic removal is permanent after review. |
| Organizr and Homarr | A stopped host cannot report its own outage | Use an independent monitor to test host and service failure. |
| Notifiarr | Provider delivery and duplicate acknowledgements | Test actual devices, destination permissions, outage recovery and duplicate handling. |

## Before handing Cask ownership

1. Start with the [companion setup](companion.md). Leave existing managers read-only and disconnect playback integrations for the independent player test. Record which functions are essential to your household.
2. Use a separate writable test library for transfers and recovery. Confirm the [storage budget](retention.md) against the filesystem Cask actually sees. On Unraid check the cache, share and mover separately. Keep cleanup disabled while comparing.
3. Take a [consistent backup](storage.md#take-a-consistent-backup) and [restore into a disposable installation](companion.md#rehearse-recovery). Verify sign-in, requests, resume data, jobs and policies after restart. Protect the managed gateway volume and torrent state separately.
4. Exercise representative daily activity, one new release cycle and a failure on each essential path. Keep the existing tool for any path that fails, lacks coverage or has unknown recovery behavior. Record the exact build, configuration and observations without tokens or media paths.
5. Transfer one workflow at a time only after reviewing ownership and conflicts. Keep one writer per destination. Stop Cask writes before restoring a previous manager. Never run two cleanup policies on the same files.
