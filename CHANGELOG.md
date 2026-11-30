# Changelog

## 0.1.0 — 2026-11-30

- Initial public LanHub release, adapted from an existing private network directory.
- Responsive dashboard with searchable groups, English and Simplified Chinese interfaces, and persisted visit rankings.
- Bounded HTTP(S) health checks, configurable timeouts, and TLS verification enabled by default.
- Token-protected administrative APIs, explicit host/origin validation, atomic configuration writes, and automatic configuration reloads.
- MCP Streamable HTTP and stdio transports using the official Go SDK, three read-only tools, two resources, and six optional mutation tools.
- Data-directory process locking, consistent configuration snapshots, and refresh-before-edit protection for completed external file changes.
- Docker, Compose, systemd examples, CI, and release builds for Linux, macOS, and Windows on amd64 and arm64.
