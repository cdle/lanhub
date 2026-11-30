# LanHub

[English](README.md) · [MCP 协议](https://modelcontextprotocol.io/) · [问题反馈](https://github.com/cdle/lanhub/issues)

LanHub 是一个轻量、自托管的内网服务导航页，提供响应式网页、服务健康探测、按访问次数排序的快捷入口，以及可选的 MCP 接口。

![LanHub 中文界面，使用通用示例服务](docs/images/dashboard-zh-CN.png)

## 功能

- 按分类整理入口并搜索，内置中英文界面。
- 使用有界工作池探测 HTTP/HTTPS 服务。低于 500 的 HTTP 状态码视为可访问；默认校验证书，只有明确设置 `insecure_skip_verify` 才会跳过校验，适用于受信任的私有网络。
- 按访问次数排列快捷入口，并将计数保存在配置文件旁。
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

## 配置

`sites.json` 是 JSON 对象，包含 `title`、可选的 `subtitle`、`interval`、`timeout`、可选的 `insecure_skip_verify` 和 `groups`。每个分类包含 `name`、`sites`；每个入口包含 `name`、`url`，以及可选的 `desc`、`icon`、`tags`、`monitor`。

时间间隔和超时可以使用 `30s` 这样的 Go 时长字符串，也可以使用秒数数字。入口支持 HTTP(S) 及 SMB、SSH、RDP、VNC、FTP、RTSP 等常见内网协议；只有 HTTP(S) 会执行在线探测。设置 `monitor: false` 可关闭该入口的探测。

配置修改会校验后原子写入。外部有效修改通常在三秒内加载。每个数据目录只允许一个 LanHub 实例，包括只读 stdio 实例。其他客户端请通过 HTTP MCP 连接到运行中的实例，或者为独立进程使用单独的数据目录。关闭服务后，数据目录中的 `.lanhub.lock` 文件会保留。外部编辑器不参与进程锁，请完成文件编辑后再通过 API 修改。

## 访问控制

未配置 `LANHUB_TOKEN` 时，HTTP 管理操作为只读。设置高强度随机令牌后，才能编辑入口、手动发起巡检和清零访问次数。网页解锁时输入令牌，令牌仅保存在当前浏览器会话。请求可使用 `X-LanHub-Token` 或 `Authorization: Bearer <token>`。网页点击入口所需的访问计数接口无需令牌。

```sh
export LANHUB_TOKEN='替换为高强度随机令牌'
export LANHUB_ALLOWED_HOSTS='lanhub.example.test'
go run ./cmd/lanhub -config sites.json -addr 0.0.0.0:8080
```

IP 地址和 `localhost` 可直接作为 Host；DNS 主机名需加入 `LANHUB_ALLOWED_HOSTS`。服务会校验请求来源并设置浏览器安全响应头。请将管理接口限制在可信网络或配置正确的私有反向代理后，不要通过公网明文 HTTP 传递管理令牌。

## HTTP API

- `GET /api/data`：仪表盘数据及当前写入权限状态。
- `GET /healthz`：健康检查，返回 `ok`。
- `POST /api/visits`：记录已配置入口的访问次数。
- `POST /api/check`：发起一轮探测（需要令牌）。
- `POST /api/sites`、`PUT /api/sites`、`DELETE /api/sites`：管理入口（需要令牌）。
- `DELETE /api/visits?url=...`：清零已配置入口的访问计数（需要令牌）。

站点 JSON 字段为 `group`、`name`、`url`，以及可选的 `desc`、`icon`、逗号分隔的 `tags`、`monitor`。更新和删除时，请在查询参数中传入原始 `group` 与 `url`；名称可能重复时不要使用仅按名称匹配的旧式选择方式。

## MCP

默认通过 `-mcp http` 在 `/mcp` 提供 Streamable HTTP 接口。设置 `-mcp off` 可关闭。若设置了 `LANHUB_TOKEN`，所有 HTTP MCP 请求都需在 Bearer 或 `X-LanHub-Token` 请求头中提供令牌。

默认只读工具：`list_sites`、`search_sites`、`get_status`。资源：`lanhub://dashboard` 和 `lanhub://config`。状态查询读取缓存结果，不会发起网络探测。

通过 `-mcp-write` 或 `LANHUB_MCP_WRITE=true` 显式启用六个写工具：`add_site`、`update_site`、`delete_site`、`check_sites`、`record_visit`、`reset_visits`。HTTP 写模式启动时必须配置 `LANHUB_TOKEN`。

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

Compose 默认只将网页发布到本机 `127.0.0.1:8080`。只有确实需要其他设备访问时才更改监听地址，并为实际使用的 DNS 主机名配置 `LANHUB_ALLOWED_HOSTS`。挂载的 `data` 目录用于保存 `sites.json` 和 `visits.json`。

## 构建

```sh
go build -trimpath -ldflags "-s -w -X github.com/cdle/lanhub/internal/app.Version=$(git describe --tags --always --dirty)" -o lanhub ./cmd/lanhub
./lanhub -version
```

可用参数：`-addr`、`-config`、`-mcp http|stdio|off`、`-mcp-write`、`-allowed-hosts`、`-version`。对应环境变量包括 `LANHUB_ADDR`、`LANHUB_CONFIG`、`LANHUB_MCP`、`LANHUB_MCP_WRITE` 和 `LANHUB_ALLOWED_HOSTS`。为迁移保留了 `SITEMAP_ADDR`、`SITEMAP_CONFIG` 和 `SITEMAP_TOKEN` 别名。

## 许可证

MIT，详见 [LICENSE](LICENSE)。

另见[贡献指南](CONTRIBUTING.md)、[安全说明](SECURITY.md)和[更新日志](CHANGELOG.md)。
