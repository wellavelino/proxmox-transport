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

## Config

```yaml
# vmid_start: 100            # optional: lowest VMID a move picks on the target
hosts:
  - name: pve1               # what --from, --to and --host take
    node: pve1               # the Proxmox node name
    endpoint: https://pve1.example:8006
    ssh: pve1                # ssh destination; an ~/.ssh/config alias works
    # sudo: true             # run pct/qm/vzdump through sudo -n
    # insecure: true         # skip TLS verification of the API (see TODOs)
    # dump_dir: /var/lib/vz/dump
    # token_env: PROXMOX_VE_API_TOKEN   # each standalone host can have its own token
  - { name: pve2, node: pve2, endpoint: "https://pve2.example:8006", ssh: pve2 }
```

Unknown keys are refused, so a province site file does not load here: keep the Proxmox hosts in their own file.

Exit codes: 0 ok, 2 refused before any change (missing `--yes`, bad config, failed preflight), 1 anything else, including a failure after the move started; the message then says how to recover.

## Carry-over TODOs

- Security audit of `insecure: true` (sending `PVEAPIToken` without TLS verification) and restoring move archives from guests that ran untrusted code.
- Enable SSH `ControlMaster`/`ControlPersist` multiplexing in `internal/sshx` to cut per-command handshake latency during preflight and move.
- Parallelize read-only preflight API checks (`ListGuests` `/lxc` + `/qemu`, `Storages`, `Bridges`).
