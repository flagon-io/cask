# syntax=docker/dockerfile:1
ARG CASK_IMAGE=cask:local
FROM ${CASK_IMAGE}
USER root
WORKDIR /test
RUN apt-get update && apt-get install -y --no-install-recommends chromium nzbget
COPY tools/browser/package*.json ./
RUN npm ci --include=dev --no-audit --no-fund
RUN mkdir -p /data /config && chown node:node /data /config
USER node
RUN --network=none /bin/sh -c 'nzbget -v && chromium --version'
RUN --network=none ffmpeg -nostdin -loglevel error -f lavfi -i testsrc2=size=1920x1080:rate=24 \
    -f lavfi -i anullsrc=r=48000:cl=mono -threads 2 -t 12 -c:v libvpx-vp9 -deadline realtime \
    -cpu-used 8 -b:v 1600k -g 24 -c:a libopus /tmp/movie.webm
COPY tests/arr-fixture.mjs ./
COPY tools/browser/select.mjs ./
COPY tools/browser/nntp.mjs tools/browser/nzbget.mjs ./
RUN --network=none timeout 300s node nzbget.mjs
