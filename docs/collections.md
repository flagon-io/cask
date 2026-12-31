# Music, books, audiobooks, magazines and comics

[Quick start](../README.md#quick-start) / [Video library](library.md)

With local storage configured, an administrator can open **Library**, select **Music**, **Books**, **Audiobooks**, **Magazines** or **Comics**, then choose **Scan folder**. Each tab reads one directory under the existing media root. You can start with any collection, even without movies or TV shows. Folder names are case insensitive. Scans leave media unchanged and never submit downloads. Only administrators can browse this inventory.

| Directory | Example relative path | What Cask counts |
| --- | --- | --- |
| music | `Artist/Sunrise [tracks-12+8]/CD 2/01 - Dawn.flac` | Numbered tracks on each disc. A gap of 2.4 means track four on disc two. |
| books | `Author/Sunrise {isbn-9780306406157}.epub` | A nonempty EPUB, PDF, MOBI, AZW3 or FB2 file. Formats with the same file stem in the same folder share one entry. |
| audiobooks | `Author/Sunrise {isbn-9780306406157} [chapters-12]/01.m4b` | Numbered audio files, independent of the ebook. Timed chapters in a single file are checked separately. |
| magazines | `Orbit {issn-0317-8471}/Orbit #12.pdf` | One entry per ISSN and positive issue number. Use PDF, EPUB, CBZ or CBR. |
| comics | `Series/Sunrise {comicvine-1200} [issues-6]/Sunrise #1.cbz` | Numbered CBZ, CBR, CB7 or PDF files. Put each volume in its own directory. |

Each tab has its own inventory. An album, novel, audiobook and film can share a title without being merged. Automatic downloads and upgrades for these collections are still in development.

## Music

Use one folder per album. Give each disc its own subfolder for a multi-disc release. For example, an album with 12 tracks on the first disc and eight on the second can use `[tracks-12+8]`. Optional `{mbid-UUID}` labels identify a MusicBrainz release and go before the track count.

Cask also reads embedded album and artist names, codecs, MusicBrainz release and release group IDs, track positions and disc totals. A file tagged as track 3 of 12 can fill position 3 even if its filename has no number. A conflict between the track tag and filename needs review. If disc totals are missing, add them to the folder name to make missing tracks visible. Search by album, artist, local ID or codec. Cask does not contact MusicBrainz.

### Follow an artist or album

Open **Artists and releases**. Enter an artist from the album tags or the name of the parent folder. To follow the same album artist across different names, copy the **Album artist** UUID from the music entry into **MusicBrainz album artist UUID**. With an ID, the name is only a label. Only matching `MUSICBRAINZ_ALBUMARTISTID` tags count. A guest track credit, an untagged album or a name match alone cannot satisfy that watch. Search by UUID to find the tagged albums. On collaborations, each album artist can satisfy a separate watch. Separate up to 16 UUIDs with semicolons, commas or slashes. Different credit order across tracks is fine. Conflicting sets or malformed IDs need review. To track a single edition, check **Specific album** and enter its title, release date and MusicBrainz release UUID. To accept any edition, use the release group UUID instead and check **Use a release group ID**. One complete edition satisfies that watch. Cask keeps the tracks from separate editions apart.

**Require lossless audio** flags complete albums containing MP3, AAC, MP2, Vorbis or Opus. Cask accepts FLAC, ALAC and supported PCM codecs. Unknown codecs and unfinished probes need review. A codec label cannot establish the quality of the original recording. The watch reports gaps or a missing lossless copy and leaves every file in place.

For an album with a release ID, open **Check MusicBrainz tags** and choose a local [MusicBrainz release JSON](https://musicbrainz.org/doc/MusicBrainz_API/Search/ReleaseJsonOutput) file. Cask looks for a single matching release and compares the album title, artist IDs, release group and track count. Missing fields require review. This check cannot verify the actual recording.

## Books and audiobooks

EPUB and plain FB2 books can supply a title, authors, language, publisher and a labelled ISBN. Cask reads the EPUB package or the FB2 description locally and leaves the file in place. The FB2 description must end within the first 512 KiB. Unsupported encodings and incomplete headers show a metadata warning. A valid embedded ISBN can satisfy an edition watch. A conflicting ISBN needs review. Author watches accept the folder name or an exact embedded creator credit, ignoring case. A matching folder and credit count once.

For an audiobook split into files, use one numbered file per part. Cask lists the first 32 files in disc and chapter order when numbering is unambiguous. For a single file with chapter markers, Cask checks for positive, ordered, non-overlapping time ranges within the recording duration. Expand the chapter count to see the first 12 titles. The optional `[chapters-12]` label checks the count against the expected 12. Without that label, valid timings alone cannot reveal an omitted chapter. Language, publisher and narrator appear when tagged. An ebook and its spoken edition have independent availability.

Under **Audiobooks**, open **Authors and audio editions** to watch an author folder or a specific ISBN and publication date. An incomplete edition shows missing chapter file positions. Adding the ebook with that ISBN does not fill the audiobook watch.

### Discover editions by author

Follow an author on the appropriate shelf, then use **Find editions by author** to choose a local [OPDS 2](https://specs.opds.io/opds-2.0.html) JSON catalog with up to 2,000 publications. Cask shows up to 100 proposals at a time. Each needs a title, a matching author, a publication date with day precision and a unique ISBN. Check language, publisher, narrator and format before selecting **Watch edition**. A new ISBN for a watched title can be acquired separately while keeping the original. Repeat on the audio shelf if needed.

Both JSON checks run in the browser with a 2 MiB file limit. Cask never visits links in the document. Only selected watch details are saved. Load a fresh export to check for additional releases.

## Comics

Keep each volume in its own folder. Put the optional Comic Vine ID before the issue count. Whole issues start at one by default. Use `[issues-0-5]` to include issue zero or `[issues-101-106]` for a later six-issue run. Each range can cover up to 10,000 issues. Label a collected edition `Sunrise #1-3.cbz` or `Sunrise #1-#3.pdf` to cover three issues with one file. Adding a separate `Sunrise #2.cbz` flags the overlap for review. A decimal issue like `#1.5` is an extra file. It cannot fill issue 1 or 2, and `#1.50` counts as the same extra. Without totals or with unnumbered files, coverage is unknown. Duplicate numbers, invalid totals, empty files and duplicate provider IDs within a collection need review. The list shows the first 20 missing positions. A complete count does not verify media integrity.

For CBZ files, a single root-level `ComicInfo.xml` up to 512 KiB can supply series, publisher and issue number. Cask checks that the number agrees with any explicit filename label. A disagreement needs review. It reads no pages or remote URLs. **Reading order** shows up to 32 files sorted by issue number, with decimal extras in sequence and a collected edition listed once. A conflict or ambiguous numbering hides the order.

Under **Series and volumes**, follow a parent folder or choose **Specific volume** and enter a numeric Comic Vine volume ID and publication date. Add an issue count to the volume folder to identify gaps in that edition. Without an expected total, the volume needs review.

## Authors and magazines

Under **Books**, open **Authors and editions** to follow an author folder by name or enter a specific ISBN and publication date. The folder count includes all titles in folders of that name. An edition matches by ISBN across the books library. Under **Magazines**, open **Issue schedules** and enter the title, ISSN, first expected number, date and frequency. Cask checks ISSN digits and groups copies by ISSN and number. For example, `#012` and `#12` produce one issue flagged for review. Both files are preserved.

Choose **calendar** for irregular issues. Set the first issue and date, then enter subsequent issue numbers and dates under **Following issues**, for example `15 2027-03-01, 18 2027-07-20`. Numbers must increase and dates cannot go backwards. Only listed numbers count, with up to 100 additional dates per title and 1,000 across the shelf. Use **Edit schedule** to correct dates or add later issues. Review and copy from the inbox uses the same due dates. Switching back to a regular frequency discards the custom dates.

## Scheduled checks

On all five tabs, a watch enables a local scan at startup and every 15 minutes. Choose **Scan folder** for an immediate check. Watches use the last successful scan. Weekly, monthly, quarterly and yearly schedules count issues due by today's UTC date, display up to 12 missing numbers and show the next expected issue. A schedule starting on January 31 uses the last day of February and returns to March 31. Dates and numbers come from your schedule. Cask does not query publisher catalogs or submit downloads for these shelves. **Unfollow** removes the watch and leaves the inventory and files alone. The last watch on a tab turns off its scheduled scans when removed. Catalog stores up to 100 watches per tab in a new `publication_settings` table alongside existing playback data.

## Find a missing release

An administrator can expand **Find a release** on a missing edition, album, volume or due magazine issue. A release group waiting for lossless audio also qualifies. Select a Torznab or torrent RSS source and a writable Deluge connection. **Search this indexer** sends the watched title to that source. The first 25 listings are checked for the title, an enclosure, a v1 hash and a positive size up to 8 GiB. Review the exact edition, language, label and size. A title match alone cannot verify a provider ID.

**Send to Deluge** repeats the search, verifies that the listing and bindings are unchanged, checks the torrent hash, size, file layout and allowed extensions, and scans the library again before submission. No magnets, nested folders, unrelated attachments or read-only clients are accepted. A lossless watch checks extensions before submission and needs verified audio codecs at import. A changed watch, occupied identity or incomplete scan blocks submission. Check **Activity** before retrying an uncertain result. Cask retains the last 512 dispatch receipts across restarts. Deluge also checks for an existing swarm.

### Copy from Deluge after completion

For a direct handoff, configure **Client folder** for Deluge before requesting the release. Set the mapped download subfolder if needed. Catalog needs the same read-only downloads mount as Discovery. New collection transfers use a separate `cask-collections/<dispatch UUID>` directory below that client root. Existing torrents and the daemon's defaults stay unchanged. With no explicit mapping use the manual inbox below.

After the download finishes, reopen **Find a release**, select the source and client and choose **Check completed download**. Check the destination and size, then choose **Copy completed release**. Use **Scan folder** to refresh the watch. Catalog copies the files into a new folder and leaves the download available for seeding.

This checks the most recent confirmed dispatch for that client and watch. Deluge must report every file selected, complete and seeding or paused. The layout must still match the verified torrent. Use a flat release folder with the same identifiers and totals as the inbox examples below. A standalone book file is also supported if its name or metadata supplies the watched ISBN. A title match at search time cannot substitute for an ID at import. A missing receipt, changed mapping, unidentifiable release or mismatched file blocks direct import. The local inbox remains available for independently prepared releases.

## Import watched releases

An administrator can review completed local releases against a shelf's active watches. Use a lowercase shelf directory. Inside its hidden `.incoming` directory place one complete release per folder. The folder name becomes the destination inside the shelf. Ordinary scans ignore the inbox.

| Example under the library root | Watch |
| --- | --- |
| `music/.incoming/Sunrise {mbid-00000000-0000-4000-8000-000000000001} [tracks-2]/01.flac` and `02.flac` | Release UUID, embedded artist or release group |
| `books/.incoming/Author/Sunrise {isbn-9780306406157}.pdf` | Author folder or ISBN |
| `audiobooks/.incoming/Sunrise {isbn-9780306406157} [chapters-1]/01.flac` | ISBN |
| `magazines/.incoming/Orbit May {issn-0317-8471}/Orbit #12.pdf` | Due issue in an ISSN schedule |
| `comics/.incoming/Sunrise {comicvine-1200} [issues-2]/Sunrise #1-2.cbz` | Comic Vine volume |

Open **Import watched releases** and choose **Review inbox**. Check the ID, formats, size and destination. **Copy release** stages an independent copy, verifies the source and watches again and publishes the folder together. Existing folders and existing provider IDs are skipped. Use a unique folder per edition. A different lossless release of the same album can satisfy a group watch while retaining the earlier edition. Rescan after a timeout before retrying. Move processed inbox folders out when ready. No scan or copy deletes the original.

The inbox accepts up to 32 folders, each with up to 64 files and 8 GiB total. Use one file per book or magazine issue. Include only supported media, without subfolders or links. Supply a stable release ID and complete track, chapter or issue totals. File labels are local assertions. Cask does not check publisher records or validate the contents of PDFs or comics. Finish pending shelf metadata scans before copying. Keep batches small enough for 128 new probes in four seconds and a 40-second copy and verification request. Publication requires Linux support for atomic rename without replacement. After a crash, inspect hidden `.cask-incoming-*` staging folders before reclaiming space.

## Scan history

Cask reads embedded details in batches of up to 128 new or changed files. Choose **Read remaining tags** to continue with the panel open. **Stop after batch** keeps the work so far. A later scan reuses unchanged results. If metadata is unreadable, check the original file. The file count still reflects what is on disk.

Search by title, parent folder, embedded details or ID. **Needs review** includes unknown, incomplete and conflicting entries, files awaiting inspection and unreadable metadata. Catalog adds a library_collections table to its local playback.sqlite database on first use. Existing playback records stay unchanged. Each tab stores its last successful inventory and up to 20 change summaries. Identical scans refresh the latest timestamp. Missing folders and failed scans preserve the previous inventory. Scans skip hidden entries and symbolic links and stop at 20,000 titles, 250,000 directory entries or eight folder levels. These limits apply separately to each scan.
