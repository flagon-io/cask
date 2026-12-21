# syntax=docker/dockerfile:1
FROM golang:1.25-bookworm AS go-build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY services ./services
COPY pkg ./pkg
RUN go test ./... && CGO_ENABLED=0 go build -trimpath -o /out/cask ./cmd/cask && CGO_ENABLED=0 go build -trimpath -o /out/cask-api ./cmd/api && CGO_ENABLED=0 go build -trimpath -o /out/cask-catalog ./cmd/catalog

FROM node:24-bookworm-slim AS web-build
WORKDIR /src
COPY web/cask/package.json web/cask/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/cask/ ./
ENV NEXT_TELEMETRY_DISABLED=1
RUN npm run build

FROM node:24-bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends gosu tini ca-certificates && rm -rf /var/lib/apt/lists/*
ENV NODE_ENV=production PORT=3000 HOSTNAME=127.0.0.1 NEXT_TELEMETRY_DISABLED=1 CASK_CONFIG_DIR=/config PUID=1000 PGID=1000 UMASK=002
WORKDIR /opt/cask
COPY --from=go-build /out/ /usr/local/bin/
COPY --from=web-build /src/.next/standalone/ ./web/
COPY --from=web-build /src/.next/static/ ./web/.next/static/
COPY deploy/docker/entrypoint.sh deploy/docker/supervisor.mjs ./
RUN chmod +x /opt/cask/entrypoint.sh
EXPOSE 8080
VOLUME ["/config", "/data"]
ENTRYPOINT ["/usr/bin/tini", "--", "/opt/cask/entrypoint.sh"]
