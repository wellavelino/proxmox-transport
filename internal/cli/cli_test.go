package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wellavelino/proxmox-transport/internal/config"
	"github.com/wellavelino/proxmox-transport/internal/hostops"
	"github.com/wellavelino/proxmox-transport/internal/hostops/hostopstest"
	"github.com/wellavelino/proxmox-transport/internal/move"
	"github.com/wellavelino/proxmox-transport/internal/proxmox"
	"github.com/wellavelino/proxmox-transport/internal/proxmox/proxmoxtest"
	"github.com/wellavelino/proxmox-transport/internal/run/runtest"
)

type out struct {
	code           int
	stdout, stderr string
}

func runWith(t *testing.T, newMover func(*app) (*move.Mover, error), args ...string) out {
	t.Helper()
	var so, se bytes.Buffer
	code := execute(context.Background(), args, &so, &se, newMover)
	return out{code, so.String(), se.String()}
}

// world is two fake Proxmox hosts after a move: pve1 holds the stopped,
// onboot=0 copy 105 "demo", pve2 the moved copy as 106. No network, no SSH.
type world struct {
	j     *hostopstest.Journal
	calls int // Mover factory calls
}

func (w *world) mover(t *testing.T) func(*app) (*move.Mover, error) {
	return func(a *app) (*move.Mover, error) {
		w.calls++
		api := map[string]*proxmoxtest.Fake{
			"pve1": {
				Guests:  []proxmox.Guest{{VMID: 105, Name: "demo", Status: "stopped", Type: "lxc"}},
				Configs: map[int]map[string]string{105: {"rootfs": "local-lvm:vm-105-disk-0,size=8G", "onboot": "0"}},
			},
			"pve2": {Guests: []proxmox.Guest{{VMID: 106, Name: "demo", Status: "running", Type: "lxc"}}},
		}
		hosts := map[string]*hostopstest.Fake{
			"pve1": {Name: "pve1", Journal: w.j, State: "stopped"},
			"pve2": {Name: "pve2", Journal: w.j, State: "running"},
		}
		return &move.Mover{
			Cfg: &config.Config{VMIDStart: 100, Hosts: []config.Host{
				{Name: "pve1", Node: "pve1", SSH: "pve1", DumpDir: "/var/lib/vz/dump"},
				{Name: "pve2", Node: "pve2", SSH: "pve2", DumpDir: "/var/lib/vz/dump"},
			}},
			Client: func(h config.Host) (proxmox.Client, error) { return api[h.Name], nil },
			Host:   func(h config.Host) hostops.Host { return hosts[h.Name] },
			Runner: &runtest.Fake{T: t},
			Now:    func() time.Time { return time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC) },
			Log:    a.stderr,
		}, nil
	}
}

func newWorld() *world { return &world{j: &hostopstest.Journal{}} }

func TestPruneHappyPathTextAndJSON(t *testing.T) {
	w := newWorld()
	o := runWith(t, w.mover(t), "prune", "105", "--host", "pve1", "--yes")
	if o.code != 0 || !strings.Contains(o.stdout, "Destroyed lxc 105 (demo) on pve1; copy remains on pve2") {
		t.Fatalf("%+v", o)
	}
	if got := w.j.Entries(); len(got) != 1 || got[0] != "pve1 Destroy lxc 105" {
		t.Fatalf("journal: %q", got)
	}

	w = newWorld()
	o = runWith(t, w.mover(t), "--json", "prune", "105", "--host", "pve1", "--yes")
	var res move.PruneResult
	if o.code != 0 || json.Unmarshal([]byte(o.stdout), &res) != nil || !res.Destroyed || res.Host != "pve1" {
		t.Fatalf("%+v", o)
	}
}

// Every refusal exits 2 and touches no host.
func TestRefusalsExit2WithoutHostCalls(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"prune", "105", "--host", "pve1"}, "pass --yes"},
		{[]string{"move", "105", "--from", "pve1", "--to", "pve2"}, "pass --yes"},
		{[]string{"move", "105", "--from", "pve1", "--to", "pve1", "--yes"}, ""},
		{[]string{"prune", "105", "--host", "nope", "--yes"}, "unknown host"},
	} {
		w := newWorld()
		o := runWith(t, w.mover(t), c.args...)
		if o.code != 2 || !strings.Contains(o.stderr, c.want) {
			t.Errorf("%v: %+v", c.args, o)
		}
		if got := w.j.Entries(); len(got) != 0 {
			t.Errorf("%v: host calls %q", c.args, got)
		}
	}
}

