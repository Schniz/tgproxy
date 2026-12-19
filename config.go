package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// HostRule is the access rule for one tailnet hostname.
type HostRule struct {
	Allowed bool `toml:"allowed"`
}

// Config is the tgproxy configuration loaded from CONFIG_DIR/config.toml.
type Config struct {
	BotToken  string              `toml:"bot_token"`
	Allowed   bool                `toml:"allowed"`
	Hostnames map[string]HostRule `toml:"hostnames"`
}

// Allows reports whether the given tailnet hostname can use the proxy.
// A hostname-specific rule overrides the default Allowed value.
func (c *Config) Allows(hostname string) bool {
	host := normalizeHostname(hostname)
	if host != "" && c.Hostnames != nil {
		if rule, ok := c.Hostnames[host]; ok {
			return rule.Allowed
		}
		if i := strings.IndexByte(host, '.'); i >= 0 {
			if rule, ok := c.Hostnames[host[:i]]; ok {
				return rule.Allowed
			}
		}
	}
	return c.Allowed
}

func normalizeHostname(hostname string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(hostname), "."))
}

func loadConfig(configDir string) (*Config, error) {
	path := filepath.Join(configDir, "config.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	md, err := toml.Decode(string(data), &cfg)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		return nil, fmt.Errorf("parse %s: unknown keys: %v", path, undecoded)
	}
	if cfg.BotToken == "" {
		return nil, fmt.Errorf("%s: bot_token is required", path)
	}

	normalized := make(map[string]HostRule, len(cfg.Hostnames))
	for host, rule := range cfg.Hostnames {
		key := normalizeHostname(host)
		if key == "" {
			return nil, fmt.Errorf("%s: hostnames: empty hostname", path)
		}
		if _, exists := normalized[key]; exists {
			return nil, fmt.Errorf("%s: hostnames: duplicate hostname %q", path, key)
		}
		normalized[key] = rule
	}
	cfg.Hostnames = normalized
	return &cfg, nil
}
