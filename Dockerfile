# syntax=docker/dockerfile:1
FROM golang:1.27.5-bookworm AS go-build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY services ./services
COPY pkg ./pkg
RUN go test ./... && mkdir -p /out && CGO_ENABLED=0 go build -trimpath -o /out/cask ./cmd/cask && CGO_ENABLED=0 go build -trimpath -o /out/cask-api ./cmd/api && CGO_ENABLED=0 go build -trimpath -o /out/cask-catalog ./cmd/catalog && CGO_ENABLED=0 go build -trimpath -o /out/cask-discovery ./cmd/discovery && CGO_ENABLED=0 go build -trimpath -o /out/cask-notifications ./cmd/notifications && CGO_ENABLED=0 go build -trimpath -o /out/cask-acquisition ./cmd/acquisition

FROM node:26.15.1-bookworm-slim AS web-build
WORKDIR /src
ENV NEXT_TELEMETRY_DISABLED=1
COPY web/cask/package.json web/cask/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/cask/ ./
RUN npm run typecheck && npm run build

FROM node:26.15.1-bookworm-slim
LABEL org.opencontainers.image.source="https://github.com/flagon-io/cask" \
      org.opencontainers.image.title="Cask" \
      org.opencontainers.image.description="Self-hosted media discovery, requests, automation, and library management" \
      org.opencontainers.image.licenses="MIT"
RUN apt-get update && apt-get install -y --no-install-recommends gosu tini ca-certificates ffmpeg 7zip && rm -rf /var/lib/apt/lists/*
ENV NODE_ENV=production PORT=3000 NEXT_TELEMETRY_DISABLED=1 CASK_CONFIG_DIR=/config PUID=1000 PGID=1000 UMASK=002
WORKDIR /opt/cask
COPY LICENSE /opt/cask/LICENSE
COPY --from=go-build /out/ /usr/local/bin/
COPY --from=web-build /src/.next/standalone/ ./web/
COPY --from=web-build /src/.next/static/ ./web/.next/static/
COPY deploy/docker/entrypoint.sh deploy/docker/supervisor.mjs deploy/docker/healthcheck.mjs ./
RUN chmod +x /opt/cask/entrypoint.sh
EXPOSE 8080 3000 8081 8082 8083 8084
VOLUME ["/config", "/data"]
HEALTHCHECK --interval=15s --timeout=5s --start-period=30s --retries=5 CMD ["node", "/opt/cask/healthcheck.mjs"]
ENTRYPOINT ["/usr/bin/tini", "--", "/opt/cask/entrypoint.sh"]
