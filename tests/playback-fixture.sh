#!/bin/sh
# Run only against an isolated, disposable library.
set -eu
root=${1:?supply the test library root}
mkdir -p "$root/TV"
dir="$root/TV/Playback Test (2025) {tmdb-82462}"
mkdir "$dir"
ffmpeg -nostdin -loglevel error -f lavfi -i testsrc2=size=480x270:rate=24 -f lavfi -i anullsrc=r=44100:cl=mono -threads 2 -t 16 -c:v libvpx-vp9 -deadline realtime -cpu-used 8 -b:v 240k -g 24 -c:a libopus "$dir/Playback Test S01E01.webm"
cp "$dir/Playback Test S01E01.webm" "$dir/Playback Test S01E02.webm"
cp "$dir/Playback Test S01E01.webm" "$dir/Playback Test S02E01.webm"
cat >"$dir/Playback Test S01E01.en.sdh.srt" <<'CUES'
1
00:00:00,000 --> 00:00:12,300
[Music playing]
CUES
