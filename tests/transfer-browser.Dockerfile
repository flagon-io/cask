# syntax=docker/dockerfile:1
ARG CASK_IMAGE=cask:local
FROM ${CASK_IMAGE} AS browser
ENV CASK_INITIAL_APPROVAL=approval_required
USER root
WORKDIR /test
RUN apt-get update && apt-get install -y --no-install-recommends chromium nzbget transmission-daemon
COPY tools/browser/package*.json ./
RUN npm ci --include=dev --no-audit --no-fund
RUN mkdir -p /data /config && chown node:node /data /config
USER node
RUN --network=none /bin/sh -c 'nzbget -v && transmission-daemon --version && chromium --version'
RUN --network=none ffmpeg -nostdin -loglevel error -f lavfi -i testsrc2=size=1920x1080:rate=24 \
    -f lavfi -i anullsrc=r=48000:cl=mono -threads 2 -t 12 -c:v libvpx-vp9 -deadline realtime \
    -cpu-used 8 -b:v 1600k -g 24 -c:a libopus /tmp/movie.webm
COPY tests/arr-fixture.mjs ./
COPY tools/browser/select.mjs tools/browser/transfer-setup.mjs ./

FROM browser AS vpn-settings
COPY --from=cask:managed-vpn /gateway /gateway
COPY --from=cask:managed-vpn /vpn-locations.json /vpn-locations.json
COPY --from=cask:managed-peer-guard /peer-guard /torrent /
USER root
RUN mkdir -p /settings /state /downloads/cask-torrent && chown node:node /settings /state /downloads/cask-torrent
USER node
COPY tools/browser/vpn.mjs ./
RUN --network=none timeout 140s node vpn.mjs

FROM browser AS engine-base
COPY --from=cask:test-plugin /torrent /torrent
USER root
RUN mkdir -p /state /downloads/cask-torrent && chown node:node /state /downloads/cask-torrent
USER node
COPY tools/browser/torrent-peer.mjs ./

FROM engine-base AS engine-mkv
RUN --network=none ffmpeg -nostdin -loglevel error -f lavfi -i testsrc2=size=1920x1080:rate=24 \
    -f lavfi -i anullsrc=r=48000:cl=5.1 -f lavfi -i anullsrc=r=48000:cl=stereo \
    -map 0:v -map 1:a -map 2:a -metadata:s:a:0 language=eng -metadata:s:a:1 language=spa -t 24 -c:v libx265 -pix_fmt yuv420p10le \
    -x265-params pools=3:frame-threads=2:log-level=error -preset ultrafast -g 48 -b:v 900k \
    -maxrate 1000k -bufsize 1000k -c:a eac3 -b:a 192k /tmp/movie.mkv
COPY tools/browser/engine-mkv.mjs ./
RUN --network=none timeout 150s node engine-mkv.mjs --engine && touch /tmp/engine-mkv.ok

FROM engine-base AS engine-episode
ENV CASK_INITIAL_APPROVAL=auto_approve
COPY tools/browser/engine-instant.mjs ./
RUN --network=none timeout 170s node engine-instant.mjs --engine --stream-episode && touch /tmp/engine-episode.ok

FROM engine-base AS engine-request
ENV CASK_INITIAL_APPROVAL=auto_approve
COPY tools/browser/engine-instant.mjs ./
RUN --network=none timeout 170s node engine-instant.mjs --engine --keep-episode && touch /tmp/engine-request.ok

FROM engine-base AS engine-instant
ENV CASK_INITIAL_APPROVAL=auto_approve
COPY tools/browser/engine-instant.mjs ./
RUN --network=none timeout 170s node engine-instant.mjs --engine && touch /tmp/engine-instant.ok

FROM engine-base AS engine
COPY tools/browser/engine.mjs ./
RUN --network=none timeout 180s node engine.mjs --engine
COPY --from=engine-mkv /tmp/engine-mkv.ok /tmp/engine-mkv.ok
COPY --from=engine-instant /tmp/engine-instant.ok /tmp/engine-instant.ok
COPY --from=engine-request /tmp/engine-request.ok /tmp/engine-request.ok
COPY --from=engine-episode /tmp/engine-episode.ok /tmp/engine-episode.ok

FROM browser AS restricted
COPY tools/browser/restricted.mjs ./
RUN --network=none timeout 120s node restricted.mjs && touch /tmp/restricted.ok

FROM browser AS local-imports
COPY tools/browser/local-imports.mjs ./
RUN --network=none timeout 150s node local-imports.mjs && touch /tmp/local-imports.ok

# Optional host-specific throughput measurement. Excluded from normal CI.
FROM browser AS playback-benchmark
RUN --network=none mkdir -p /data/media/Movies && for n in HD UHD; do \
    if [ "$n" = HD ]; then size=1920x1080; else size=3840x2160; fi; \
    ffmpeg -nostdin -loglevel error -f lavfi -i testsrc2=size=$size:rate=24 -f lavfi -i anullsrc=r=48000:cl=5.1 -t 8 -c:v libx265 -pix_fmt yuv420p10le -x265-params pools=4:frame-threads=2:log-level=error -preset ultrafast -c:a eac3 /tmp/$n.mkv && \
    ffmpeg -nostdin -loglevel error -stream_loop 5 -i /tmp/$n.mkv -c copy "/data/media/Movies/$n Benchmark (2025).mkv" || exit 1; done
COPY tools/browser/local-benchmark.mjs ./
RUN --network=none timeout 500s node local-benchmark.mjs

FROM browser AS plex-playback
COPY tools/browser/plex-playback.mjs ./
RUN --network=none timeout 150s node plex-playback.mjs --engine && touch /tmp/plex-playback.ok

FROM browser AS compatibility
COPY tools/browser/compatibility.mjs ./
RUN --network=none timeout 150s node compatibility.mjs && touch /tmp/compatibility.ok

FROM browser AS movie-parts
COPY tools/browser/movie-parts.mjs ./
RUN --network=none timeout 150s node movie-parts.mjs && touch /tmp/movie-parts.ok

FROM browser AS media-folders
COPY tools/browser/media-folders.mjs ./
RUN --network=none timeout 120s node media-folders.mjs && touch /tmp/media-folders.ok

