# syntax=docker/dockerfile:1
FROM golang:1.27.5-bookworm AS build
WORKDIR /src
COPY *.go ca.rsa.4096.crt ./
ENV CGO_ENABLED=0
RUN --network=none go test *.go && go build -trimpath -o /pia-wireguard main.go
FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /pia-wireguard /
ENTRYPOINT ["/pia-wireguard"]
