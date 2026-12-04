# LanHub

[English](README.md) · [MCP 协议](https://modelcontextprotocol.io/) · [问题反馈](https://github.com/cdle/lanhub/issues)

LanHub 是一个轻量、自托管的内网服务导航页，提供响应式网页、服务健康探测、按访问次数排序的快捷入口，以及可选的 MCP 接口。

![LanHub 中文界面，使用通用示例服务](docs/images/dashboard-zh-CN.png)

## 功能

- 按分类整理入口并搜索，同一网站可同时属于多个分类，内置中英文界面。
- 直接拖拽整个分类和卡片并保存顺序，支持触屏长按拖动和键盘操作。
- 使用有界工作池探测 HTTP/HTTPS 服务。低于 500 的 HTTP 状态码视为可访问；默认校验证书，只有明确设置 `insecure_skip_verify` 才会跳过校验，适用于受信任的私有网络。
- 按访问次数排列快捷入口，并将计数保存在配置文件旁。
- 在入口中显示紧凑的信息卡片，后端采集与前端渲染脚本分离，支持私有认证头，并在前端连接期间通过 WebSocket 共享更新。
- 自动重新加载有效的配置修改。
- 支持 Streamable HTTP 和 stdio 两种 MCP 传输。默认只读，写操作需显式开启。
- 可作为单个 Go 程序、Docker Compose 容器或 systemd 服务运行。

## 快速开始

安装 Go 1.25 或更新版本：

```sh
git clone https://github.com/cdle/lanhub.git
cd lanhub
cp examples/sites.json sites.json
go run ./cmd/lanhub -config sites.json
```

打开 <http://127.0.0.1:8080>。示例使用保留的 `.test` 域名，请替换成自己的服务地址。默认只监听本机回环地址。若需供局域网设备访问，可设置 `LANHUB_ADDR=0.0.0.0:8080`，并通过 `LANHUB_ALLOWED_HOSTS` 配置客户端使用的 DNS 主机名。

### 预编译程序

从 [Releases](https://github.com/cdle/lanhub/releases) 下载对应系统与架构的文件，并将其 SHA-256 摘要与 `SHA256SUMS` 对照。Linux/macOS 使用 `.tar.gz`，Windows 使用 `.zip`。新发布包包含程序、中英 README、示例配置、部署文件、截图和许可证。

Linux/macOS 在发布包解压目录执行：

```sh
cp examples/sites.json sites.json
# 将示例服务地址改成自己的地址。
./lanhub -check -config sites.json
./lanhub -config sites.json
```

Windows PowerShell 使用 `Copy-Item examples/sites.json sites.json`，再执行 `./lanhub.exe -check -config sites.json` 和 `./lanhub.exe -config sites.json`。

## 配置

`sites.json` 是 JSON 对象，包含 `title`、可选的 `subtitle`、`interval`、`timeout`、可选的 `insecure_skip_verify` 和 `groups`。每个分类包含 `name`、`sites`；每个入口必须包含 `id`、`name`、`url`，以及可选的 `desc`、`icon`、字符串数组 `tags`、`monitor`。

配置文件中的每个入口必须有固定 `id`，由 1–64 个英文字母、数字、下划线或连字符组成。通过网页和 API 新增入口时会生成 ID，修改名称、分类或网址时保留原 ID。手动编辑文件时也请保留 ID，以维持信息卡片的关联。

入口编辑器可以为同一网站勾选多个分类。同一 ID 共用网站资料、探测状态、采集缓存和卡片配置；从任一分类编辑，其他分类中的入口同步更新。从某个分类删除只移除该处关联，最后一个分类关联删除后，网站才从仪表盘消失。文件中应在各分类的 `sites` 数组内放置相同 ID、字段完全一致的网站对象；相同 ID 的字段不一致会校验失败。ID 不同的入口视为独立网站，即使网址相同也不会自动合并。

解锁后，拖拽顶部分类或左侧索引可调整两处共用的分类顺序；在分类内拖拽整张卡片可调整该分类的卡片顺序。触屏短暂长按分类或卡片后拖动，普通滑动仍可滚动页面。键盘聚焦分类或卡片后，按 Alt+方向键移动。顺序对所有访客生效，重启后仍保留。遇到并发修改时会提示并重新读取当前顺序。

时间间隔和超时可以使用 `30s` 这样的 Go 时长字符串，也可以使用秒数数字。入口支持 HTTP(S) 及 SMB、SSH、RDP、VNC、FTP、RTSP 等常见内网协议；只有 HTTP(S) 会执行在线探测。设置 `monitor: false` 可关闭该入口的探测。

配置修改会校验后原子写入。外部有效修改通常在三秒内加载。每个数据目录只允许一个 LanHub 实例，包括只读 stdio 实例。其他客户端请通过 HTTP MCP 连接到运行中的实例，或者为独立进程使用单独的数据目录。关闭服务后，数据目录中的 `.lanhub.lock` 文件会保留。外部编辑器不参与进程锁，请完成文件编辑后再通过 API 修改。

默认巡检间隔为 `30s`，允许范围为 `5s`–`24h`；默认超时为 `3s`，必须大于零且不超过 `60s`。分类名不能重复，同一分类内的 URL 不能重复。文件上限为 4 MiB，未知字段会报错，便于发现拼写错误。详见 [examples/sites.json](examples/sites.json)。

启动或重新加载前可执行 `lanhub -check -config /path/to/sites.json`。配置有效时成功退出，否则返回错误。它不会启动 HTTP/MCP、探测服务、加载访问记录、获取目录锁或写入数据，因此也可以检查运行中实例的配置。

## 信息卡片

解锁管理权限后，编辑已有入口，点击「信息卡片」。启用卡片，选择指标、列表、进度、文字摘要或自定义界面，再编写采集脚本。「试运行」可在保存前预览效果。所有导航卡片保持原有的紧凑尺寸，内置摘要会截断超出空间的内容。自定义界面可接管卡片内部的名称、图标、状态和地址，编辑与删除按钮仍由 LanHub 保留。

自定义界面可以从「青绿晨光」「午夜蓝」「暖纸简报」三套模板开始，再分别编辑 HTML、CSS 和 JavaScript。应用模板会替换这三个字段，采集脚本、私有请求头、可见范围和刷新间隔保留当前值。MCP 写入模式同样支持读取、局部修改和试运行卡片配置。

后端采集脚本由 Go 在服务器中执行，使用 `http.getJSON("/api/status")` 读取入口所在 HTTP(S) 站点的数据，通过私有请求头提供认证，再调用 `emit(data)` 将最终对象提交给 Go。Go 缓存结果并推送给已连接页面，独立的前端脚本使用 `data` 和 `root` 渲染界面。采集器和自定义渲染脚本还可使用 `lan_name`、`lan_url`、`lan_status`、`lan_delay` 等系统变量；自定义 HTML 支持按文本安全替换的 `${lan_name}` 占位符。HTML、CSS 和 JavaScript 界面在沙箱 iframe 中运行，只接收展示数据与系统值，不能访问仪表盘 DOM 或管理令牌。界面代码只应由可信管理员编写。卡片默认解锁后可见，选择「所有访客可见」会公开展示数据和自定义界面代码，发布前请检查两者。采集凭据和采集脚本保存在私有 `widgets.json` 中，不会出现在仪表盘视图中。

脚本和自定义界面示例、数据格式、接口和运行限制见[信息卡片指南](docs/widgets.zh-CN.md)。备份时请一起保存 `sites.json`、`visits.json` 和 `widgets.json`。摘要缓存在内存中，至少有一个前端 WebSocket 连接时才执行定时采集，重启后也在前端连接时恢复。

卡片刷新间隔默认为 30 秒，允许 1 至 86,400 秒。多个页面共用每个网站的一份采集器，Go 按连接权限过滤推送内容；最后一个连接断开后停止定时采集并取消正在执行的自动采集。试运行和手动刷新仍可独立执行。探测为离线的网站显示灰色蒙版，恢复在线后自动去除；未监测和等待探测的入口不变灰。

## 访问控制

未配置 `LANHUB_TOKEN` 时，HTTP 管理操作为只读。设置高强度随机令牌后，才能编辑入口、手动发起巡检和清零访问次数。网页解锁时输入令牌，令牌仅保存在当前浏览器会话。请求可使用 `X-LanHub-Token` 或 `Authorization: Bearer <token>`。网页点击入口所需的访问计数接口无需令牌。

```sh
export LANHUB_TOKEN='替换为高强度随机令牌'
export LANHUB_ALLOWED_HOSTS='lanhub.example.test'
go run ./cmd/lanhub -config sites.json -addr 0.0.0.0:8080
```

IP 地址和 `localhost` 可直接作为 Host；DNS 主机名需加入 `LANHUB_ALLOWED_HOSTS`。服务会校验请求来源并设置浏览器安全响应头。请将管理接口限制在可信网络或配置正确的私有反向代理后，不要通过公网明文 HTTP 传递管理令牌。

鼠标悬浮或键盘聚焦入口时显示铅笔（编辑）和垃圾桶（删除）图标，触屏设备上按钮始终可见。悬停提示和无障碍名称随界面语言切换。未解锁时点击操作会提示输入令牌，验证后继续刚才选定的操作；删除仍需二次确认。语言按钮可切换简体中文和英文，选择保存在当前浏览器中。

## HTTP API

- `GET /api/data`：仪表盘数据及当前写入权限状态。
- `GET /healthz`：健康检查，返回 `ok`。
- `POST /api/visits`：记录已配置入口的访问次数。
- `POST /api/check`：发起一轮探测（需要令牌）。
- `POST /api/sites`、`PUT /api/sites`、`DELETE /api/sites`：管理入口（需要令牌）。
- `PUT /api/order`：携带当前配置哈希，保存完整的分类顺序或分类内卡片顺序（需要令牌）。
- `DELETE /api/visits?url=...`：清零已配置入口的访问计数（需要令牌）。
- `GET /api/widgets`：读取缓存摘要，按可见范围和当前令牌过滤；不会启动定时采集。
- `GET /api/widgets/ws`：WebSocket 卡片更新，按可见范围过滤；首条消息发送 `{"type":"subscribe","token":"…"}`，公开视图使用空令牌。
- `GET`、`PUT`、`DELETE /api/widgets/config?id=...`：读取、替换或移除卡片的私有配置（需要令牌）。
- `POST /api/widgets/test?id=...`、`POST /api/widgets/refresh?id=...`：试运行脚本或安排刷新（需要令牌）。

新增或更新入口必须提供 `name`、`url` 和 `groups` 数组；数组包含 1–64 个非空分类名，例如 `groups: ["服务", "常用"]`。可选字段为 `desc`、`icon`、字符串数组 `tags`、`monitor`。更新会替换全部分类关联与可编辑资料，并保留网站 ID。更新和删除时，请在查询参数中用已有分类的完整 `group` 与 `url` 定位入口。删除只移除该分类关联；最后一个分类关联删除后，网站才被移除。

```json
{
  "name": "存储",
  "url": "https://storage.example.test/",
  "groups": ["服务", "常用"],
  "tags": ["文件", "备份"]
}
```

## MCP

默认通过 `-mcp http` 在 `/mcp` 提供 Streamable HTTP 接口。设置 `-mcp off` 可关闭。若设置了 `LANHUB_TOKEN`，所有 HTTP MCP 请求都需在 Bearer 或 `X-LanHub-Token` 请求头中提供令牌。

默认只读工具：`list_sites`、`search_sites`、`get_status`。资源：`lanhub://dashboard` 和 `lanhub://config`。状态查询读取缓存结果，不会发起网络探测。

通过 `-mcp-write` 或 `LANHUB_MCP_WRITE=true` 显式启用管理工具。HTTP 写模式启动时必须配置 `LANHUB_TOKEN`。入口与访问工具为 `add_site`、`update_site`、`delete_site`、`check_sites`、`record_visit`、`reset_visits`；信息卡片工具为 `get_widget_config`、`update_widget_config`、`test_widget`、`delete_widget_config`、`refresh_widgets`。读取私有配置和试运行脚本也需要写入模式。`add_site` 和 `update_site` 均需传入包含全部目标分类的 `groups` 数组与 `site` 对象；`update_site` 还需用原 `group`、`url` 定位网站。`delete_site` 使用同样的 `group`、`url`，只移除该分类关联。局部修改采集脚本和 CSS 的示例见[卡片 MCP 说明](docs/widgets.zh-CN.md#mcp-编辑)。

本地 MCP 客户端以子进程方式启动 LanHub 时，可选 stdio：

```sh
lanhub -mcp stdio -config /path/to/sites.json
```

stdio 以本地进程访问权限作为边界。若在 stdio 模式显式启用 `-mcp-write`，本地 MCP 客户端无需 HTTP 令牌即可修改配置和访问记录。stdio 会取得数据目录锁；若 HTTP 服务已占用同一目录，请使用 HTTP MCP。

## Docker Compose

```sh
mkdir -p data
cp examples/sites.json data/sites.json
# 按实际情况修改 data/sites.json。
LANHUB_UID="$(id -u)" LANHUB_GID="$(id -g)" \
  LANHUB_TOKEN='替换为高强度随机令牌' docker compose up -d --build
```

请以 `data` 目录所有者的身份执行命令。Compose 使用传入的 UID/GID，使程序能够创建锁和访问记录文件，并原子替换配置。后续运行 Compose 时应传入相同值，或将 `LANHUB_UID`、`LANHUB_GID` 保存到本地 `.env` 文件；默认值为 `1000:1000`。单独运行镜像时，默认使用非 root 的 `lanhub` 用户，挂载目录需允许该用户写入。

Compose 默认只将网页发布到本机 `127.0.0.1:8080`。只有确实需要其他设备访问时才更改监听地址，并为实际使用的 DNS 主机名配置 `LANHUB_ALLOWED_HOSTS`。挂载的 `data` 目录用于保存 `sites.json`、`visits.json` 和私有 `widgets.json`。

## 构建

```sh
go build -trimpath -ldflags "-s -w -X github.com/cdle/lanhub/internal/app.Version=$(git describe --tags --always --dirty)" -o lanhub ./cmd/lanhub
./lanhub -version
```

`make build VERSION=v0.3.0` 会生成 `bin/lanhub`。Docker 构建支持 `VERSION` 构建参数。编译和运行 LanHub 均不需要 Node.js 或 Python。

## 命令行参考

| 参数 | 环境变量 | 默认值 |
| --- | --- | --- |
| `-addr` | `LANHUB_ADDR` | `127.0.0.1:8080` |
| `-config` | `LANHUB_CONFIG` | `sites.json` |
| `-mcp` | `LANHUB_MCP` | `http`，可选 `http`、`stdio`、`off` |
| `-mcp-write` | `LANHUB_MCP_WRITE` | `false`，环境变量设为 `true` 才启用 |
| `-allowed-hosts` | `LANHUB_ALLOWED_HOSTS` | 空；默认接受 IP 地址和 `localhost` |
| — | `LANHUB_TOKEN` | 空；HTTP 管理操作只读 |
| `-check` | — | 校验配置后退出 |
| `-version` | — | 输出构建版本后退出 |

命令行参数覆盖对应环境变量。使用 `lanhub -help` 查看用法。

## 部署与维护

详见 [systemd、备份与排错指南](docs/deployment.zh-CN.md)、[服务单元](deploy/lanhub.service)和[环境变量示例](deploy/lanhub.env.example)。服务模板使用独立账号，启动前校验配置，并将写入范围限制在数据目录。

## 开发与发布

使用 Go 1.25+、Node.js 20+ 执行检查，发布打包另需 Python 3。在源码目录执行：

```sh
make check build
npm ci
npx playwright install chromium
npm run test:browser
python3 scripts/release.py --version v0.3.0
python3 scripts/verify_release.py
```

`make check` 执行 Go 竞态测试、vet、JavaScript 语法检查、文档本地链接检查、翻译覆盖检查和示例配置校验。浏览器测试使用本地测试数据，覆盖令牌流程、编辑竞态、探测设置保留及中英文桌面和移动端布局。Linux 可用 `npx playwright install --with-deps chromium` 安装浏览器及系统依赖。

发布脚本为 Linux、macOS、Windows 的 amd64 和 arm64 交叉编译，打包运行示例及文档，并生成 `dist/SHA256SUMS`。可重复传入 `--target OS/ARCH` 选择目标。CI 检查改动；推送 `v*` 标签后，流程会先验证和执行浏览器测试，再发布压缩包。详见[贡献指南](CONTRIBUTING.md)。

## 许可证

MIT，详见 [LICENSE](LICENSE)。

另见[贡献指南](CONTRIBUTING.md)、[安全说明](SECURITY.md)和[更新日志](CHANGELOG.md)。
