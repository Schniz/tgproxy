package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// Config is the tgproxy configuration loaded from CONFIG_DIR/config.toml.
type Config struct {
	BotToken string `toml:"bot_token"`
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
	return &cfg, nil
}
