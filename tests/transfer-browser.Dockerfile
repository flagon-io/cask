# syntax=docker/dockerfile:1
ARG CASK_IMAGE=cask:local
FROM ${CASK_IMAGE} AS browser
USER root
WORKDIR /test
RUN apt-get update && apt-get install -y --no-install-recommends chromium
COPY tools/browser/package*.json ./
RUN npm ci --include=dev --no-audit --no-fund
RUN mkdir -p /data /config && chown node:node /data /config
USER node
COPY tests/arr-fixture.mjs ./
COPY tools/browser/select.mjs tools/browser/transfer-setup.mjs ./

FROM browser AS discover
COPY tools/browser/discover.mjs ./
RUN --network=none timeout 120s node discover.mjs && touch /tmp/discover.ok

FROM browser AS comparison
COPY tools/browser/comparison.mjs ./
RUN --network=none timeout 100s node comparison.mjs && touch /tmp/comparison.ok
