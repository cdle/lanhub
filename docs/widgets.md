# Information cards

[简体中文](widgets.zh-CN.md) · [README](../README.md)

Information cards collect a service summary on the LanHub server and display the cached result inside its navigation entry. The page remains usable while collection runs or an upstream service fails.

## Configure a card

1. Set `LANHUB_TOKEN` and unlock administration in the dashboard.
2. Edit an existing entry and select **Information card**. Save a new entry before configuring its card.
3. Enable the card and choose its layout, colors, visibility, and refresh interval.
4. If the upstream API requires authentication, enter a JSON object in **Private authentication headers**, for example `{"Authorization":"Bearer replace-with-upstream-token"}`. Use the upstream service's credentials here.
5. Write the **Backend collector script** and submit its final data with `emit(data)`. For a custom interface, write a separate **Frontend renderer script**. Select **Test run**, inspect the preview and JSON, then save.

Cards are private by default: visitors see an unlock button, and only authenticated requests receive their data. **Visible to all visitors** publishes the returned JSON and any custom renderer source. Review both before choosing that option. Collector scripts and private headers remain accessible only through the authenticated configuration API.

Choose metrics, a list, progress bars, a text summary, or a custom interface. Every navigation card keeps its original compact size in one grid column; summaries use the available space without enlarging the card. A custom interface controls the whole interior while LanHub retains the edit and delete controls. Keep only the key information in that limited space. The refresh interval defaults to 30 seconds and accepts 1–86,400 seconds. Go runs scheduled collectors only while at least one dashboard WebSocket is connected. Each site has one shared collector; Go sends its results to connected pages by card ID and visibility. When the last connection closes, scheduled collection stops and in-flight automatic collection is canceled; cached data remains. New connections first receive the current cache, then resume due collection. Test runs and explicit manual refreshes still work on demand.

## Backend collector API

`script` is a synchronous JavaScript function body executed by Go on the server. It fetches and processes data, then calls `emit(data)` to hand its final JSON object to Go. Go validates and caches the result, then pushes it to authorized frontends over WebSocket. The backend script has no DOM and does not render HTML or CSS. The server provides:

| Value | Meaning |
| --- | --- |
| `site.id`, `site.name`, `site.url` | The entry's persistent ID, name, and URL |
| `lan_*`, `variables` | System values listed below, also exposed to custom renderers |
| `emit(data)` | Required: submit the final JSON object to Go for caching and delivery |
| `http.getJSON(pathOrURL)` | Perform a GET and return parsed JSON |
| `http.get(pathOrURL)` | Perform a GET and return `{status, body, json}`; `json` is `null` for a non-JSON body |

HTTP helpers accept paths relative to the entry URL or an absolute URL with the same scheme, host, and port. Use a leading slash for an origin-relative path. Redirects to another origin are rejected. Private headers are attached to the requests. Responses outside HTTP 200–299 cause collection to fail. Helpers do not expose response headers or perform login flows; use an API key, cookie, or bearer header already supported by the upstream service.

There is no `fetch`, `require`, shell, filesystem, or environment access. Promises and `async` collectors are unsupported. Use standard JavaScript to select and process data, then submit only the fields the card needs. `http.get` can read a text or XML response, but no HTML/XML parser is provided.

This example assumes the upstream `/api/status` response contains `online`, `free_gb`, and `total_gb`. Adapt the path and fields to your service:

```js
const status = http.getJSON("/api/status");
emit({
  title: site.name,
  metrics: [
    { label: "State", value: status.online ? "Online" : "Offline" },
    { label: "Free space", value: status.free_gb, unit: "GB" }
  ]
});
```

## System values

The following values are available as variables in server-side Goja collectors and custom browser JavaScript. `variables.lan_name`, for example, reads the same value as `lan_name`. They are snapshots of the saved entry and its latest health probe; collector values are captured at execution time, and browser values update with dashboard health data.

