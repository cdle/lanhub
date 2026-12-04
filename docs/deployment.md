# Deploying and maintaining LanHub

[简体中文](deployment.zh-CN.md) · [README](../README.md)

## systemd on Debian/Ubuntu

Run these commands from an extracted release directory. When building from source, first run `make build` and use `bin/lanhub` as the binary source in the install command.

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

Create the account only once. The [unit](../deploy/lanhub.service) runs as `lanhub`, checks configuration before startup, and limits writes to `/var/lib/lanhub`. The [environment example](../deploy/lanhub.env.example) defaults to loopback. Configure the listener, allowed DNS names, and optional token for your deployment. Restart after changing the environment file; valid configuration edits reload automatically.

## Backup and upgrade

Keep `sites.json`, the adjacent `visits.json`, and private `widgets.json` together. Stop LanHub before copying them for a consistent backup, then restart it. Back up the environment file containing the token separately with restricted permissions. Do not put these private files in Git or release archives. Summary results are cached in memory and collection resumes when a dashboard WebSocket connects; scripts and authentication headers persist in `widgets.json`.

Before upgrading, keep the current binary and back up data and environment settings. Stop the service, install the new binary, run `lanhub -check -config /var/lib/lanhub/sites.json`, and restart. Check `lanhub -version`, service status, and `/healthz`. Preserve your configuration instead of replacing it with `examples/sites.json`. To roll back, stop the service and restore the previous binary and backup; retain service-user ownership and directory write permission.

Every site in `sites.json` requires a stable `id`; keep it when editing names, URLs, or category memberships. Collectors in `widgets.json` submit their output with `emit(data)`. `-check` validates the site configuration without writing data; it does not validate private widget configuration.

## Troubleshooting

- **Startup failure:** run `journalctl -u lanhub.service -n 50 --no-pager` and `sudo -u lanhub /usr/local/bin/lanhub -check -config /var/lib/lanhub/sites.json`.
- **Directory lock:** stop the other instance or use HTTP MCP. Do not remove `.lanhub.lock` while an instance is running. The persistent file alone does not mean a process still owns the lock.
- **403 for a DNS hostname:** add it to `LANHUB_ALLOWED_HOSTS`. A reverse proxy should preserve the original Host header; page and API must use the same origin.
- **Cannot save:** verify the token and the service user's write access to the directory, not just `sites.json`. Atomic replacement, locking, and visit persistence all require directory access.
- **Availability status:** responses below 500 count as reachable, including login prompts. Timeouts, certificate failures, and connection failures count as down. Probe errors use fixed descriptions so nested transport errors cannot publish embedded URL credentials. Only HTTP(S) links are probed; editing other protocols preserves the stored `monitor` preference.
- **Token change:** update the private environment file and restart. Unlock again with the new token; an old browser-session token no longer grants access.
