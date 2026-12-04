# Changelog

## 0.6.1 — 2026-12-04

- Refresh the dashboard with a lighter paper background, green accents, rounded cards, and simpler navigation and typography.
- Match the favicon, editing dialogs, and information-card previews to the updated dashboard.
- Keep 180px cards, provide 44px touch controls, and leave room for those controls in the built-in card templates.

## 0.6.0 — 2026-12-04

- Require information-card collectors to submit their result with `emit(data)`; remove return-value collection and the unused card width setting.
- Use complete `groups` arrays and string-array tags for site edits, with exact group-and-URL selectors for updates and deletions.
- Require stable site IDs in configuration files; create IDs for dashboard and API additions without startup migration.
- Remove `SITEMAP_*` environment aliases, the old token header, retired themes, and obsolete frontend response handling.
- Update both interface languages, documentation, examples, and browser checks to use the current formats.

## 0.5.0 — 2026-12-04

- Run scheduled information-card collectors only while a dashboard WebSocket is connected; share each result across authorized frontends and stop automatic jobs after the last disconnect.
- Push card snapshots over WebSocket, with reconnect support and per-connection public/private filtering; send subscription credentials in the first frame rather than the URL.
- Separate backend data collection using `emit(data)` from browser rendering using `data` and `root`; retain existing `return` collectors.
- Allow card refresh intervals from 1 to 86,400 seconds, defaulting to 30 seconds.
- Remove drag grips in favor of dragging whole categories and cards, with held touch gestures and Alt+arrow keyboard movement.
- Dim offline cards with a gray overlay and restore their appearance when health probes recover.

## 0.4.1 — 2026-12-04

- Fix touch sorting on iPad by preventing native long-press dragging from taking over pointer gestures, and clean up canceled or lost pointer capture.
- Let touch users drag category labels directly, and keep larger card controls visible when a mouse or trackpad is connected.

## 0.4.0 — 2026-12-04

- Persist category and per-category card ordering through desktop drag, touch grips, and Alt+arrow keys; synchronize the top categories and left index.
- Reject stale ordering updates without overwriting concurrent edits.
- Add Aurora, Midnight, and Warm paper templates with editable HTML, CSS, and JavaScript, preserving collector settings and compact card dimensions.
- Add five private information-card MCP tools for reading, partial editing, testing, removing, and refreshing configurations; preserve omitted fields and headers.

## 0.3.0 — 2026-12-03

- Add information cards with server-side JavaScript collectors, cached results, private HTTP headers, and token-protected editing and previews.
- Offer metrics, list, progress, and text layouts, three color themes, and public or unlocked visibility while keeping navigation cards compact.
- Add custom HTML/CSS/JavaScript interfaces that replace the card interior in a sandboxed iframe while preserving host edit and delete controls.
- Expose saved site details and health snapshots as `lan_*` variables to collectors and custom renderers, with text-safe HTML placeholders.
- Assign persistent site IDs so collectors remain attached when entries are renamed, moved, or given a new address.
- Allow one logical website in several categories, sharing edits, health, and information cards; category deletion detaches only that membership.
- Bound collector concurrency, execution time, HTTP responses, and JSON results; keep the last successful summary after a collection error.

## 0.2.0 — 2026-12-01

- Use pencil and trash icons for entry actions, with localized tooltips and accessible names.
- Add `-check` to validate configuration without a data lock, visits, server startup, or probes.
- Preserve newer editor drafts when an earlier save or deletion finishes, and retain configured monitoring preferences for non-HTTP entries.
- Redact transport error details, including malformed redirect locations, from public probe results.
- Complete English and Simplified Chinese READMEs with binary installation, CLI defaults, validation, deployment, backups, troubleshooting, and contributor checks.
- Add a restricted systemd unit, environment example, Makefile, documentation/translation checks, and browser regression tests.
- Include examples, deployment files, and linked local documentation in six release archives; run checks before publishing tags.

## 0.1.1 — 2026-11-30

- Show entry edit and delete controls on hover or keyboard focus before unlocking; keep them visible on touch devices.
- Prompt for the admin token when an action is selected, then resume that exact action after successful verification.
- Keep retries available after invalid tokens or connection failures, discard canceled actions, and retain deletion confirmation.
- Prevent entry controls from overlapping availability status on narrow cards in both interface languages.

## 0.1.0 — 2026-11-30

- Initial public LanHub release, adapted from an existing private network directory.
- Responsive dashboard with searchable groups, English and Simplified Chinese interfaces, and persisted visit rankings.
- Bounded HTTP(S) health checks, configurable timeouts, and TLS verification enabled by default.
- Token-protected administrative APIs, explicit host/origin validation, atomic configuration writes, and automatic configuration reloads.
- MCP Streamable HTTP and stdio transports using the official Go SDK, three read-only tools, two resources, and six optional mutation tools.
- Data-directory process locking, consistent configuration snapshots, and refresh-before-edit protection for completed external file changes.
- Docker, Compose, systemd examples, CI, and release builds for Linux, macOS, and Windows on amd64 and arm64.