| Variable | Value |
| --- | --- |
| `lan_id` | Stable site ID |
| `lan_name`, `lan_url` | Name and configured destination |
| `lan_desc`, `lan_icon` | Description and icon; empty string when unset |
| `lan_group` | Collector: first membership in configuration order; browser: the category containing that card |
| `lan_delay` | Probe delay in milliseconds, or `null` before a result is available or when probing is disabled |
| `lan_status` | `up`, `down`, `unknown` before a result, or `none` when probing is disabled or unsupported |
| `lan_status_code` | Probe HTTP response code; `0` when unavailable |
| `lan_checked_at` | ISO timestamp of the latest probe, or an empty string |

Collectors use ordinary JavaScript template literals:

```js
emit({
  title: lan_name,
  text: `${lan_status} · ${lan_delay === null ? "—" : `${lan_delay} ms`}`
});
```

## Result formats

Built-in layouts accept optional `title` and `text` strings. The selected layout determines which additional fields are displayed. Strings are rendered as text; HTML and custom CSS or JavaScript are not interpreted by built-in layouts. Metrics show at most four values, or two when text is present; lists and progress layouts show at most two entries, or one when text is present. Content is truncated or clipped to the compact card area. Prefer a few short values over a long report.

Metrics:

```js
emit({
  title: "Storage",
  metrics: [
    { label: "Free space", value: 420, unit: "GB" },
    { label: "Healthy disks", value: "4 / 4" }
  ]
});
```

List:

```js
emit({
  title: "Recent items",
  items: [
    { label: "Example article", detail: "A short description", url: "https://blog.example.test/article" },
    { label: "Pending jobs", value: 3 }
  ]
});
```

Progress:

```js
emit({
  progress: [
    { label: "Download", value: 72, max: 100, unit: "%" },
    { label: "Storage used", value: 580, max: 1000, unit: "GB" }
  ]
});
```

Text summary:

```js
emit({ title: site.name, text: "All scheduled backups completed." });
```

## Custom interface

