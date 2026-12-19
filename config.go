package main

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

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
	return parseConfig(path, data)
}

func parseConfig(path string, data []byte) (*Config, error) {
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

// watchConfig polls config.toml and calls apply with each valid new version.
// Invalid updates are logged and the last valid config stays active.
func watchConfig(ctx context.Context, configDir string, interval time.Duration, apply func(*Config)) {
	path := filepath.Join(configDir, "config.toml")
	var last []byte
	if data, err := os.ReadFile(path); err == nil {
		last = data
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			data, err := os.ReadFile(path)
			if err != nil {
				if !os.IsNotExist(err) {
					slog.Warn("watch config", "path", path, "error", err)
				}
				continue
			}
			if bytes.Equal(data, last) {
				continue
			}
			last = data
			cfg, err := parseConfig(path, data)
			if err != nil {
				slog.Warn("reload config failed", "path", path, "error", err)
				continue
			}
			apply(cfg)
			slog.Info("reloaded config", "path", path)
		}
	}
}
