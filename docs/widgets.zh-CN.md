# 信息卡片

[English](widgets.md) · [README](../README.zh-CN.md)

信息卡片由 LanHub 后台采集服务摘要，再将缓存结果显示在对应的导航入口中。采集运行或上游服务故障时，导航仍可正常使用。

## 配置卡片

1. 配置 `LANHUB_TOKEN`，在网页中解锁管理权限。
2. 编辑已有入口，点击「信息卡片」。新入口需先保存，再配置卡片。
3. 启用卡片，选择布局、配色、可见范围和刷新间隔。
4. 若上游 API 需要认证，在「私有请求头」中填写 JSON 对象，例如 `{"Authorization":"Bearer 替换为上游令牌"}`。这里使用上游服务的凭据。
5. 编写「后端采集脚本」，用 `emit(data)` 提交最终数据；如需自定义界面，另写「前端渲染脚本」。点击「试运行」，检查预览和 JSON，然后保存。

卡片默认私有：访客看到解锁按钮，只有通过认证的请求才能读取数据。「所有访客可见」会公开脚本返回的完整 JSON 和自定义界面代码，请先检查两者。采集脚本和私有请求头始终只通过需要认证的配置接口读取。

支持指标、列表、进度、文字摘要和自定义界面。所有导航卡片保持原有紧凑尺寸，每张占一列；摘要只使用卡片内的空间，不会撑大卡片。自定义界面可接管内部全部内容，编辑和删除按钮仍由 LanHub 保留，请在有限空间内突出关键信息。刷新间隔默认为 30 秒，可设为 1 至 86,400 秒。至少有一个前端 WebSocket 连接时，Go 才按各卡片间隔执行定时采集；同一网站只采集一份数据，再按卡片 ID 和访问权限推送给各个已连接页面。最后一个连接断开后停止定时采集并取消正在执行的自动采集，已有缓存保留。新连接先收到当前缓存，再恢复到期采集；试运行和手动刷新仍可按需执行。

## 后端采集脚本 API

`script` 是由 Go 在服务器内执行的同步 JavaScript 函数体，只负责请求和处理数据。调用 `emit(data)` 把最终 JSON 对象交给 Go；Go 校验并缓存后，通过 WebSocket 推送给有权限的前端。后端脚本不访问 DOM，也不负责 HTML/CSS 渲染。后台提供：

| 值 | 含义 |
| --- | --- |
| `site.id`、`site.name`、`site.url` | 入口的固定 ID、名称和网址 |
| `lan_*`、`variables` | 下文列出的系统值，也提供给自定义渲染脚本 |
| `emit(data)` | 必须调用：将最终 JSON 对象提交给 Go，供缓存和推送 |
| `http.getJSON(pathOrURL)` | 发起 GET 请求，返回解析后的 JSON |
| `http.get(pathOrURL)` | 发起 GET 请求，返回 `{status, body, json}`；非 JSON 响应的 `json` 为 `null` |

HTTP 方法接受相对入口网址的路径，或协议、主机、端口相同的绝对网址。以 `/` 开头的路径相对于站点根地址。跨站重定向会被拒绝，私有请求头会附加到请求中。HTTP 状态不在 200–299 范围内时采集失败。方法不提供响应头，也不执行登录流程；请使用上游服务支持的 API 密钥、Cookie 或 Bearer 请求头。

脚本无法使用 `fetch`、`require`、Shell、文件系统或环境变量，不支持 Promise 和 `async`。可用标准 JavaScript 挑选和处理数据，只提交卡片需要的字段。`http.get` 可以读取文本或 XML，但没有内置 HTML/XML 解析器。

下面的例子假设上游 `/api/status` 返回 `online`、`free_gb`、`total_gb`，请按实际服务调整路径和字段：

```js
const status = http.getJSON("/api/status");
emit({
  title: site.name,
  metrics: [
    { label: "状态", value: status.online ? "在线" : "离线" },
    { label: "剩余空间", value: status.free_gb, unit: "GB" }
  ]
});
```

## 系统变量

以下变量可同时用于后台 Goja 采集脚本和自定义界面的 JavaScript。例如 `variables.lan_name` 与 `lan_name` 取值相同。系统值来自已保存的入口及最近一次健康探测；采集器在每次执行时取得快照，前端随仪表盘探测数据更新。

