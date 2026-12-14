<p align="center"><img src="docs/assets/icon.svg" alt="proxmox-transport icon: a rocket-powered Proxmox-orange shipping container arcing from a stopped source server to an active target server" width="128" height="128"></p>

<h1 align="center">proxmox-transport</h1>

<p align="center"><b>Move and prune LXC containers and VMs between standalone Proxmox VE hosts.</b><br>
Proxmox API · SSH · one binary, no cluster required</p>

`proxmox-transport` moves LXC containers (`pct`) and QEMU VMs (`qm`) between standalone (non-clustered) Proxmox VE hosts over SSH + the Proxmox HTTP API, keeping MAC addresses and verifying `vzdump` archives before restoring.

Extracted from [`province`](https://github.com/wellavelino/province) (issue #43) so `province` can stay focused on fast throwaway Incus environments while Proxmox guest transport lives here.

## How it works

1. **Preflight (read-only).** Checks both hosts' API tokens, finds the guest (`lxc` or `qemu`), verifies the target VMID is free (suggesting the next free ID across configured hosts if taken), checks network bridges and target storage capacity, verifies SSH/sudo access on both hosts, estimates dump size against `dump_dir` free space (and combined space when target storage shares a filesystem with `dump_dir`), and warns on host-bound passthrough config (`devN`, `usbN`, `hostpciN`, `lxc.*`).
2. **Stop source (if running).** Cleanly shuts down a running guest (`ShutdownTimeout` 120 s) so both copies never run at once.
3. **Stream & verify.** Pipes `vzdump <vmid> --stdout --mode stop --compress zstd` over SSH into `<dump_dir>/vzdump-...` on the target (`umask 077`), then runs `zstd -t` on the target before touching any guest config.
4. **Restore & lock source.** Runs `pct restore` / `qmrestore` on the target (preserving the MAC address from the archive), sets `--onboot 0` on the source copy as a stopped rollback, and deletes the temporary dump file.
5. **Optional start.** With `--start`, boots the restored guest on the target only after `--onboot 0` succeeded on the source. Once satisfied with the copy, remove the stopped source with `proxmox-transport prune`.

## What you need

- **Go 1.27.5 or later** (see `go.mod`) to install or build.
- **SSH access** to each Proxmox VE host as `root` or a user with passwordless `sudo` (`sudo: true`), reachable via `~/.ssh/config` aliases or hostnames; `zstd` installed on the hosts.
- **A Proxmox VE API token** per host (or shared across hosts) with read-only audit privileges: `VM.Audit`, `Datastore.Audit`, `Sys.Audit`, and `SDN.Audit` (mutations run over SSH).

## Install

```sh
go install github.com/wellavelino/proxmox-transport/cmd/proxmox-transport@latest
```

## Usage

```sh
export PROXMOX_TRANSPORT_CONFIG=~/infra/proxmox.yaml
export PROXMOX_VE_API_TOKEN='user@realm!tokenid=secret'

proxmox-transport move 105 --from pve1 --to pve2 --start --yes
proxmox-transport prune 105 --host pve1 --yes
```

## Config

```yaml
# vmid_start: 100            # optional (100..999999000): lowest VMID suggested or picked on conflict
hosts:
  - name: pve1               # what --from, --to and --host take
    node: pve1               # the Proxmox node name
    endpoint: https://pve1.example:8006
    ssh: pve1                # ssh destination; an ~/.ssh/config alias works
    # sudo: true             # run pct/qm/vzdump/zstd/df/rm/pvesm/lvs/zfs through sudo -n
    # insecure: true         # skip TLS verification of the API (see SECURITY.md / Carry-over TODOs)
    # dump_dir: /var/lib/vz/dump
    # token_env: PROXMOX_VE_API_TOKEN   # each standalone host can have its own token
  - { name: pve2, node: pve2, endpoint: "https://pve2.example:8006", ssh: pve2 }
```

Pass the config path with `--config <path>` or `PROXMOX_TRANSPORT_CONFIG`. Unknown keys are refused, so a `province` site file does not load here: keep Proxmox hosts in their own file.

## Commands

Every command accepts `--json` (prints one JSON document on stdout, or `{"error":"…","code":"refused|preflight|failed"}`) and `--config <file>`.

Exit codes: `0` ok, `2` refused/usage/preflight before any change (missing `--yes`, invalid flags/args, bad config, failed preflight), `1` failed after changes may have started.

| Command | What it does |
|---|---|
| `move <vmid> --from <host> --to <host> [--to-vmid id] [--storage s] [--start] --yes` | Runs preflight, stops source if running, streams `vzdump` over SSH, verifies `zstd -t`, restores on target (`--storage` defaults to source primary storage; `--to-vmid` defaults to `<vmid>`), sets `onboot=0` on source, deletes dump, and optionally starts target (`--start`). |
| `prune <vmid> --host <host> [--force] --yes` | Deletes the stopped rollback copy left by a move (`pct\|qm destroy --purge`). Refuses unless the guest is `stopped`, has `onboot=0`, has no `protection=1` or `lock`, and (unless `--force`) a guest of the same name exists on another configured host. |
| `--version` | Prints the module version (or `devel <commit>`). |

## Secrets

API tokens come only from environment variables (`PROXMOX_VE_API_TOKEN` by default, or each host's `token_env`) in `user@realm!tokenid=secret` format. A central redactor scrubs both the full token and the bare secret after `=` from stdout, stderr, and error messages.

## Recovery

- **Transfer failed or archive corrupt:** the partial dump on the target is removed; the source guest remains stopped on `--from` and the error prints the exact `pct start` / `qm start` command to bring it back.
- **Restore failed:** the verified dump archive is kept at `<dump_dir>` on `--to`, so a manual `pct restore` / `qmrestore` (command printed in the error) or retry needs no second transfer. Delete the dump or partial target guest if aborting.
- **`onboot=0` failed after restore:** the target guest is **not** started and the dump is kept; set `onboot=0` on `--from` by hand before starting the target, and do not re-run `move`.
- **After a successful move:** the source stays stopped with `onboot=0` as a rollback copy until you delete it with `proxmox-transport prune <vmid> --host <from> --yes`.

## Development

Unit tests use fakes only and never talk to real Proxmox hosts. Run the CI checks locally before opening a pull request:

```sh
test -z "$(gofmt -l .)"
go vet ./...
go build ./...
go mod tidy -diff
CGO_ENABLED=1 go test -race -count=1 ./...
staticcheck ./...
govulncheck ./...
```

## Carry-over TODOs

- Security audit of `insecure: true` (sending `PVEAPIToken` without TLS verification) and restoring move archives from guests that ran untrusted code.
- Enable SSH `ControlMaster`/`ControlPersist` multiplexing in `internal/sshx` to cut per-command handshake latency during preflight and move.
- Parallelize read-only preflight API checks (`ListGuests` `/lxc` + `/qemu`, `Storages`, `Bridges`).

License: [MPL-2.0](LICENSE).