FROM browser AS collections-local
COPY tools/browser/collections.mjs ./
RUN --network=none timeout 120s node collections.mjs && touch /tmp/collections-local.ok
COPY --from=media-folders /tmp/media-folders.ok /tmp/media-folders.ok

FROM browser AS scroll
COPY tools/browser/library-scroll.mjs ./
RUN --network=none timeout 120s node library-scroll.mjs && touch /tmp/scroll.ok

FROM browser AS metadata
COPY tools/browser/metadata.mjs ./
RUN --network=none timeout 120s node metadata.mjs && touch /tmp/metadata.ok

FROM browser AS recovery
COPY tools/browser/access-recovery.mjs tools/browser/health.mjs tools/browser/request-playback.mjs ./
RUN --network=none timeout 120s node access-recovery.mjs && touch /tmp/recovery.ok

FROM browser AS discover
COPY tools/browser/discover.mjs ./
RUN --network=none timeout 120s node discover.mjs && touch /tmp/discover.ok

FROM browser AS comparison
COPY tools/browser/comparison.mjs ./
RUN --network=none timeout 100s node comparison.mjs && touch /tmp/comparison.ok

FROM browser AS news
COPY tools/browser/nntp.mjs tools/browser/nzbget.mjs ./

FROM news AS mixed-movie
RUN --network=none timeout 300s node nzbget.mjs --mixed-sources && touch /tmp/mixed-movie.ok

FROM news AS mixed-series
RUN --network=none timeout 360s node nzbget.mjs --mixed-sources --series && touch /tmp/mixed-series.ok

FROM news AS two-sources
RUN --network=none timeout 450s node nzbget.mjs --two-sources && touch /tmp/two-sources.ok

FROM news AS nzbget
RUN --network=none timeout 300s node nzbget.mjs && touch /tmp/nzbget.ok

FROM news AS nzb-request-extension
RUN --network=none ffmpeg -nostdin -v error -i /tmp/movie.webm -c copy /tmp/replacement.mkv && timeout 360s node nzbget.mjs --request-extension && touch /tmp/nzb-request-extension.ok

FROM news AS nzb-conversion-restore
RUN --network=none timeout 360s node nzbget.mjs --restore-conversion && touch /tmp/nzb-conversion-restore.ok

FROM news AS nzb-regional
RUN --network=none timeout 300s node nzbget.mjs --regional && touch /tmp/nzb-regional.ok

FROM news AS nzb-subtitles
COPY tools/browser/subtitle-provider.mjs tools/browser/household.mjs ./
RUN --network=none openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=fixture' \
    -addext 'subjectAltName=DNS:api.opensubtitles.com,DNS:www.opensubtitles.com' \
    -keyout /tmp/provider.key -out /tmp/provider.crt && \
    timeout 450s node nzbget.mjs --subtitles && touch /tmp/nzb-subtitles.ok

FROM news AS upgrade-fixtures
RUN --network=none ffmpeg -nostdin -v error -i /tmp/movie.webm -vf scale=1280:720 -c:v libvpx-vp9 -deadline realtime -cpu-used 8 -threads 2 -b:v 1400k -c:a copy /tmp/fallback.webm && \
    ffmpeg -nostdin -v error -i /tmp/movie.webm -an -c:v copy /tmp/silent.webm
FROM upgrade-fixtures AS linked-series
RUN --network=none timeout 240s node nzbget.mjs --series --linked-series && touch /tmp/linked-series.ok

FROM upgrade-fixtures AS movie-extension
RUN --network=none ffmpeg -nostdin -v error -i /tmp/fallback.webm -c copy /tmp/fallback.mkv && timeout 240s node nzbget.mjs --upgrade --adopt --linked-movie --loose-movie --change-extension && touch /tmp/movie-extension.ok

FROM upgrade-fixtures AS movie-recovery
RUN --network=none ffmpeg -nostdin -v error -i /tmp/fallback.webm -c copy /tmp/fallback.mkv && timeout 240s node nzbget.mjs --upgrade --adopt --linked-movie --loose-movie --change-extension --recover-backup && touch /tmp/movie-recovery.ok

FROM upgrade-fixtures AS loose-movie
RUN --network=none timeout 240s node nzbget.mjs --upgrade --adopt --linked-movie --loose-movie && touch /tmp/loose-movie.ok

FROM upgrade-fixtures AS linked-cuts
RUN --network=none timeout 240s node nzbget.mjs --upgrade --adopt --linked-movie --linked-cuts && touch /tmp/linked-cuts.ok

FROM upgrade-fixtures AS linked-movie
RUN --network=none timeout 240s node nzbget.mjs --upgrade --adopt --linked-movie && touch /tmp/linked-movie.ok

FROM upgrade-fixtures AS movie-adopt
RUN --network=none timeout 240s node nzbget.mjs --upgrade --adopt && touch /tmp/movie-adopt.ok

FROM upgrade-fixtures AS movie-upgrade
RUN --network=none timeout 240s node nzbget.mjs --upgrade && touch /tmp/movie-upgrade.ok

FROM news AS tagged-audio
RUN --network=none ffmpeg -nostdin -v error -i /tmp/movie.webm -c copy -metadata:s:a:0 language=eng /tmp/tagged.webm && mv /tmp/tagged.webm /tmp/movie.webm

FROM tagged-audio AS audio-commentary
RUN --network=none ffmpeg -nostdin -v error -i /tmp/movie.webm -map 0:v -map 0:a -map 0:a -c copy -metadata:s:a:1 language=jpn -metadata:s:a:1 title="Director Commentary" /tmp/commentary.webm && mv /tmp/commentary.webm /tmp/movie.webm
RUN --network=none timeout 180s node nzbget.mjs --movie-follow --wrong-audio --commentary && touch /tmp/audio-commentary.ok

FROM tagged-audio AS audio-mismatch
RUN --network=none timeout 180s node nzbget.mjs --movie-follow --wrong-audio && touch /tmp/audio-mismatch.ok

FROM tagged-audio AS movie-follow
RUN --network=none timeout 180s node nzbget.mjs --movie-follow && touch /tmp/movie-follow.ok

