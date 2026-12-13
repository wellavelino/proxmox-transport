package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "proxmox.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const valid = `hosts:
  - {name: pve1, node: pve1, endpoint: https://pve1.example:8006, ssh: pve1}
  - {name: pve2, node: pve2, endpoint: https://pve2.example:8006, ssh: root@pve2, sudo: true, insecure: true, dump_dir: /srv/dump, token_env: PVE2_TOKEN}
`

func TestLoadAppliesDefaults(t *testing.T) {
	c, err := Load(write(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	if c.VMIDStart != 100 || len(c.Hosts) != 2 {
		t.Fatalf("config = %+v", c)
	}
	h1, h2 := c.Hosts[0], c.Hosts[1]
	if h1.DumpDir != DefaultDumpDir || h1.TokenEnv != DefaultTokenEnv {
		t.Errorf("pve1 defaults: %+v", h1)
	}
	if h2.DumpDir != "/srv/dump" || h2.TokenEnv != "PVE2_TOKEN" || !h2.Sudo || !h2.Insecure {
		t.Errorf("pve2 kept: %+v", h2)
	}
	if h, err := c.HostByName("pve2"); err != nil || h.SSH != "root@pve2" {
		t.Errorf("HostByName: %+v, %v", h, err)
	}
	if _, err := c.HostByName("pve3"); err == nil || !strings.Contains(err.Error(), "pve1, pve2") {
		t.Errorf("unknown host: %v", err)
	}
}

func TestLoadRefusals(t *testing.T) {
	host := func(extra string) string {
		return "hosts:\n  - {name: pve1, node: pve1, endpoint: https://pve1.example:8006, ssh: pve1" + extra + "}\n"
	}
	for name, c := range map[string]struct{ body, want string }{
		"no hosts":          {"vmid_start: 200\n", "at least one host"},
		"unknown key":       {host(", remote: box"), "remote"},
		"province site key": {"state_dir: ~/province\n" + host(""), "state_dir"},
		"http endpoint":     {"hosts:\n  - {name: pve1, node: pve1, endpoint: http://pve1.example:8006, ssh: pve1}\n", "https URL"},
		"no node":           {"hosts:\n  - {name: pve1, endpoint: https://pve1.example:8006, ssh: pve1}\n", "node and ssh"},
		"no ssh":            {"hosts:\n  - {name: pve1, node: pve1, endpoint: https://pve1.example:8006}\n", "node and ssh"},
		"no name":           {"hosts:\n  - {node: pve1, endpoint: https://pve1.example:8006, ssh: pve1}\n", "name is required"},
		"duplicate":         {host("") + "  - {name: pve1, node: pve2, endpoint: https://pve2.example:8006, ssh: pve2}\n", "duplicate name"},
		"bad token_env":     {host(", token_env: 'A-B'"), "token_env"},
		"relative dump_dir": {host(", dump_dir: dump"), "absolute path"},
		"vmid_start low":    {"vmid_start: 50\n" + host(""), "vmid_start"},
	} {
		_, err := Load(write(t, c.body))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "PROXMOX_TRANSPORT_CONFIG") {
		t.Errorf("no path: %v", err)
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Error("missing file accepted")
	}
}
