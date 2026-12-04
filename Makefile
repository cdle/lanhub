GO ?= go
NODE ?= node
VERSION ?= dev

.PHONY: build test check

build:
	$(GO) build -trimpath -ldflags="-X github.com/cdle/lanhub/internal/app.Version=$(VERSION)" -o bin/lanhub ./cmd/lanhub

test:
	$(GO) test -race ./...

check: test
	$(GO) vet ./...
	$(NODE) --check internal/app/web/app.js
	$(NODE) --check internal/app/web/card-templates.js
	$(NODE) --test scripts/project.test.mjs
	$(GO) run ./cmd/lanhub -check -config examples/sites.json
