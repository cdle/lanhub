# LanHub

[简体中文](README.zh-CN.md) · [MCP](https://modelcontextprotocol.io/) · [Issues](https://github.com/cdle/lanhub/issues)

LanHub is a small, self-hosted directory for links to services on your home or office network. It combines a responsive dashboard, configurable health checks, visit-based quick access, and an optional Model Context Protocol (MCP) interface.

![LanHub dashboard with generic example services](docs/images/dashboard-en.png)

## Features

- Organize links into searchable groups; use the built-in English and Chinese interface.
- Check HTTP and HTTPS services with a bounded worker pool. HTTP responses below 500 count as reachable. TLS certificates are verified by default; `insecure_skip_verify` is an explicit opt-in for trusted private networks.
- Rank frequently opened links and persist visit counts next to the config.
- Reload valid configuration edits automatically.
- Use MCP over Streamable HTTP or stdio. Read-only tools are the default; mutation tools are explicitly enabled.
- Run as a single Go binary, in Docker Compose, or under systemd.

## Quick start

Install Go 1.25 or newer, then:

```sh
git clone https://github.com/cdle/lanhub.git
cd lanhub
cp examples/sites.json sites.json
go run ./cmd/lanhub -config sites.json
```

Open <http://127.0.0.1:8080>. The example config uses reserved `.test` hostnames; replace them with your own service URLs. LanHub binds to loopback by default. To serve on a trusted network, set `LANHUB_ADDR=0.0.0.0:8080` and configure the hostnames clients use with `LANHUB_ALLOWED_HOSTS`.

## Configuration

`sites.json` is a JSON object with `title`, optional `subtitle`, `interval`, `timeout`, optional `insecure_skip_verify`, and `groups`. Each group contains `name` and `sites`; each site has `name`, `url`, optional `desc`, `icon`, `tags`, and `monitor`.

Intervals and timeouts accept Go duration strings such as `30s` or numeric seconds. Supported site URL schemes include HTTP(S) and common LAN protocols such as SMB, SSH, RDP, VNC, FTP, and RTSP. Only HTTP(S) sites are probed. `monitor: false` disables probing for that site.

Edits are validated and persisted atomically. A valid external edit is picked up within about three seconds. A process lock allows only one LanHub instance per data directory, including read-only stdio instances. Connect clients to the running instance through HTTP MCP, or give an independent process its own data directory. The lock file `.lanhub.lock` remains in the data directory after shutdown. Finish external file edits before making API changes; external editors do not participate in the process lock.

## Access control

Without `LANHUB_TOKEN`, administrative HTTP operations are read-only. Set a long random token in the process environment to enable site editing, manual checks, and visit resets. The browser asks for the token when unlocking; it is kept in that browser session. Requests accept `X-LanHub-Token` or `Authorization: Bearer <token>`. Public visit recording is available to the dashboard so link clicks can update rankings.

```sh
export LANHUB_TOKEN='replace-with-a-long-random-secret'
export LANHUB_ALLOWED_HOSTS='lanhub.example.test'
go run ./cmd/lanhub -config sites.json -addr 0.0.0.0:8080
```

IP literals and `localhost` are accepted as Host values. Add DNS hostnames explicitly to `LANHUB_ALLOWED_HOSTS`. The server validates request origins and applies browser security headers. Keep the service on a trusted network or behind an appropriately configured private reverse proxy; do not expose an administrative token over public plain HTTP.

## HTTP API

- `GET /api/data` — dashboard data and write-access state.
- `GET /healthz` — `ok` health response.
- `POST /api/visits` — record a visit to a configured URL.
- `POST /api/check` — schedule a health-check round (token required).
- `POST /api/sites`, `PUT /api/sites`, `DELETE /api/sites` — manage links (token required).
- `DELETE /api/visits?url=...` — reset a configured link's count (token required).

Site JSON has `group`, `name`, `url`, optional `desc`, `icon`, comma-separated `tags`, and `monitor`. For update and delete, pass the existing `group` and `url` as query parameters. Do not use a name-only selector if names may repeat.

## MCP

The Streamable HTTP endpoint is `/mcp` when `-mcp http` is selected (the default). Use `-mcp off` to disable it. If `LANHUB_TOKEN` is set, all HTTP MCP requests require that token as a bearer token or `X-LanHub-Token` header.

Default read-only tools: `list_sites`, `search_sites`, and `get_status`. Resources: `lanhub://dashboard` and `lanhub://config`. Status reads use cached probe data and do not initiate network requests.

Enable the six mutation tools with `-mcp-write` or `LANHUB_MCP_WRITE=true`. HTTP write mode requires `LANHUB_TOKEN` at startup. The tools are `add_site`, `update_site`, `delete_site`, `check_sites`, `record_visit`, and `reset_visits`.

For a local MCP client that launches LanHub as a subprocess, select stdio:

```sh
lanhub -mcp stdio -config /path/to/sites.json
```

Stdio is a local process boundary. If you explicitly enable `-mcp-write` in stdio mode, local MCP clients can change the config and visit records without an HTTP token. Since stdio acquires the data-directory lock, use HTTP MCP when the HTTP service already owns the same directory.

## Docker Compose

```sh
mkdir -p data
cp examples/sites.json data/sites.json
# Edit data/sites.json for your environment.
LANHUB_UID="$(id -u)" LANHUB_GID="$(id -g)" \
  LANHUB_TOKEN='replace-with-a-long-random-secret' docker compose up -d --build
```

Run these commands as the user who owns `data`. Compose uses the supplied UID/GID so the application can create lock and visit files and atomically replace the config. Set the same values for later Compose runs, or save `LANHUB_UID` and `LANHUB_GID` in a local `.env` file. They default to `1000:1000`. The standalone image runs as its non-root `lanhub` user; give that user write access to any bind mount.

Compose publishes the dashboard on `127.0.0.1:8080`. Change the bind address only if you intend to make it reachable from other devices, and set `LANHUB_ALLOWED_HOSTS` for the DNS hostname you use. The mounted `data` directory holds `sites.json` and `visits.json`.

## Build

```sh
go build -trimpath -ldflags "-s -w -X github.com/cdle/lanhub/internal/app.Version=$(git describe --tags --always --dirty)" -o lanhub ./cmd/lanhub
./lanhub -version
```

Configuration flags: `-addr`, `-config`, `-mcp http|stdio|off`, `-mcp-write`, `-allowed-hosts`, and `-version`. Environment equivalents include `LANHUB_ADDR`, `LANHUB_CONFIG`, `LANHUB_MCP`, `LANHUB_MCP_WRITE`, and `LANHUB_ALLOWED_HOSTS`. `SITEMAP_ADDR`, `SITEMAP_CONFIG`, and `SITEMAP_TOKEN` remain available as migration aliases.

## License

MIT. See [LICENSE](LICENSE).

See [contributing](CONTRIBUTING.md), [security](SECURITY.md), and the [changelog](CHANGELOG.md).