Select **Custom interface** to provide HTML markup, CSS, and a browser-side JavaScript renderer. Each custom field is limited to 32 KiB. The markup supplies the whole card interior, not a full HTML document. `custom_js` is a separate frontend renderer: it reads the `data` Go sends and updates the browser interface. Keep collection logic and private headers in the backend `script`. The renderer receives `root` (the card's root DOM element), `data` (the latest JSON Go pushed), `site` (only `id`, `name`, and `url`), and the system values above. Host edit and delete controls stay above the interface; leave room for them at the top right. The iframe has a fixed card-sized viewport rather than growing with its contents. Keep the key summary visible without requiring scrolling.

The editor includes **Aurora**, **Midnight**, and **Warm paper** templates. Choose one and select **Apply style template**, then adjust the generated HTML, CSS, and JavaScript. Existing renderer content requires overwrite confirmation. Templates keep the current collector, private headers, visibility, refresh interval, and other settings. They display up to two returned metrics or list items; when neither exists, they show the site's health and latency. Test and save to apply the result.

HTML text nodes and supported attributes accept `${lan_name}` placeholders. Supported attributes are `href`, `title`, `alt`, `placeholder`, `value`, `aria-label`, `aria-description`, and `data-*`. Values are inserted as text or attribute values, never parsed as raw HTML; `null` becomes empty text and unknown placeholders remain unchanged. Script, style, and template contents are not substituted. In custom JavaScript use ordinary template literals and `textContent` instead.

This compact example works with `emit({text: "All scheduled backups completed."});` as the collector:

```html
<a class="summary" href="${lan_url}" title="${lan_desc}">
  <strong>${lan_name}</strong>
  <span class="state">${lan_status}</span>
  <small class="detail"></small>
</a>
```

```css
.summary { display: grid; gap: 4px; height: 100%; padding: 14px 16px; color: #245e58; background: #e8f4f2; text-decoration: none; }
.summary strong { padding-right: 100px; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.state { font-size: 12px; }
.detail { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
```

```js
root.querySelector(".state").textContent =
  `${lan_status} · ${lan_delay === null ? "—" : `${lan_delay} ms`}`;
root.querySelector(".detail").textContent = data.text || lan_desc;
```

Clicking a custom card or one of its links opens the configured site URL through the host and records a visit. The host's navigation helper always uses that configured destination. Interactive controls can use `openSite()` during a user action to request the same navigation. Collectors and browser JavaScript also have a `lan` convenience object, such as `lan.name` and `lan.delay`, containing the same values as `lan_*` and `variables`.

The renderer runs in a sandboxed iframe with an opaque origin, separate from the dashboard DOM and session token. Its Content Security Policy restricts scripts, styles, images, and connections. This is not a guarantee of complete network isolation or a way to run hostile code. Custom renderer source is sent to any visitor allowed to see the card (including every visitor for a public card). Do not put credentials or secrets in custom HTML, CSS, or JavaScript. Keep both collector and renderer code limited to trusted administrators. For public cards, review the collector's returned data as well as the renderer before enabling visibility.

## Storage and failures

Private configuration is stored in `widgets.json` next to `sites.json`. The top-level object maps persistent site IDs to configuration objects. Saves replace the file atomically with mode `0600` where supported. Configure cards through the dashboard/API; manual changes to `widgets.json` require a restart. Back up that file together with `sites.json` and `visits.json`.

`sites.json` requires a stable `id` for every entry. Dashboard and API additions create an ID; later edits preserve it when the entry is renamed, moved, or given a different URL. Preserve IDs when editing files yourself.

One website can belong to several categories. Select its memberships in the site editor; edits to shared details are reflected in every category. There is one collector, cached result, and widget configuration per site ID. Health status is shared too. Deleting from a category detaches only that entry; scheduled collection continues while another membership exists and a frontend is connected. Removing the final membership stops collection and removes the card from result views, but its stored configuration remains in `widgets.json`. Deleting a card configuration through its API removes that configuration. On disk, repeated instances of one ID must have identical site fields. Creating or updating a site requires a `groups` array of all desired category memberships. Updates and deletions select an existing membership with exact `group` and `url` query parameters; see the [README](../README.md#http-api).

Results are held in memory and scheduled collection resumes after restart when a dashboard WebSocket connects. A failed refresh retains the last successful result and marks it stale. Changing card configuration or its entry's details invalidates the previous cache. If collection has never succeeded, the card reports that the summary is unavailable. Errors are generic and omit scripts, credentials, and upstream response details.

## Limits

| Limit | Value |
| --- | --- |
| Simultaneous collectors and previews combined | 2 |
| Total execution time, including HTTP and serialization | 3 seconds |
| Backtracking regular expression match | Approximately 200 milliseconds |
| HTTP helper calls per execution | 4 |
| Upstream response size | 1 MiB |
| Script size / returned JSON size | 64 KiB each |
| Custom HTML / CSS / JavaScript size | 32 KiB each |
| Returned string size | 8,192 bytes |
| Returned array length | 128 |
| Returned nesting / total values | 12 levels / 2,048 values |
| Private header count | 16 |
| Private configuration file size | 2 MiB |

Collectors are trusted administrator scripts running in Goja inside the LanHub process. Native operations can slightly delay the execution deadline, and there is no hard per-script memory limit. Backtracking regular expressions have a separate approximate timeout; Goja may treat a timed-out match as no match. Only trusted administrators should edit scripts. See [Security](../SECURITY.md).

## HTTP endpoints

All configuration, preview, and refresh endpoints require the LanHub administrative token. The request body is the configuration object directly:

```json
{
  "enabled": true,
  "public": false,
  "layout": "custom",
  "theme": "paper",
  "interval_seconds": 30,
  "headers": { "Authorization": "Bearer replace-with-upstream-token" },
  "script": "emit({title:site.name,text:'Ready'});",
  "custom_html": "<h3 class='title'></h3><p class='state'></p>",
  "custom_css": ".state { color: green; }",
  "custom_js": "root.querySelector('.title').textContent=data.title; root.querySelector('.state').textContent=data.text;"
}
```

| Method and path | Result |
| --- | --- |
| `GET /api/widgets` | `{widgets:{ID:view}}`; public visitors receive locked metadata for private cards; a snapshot request does not activate scheduled collection |
| `GET /api/widgets/ws` | WebSocket snapshots filtered by visibility; an active subscription enables scheduled collection |
| `GET /api/widgets/config?id=ID` | Private configuration, or defaults if no configuration exists |
| `PUT /api/widgets/config?id=ID` | Replace configuration; collect under the new settings while a frontend is connected |
| `DELETE /api/widgets/config?id=ID` | Remove configuration and cached result |
| `POST /api/widgets/test?id=ID` | Run the supplied configuration without saving; return `{data:object}` or `{error:message}` |
| `POST /api/widgets/refresh?id=ID` | Schedule a collection round; return HTTP 202 |

The dashboard opens one same-origin `ws://` connection (or `wss://` on HTTPS) at `/api/widgets/ws`. Its first text message is `{"type":"subscribe","token":"..."}`; use an empty token for public access. Credentials are sent in that message, never in the URL. Go sends snapshots shaped as `{"widgets":{"site_id":{...}}}`, keyed by the persistent site ID. Each snapshot is filtered for that connection: a private card's data and renderer source stay hidden from visitors. A connection receives the current snapshot first and further snapshots when cached results or card configuration change. Multiple pages share the backend schedule and data; they do not start separate collectors. The dashboard reconnects after a connection failure and replaces its stream when access changes. Reverse proxies must forward WebSocket upgrades for this path.

Views contain `enabled`, `public`, `layout`, `theme`, `interval_seconds`, `locked`, and `stale`, plus optional `data`, `error`, and `updated_at`. Unlocked views with `layout: "custom"` also include `custom_html`, `custom_css`, and `custom_js`; a public custom card is unlocked for all visitors. Locked views omit data and custom renderer fields. A preview execution error is returned as an `error` object with HTTP 200; invalid configuration returns HTTP 400, and busy preview workers return HTTP 429.

## MCP editing

Enable `-mcp-write` or `LANHUB_MCP_WRITE=true` to manage information cards through MCP. HTTP MCP also requires the administrative token. The default read-only MCP mode does not register these private tools, including configuration reads and script tests. Find the stable site `id` with `list_sites` or `search_sites`.

| Tool | Arguments and behavior |
| --- | --- |
| `get_widget_config` | `{id}` returns the complete private configuration, including headers, or editor defaults when no card is saved |
| `update_widget_config` | `{id,config:{...}}` validates and saves a partial update, preserving omitted fields |
| `test_widget` | `{id,config?:{...}}` tests the saved collector with optional temporary overrides; no configuration or cached result is saved |
| `delete_widget_config` | `{id}` removes the card configuration and cache, keeping the navigation site |
| `refresh_widgets` | `{}` schedules collection of enabled cards |

For example, call `update_widget_config` to change a collector while keeping its private headers and current renderer:

```json
{
  "id": "s_replace_with_site_id",
  "config": {
    "script": "const status=http.getJSON('/api/status'); emit({title:lan_name,metrics:[{label:'Jobs',value:status.count}]});"
  }
}
```

To edit CSS independently, call the same tool with:

```json
{
  "id": "s_replace_with_site_id",
  "config": { "custom_css": ".summary { height:100%; padding:16px; color:#e3eefb; background:#182338; }" }
}
```

`custom_html` and `custom_js` use the same partial-update format. An empty string clears a renderer field; `headers:{}` explicitly clears private request headers. New cards start from editor defaults for omitted values. `test_widget` accepts the same optional `config` overrides for a trial before saving and uses the same execution limits and shared worker slots as HTTP previews. Saving allows collection under the new settings while a frontend is connected; Go pushes the completed result to each page allowed to see it.