| 变量 | 含义 |
| --- | --- |
| `lan_id` | 网站的固定 ID |
| `lan_name`、`lan_url` | 名称和已配置的目标网址 |
| `lan_desc`、`lan_icon` | 描述和图标，未设置时为空字符串 |
| `lan_group` | 后台采集器取配置顺序中的首个所属分类；前端取当前卡片所在分类 |
| `lan_delay` | 探测延迟，单位毫秒；尚无结果或关闭探测时为 `null` |
| `lan_status` | `up`、`down`；尚无结果为 `unknown`，关闭或不支持探测为 `none` |
| `lan_status_code` | 探测的 HTTP 响应码，不可用时为 `0` |
| `lan_checked_at` | 最近探测时间的 ISO 字符串，没有结果时为空字符串 |

采集脚本中可以直接使用 JavaScript 模板字符串：

```js
emit({
  title: lan_name,
  text: `${lan_status} · ${lan_delay === null ? "—" : `${lan_delay} ms`}`
});
```

## 返回数据格式

内置布局支持可选的 `title` 和 `text` 字符串，其余字段按所选布局展示。字符串按纯文本渲染；内置布局不执行 HTML、自定义 CSS 或 JavaScript。指标最多展示四项，有文字时最多两项；列表和进度最多展示两项，有文字时最多一项。超出紧凑卡片空间的内容会截断或裁切，建议只返回少量简短的关键值。

指标：

```js
emit({
  title: "存储概览",
  metrics: [
    { label: "剩余空间", value: 420, unit: "GB" },
    { label: "健康磁盘", value: "4 / 4" }
  ]
});
```

列表：

```js
emit({
  title: "最近条目",
  items: [
    { label: "示例文章", detail: "简短描述", url: "https://blog.example.test/article" },
    { label: "等待任务", value: 3 }
  ]
});
```

进度：

```js
emit({
  progress: [
    { label: "下载", value: 72, max: 100, unit: "%" },
    { label: "存储已用", value: 580, max: 1000, unit: "GB" }
  ]
});
```

文字摘要：

```js
emit({ title: site.name, text: "所有计划备份均已完成。" });
```

## 自定义界面

选择「自定义界面」后，可以分别填写 HTML 结构、CSS 样式和浏览器端 JavaScript 渲染脚本。每个自定义字段最多 32 KiB。HTML 填写卡片内部的全部结构，不是完整 HTML 文档。`custom_js` 是独立的前端渲染脚本，在浏览器中读取 Go 推送的 `data` 并更新界面；数据采集逻辑和私有请求头保留在后端 `script` 中。渲染脚本可使用 `root`（卡片根 DOM 元素）、`data`（Go 推送的最新 JSON）、`site`（仅包含 `id`、`name`、`url`）和上面的系统变量。主页面的编辑和删除按钮在界面上方，请为右上角留出空间。iframe 使用固定的卡片大小，不会随内容自由增高；应让关键信息直接可见，无需滚动。

编辑器提供「青绿晨光」「午夜蓝」「暖纸简报」三套模板。选择后点击「应用样式模板」，再调整生成的 HTML、CSS 和 JavaScript；已有界面内容时需确认覆盖。模板会保留当前采集脚本、私有请求头、可见范围、刷新间隔及其他设置。优先展示返回的两项指标或列表项；两者都没有时显示网站状态和延迟。通过试运行检查，再保存生效。

HTML 文本节点和支持的属性可以使用 `${lan_name}` 占位符。支持的属性包括 `href`、`title`、`alt`、`placeholder`、`value`、`aria-label`、`aria-description` 和 `data-*`。替换结果只作为文本或属性值，不会重新解析为 HTML；`null` 替换为空，未知占位符原样保留。`script`、`style` 和 `template` 内容不会替换。界面 JavaScript 则使用原生模板字符串和 `textContent`。

以下紧凑示例可配合采集脚本 `emit({text: "所有计划备份均已完成。"});` 使用：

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

