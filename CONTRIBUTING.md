# Contributing to LanHub

Open an issue for a reproducible bug or a proposed feature. Include the LanHub version, operating system, launch method, and a minimal configuration using generic hostnames. Remove private service URLs, tokens, and visit records.

Use Go 1.25+ and Node.js 20+ for checks, and Python 3 for release packaging. The frontend is embedded plain HTML, CSS, and JavaScript; no frontend build step is required.

```sh
make check build
npm ci
npx playwright install chromium
npm run test:browser
```

Run `gofmt` on changed Go files. Add regression coverage for behavior changes. For UI changes, check both languages, keyboard navigation, authenticated and read-only views, and narrow mobile widths. Use a separate temporary data directory while testing.

Keep pull requests focused and describe the changed behavior and verification. Never include a real `sites.json`, `visits.json`, `.env`, private hostnames, or access tokens. New examples and screenshots should use reserved example domains.

`make check` covers Go race tests and vet, JavaScript syntax, local Markdown links, translation keys, and example configuration validation. Browser tests serve local fixtures. On Linux use `npx playwright install --with-deps chromium` for system dependencies. Set `PLAYWRIGHT_CHROMIUM_EXECUTABLE` to use an existing Chromium executable.

Update both READMEs for changes to commands, defaults, behavior, or deployment requirements, and record changes in `CHANGELOG.md`. Production builds must remain independent of Node.js and Python.

Build releases with `python3 scripts/release.py --version vX.Y.Z`, substituting a real version, and verify them with `python3 scripts/verify_release.py`. Pass the same repeated `--target OS/ARCH` options to both commands for a subset. Verification checks checksums, binary architectures, examples, and all local documentation links inside the archives; a matching native binary also runs `-version` and `-check`. A pushed `v*` tag runs checks and browser tests before publication. Correct a release by publishing a new version; do not replace an existing release tag.

Contributions are made under the project's MIT license.
