# Security

LanHub is intended for trusted private networks. The dashboard and configuration API expose configured service names, addresses, and cached health. Do not put credentials or secret query strings in service URLs. An administrative token protects writes, not the public dashboard.

Without `LANHUB_TOKEN`, administrative HTTP writes are disabled. Public visit recording remains enabled for configured links. Setting a token also protects all HTTP MCP requests. Enable MCP mutation tools only when needed with `-mcp-write`; local stdio write mode trusts the user running the subprocess.

Use TLS at a trusted reverse proxy when carrying tokens across an untrusted network. Add the proxy's public DNS hostname to `LANHUB_ALLOWED_HOSTS`. Preserve the original Host and Origin headers. Restrict dashboard access at the network or reverse-proxy layer when the directory itself is sensitive.

Health checks make server-side HTTP(S) requests to configured addresses and follow a limited number of redirects. Anyone permitted to edit sites can direct those probes toward services reachable by the LanHub process. Only grant write access to trusted operators. TLS verification is enabled by default; `insecure_skip_verify` disables it globally and should only be used deliberately on a trusted network.

One process owns each data directory through an OS file lock. Give that process write access to the directory and protect configuration, visits, and token environment files with appropriate filesystem permissions. Back up data before upgrades.

If you find a vulnerability, use GitHub's private vulnerability reporting feature if enabled. Otherwise open a minimal issue asking the maintainer for a private reporting channel; do not publish exploit details, secrets, or private infrastructure information in a public issue.
