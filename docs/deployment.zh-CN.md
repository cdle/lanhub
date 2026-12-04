# LanHub 部署与维护

[English](deployment.md) · [README](../README.zh-CN.md)

## Debian/Ubuntu 的 systemd 部署

在发布包解压目录执行。若从源码构建，先运行 `make build`，安装命令中的程序来源改成 `bin/lanhub`。

```sh
sudo useradd --system --user-group --home-dir /var/lib/lanhub --shell /usr/sbin/nologin lanhub
sudo install -m 0755 lanhub /usr/local/bin/lanhub
sudo install -d -o lanhub -g lanhub -m 0700 /var/lib/lanhub
sudo install -o lanhub -g lanhub -m 0600 examples/sites.json /var/lib/lanhub/sites.json
sudo install -d -m 0755 /etc/lanhub
sudo install -m 0600 deploy/lanhub.env.example /etc/lanhub/lanhub.env
sudo install -m 0644 deploy/lanhub.service /etc/systemd/system/lanhub.service
sudoedit /var/lib/lanhub/sites.json /etc/lanhub/lanhub.env
sudo systemctl daemon-reload
sudo systemctl enable --now lanhub.service
sudo systemctl status lanhub.service
```

账号只需创建一次。[服务单元](../deploy/lanhub.service)以 `lanhub` 用户运行，启动前校验配置，将可写范围限制到 `/var/lib/lanhub`。[环境变量示例](../deploy/lanhub.env.example)默认监听回环地址。请按部署需要设置监听地址、允许的 DNS 主机名和可选令牌。修改环境变量文件后需重启服务；有效的站点配置修改会自动加载。

## 备份与升级

将 `sites.json`、同目录的 `visits.json` 和私有 `widgets.json` 一同保留。需要一致备份时，先停止 LanHub，复制后再启动。包含令牌的环境变量文件应单独备份并限制读取权限。不要将这些私有文件放入 Git 或发布包。摘要结果缓存在内存中，前端 WebSocket 连接后恢复采集；脚本和认证头持久保存在 `widgets.json`。

升级前保留当前程序，并备份数据和环境变量设置。停止服务，安装新程序，执行 `lanhub -check -config /var/lib/lanhub/sites.json`，再启动。核对 `lanhub -version`、服务状态及 `/healthz`。保留自己的配置，不要用 `examples/sites.json` 覆盖。需要回退时，停止服务后恢复旧程序和备份，保留服务用户所有权与目录写权限。

`sites.json` 中的每个入口必须有固定 `id`，修改名称、网址或分类关联时请保留。`widgets.json` 中的采集脚本使用 `emit(data)` 提交结果。`-check` 只校验站点配置，不写入数据，也不会校验私有卡片配置。

## 排错

- **启动失败：**执行 `journalctl -u lanhub.service -n 50 --no-pager`，并用 `sudo -u lanhub /usr/local/bin/lanhub -check -config /var/lib/lanhub/sites.json` 校验配置。
- **目录锁：**停止占用目录的另一实例或使用 HTTP MCP。实例运行时不要删除 `.lanhub.lock`；文件保留不代表仍有进程持锁。
- **通过 DNS 主机名访问出现 403：**将其加入 `LANHUB_ALLOWED_HOSTS`。反向代理应保留原始 Host 请求头，页面与 API 必须同源。
- **无法保存：**检查令牌和服务用户对目录的写权限，而不只是 `sites.json`；原子替换、进程锁和访问记录持久化都需要目录权限。
- **在线状态：**低于 500 的响应算作可访问，包括登录提示；超时、证书校验失败和连接失败算作离线。探测错误使用固定描述，避免嵌套错误中的 URL 凭据被公开。只有 HTTP(S) 会被探测；编辑其他协议时保留原始 `monitor` 偏好。
- **修改令牌：**更新私有环境变量文件并重启服务。浏览器需使用新令牌重新解锁，原会话中的旧令牌不再拥有写入权限。
