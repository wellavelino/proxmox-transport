// Package config loads the proxmox-transport site file listing standalone Proxmox VE hosts.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	DefaultDumpDir  = "/var/lib/vz/dump"
	DefaultTokenEnv = "PROXMOX_VE_API_TOKEN"
)

var envRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Config lists standalone Proxmox VE hosts.
type Config struct {
	VMIDStart int    `yaml:"vmid_start"`
	Hosts     []Host `yaml:"hosts"`
}

// Host is one standalone Proxmox VE node.
type Host struct {
	Name     string `yaml:"name"`
	Node     string `yaml:"node"`
	Endpoint string `yaml:"endpoint"`
	Insecure bool   `yaml:"insecure"`
	SSH      string `yaml:"ssh"`
	Sudo     bool   `yaml:"sudo"`
	DumpDir  string `yaml:"dump_dir"`
	TokenEnv string `yaml:"token_env"`
}

// IsIncus reports false; proxmox-transport only operates on Proxmox hosts.
func (Host) IsIncus() bool { return false }

// Load reads, defaults, and validates the site YAML at path.
func Load(path string) (*Config, error) {
	if path == "" {
		return nil, errors.New("no config: pass --config or set PROXMOX_TRANSPORT_CONFIG")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	if c.VMIDStart == 0 {
		c.VMIDStart = 100
	}
	for i := range c.Hosts {
		h := &c.Hosts[i]
		if h.DumpDir == "" {
			h.DumpDir = DefaultDumpDir
		}
		if h.TokenEnv == "" {
			h.TokenEnv = DefaultTokenEnv
		}
	}
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	return &c, nil
}

// Validate checks the loaded config.
func (c *Config) Validate() error {
	var problems []string
	add := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }
	if c.VMIDStart < 100 || c.VMIDStart > 999999000 {
		add("vmid_start must be between 100 and 999999000, got %d", c.VMIDStart)
	}
	if len(c.Hosts) == 0 {
		add("hosts needs at least one host")
	}
	seen := map[string]bool{}
	for i, h := range c.Hosts {
		where := fmt.Sprintf("hosts[%d]", i)
		if h.Name == "" {
			add("%s: name is required", where)
		} else if seen[h.Name] {
			add("%s: duplicate name %q", where, h.Name)
		}
		seen[h.Name] = true
		if h.Node == "" || h.SSH == "" {
			add("%s: node and ssh are required", where)
		}
		if u, err := url.Parse(h.Endpoint); err != nil || u.Scheme != "https" || u.Host == "" {
			add("%s: endpoint must be an https URL, got %q", where, h.Endpoint)
		}
		if !envRE.MatchString(h.TokenEnv) {
			add("%s: token_env %q is not an environment variable name", where, h.TokenEnv)
		}
		if !strings.HasPrefix(h.DumpDir, "/") {
			add("%s: dump_dir must be an absolute path", where)
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

// HostByName returns the host called name.
func (c *Config) HostByName(name string) (Host, error) {
	for _, h := range c.Hosts {
		if h.Name == name {
			return h, nil
		}
	}
	names := make([]string, len(c.Hosts))
	for i, h := range c.Hosts {
		names[i] = h.Name
	}
	return Host{}, fmt.Errorf("unknown host %q (configured: %s)", name, strings.Join(names, ", "))
}

// ProxmoxHosts returns all configured hosts in config order.
func (c *Config) ProxmoxHosts() []Host {
	out := make([]Host, len(c.Hosts))
	copy(out, c.Hosts)
	return out
}