FROM news AS collections
RUN --network=none timeout 180s node nzbget.mjs --collections && touch /tmp/collections.ok

FROM news AS continue-series
RUN --network=none timeout 180s node nzbget.mjs --continue-series && touch /tmp/continue-series.ok

FROM news AS nzb-reordered
RUN --network=none timeout 330s node nzbget.mjs --series --absolute --gaps --reordered && touch /tmp/nzb-reordered.ok

FROM news AS nzb-gaps
RUN --network=none timeout 330s node nzbget.mjs --series --absolute --gaps && touch /tmp/nzb-gaps.ok

FROM news AS nzb-irregular
RUN --network=none timeout 240s node nzbget.mjs --series --irregular && touch /tmp/nzb-irregular.ok

FROM news AS nzb-double
RUN --network=none timeout 240s node nzbget.mjs --series --daily --double && touch /tmp/nzb-double.ok

FROM news AS nzb-numbered-day
RUN --network=none timeout 240s node nzbget.mjs --series --daily --numbered-day && touch /tmp/nzb-numbered-day.ok

FROM news AS nzb-manual-parts
RUN --network=none timeout 240s node nzbget.mjs --series --daily --manual-parts && touch /tmp/nzb-manual-parts.ok

FROM news AS nzb-named
RUN --network=none timeout 240s node nzbget.mjs --series --daily --named && touch /tmp/nzb-named.ok

FROM news AS nzb-daily
RUN --network=none timeout 240s node nzbget.mjs --series --daily && touch /tmp/nzb-daily.ok

FROM news AS nzb-absolute
RUN --network=none timeout 330s node nzbget.mjs --series --absolute && touch /tmp/nzb-absolute.ok

FROM news AS nzb-partial
RUN --network=none timeout 330s node nzbget.mjs --series --absolute --partial && touch /tmp/nzb-partial.ok

FROM news AS nzb-listed
RUN --network=none timeout 360s node nzbget.mjs --series --listed && touch /tmp/nzb-listed.ok

FROM news AS nzb-multi
RUN --network=none timeout 360s node nzbget.mjs --series --multi && touch /tmp/nzb-multi.ok

FROM news AS nzb-season
RUN --network=none timeout 300s node nzbget.mjs --series && touch /tmp/nzb-season.ok

FROM news AS nzb-retry
RUN --network=none timeout 360s node nzbget.mjs --series --automatic && touch /tmp/nzb-retry.ok

FROM browser AS torrent
COPY tools/browser/torrent-peer.mjs tools/browser/transmission.mjs ./

FROM torrent AS transmission
RUN --network=none timeout 300s node transmission.mjs && touch /tmp/transmission.ok

FROM torrent AS skipped
RUN --network=none timeout 300s node transmission.mjs --skip && touch /tmp/skipped.ok

FROM torrent AS split-fixture
RUN --network=none for n in 1 2 3; do ffmpeg -nostdin -loglevel error -i /tmp/movie.webm \
    -c copy -metadata title="Episode $n" "/tmp/episode$n.webm" || exit 1; done

FROM split-fixture AS deluge
USER root
RUN apt-get update && apt-get install -y --no-install-recommends deluged deluge-web
USER node
RUN --network=none dpkg-query -W deluged deluge-web libtorrent-rasterbar2.0
COPY tools/browser/deluge.mjs ./

FROM deluge AS deluge-fallback
RUN --network=none ffmpeg -nostdin -v error -i /tmp/movie.webm -vf scale=1280:720 -c:v libvpx-vp9 -deadline realtime -cpu-used 8 -threads 2 -b:v 1400k -c:a copy /tmp/fallback.webm
FROM deluge-fallback AS deluge-import-upgrades
RUN --network=none for n in 1 2 3; do ffmpeg -nostdin -loglevel error -y -i /tmp/fallback.webm \
    -c copy -metadata title="Episode $n" "/tmp/episode$n.webm" || exit 1; done && \
    timeout 420s node transmission.mjs --deluge --series --existing-deluge --upgrade-import && touch /tmp/deluge-import-upgrades.ok

FROM deluge-fallback AS deluge-import-source-upgrades
RUN --network=none for n in 1 2 3; do ffmpeg -nostdin -loglevel error -y -i /tmp/fallback.webm \
    -c copy -metadata title="Episode $n" "/tmp/episode$n.webm" || exit 1; done && \
    timeout 420s node transmission.mjs --deluge --series --existing-deluge --upgrade-import --review-import-source && touch /tmp/deluge-import-source-upgrades.ok

FROM deluge-fallback AS deluge-combined-request
RUN --network=none timeout 300s node transmission.mjs --deluge --series --existing-deluge --request-import --combined-request && touch /tmp/deluge-combined-request.ok

FROM deluge AS deluge-parts-watch
RUN --network=none timeout 300s node transmission.mjs --deluge --series --existing-deluge --existing-parts --request-import --watch-queue --watch-batch && touch /tmp/deluge-parts-watch.ok

FROM deluge AS deluge-parts-request
RUN --network=none timeout 300s node transmission.mjs --deluge --series --existing-deluge --existing-parts --request-import && touch /tmp/deluge-parts-request.ok

FROM deluge AS deluge-parts-direct
RUN --network=none timeout 300s node transmission.mjs --deluge --series --existing-deluge --existing-parts --direct-import && touch /tmp/deluge-parts-direct.ok

FROM deluge AS deluge-parts-scan
RUN --network=none timeout 300s node transmission.mjs --deluge --series --existing-deluge --existing-parts --scan-deluge && touch /tmp/deluge-parts-scan.ok

FROM deluge AS deluge-watch
RUN --network=none ffmpeg -nostdin -v error -i /tmp/episode1.webm -c copy -t 0.5 /tmp/short.webm && \
    timeout 300s node transmission.mjs --deluge --series --existing-deluge --request-import --watch-queue --large-watch && touch /tmp/deluge-watch.ok

FROM deluge AS deluge-request-import
RUN --network=none ffmpeg -nostdin -v error -i /tmp/episode1.webm -c copy -t 0.5 /tmp/short.webm && \
    timeout 300s node transmission.mjs --deluge --series --existing-deluge --request-import --large-pack && touch /tmp/deluge-request-import.ok

