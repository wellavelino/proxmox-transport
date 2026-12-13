package config

import (
	"os"
	"strings"
	"testing"
)

// TestReadmeConfigLoads keeps the README's example config valid.
func TestReadmeConfigLoads(t *testing.T) {
	b, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(b), "\n## Config\n")
	if !ok {
		t.Fatal("README.md has no ## Config heading")
	}
	_, rest, ok = strings.Cut(rest, "```yaml\n")
	if !ok {
		t.Fatal("README.md has no yaml block after ## Config")
	}
	block, _, _ := strings.Cut(rest, "```")
	c, err := Load(write(t, block))
	if err != nil {
		t.Fatalf("README config: %v", err)
	}
	if len(c.Hosts) != 2 {
		t.Fatalf("hosts = %+v", c.Hosts)
	}
	for _, name := range []string{"pve1", "pve2"} {
		if _, err := c.HostByName(name); err != nil {
			t.Errorf("HostByName(%q): %v", name, err)
		}
	}
}
