.PHONY: install generate verify test build up split smoke
install:
	npm ci --prefix tools/openapi
	npm ci --prefix web/cask

generate:
	go run ./cmd/openapi > docs/openapi.json
	npm run --prefix tools/openapi generate

test:
	go vet ./...
	go test -race ./...
	npm run --prefix web/cask typecheck

build:
	go build ./cmd/...
	npm run --prefix web/cask build

verify: generate test build
	git diff --exit-code -- docs/openapi.json web/cask/lib/generated go.mod go.sum

up:
	docker compose up -d --build --wait

split:
	docker compose -f compose.split.yml up -d --build --wait

# Use a disposable instance with registration enabled.
smoke:
	node tests/smoke.mjs