FROM deluge AS deluge-scan
RUN --network=none timeout 300s node transmission.mjs --deluge --series --existing-deluge --scan-deluge && touch /tmp/deluge-scan.ok

FROM deluge AS deluge-direct
RUN --network=none timeout 300s node transmission.mjs --deluge --series --existing-deluge --direct-import --selective && touch /tmp/deluge-direct.ok

FROM deluge AS deluge-direct-assignments
RUN --network=none timeout 300s node transmission.mjs --deluge --series --existing-deluge --direct-import --assign-files && touch /tmp/deluge-direct-assignments.ok

FROM deluge AS deluge-assignments
RUN --network=none timeout 300s node transmission.mjs --deluge --series --existing-deluge --assign-files && touch /tmp/deluge-assignments.ok

FROM deluge AS deluge-existing
RUN --network=none timeout 300s node transmission.mjs --deluge --series --existing-deluge && touch /tmp/deluge-existing.ok

FROM deluge AS deluge-linked-movie
RUN --network=none timeout 300s node transmission.mjs --deluge --library-upgrade --recover-library --matched-recovery && touch /tmp/deluge-linked-movie.ok

FROM deluge AS deluge-loose-movie
RUN --network=none timeout 300s node transmission.mjs --deluge --library-upgrade --recover-library --matched-recovery --loose-recovery && touch /tmp/deluge-loose-movie.ok

FROM deluge AS deluge-linked-episode
RUN --network=none timeout 300s node transmission.mjs --deluge --library-episode --recover-library --matched-recovery && touch /tmp/deluge-linked-episode.ok

FROM deluge AS deluge-library-recovery
RUN --network=none timeout 300s node transmission.mjs --deluge --library-upgrade --recover-library && touch /tmp/deluge-library-recovery.ok

FROM deluge AS deluge-episode-recovery
RUN --network=none timeout 300s node transmission.mjs --deluge --library-episode --recover-library && touch /tmp/deluge-episode-recovery.ok

FROM deluge-fallback AS deluge-library-episode
RUN --network=none timeout 300s node transmission.mjs --deluge --library-episode && touch /tmp/deluge-library-episode.ok

FROM deluge-fallback AS deluge-adopt
COPY tools/browser/irc-fixture.mjs ./
RUN --network=none openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=fixture' \
    -addext 'subjectAltName=IP:127.0.0.1' -keyout /tmp/irc.key -out /tmp/irc.crt && \
    ffmpeg -nostdin -v error -f lavfi -i testsrc2=size=3840x2160:rate=4 -f lavfi -i anullsrc=r=48000:cl=mono \
    -t 6 -threads 2 -c:v libvpx-vp9 -deadline realtime -cpu-used 8 -b:v 5000k -c:a libopus /tmp/uhd.webm && \
    ffmpeg -nostdin -loglevel error -i /tmp/uhd.webm -c copy -metadata title=Proper /tmp/proper.webm && \
    timeout 420s node transmission.mjs --deluge --library-upgrade --irc && touch /tmp/deluge-adopt.ok

FROM deluge AS deluge-large-list
RUN --network=none timeout 270s node transmission.mjs --deluge --large-list && touch /tmp/deluge-large-list.ok

FROM deluge AS deluge-household-quality
RUN --network=none ffmpeg -nostdin -v error -f lavfi -i testsrc2=size=3840x2160:rate=4 -f lavfi -i anullsrc=r=48000:cl=mono \
    -t 12 -threads 2 -c:v libvpx-vp9 -deadline realtime -cpu-used 8 -b:v 3500k -g 12 -c:a libopus /tmp/uhd.webm && \
    timeout 420s node transmission.mjs --deluge --household-quality && touch /tmp/deluge-household-quality.ok

FROM deluge AS deluge-score-fixture
RUN --network=none ffmpeg -nostdin -v error -i /tmp/movie.webm -c copy -metadata title=HDTV /tmp/fallback.webm

FROM deluge-score-fixture AS deluge-library-score-upgrade
RUN --network=none timeout 330s node transmission.mjs --deluge --library-upgrade --score-upgrade && touch /tmp/deluge-library-score-upgrade.ok

FROM deluge-score-fixture AS deluge-import-score-upgrades
RUN --network=none timeout 420s node transmission.mjs --deluge --series --existing-deluge --upgrade-import --score-upgrade && touch /tmp/deluge-import-score-upgrades.ok

FROM deluge AS deluge-library-source-upgrade
RUN --network=none ffmpeg -nostdin -v error -i /tmp/movie.webm -c copy -metadata title=HDTV /tmp/fallback.webm && \
    timeout 330s node transmission.mjs --deluge --library-upgrade --source-upgrade && touch /tmp/deluge-library-source-upgrade.ok

FROM deluge AS deluge-movie-source-upgrade
RUN --network=none ffmpeg -nostdin -v error -i /tmp/movie.webm -c copy -metadata title=HDTV /tmp/fallback.webm && \
    timeout 360s node transmission.mjs --deluge --upgrade --movie-rule-upgrade --source-upgrade && touch /tmp/deluge-movie-source-upgrade.ok

FROM deluge AS deluge-series-source-upgrade
RUN --network=none timeout 420s node transmission.mjs --deluge --series --upgrade-episode --auto-pack-upgrade --series-rule --source-upgrade && touch /tmp/deluge-series-source-upgrade.ok

FROM deluge-fallback AS deluge-movie-rule-upgrade
RUN --network=none timeout 360s node transmission.mjs --deluge --upgrade --movie-rule-upgrade && touch /tmp/deluge-movie-rule-upgrade.ok

FROM deluge-fallback AS deluge-upgrade
RUN --network=none timeout 360s node transmission.mjs --deluge --upgrade && touch /tmp/deluge-upgrade.ok

FROM deluge-fallback AS deluge-extension
RUN --network=none ffmpeg -nostdin -v error -i /tmp/fallback.webm -c copy /tmp/fallback.mkv && timeout 360s node transmission.mjs --deluge --upgrade --auto-extension && touch /tmp/deluge-extension.ok

FROM deluge-fallback AS deluge-policy
RUN --network=none timeout 360s node transmission.mjs --deluge --upgrade --policy && touch /tmp/deluge-policy.ok

