# Contributing to LanHub

Open an issue for a reproducible bug or a proposed feature. Include the LanHub version, operating system, launch method, and a minimal configuration using generic hostnames. Remove private service URLs, tokens, and visit records.

Use Go 1.25 or newer. The frontend is embedded plain HTML, CSS, and JavaScript; no frontend build step is required.

```sh
go test -race ./...
go vet ./...
go build ./cmd/lanhub
node --check internal/app/web/app.js
```

Run `gofmt` on changed Go files. Add regression coverage for behavior changes. For UI changes, check both languages, keyboard navigation, authenticated and read-only views, and narrow mobile widths. Use a separate temporary data directory while testing.

Keep pull requests focused and describe the changed behavior and verification. Never include a real `sites.json`, `visits.json`, `.env`, private hostnames, or access tokens. New examples and screenshots should use reserved example domains.

Contributions are made under the project's MIT license.
