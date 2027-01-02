# syntax=docker/dockerfile:1
FROM golang:1.27.5-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY pkg ./pkg
COPY services/vpn ./services/vpn
COPY cmd/vpn ./cmd/vpn
COPY cmd/pia-wireguard ./cmd/pia-wireguard
ENV CGO_ENABLED=0
RUN --network=none go test ./cmd/vpn ./cmd/pia-wireguard ./services/vpn/... ./pkg/vpnroute && go build -trimpath -o /out/gateway ./cmd/vpn && go build -trimpath -o /out/pia-wireguard ./cmd/pia-wireguard
FROM qmcgaw/gluetun:v3.41.0 AS gluetun
FROM gluetun AS directory
COPY --from=build /out/gateway /gateway
RUN --network=none /gateway locations > /vpn-locations.json
FROM gluetun
COPY --from=directory /vpn-locations.json /
COPY --from=build /out/ /
HEALTHCHECK NONE
ENTRYPOINT ["/gateway"]
