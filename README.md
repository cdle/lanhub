# LanHub

[简体中文](README.zh-CN.md) · [MCP](https://modelcontextprotocol.io/) · [Issues](https://github.com/cdle/lanhub/issues)

LanHub is a small, self-hosted directory for links to services on your home or office network. It combines a responsive dashboard, configurable health checks, visit-based quick access, and an optional Model Context Protocol (MCP) interface.

![LanHub dashboard with generic example services](docs/images/dashboard-en.png)

## Features

- Organize links into searchable groups, with one website shared across several groups; use the built-in English and Chinese interface.
- Drag whole categories and cards to save their order, with touch hold gestures and keyboard support.
- Check HTTP and HTTPS services with a bounded worker pool. HTTP responses below 500 count as reachable. TLS certificates are verified by default; `insecure_skip_verify` is an explicit opt-in for trusted private networks.
- Rank frequently opened links and persist visit counts next to the config.
- Show compact service summaries with separate backend collectors and frontend renderers, private authentication headers, and shared WebSocket updates while dashboards are connected.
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

### Prebuilt binaries

Download the matching OS and architecture from [Releases](https://github.com/cdle/lanhub/releases) and compare its SHA-256 digest with `SHA256SUMS`. Linux/macOS archives use `.tar.gz`; Windows uses `.zip`. New archives include the binary, both READMEs, example configuration, deployment files, screenshots, and license.

From an extracted Linux/macOS release directory:

```sh
cp examples/sites.json sites.json
# Replace the example service addresses.
./lanhub -check -config sites.json
./lanhub -config sites.json
```

On Windows PowerShell, use `Copy-Item examples/sites.json sites.json`, then `./lanhub.exe -check -config sites.json` and `./lanhub.exe -config sites.json`.

## Configuration

`sites.json` is a JSON object with `title`, optional `subtitle`, `interval`, `timeout`, optional `insecure_skip_verify`, and `groups`. Each group contains `name` and `sites`; each site requires `id`, `name`, and `url`, with optional `desc`, `icon`, string-array `tags`, and `monitor`.

Every site in the configuration file must have a stable `id` of 1–64 letters, digits, underscores, or hyphens. Dashboard and API additions create an ID; edits preserve it when a site is renamed, moved, or given a different URL. Keep the same ID when editing the file so information cards remain attached.

The site editor can select several categories for one website. Its details, health status, collector cache, and card configuration are shared through the same ID; editing it from any category updates all its entries. Deleting from one category removes only that membership; removing the last membership removes the site from the dashboard. On disk, place identical site objects with the same `id` in each category's `sites` array. Differing fields for one ID are rejected. Entries with separate IDs are separate websites even if their URLs match.

After unlocking, drag the top categories or left index to set their shared order. Drag whole cards within a category to set that category's card order. On touch devices, hold a category or card briefly, then drag it; a normal swipe scrolls the page. With a keyboard, focus a category or card and press Alt+arrow keys. The order is saved for all visitors and survives restarts. Concurrent edits prompt a reload of the current order.

Intervals and timeouts accept Go duration strings such as `30s` or numeric seconds. Supported site URL schemes include HTTP(S) and common LAN protocols such as SMB, SSH, RDP, VNC, FTP, and RTSP. Only HTTP(S) sites are probed. `monitor: false` disables probing for that site.

Edits are validated and persisted atomically. A valid external edit is picked up within about three seconds. A process lock allows only one LanHub instance per data directory, including read-only stdio instances. Connect clients to the running instance through HTTP MCP, or give an independent process its own data directory. The lock file `.lanhub.lock` remains in the data directory after shutdown. Finish external file edits before making API changes; external editors do not participate in the process lock.

Defaults are `30s` for the interval (allowed: `5s`–`24h`) and `3s` for the timeout (greater than zero, at most `60s`). Group names must be unique, as must URLs within each group. Files are limited to 4 MiB; unknown fields are rejected to catch spelling mistakes. See [examples/sites.json](examples/sites.json).

Run `lanhub -check -config /path/to/sites.json` before starting or reloading. It exits successfully for valid configuration and with an error otherwise. It does not start HTTP/MCP, probe services, load visits, acquire the directory lock, or write data, so it can check a running instance's configuration.

## Information cards

Unlock administration, edit an existing entry, then select **Information card**. Enable the card, choose metrics, a list, progress bars, a text summary, or a custom interface, and write a collector script. **Test run** previews the result before saving. All navigation cards keep the same compact size; built-in summaries truncate content to fit. A custom interface controls the whole card interior, including the name, icon, status, and address, while LanHub retains the edit and delete controls.

For a custom interface, start with **Aurora**, **Midnight**, or **Warm paper**, then edit its separate HTML, CSS, and JavaScript fields. Applying a template replaces those three fields; the collector, private headers, visibility, and refresh interval retain their current values. MCP write mode also supports reading, partially editing, and testing card configurations.

Backend collector scripts run in Go on the server: `http.getJSON("/api/status")` reads JSON from the entry's own HTTP(S) origin, private headers provide authentication, and `emit(data)` submits the final object to Go. Go caches the result and pushes it to connected pages; separate frontend scripts use `data` and `root` to render the interface. Collectors and custom renderers can also use system variables such as `lan_name`, `lan_url`, `lan_status`, and `lan_delay`. Custom HTML supports text-safe `${lan_name}` placeholders. The custom interface uses HTML, CSS, and JavaScript in a sandboxed iframe with display data and system values, separate from the dashboard DOM and administration token. Only trusted administrators should write renderer code. Cards are private by default. Select **Visible to all visitors** to publish their display data and custom renderer, reviewing both first. Collector credentials and collector scripts remain in the private `widgets.json` configuration and are never included in dashboard views.

See the [information-card guide](docs/widgets.md) for collector and renderer examples, result formats, API endpoints, and execution limits. Back up `sites.json`, `visits.json`, and `widgets.json` together. Cached results are held in memory. Scheduled collection runs only while at least one dashboard WebSocket is connected and resumes on connection after a restart.

Card refresh defaults to 30 seconds and accepts 1–86,400 seconds. All connected pages share one collector per site; Go filters each pushed snapshot for that connection. The last disconnect stops scheduled collection and cancels in-flight automatic jobs. Explicit test runs and manual refreshes remain available without a viewer. Offline sites receive a gray overlay that clears when the health probe reports them online; unmonitored or pending sites are not dimmed.

## Access control

Without `LANHUB_TOKEN`, administrative HTTP operations are read-only. Set a long random token in the process environment to enable site editing, manual checks, and visit resets. The browser asks for the token when unlocking; it is kept in that browser session. Requests accept `X-LanHub-Token` or `Authorization: Bearer <token>`. Public visit recording is available to the dashboard so link clicks can update rankings.

```sh
export LANHUB_TOKEN='replace-with-a-long-random-secret'
export LANHUB_ALLOWED_HOSTS='lanhub.example.test'
go run ./cmd/lanhub -config sites.json -addr 0.0.0.0:8080
```

IP literals and `localhost` are accepted as Host values. Add DNS hostnames explicitly to `LANHUB_ALLOWED_HOSTS`. The server validates request origins and applies browser security headers. Keep the service on a trusted network or behind an appropriately configured private reverse proxy; do not expose an administrative token over public plain HTTP.

Hover over an entry or focus it with the keyboard to reveal the pencil (edit) and trash (delete) icons; touch devices show these controls continuously. Tooltips and accessible names follow the interface language. A locked action prompts for the token and resumes the selected action after verification. Deletion still requires confirmation. The language button switches between English and Simplified Chinese and saves the choice in that browser.

## HTTP API

- `GET /api/data` — dashboard data and write-access state.
- `GET /healthz` — `ok` health response.
- `POST /api/visits` — record a visit to a configured URL.
- `POST /api/check` — schedule a health-check round (token required).
- `POST /api/sites`, `PUT /api/sites`, `DELETE /api/sites` — manage links (token required).
- `PUT /api/order` — save a complete category or per-category site order with the current configuration hash (token required).
- `DELETE /api/visits?url=...` — reset a configured link's count (token required).
- `GET /api/widgets` — cached card results, filtered by visibility and the request's token; does not start scheduled collection.
- `GET /api/widgets/ws` — WebSocket card updates, filtered by visibility; send `{"type":"subscribe","token":"…"}` as the first message, using an empty token for public views.
- `GET`, `PUT`, `DELETE /api/widgets/config?id=...` — read, replace, or remove private card configuration (token required).
- `POST /api/widgets/test?id=...`, `POST /api/widgets/refresh?id=...` — preview a script or schedule collection (token required).

Creating or updating a site requires `name`, `url`, and a `groups` array containing 1–64 nonempty category names, for example `groups: ["Services", "Favorites"]`. Optional fields are `desc`, `icon`, string-array `tags`, and `monitor`. An update replaces all category memberships and editable fields while preserving the site ID. For update and delete, identify an existing membership with exact `group` and `url` query parameters. Deleting detaches that category; removing the last membership removes the site.

```json
{
  "name": "Storage",
  "url": "https://storage.example.test/",
  "groups": ["Services", "Favorites"],
  "tags": ["files", "backup"]
}
```

## MCP

The Streamable HTTP endpoint is `/mcp` when `-mcp http` is selected (the default). Use `-mcp off` to disable it. If `LANHUB_TOKEN` is set, all HTTP MCP requests require that token as a bearer token or `X-LanHub-Token` header.

Default read-only tools: `list_sites`, `search_sites`, and `get_status`. Resources: `lanhub://dashboard` and `lanhub://config`. Status reads use cached probe data and do not initiate network requests.

Enable administration tools with `-mcp-write` or `LANHUB_MCP_WRITE=true`. HTTP write mode requires `LANHUB_TOKEN` at startup. Site and visit tools are `add_site`, `update_site`, `delete_site`, `check_sites`, `record_visit`, and `reset_visits`. Information-card tools are `get_widget_config`, `update_widget_config`, `test_widget`, `delete_widget_config`, and `refresh_widgets`. Private configuration reads and script tests also require write mode. Both `add_site` and `update_site` require a `groups` array of all desired category memberships and a `site` object; `update_site` also requires the original `group` and `url` as selectors. `delete_site` takes that same `group` and `url` pair and detaches one category. See the [card MCP examples](docs/widgets.md#mcp-editing) for partial collector and CSS updates.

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

Compose publishes the dashboard on `127.0.0.1:8080`. Change the bind address only if you intend to make it reachable from other devices, and set `LANHUB_ALLOWED_HOSTS` for the DNS hostname you use. The mounted `data` directory holds `sites.json`, `visits.json`, and private `widgets.json`.

## Build

```sh
go build -trimpath -ldflags "-s -w -X github.com/cdle/lanhub/internal/app.Version=$(git describe --tags --always --dirty)" -o lanhub ./cmd/lanhub
./lanhub -version
```

`make build VERSION=v0.3.0` writes `bin/lanhub`. Docker builds accept a `VERSION` build argument. Building and running LanHub require neither Node.js nor Python.

## Command-line reference

| Flag | Environment | Default |
| --- | --- | --- |
| `-addr` | `LANHUB_ADDR` | `127.0.0.1:8080` |
| `-config` | `LANHUB_CONFIG` | `sites.json` |
| `-mcp` | `LANHUB_MCP` | `http` (`http`, `stdio`, or `off`) |
| `-mcp-write` | `LANHUB_MCP_WRITE` | `false`; set the environment value to `true` to enable |
| `-allowed-hosts` | `LANHUB_ALLOWED_HOSTS` | Empty; IP literals and `localhost` are accepted |
| — | `LANHUB_TOKEN` | Empty; administrative HTTP operations are read-only |
| `-check` | — | Validate configuration and exit |
| `-version` | — | Print the build version and exit |

Flags override their environment equivalents. Run `lanhub -help` for usage.

## Deployment and maintenance

See the [systemd, backup, and troubleshooting guide](docs/deployment.md), the [service unit](deploy/lanhub.service), and the [environment example](deploy/lanhub.env.example). The template uses a dedicated account, validates configuration before startup, and limits writes to its data directory.

## Development and releases

Use Go 1.25+, Node.js 20+ for checks, and Python 3 for packaging. From the source repository:

```sh
make check build
npm ci
npx playwright install chromium
npm run test:browser
python3 scripts/release.py --version v0.3.0
python3 scripts/verify_release.py
```

`make check` runs Go race tests, vet, JavaScript syntax checks, local documentation links, translation coverage, and example configuration validation. Browser tests use local fixtures for token flows, editor races, stored monitoring preferences, and Chinese/English desktop and mobile layouts. On Linux, use `npx playwright install --with-deps chromium` for browser dependencies.

The release script cross-compiles Linux, macOS, and Windows for amd64 and arm64, packages runtime examples and documentation, and writes `dist/SHA256SUMS`. Repeat `--target OS/ARCH` to select targets. CI checks changes; a pushed `v*` tag runs checks and browser tests before publishing archives. See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

MIT. See [LICENSE](LICENSE).

See [contributing](CONTRIBUTING.md), [security](SECURITY.md), and the [changelog](CHANGELOG.md).