点击自定义卡片或其中的链接，会由主页面打开已配置的网站网址并记录访问；主页面提供的导航方法始终使用该地址。交互控件可在用户操作中调用 `openSite()` 请求打开同一网站。后台采集器和浏览器端 JavaScript 还提供 `lan` 便捷对象，例如 `lan.name` 和 `lan.delay`，其内容与 `lan_*`、`variables` 中的系统值相同。

渲染代码在独立、来源隔离的沙箱 iframe 内运行，不能访问仪表盘 DOM 和会话令牌。内容安全策略会限制脚本、样式、图片和连接，但不保证完全隔离网络，也不代表它可安全运行恶意代码。允许查看卡片的访客也会收到自定义渲染代码；若卡片设为公开，所有访客都能取得这些代码。不要在 HTML、CSS 或 JavaScript 中放置凭据或秘密，只让可信管理员编写采集器和渲染器。公开前同时检查采集器返回的数据及界面代码。

## 存储与失败处理

私有配置保存在 `sites.json` 旁的 `widgets.json` 中，顶层对象以固定入口 ID 为键。保存采用原子替换，在支持的系统中使用 `0600` 权限。请通过网页或 API 配置卡片；手动修改 `widgets.json` 后需重启服务。备份时将它与 `sites.json`、`visits.json` 一起保留。

`sites.json` 中的每个入口必须有固定 `id`。通过网页和 API 新增入口时会生成 ID，后续改名、移动分类或更换网址时保留 ID，手动编辑文件时也请保留。