FROM deluge-fallback AS deluge-restore
RUN --network=none timeout 360s node transmission.mjs --deluge --upgrade --restore-fallback && touch /tmp/deluge-restore.ok

FROM deluge-fallback AS deluge-episode-fixture
RUN --network=none for n in 1 2 3; do ffmpeg -y -nostdin -loglevel error -i /tmp/fallback.webm \
    -c copy -metadata title="Episode $n" "/tmp/episode$n.webm" || exit 1; done
FROM deluge-episode-fixture AS deluge-ordered-batch
RUN --network=none timeout 420s node transmission.mjs --deluge --series --upgrade-episode --auto-pack-upgrade --ordered-batch && touch /tmp/deluge-ordered-batch.ok

FROM deluge-episode-fixture AS deluge-series-rule-upgrade
RUN --network=none timeout 420s node transmission.mjs --deluge --series --upgrade-episode --auto-pack-upgrade --series-rule && touch /tmp/deluge-series-rule-upgrade.ok

FROM deluge-episode-fixture AS deluge-pack-upgrade
RUN --network=none timeout 360s node transmission.mjs --deluge --series --upgrade-episode --auto-pack-upgrade && touch /tmp/deluge-pack-upgrade.ok

FROM deluge-episode-fixture AS deluge-episode-upgrade
RUN --network=none timeout 360s node transmission.mjs --deluge --series --upgrade-episode && touch /tmp/deluge-episode-upgrade.ok

FROM deluge AS deluge-zip-footer
RUN --network=none timeout 420s node transmission.mjs --deluge --archive --missing-zip-footer && touch /tmp/deluge-zip-footer.ok

FROM deluge AS deluge-archive
RUN --network=none timeout 420s node transmission.mjs --deluge --archive --zip-password && touch /tmp/deluge-archive.ok

FROM deluge AS deluge-rar
RUN --network=none timeout 420s node transmission.mjs --deluge --series --household --protect-seeding --archive --rar-parts && touch /tmp/deluge-rar.ok

FROM deluge AS deluge-archive-pack
RUN --network=none timeout 420s node transmission.mjs --deluge --archive --zip-password --series --series-rule && touch /tmp/deluge-archive-pack.ok

# Optional test target only. The application and the standard CI suite use
# the Go decoder and do not install or redistribute the RAR encoder.
FROM deluge AS solid-encoder
USER root
RUN sed -i 's/^Components: main$/Components: main non-free/' /etc/apt/sources.list.d/debian.sources && \
    apt-get update && apt-get install -y --no-install-recommends rar
USER node
RUN --network=none cd /tmp && for n in 1 2 3; do cp "episode$n.webm" "Fixture.Discovery.Series.S02E0$n.webm" || exit 1; done && \
    rar a -hpfixture -s -md4m -m3 -ma5 season.rar Fixture*.webm && \
    rar lt -pfixture season.rar | grep -q 'Flags: solid'

FROM deluge AS deluge-solid-season
COPY --from=solid-encoder /tmp/season.rar /tmp/
RUN --network=none timeout 420s node transmission.mjs --deluge --archive --solid-season --series --series-rule && touch /tmp/deluge-solid-season.ok

FROM deluge AS deluge-subtitles
COPY tools/browser/subtitle-provider.mjs tools/browser/auto-subtitles.mjs ./
RUN --network=none openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=fixture' \
    -addext 'subjectAltName=DNS:api.opensubtitles.com,DNS:www.opensubtitles.com' \
    -keyout /tmp/provider.key -out /tmp/provider.crt && \
    timeout 450s node transmission.mjs --deluge --series --household --auto-subtitles && touch /tmp/deluge-subtitles.ok

FROM deluge AS deluge-reporting
RUN --network=none timeout 300s node transmission.mjs --deluge --reporting && touch /tmp/deluge-reporting.ok

FROM deluge AS deluge-staging
# Simulate two tagged main tracks on every generated video in this test.
RUN --network=none for input in movie episode1 episode2 episode3; do \
    ffmpeg -nostdin -v error -i "/tmp/$input.webm" -map 0:v -map 0:a -map 0:a -c copy \
      -metadata:s:a:0 language=jpn -metadata:s:a:1 language=eng /tmp/tagged.webm && \
    mv /tmp/tagged.webm "/tmp/$input.webm" || exit 1; done
COPY tools/browser/stage-wanted.mjs ./
RUN --network=none timeout 420s node transmission.mjs --deluge --series --stage-wanted && touch /tmp/deluge-staging.ok

FROM deluge AS deluge-episode-choice
COPY tools/browser/stage-wanted.mjs ./
RUN --network=none timeout 420s node transmission.mjs --deluge --series --stage-wanted --sonarr-wanted --choose-episode && touch /tmp/deluge-episode-choice.ok

FROM deluge AS deluge-sonarr
COPY tools/browser/stage-wanted.mjs ./
RUN --network=none timeout 420s node transmission.mjs --deluge --series --stage-wanted --sonarr-wanted && touch /tmp/deluge-sonarr.ok

FROM deluge AS deluge-series-rule
RUN --network=none timeout 420s node transmission.mjs --deluge --series --series-rule && touch /tmp/deluge-series-rule.ok

FROM deluge AS deluge-household
RUN --network=none timeout 420s node transmission.mjs --deluge --series --household --protect-seeding && touch /tmp/deluge-household.ok

FROM deluge AS deluge-pack-stall
RUN --network=none timeout 450s node transmission.mjs --deluge --series --follow-retry --pack-stall && touch /tmp/deluge-pack-stall.ok

FROM deluge AS deluge-follow-retry
RUN --network=none timeout 420s node transmission.mjs --deluge --series --follow-retry && touch /tmp/deluge-follow-retry.ok

FROM deluge AS deluge-seasons
RUN --network=none for code in S03E01 S03E02 S04E01; do ffmpeg -nostdin -loglevel error -i /tmp/movie.webm -c copy -metadata title="$code" "/tmp/$code.webm" || exit 1; done

FROM deluge-seasons AS deluge-subscription
RUN --network=none timeout 420s node transmission.mjs --deluge --series --subscription && touch /tmp/deluge-subscription.ok

