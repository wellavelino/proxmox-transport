# Security

`proxmox-transport` holds Proxmox VE API tokens and drives `pct`, `qm`, and `vzdump` over SSH with root or passwordless `sudo` access on Proxmox hosts, so leaks of credentials, unintended host mutations, or unsafe archive handling are vulnerabilities.

## Reporting

Report vulnerabilities privately through GitHub's private vulnerability reporting: the **Report a vulnerability** button on this repository's **Security** tab. Do not open a public issue, and there is no email address for reports.

## Known caveats

- **`insecure: true`**: disables TLS certificate verification for that Proxmox host while still sending `PVEAPIToken` in the `Authorization` header. Prefer a valid certificate (or trust your private/tailnet CA in the system trust store) instead of `insecure: true`.
- **Guests with untrusted code**: `move` streams a `vzdump` archive from the source host, checks it with `zstd -t`, and restores it on the target host with `pct restore` / `qmrestore`. Do not move untrusted guests onto hosts holding trusted workloads without reviewing the host/storage isolation model.

## Supported versions

Only the latest `main` is supported; fixes land there.
