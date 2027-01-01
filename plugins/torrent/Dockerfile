# syntax=docker/dockerfile:1
FROM golang:1.27.5-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
ENV CGO_ENABLED=0
RUN --network=none go vet ./... && go test -v -timeout 90s ./... && go build -trimpath -o /out/torrent ./cmd/torrent
RUN mkdir -p /state /downloads/cask-torrent && chown 1000:1000 /state /downloads/cask-torrent
FROM scratch
COPY --from=build /out/torrent /torrent
COPY --from=build --chown=1000:1000 /state/ /state/
COPY --from=build --chown=1000:1000 /downloads/ /downloads/
USER 1000:1000
ENTRYPOINT ["/torrent"]
