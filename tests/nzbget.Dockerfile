# syntax=docker/dockerfile:1
FROM golang:1.27.5-bookworm
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
RUN apt-get update && apt-get install -y --no-install-recommends nzbget
COPY services ./services
COPY pkg ./pkg
RUN --network=none go test -c -race -tags nzbget -o /tmp/adapter.test ./services/acquisition/adapter
USER 65534:65534
RUN --network=none nzbget -v && /tmp/adapter.test -test.v -test.timeout=45s -test.run '^TestNZBGetTransfer$'
