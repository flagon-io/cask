# syntax=docker/dockerfile:1
FROM golang:1.27.5-bookworm
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg 7zip
COPY services ./services
COPY pkg ./pkg
RUN --network=none command -v 7zz && go test -v -count=1 -run "^TestEncryptedZIPStaging$" ./services/discovery/processing
# Only the generated library occupies this small mount. Keep state and build
# artifacts outside it so the worker can report a failed write across restart.
RUN --network=none --mount=type=tmpfs,target=/test-library,size=4194304 \
    CASK_TEST_SMALL_TMPFS=/test-library go test -v -count=1 -run '^TestStageAndRestoreMKV$' ./services/discovery
