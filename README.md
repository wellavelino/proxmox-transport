# proxmox-transport

Move and prune LXC containers and VMs between standalone (non-clustered) Proxmox VE hosts over SSH + the Proxmox API, keeping MAC addresses and verifying `vzdump` archives before restoring.

Extracted from [`province`](https://github.com/wellavelino/province) (issue #43) so `province` can stay focused on fast throwaway Incus environments while Proxmox guest transport lives here.

## Usage

```sh
export PROXMOX_TRANSPORT_CONFIG=~/infra/proxmox.yaml
export PROXMOX_VE_API_TOKEN='user@realm!tokenid=secret'

proxmox-transport move 105 --from pve1 --to pve2 --start --yes
proxmox-transport prune 105 --host pve1 --yes
```

## Carry-over TODOs

- Security audit of `insecure: true` (sending `PVEAPIToken` without TLS verification) and restoring move archives from guests that ran untrusted code.
- Enable SSH `ControlMaster`/`ControlPersist` multiplexing in `internal/sshx` to cut per-command handshake latency during preflight and move.
- Parallelize read-only preflight API checks (`ListGuests` `/lxc` + `/qemu`, `Storages`, `Bridges`).