func TestBadVMIDNeverLoadsConfig(t *testing.T) {
	for _, args := range [][]string{
		{"move", "abc", "--from", "pve1", "--to", "pve2", "--yes"},
		{"move", "0", "--from", "pve1", "--to", "pve2", "--yes"},
		{"prune", "--host", "pve1", "--yes", "--", "-5"},
	} {
		w := newWorld()
		o := runWith(t, w.mover(t), args...)
		if o.code != 2 || w.calls != 0 {
			t.Errorf("%v: %+v, mover calls %d", args, o, w.calls)
		}
	}
}

func TestJSONErrorShape(t *testing.T) {
	w := newWorld()
	o := runWith(t, w.mover(t), "--json", "prune", "105", "--host", "pve1")
	var e struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if o.code != 2 || json.Unmarshal([]byte(o.stdout), &e) != nil || !strings.Contains(e.Error, "--yes") || e.Code == "" {
		t.Fatalf("%+v (%+v)", o, e)
	}
}

func TestMissingConfigNamesTheVariable(t *testing.T) {
	t.Setenv("PROXMOX_TRANSPORT_CONFIG", "")
	o := runWith(t, nil, "prune", "105", "--host", "pve1", "--yes")
	if o.code != 2 || !strings.Contains(o.stderr, "PROXMOX_TRANSPORT_CONFIG") {
		t.Fatalf("%+v", o)
	}
}

// The real factory: config from PROXMOX_TRANSPORT_CONFIG, and a host whose
// token is unset is refused before any API or SSH call.
func TestRealMoverRefusesMissingToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "proxmox.yaml")
	cfg := "hosts:\n" +
		"  - {name: pve1, node: pve1, endpoint: https://pve1.example:8006, ssh: pve1, token_env: PT_TEST_TOKEN_1}\n" +
		"  - {name: pve2, node: pve2, endpoint: https://pve2.example:8006, ssh: pve2, token_env: PT_TEST_TOKEN_2}\n"
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROXMOX_TRANSPORT_CONFIG", path)
	t.Setenv("PT_TEST_TOKEN_1", "")
	t.Setenv("PT_TEST_TOKEN_2", "")
	o := runWith(t, nil, "prune", "105", "--host", "pve1", "--yes")
	if o.code != 2 || !strings.Contains(o.stderr, "PT_TEST_TOKEN_1") {
		t.Fatalf("%+v", o)
	}
}

// A secret that reaches an error message is scrubbed on stderr and in JSON.
func TestErrorsAreRedacted(t *testing.T) {
	const tok = "user@pve!cli=FAKE-0000-1111"
	t.Setenv("PROXMOX_VE_API_TOKEN", tok)
	leak := func(*app) (*move.Mover, error) { return nil, errors.New("boom " + tok) }
	for _, args := range [][]string{
		{"prune", "105", "--host", "pve1", "--yes"},
		{"--json", "prune", "105", "--host", "pve1", "--yes"},
	} {
		o := runWith(t, leak, args...)
		if o.code == 0 || strings.Contains(o.stdout+o.stderr, "FAKE-0000-1111") || !strings.Contains(o.stdout+o.stderr, "boom") {
			t.Errorf("%v: %+v", args, o)
		}
	}
}

func TestVersionFlag(t *testing.T) {
	o := runWith(t, nil, "--version")
	if o.code != 0 || !strings.Contains(o.stdout, "proxmox-transport version ") {
		t.Fatalf("%+v", o)
	}
}

func TestUsageErrorsExit2AndFormatJSON(t *testing.T) {
	o := runWith(t, nil, "move", "--from", "pve1")
	if o.code != 2 || o.stderr == "" {
		t.Fatalf("text usage error: %+v", o)
	}
	for _, args := range [][]string{
		{"--json", "move"},
		{"--json", "--bogus"},
	} {
		o = runWith(t, nil, args...)
		var e struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		if o.code != 2 || json.Unmarshal([]byte(o.stdout), &e) != nil || e.Code != "refused" || e.Error == "" {
			t.Errorf("%v: %+v (%+v)", args, o, e)
		}
	}
}