FROM deluge-seasons AS deluge-box
RUN --network=none timeout 360s node transmission.mjs --deluge --series --multi --box-set && touch /tmp/deluge-box.ok

FROM deluge-seasons AS deluge-multi
RUN --network=none timeout 360s node transmission.mjs --deluge --series --multi && touch /tmp/deluge-multi.ok

FROM deluge AS deluge-movie-parts
RUN --network=none timeout 360s node transmission.mjs --deluge --movie-parts && touch /tmp/deluge-movie-parts.ok

FROM deluge AS deluge-disc-conversion
RUN --network=none timeout 420s node transmission.mjs --deluge --movie-parts --restore-conversion && touch /tmp/deluge-disc-conversion.ok

FROM deluge AS deluge-choice
RUN --network=none timeout 360s node transmission.mjs --deluge --choose-video && touch /tmp/deluge-choice.ok

FROM deluge AS deluge-stall
RUN --network=none timeout 420s node transmission.mjs --deluge --stall && touch /tmp/deluge-stall.ok

FROM deluge AS deluge-movie
RUN --network=none timeout 330s node transmission.mjs --deluge --inherit-ratio --with-extras && touch /tmp/deluge-movie.ok

FROM deluge AS deluge-replacement
RUN --network=none timeout 360s node transmission.mjs --deluge --series --replace-pack && touch /tmp/deluge-replacement.ok

FROM deluge AS deluge-lost-movie
RUN --network=none timeout 360s node transmission.mjs --deluge --lose-client-reply && touch /tmp/deluge-lost-movie.ok

FROM deluge AS deluge-lost-pack
RUN --network=none timeout 420s node transmission.mjs --deluge --series --replace-pack --lose-client-reply && touch /tmp/deluge-lost-pack.ok

FROM deluge AS deluge-magnet
RUN --network=none timeout 330s node transmission.mjs --deluge --magnet --protect-seeding && touch /tmp/deluge-magnet.ok

FROM deluge AS rss-movie
RUN --network=none timeout 330s node transmission.mjs --deluge --magnet --rss && touch /tmp/rss-movie.ok

FROM deluge AS rss-enclosure
RUN --network=none timeout 330s node transmission.mjs --deluge --rss --derive-hash && touch /tmp/rss-enclosure.ok

FROM deluge AS rss-series
RUN --network=none timeout 360s node transmission.mjs --deluge --series --replace-pack --rss && touch /tmp/rss-series.ok

FROM deluge AS deluge-private
COPY tools/browser/tracker.mjs ./
RUN --network=none openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=fixture -addext subjectAltName=IP:127.0.0.1 -keyout /tmp/tracker.key -out /tmp/tracker.crt
ENV SSL_CERT_FILE=/tmp/tracker.crt

FROM deluge-private AS rss-history
RUN --network=none timeout 450s node transmission.mjs --deluge --private-tracker --rss --rss-cookie --rss-history --derive-hash --series --household --protect-seeding && touch /tmp/rss-history.ok

FROM deluge-private AS cookie-rss
RUN --network=none timeout 420s node transmission.mjs --deluge --private-tracker --rss --rss-cookie --derive-hash --series --household --protect-seeding && touch /tmp/cookie-rss.ok

FROM deluge-private AS private-rss
RUN --network=none timeout 420s node transmission.mjs --deluge --private-tracker --rss --derive-hash --series --household --protect-seeding && touch /tmp/private-rss.ok

FROM deluge-private AS deluge-cross
RUN --network=none mkdir /data/seeds && timeout 420s node transmission.mjs --deluge --private-tracker --with-extras --cross-seed && touch /tmp/deluge-cross.ok

FROM deluge-private AS private-movie
RUN --network=none timeout 330s node transmission.mjs --deluge --private-tracker --tracker-goals && touch /tmp/private-movie.ok

FROM deluge-private AS private-season
RUN --network=none timeout 360s node transmission.mjs --deluge --private-tracker --series --replace-pack && touch /tmp/private-season.ok

FROM scratch AS archive-coverage
COPY --from=deluge-archive /tmp/deluge-archive.ok /
COPY --from=deluge-zip-footer /tmp/deluge-zip-footer.ok /
COPY --from=deluge-rar /tmp/deluge-rar.ok /
COPY --from=deluge-archive-pack /tmp/deluge-archive-pack.ok /
COPY --from=deluge-solid-season /tmp/deluge-solid-season.ok /

FROM scratch AS deluge-season-a-checks
COPY --from=deluge-series-source-upgrade /tmp/deluge-series-source-upgrade.ok /
COPY --from=deluge-ordered-batch /tmp/deluge-ordered-batch.ok /
COPY --from=deluge-series-rule-upgrade /tmp/deluge-series-rule-upgrade.ok /
COPY --from=deluge-pack-stall /tmp/deluge-pack-stall.ok /
COPY --from=deluge-subtitles /tmp/deluge-subtitles.ok /

FROM scratch AS deluge-season-b-checks
COPY --from=deluge-archive /tmp/deluge-archive.ok /
COPY --from=deluge-zip-footer /tmp/deluge-zip-footer.ok /
COPY --from=deluge-rar /tmp/deluge-rar.ok /
COPY --from=deluge-archive-pack /tmp/deluge-archive-pack.ok /
COPY --from=deluge-series-rule /tmp/deluge-series-rule.ok /
COPY --from=deluge-subscription /tmp/deluge-subscription.ok /
COPY --from=deluge-multi /tmp/deluge-multi.ok /

FROM scratch AS deluge-season-checks
COPY --from=deluge-season-a-checks / /
COPY --from=deluge-season-b-checks / /

FROM scratch AS deluge-import-a-checks
COPY --from=deluge-linked-movie /tmp/deluge-linked-movie.ok /
COPY --from=deluge-loose-movie /tmp/deluge-loose-movie.ok /
COPY --from=deluge-parts-watch /tmp/deluge-parts-watch.ok /
COPY --from=deluge-parts-request /tmp/deluge-parts-request.ok /
COPY --from=deluge-watch /tmp/deluge-watch.ok /
COPY --from=deluge-combined-request /tmp/deluge-combined-request.ok /
COPY --from=deluge-request-import /tmp/deluge-request-import.ok /
COPY --from=deluge-scan /tmp/deluge-scan.ok /
COPY --from=deluge-existing /tmp/deluge-existing.ok /