同一网站可属于多个分类，在入口编辑器中选择所属分类即可。共享资料修改后会同步到每个分类；同一网站 ID 只有一份采集器、缓存结果和卡片配置，探测状态也共用。从某个分类删除只移除该处入口，仍有其他分类关联且前端保持连接时继续定时采集。最后一个分类关联删除后才停止采集并从结果视图移除卡片，但私有配置仍保存在 `widgets.json` 中；调用卡片配置删除接口才会移除该配置。文件中相同 ID 的网站对象必须保持字段一致。新增或更新入口必须传入包含全部目标分类的 `groups` 数组；更新和删除使用已有分类的完整 `group`、`url` 查询参数定位入口，详见 [README](../README.zh-CN.md#http-api)。

结果缓存在内存中，重启后在有前端 WebSocket 连接时重新定时采集。刷新失败会保留上次成功结果，并标为过期。修改卡片配置或入口信息会使旧缓存失效。从未采集成功时，卡片提示摘要暂不可用。错误采用通用信息，不包含脚本、凭据或上游响应详情。

## 运行限制

| 限制 | 数值 |
| --- | --- |
| 采集与试运行共用的并发数 | 2 |
| 总执行时间，含 HTTP 和序列化 | 3 秒 |
| 回溯正则表达式单次匹配 | 约 200 毫秒 |
| 每次执行的 HTTP 方法调用次数 | 4 |
| 上游响应大小 | 1 MiB |
| 脚本大小 / 返回 JSON 大小 | 各 64 KiB |
| 自定义 HTML / CSS / JavaScript 大小 | 各 32 KiB |
| 返回字符串大小 | 8,192 字节 |
| 返回数组长度 | 128 |
| 返回嵌套 / 总值数 | 12 层 / 2,048 个 |
| 私有请求头数量 | 16 |
| 私有配置文件大小 | 2 MiB |

脚本由可信管理员编写，在 LanHub 进程内的 Goja 中运行。原生操作可能使执行超时稍有延迟，也没有强制的单脚本内存上限。回溯正则表达式有独立的近似超时；Goja 可能将超时匹配视为未匹配。只有可信管理员应拥有脚本编辑权限。详见[安全说明](../SECURITY.md)。

## HTTP 接口

配置、试运行和刷新接口均需要 LanHub 管理令牌。请求体直接传配置对象：

```json
{
  "enabled": true,
  "public": false,
  "layout": "custom",
  "theme": "paper",
  "interval_seconds": 30,
  "headers": { "Authorization": "Bearer 替换为上游令牌" },
  "script": "emit({title:site.name,text:'就绪'});",
  "custom_html": "<h3 class='title'></h3><p class='state'></p>",
  "custom_css": ".state { color: green; }",
  "custom_js": "root.querySelector('.title').textContent=data.title; root.querySelector('.state').textContent=data.text;"
}
```

| 方法和路径 | 结果 |
| --- | --- |
| `GET /api/widgets` | `{widgets:{ID:view}}`；访客只能读取私有卡片的锁定状态等元数据；仅获取快照，不启用定时采集 |
| `GET /api/widgets/ws` | WebSocket，接收按权限过滤的卡片快照，并在连接期间启用定时采集 |
| `GET /api/widgets/config?id=ID` | 私有配置；未配置时返回默认值 |
| `PUT /api/widgets/config?id=ID` | 替换配置；有前端连接时按新配置采集 |
| `DELETE /api/widgets/config?id=ID` | 移除配置和缓存结果 |
| `POST /api/widgets/test?id=ID` | 使用请求中的配置试运行，不保存；返回 `{data:object}` 或 `{error:message}` |
| `POST /api/widgets/refresh?id=ID` | 安排新一轮采集，返回 HTTP 202 |

网页在同源 `/api/widgets/ws` 建立一条 `ws://` 连接，HTTPS 页面使用 `wss://`。首条文本消息为 `{"type":"subscribe","token":"..."}`，公开访问传空令牌；凭据放在消息中，不放入 URL。Go 推送 `{"widgets":{"site_id":{...}}}` 形状的快照，以固定网站 ID 为键，逐连接按权限过滤；访客看不到私有卡片的数据或渲染代码。连接先收到当前快照，缓存或卡片配置变化后继续接收更新。多个页面共用后端定时任务和数据，不会各自运行一份采集器。网页断线后自动重连，访问权限改变时重新建立对应权限的连接。使用反向代理时，请为该路径转发 WebSocket Upgrade。

卡片视图包含 `enabled`、`public`、`layout`、`theme`、`interval_seconds`、`locked`、`stale`，以及可选的 `data`、`error`、`updated_at`。`layout: "custom"` 的未锁定视图还包含 `custom_html`、`custom_css` 和 `custom_js`；公开自定义卡片对所有访客均未锁定。锁定视图不包含数据和自定义界面字段。试运行执行失败时，HTTP 200 响应中包含 `error`；配置无效返回 HTTP 400，并发槽位忙时返回 HTTP 429。

## MCP 编辑

通过 `-mcp-write` 或 `LANHUB_MCP_WRITE=true` 启用信息卡片管理，HTTP MCP 还需要管理令牌。默认只读模式不会注册这些私有工具，包括配置读取和脚本试运行。先用 `list_sites` 或 `search_sites` 获取网站的固定 `id`。

| 工具 | 参数及行为 |
| --- | --- |
| `get_widget_config` | `{id}`：读取包含私有请求头的完整配置；未保存过卡片时返回编辑器默认值 |
| `update_widget_config` | `{id,config:{...}}`：校验并保存局部更新，保留未提交字段 |
| `test_widget` | `{id,config?:{...}}`：使用已保存配置及可选的临时覆盖项试运行，不保存配置或缓存结果 |
| `delete_widget_config` | `{id}`：删除卡片配置与缓存，保留导航入口 |
| `refresh_widgets` | `{}`：安排已启用卡片的新一轮采集 |

例如，调用 `update_widget_config` 修改采集脚本，并保留私有请求头和现有界面：

```json
{
  "id": "s_replace_with_site_id",
  "config": {
    "script": "const status=http.getJSON('/api/status'); emit({title:lan_name,metrics:[{label:'任务',value:status.count}]});"
  }
}
```

单独修改 CSS 时，向同一工具提交：

```json
{
  "id": "s_replace_with_site_id",
  "config": { "custom_css": ".summary { height:100%; padding:16px; color:#e3eefb; background:#182338; }" }
}
```

`custom_html` 和 `custom_js` 使用相同的局部更新格式。空字符串清除对应界面字段，`headers:{}` 显式清除私有请求头；新卡片的未提交字段使用编辑器默认值。保存前可以向 `test_widget` 传相同的可选 `config` 覆盖项试运行，沿用 HTTP 预览的执行限制和共用并发槽位。保存后，有前端连接时会按新配置采集，完成后由 Go 推送给各个有权限的页面。
