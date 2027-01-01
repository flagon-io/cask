# syntax=docker/dockerfile:1
FROM golang:1.27.5-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY pkg ./pkg
COPY cmd/peer-guard ./cmd/peer-guard
ENV CGO_ENABLED=0
RUN --network=none go build -trimpath -o /out/peer-guard ./cmd/peer-guard
WORKDIR /plugin
COPY plugins/torrent/go.mod plugins/torrent/go.sum ./
RUN go mod download
COPY plugins/torrent/cmd ./cmd
RUN --network=none go build -trimpath -o /out/torrent ./cmd/torrent
FROM scratch
COPY --from=build /out/ /
USER 1000:1000
ENTRYPOINT ["/peer-guard"]