FROM scratch AS deluge-import-b-checks
COPY --from=deluge-linked-episode /tmp/deluge-linked-episode.ok /
COPY --from=deluge-parts-direct /tmp/deluge-parts-direct.ok /
COPY --from=deluge-parts-scan /tmp/deluge-parts-scan.ok /
COPY --from=deluge-direct /tmp/deluge-direct.ok /
COPY --from=deluge-direct-assignments /tmp/deluge-direct-assignments.ok /
COPY --from=deluge-assignments /tmp/deluge-assignments.ok /
COPY --from=deluge-library-recovery /tmp/deluge-library-recovery.ok /
COPY --from=deluge-episode-recovery /tmp/deluge-episode-recovery.ok /
COPY --from=deluge-library-episode /tmp/deluge-library-episode.ok /

FROM scratch AS deluge-import-checks
COPY --from=deluge-import-a-checks / /
COPY --from=deluge-import-b-checks / /

FROM scratch AS deluge-upgrade-a-checks
COPY --from=deluge-library-score-upgrade /tmp/deluge-library-score-upgrade.ok /
COPY --from=deluge-import-score-upgrades /tmp/deluge-import-score-upgrades.ok /
COPY --from=deluge-library-source-upgrade /tmp/deluge-library-source-upgrade.ok /
COPY --from=deluge-household-quality /tmp/deluge-household-quality.ok /
COPY --from=deluge-movie-source-upgrade /tmp/deluge-movie-source-upgrade.ok /
COPY --from=deluge-movie-rule-upgrade /tmp/deluge-movie-rule-upgrade.ok /
COPY --from=deluge-extension /tmp/deluge-extension.ok /

FROM scratch AS deluge-upgrade-b-checks
COPY --from=deluge-pack-upgrade /tmp/deluge-pack-upgrade.ok /
COPY --from=deluge-episode-upgrade /tmp/deluge-episode-upgrade.ok /
COPY --from=deluge-import-upgrades /tmp/deluge-import-upgrades.ok /
COPY --from=deluge-import-source-upgrades /tmp/deluge-import-source-upgrades.ok /
COPY --from=deluge-adopt /tmp/deluge-adopt.ok /
COPY --from=deluge-upgrade /tmp/deluge-upgrade.ok /

FROM scratch AS deluge-upgrade-checks
COPY --from=deluge-upgrade-a-checks / /
COPY --from=deluge-upgrade-b-checks / /

FROM scratch AS deluge-library-checks
COPY --from=deluge-import-checks / /
COPY --from=deluge-upgrade-checks / /

FROM scratch AS deluge-source-a-checks
COPY --from=deluge-large-list /tmp/deluge-large-list.ok /
COPY --from=deluge-box /tmp/deluge-box.ok /
COPY --from=rss-history /tmp/rss-history.ok /
COPY --from=private-rss /tmp/private-rss.ok /
COPY --from=cookie-rss /tmp/cookie-rss.ok /
COPY --from=deluge-movie-parts /tmp/deluge-movie-parts.ok /
COPY --from=deluge-disc-conversion /tmp/deluge-disc-conversion.ok /
COPY --from=deluge-choice /tmp/deluge-choice.ok /
COPY --from=rss-enclosure /tmp/rss-enclosure.ok /

FROM scratch AS deluge-source-b-checks
COPY --from=rss-movie /tmp/rss-movie.ok /
COPY --from=rss-series /tmp/rss-series.ok /
COPY --from=deluge-cross /tmp/deluge-cross.ok /
COPY --from=private-movie /tmp/private-movie.ok /
COPY --from=private-season /tmp/private-season.ok /
COPY --from=deluge-magnet /tmp/deluge-magnet.ok /
COPY --from=deluge-movie /tmp/deluge-movie.ok /

FROM scratch AS deluge-source-checks
COPY --from=deluge-source-a-checks / /
COPY --from=deluge-source-b-checks / /

FROM scratch AS deluge-recovery-a-checks
COPY --from=deluge-reporting /tmp/deluge-reporting.ok /
COPY --from=deluge-stall /tmp/deluge-stall.ok /
COPY --from=deluge-follow-retry /tmp/deluge-follow-retry.ok /
COPY --from=deluge-household /tmp/deluge-household.ok /
COPY --from=deluge-policy /tmp/deluge-policy.ok /
COPY --from=deluge-restore /tmp/deluge-restore.ok /

FROM scratch AS deluge-recovery-b-checks
COPY --from=deluge-staging /tmp/deluge-staging.ok /
COPY --from=deluge-lost-movie /tmp/deluge-lost-movie.ok /
COPY --from=deluge-lost-pack /tmp/deluge-lost-pack.ok /
COPY --from=deluge-replacement /tmp/deluge-replacement.ok /
COPY --from=deluge-episode-choice /tmp/deluge-episode-choice.ok /
COPY --from=deluge-sonarr /tmp/deluge-sonarr.ok /

FROM scratch AS deluge-recovery-checks
COPY --from=deluge-recovery-a-checks / /
COPY --from=deluge-recovery-b-checks / /

FROM scratch AS deluge-checks
COPY --from=deluge-recovery-checks / /
COPY --from=deluge-season-checks / /
COPY --from=deluge-library-checks / /
COPY --from=deluge-source-checks / /

FROM split-fixture AS season
RUN --network=none timeout 300s node transmission.mjs --series && touch /tmp/season.ok

FROM split-fixture AS replacement
RUN --network=none timeout 330s node transmission.mjs --series --replace-pack && touch /tmp/replacement.ok

# Keep concurrent browser sessions bounded on CI runners.
FROM scratch AS browser-library-checks
COPY --from=plex-playback /tmp/plex-playback.ok /
COPY --from=compatibility /tmp/compatibility.ok /
COPY --from=restricted /tmp/restricted.ok /
COPY --from=collections-local /tmp/collections-local.ok /
COPY --from=local-imports /tmp/local-imports.ok /
COPY --from=movie-parts /tmp/movie-parts.ok /
COPY --from=scroll /tmp/scroll.ok /

FROM scratch AS browser-discovery-checks
COPY --from=metadata /tmp/metadata.ok /
COPY --from=recovery /tmp/recovery.ok /
COPY --from=movie-follow /tmp/movie-follow.ok /
COPY --from=discover /tmp/discover.ok /
COPY --from=comparison /tmp/comparison.ok /
COPY --from=collections /tmp/collections.ok /
COPY --from=continue-series /tmp/continue-series.ok /

# Preserve the aggregate target for local builds.
FROM scratch AS browser-checks
COPY --from=browser-library-checks / /
COPY --from=browser-discovery-checks / /

FROM scratch AS import-checks
COPY --from=audio-commentary /tmp/audio-commentary.ok /
COPY --from=audio-mismatch /tmp/audio-mismatch.ok /
COPY --from=linked-series /tmp/linked-series.ok /
COPY --from=loose-movie /tmp/loose-movie.ok /
COPY --from=linked-cuts /tmp/linked-cuts.ok /
COPY --from=linked-movie /tmp/linked-movie.ok /
COPY --from=movie-adopt /tmp/movie-adopt.ok /
COPY --from=movie-upgrade /tmp/movie-upgrade.ok /

FROM scratch AS recovery-checks
COPY --from=mixed-movie /tmp/mixed-movie.ok /
COPY --from=mixed-series /tmp/mixed-series.ok /
COPY --from=two-sources /tmp/two-sources.ok /
COPY --from=movie-extension /tmp/movie-extension.ok /
COPY --from=movie-recovery /tmp/movie-recovery.ok /
COPY --from=nzb-listed /tmp/nzb-listed.ok /
COPY --from=nzb-multi /tmp/nzb-multi.ok /
COPY --from=nzb-request-extension /tmp/nzb-request-extension.ok /
COPY --from=nzb-conversion-restore /tmp/nzb-conversion-restore.ok /

FROM scratch AS episode-checks
COPY --from=nzb-reordered /tmp/nzb-reordered.ok /
COPY --from=nzb-gaps /tmp/nzb-gaps.ok /
COPY --from=nzb-irregular /tmp/nzb-irregular.ok /
COPY --from=nzb-double /tmp/nzb-double.ok /
COPY --from=nzb-numbered-day /tmp/nzb-numbered-day.ok /
COPY --from=nzb-manual-parts /tmp/nzb-manual-parts.ok /
COPY --from=nzb-named /tmp/nzb-named.ok /
COPY --from=nzb-daily /tmp/nzb-daily.ok /

FROM scratch AS transfer-checks
COPY --from=nzbget /tmp/nzbget.ok /
COPY --from=nzb-regional /tmp/nzb-regional.ok /
COPY --from=nzb-subtitles /tmp/nzb-subtitles.ok /
COPY --from=nzb-absolute /tmp/nzb-absolute.ok /
COPY --from=nzb-partial /tmp/nzb-partial.ok /
COPY --from=nzb-season /tmp/nzb-season.ok /
COPY --from=nzb-retry /tmp/nzb-retry.ok /
COPY --from=transmission /tmp/transmission.ok /
COPY --from=season /tmp/season.ok /
COPY --from=skipped /tmp/skipped.ok /
COPY --from=replacement /tmp/replacement.ok /

# Run a workflow on its own using the same isolated scenarios as the split CI jobs.
FROM scratch AS quality-coverage
COPY --from=deluge-staging /tmp/deluge-staging.ok /
COPY --from=deluge-policy /tmp/deluge-policy.ok /
COPY --from=deluge-import-score-upgrades /tmp/deluge-import-score-upgrades.ok /
COPY --from=deluge-library-score-upgrade /tmp/deluge-library-score-upgrade.ok /
COPY --from=audio-mismatch /tmp/audio-mismatch.ok /
COPY --from=audio-commentary /tmp/audio-commentary.ok /
COPY --from=movie-extension /tmp/movie-extension.ok /

FROM scratch AS sources-coverage
COPY --from=rss-enclosure /tmp/rss-enclosure.ok /
COPY --from=rss-history /tmp/rss-history.ok /
COPY --from=cookie-rss /tmp/cookie-rss.ok /
COPY --from=private-rss /tmp/private-rss.ok /

FROM scratch AS library-coverage
COPY --from=local-imports /tmp/local-imports.ok /
COPY --from=movie-parts /tmp/movie-parts.ok /
COPY --from=deluge-library-recovery /tmp/deluge-library-recovery.ok /
COPY --from=deluge-library-episode /tmp/deluge-library-episode.ok /
COPY --from=linked-cuts /tmp/linked-cuts.ok /

FROM scratch AS processing-coverage
COPY --from=nzb-conversion-restore /tmp/nzb-conversion-restore.ok /
COPY --from=deluge-disc-conversion /tmp/deluge-disc-conversion.ok /

FROM scratch AS movie-coverage
COPY --from=movie-follow /tmp/movie-follow.ok /
COPY --from=collections /tmp/collections.ok /
COPY --from=linked-cuts /tmp/linked-cuts.ok /
COPY --from=deluge-disc-conversion /tmp/deluge-disc-conversion.ok /

FROM scratch AS tv-coverage
COPY --from=deluge-sonarr /tmp/deluge-sonarr.ok /
COPY --from=nzb-multi /tmp/nzb-multi.ok /
COPY --from=deluge-series-rule-upgrade /tmp/deluge-series-rule-upgrade.ok /
COPY --from=deluge-watch /tmp/deluge-watch.ok /

FROM scratch AS collection-coverage
COPY --from=collections-local /tmp/collections-local.ok /

FROM scratch AS household-coverage
COPY --from=movie-parts /tmp/movie-parts.ok /
COPY --from=scroll /tmp/scroll.ok /
COPY --from=movie-extension /tmp/movie-extension.ok /

# Run every clean installation when no individual target is specified.
FROM scratch AS checks
COPY --from=browser-checks / /
COPY --from=episode-checks / /
COPY --from=recovery-checks / /
COPY --from=import-checks / /
COPY --from=transfer-checks / /
