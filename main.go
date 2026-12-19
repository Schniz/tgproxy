package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"tailscale.com/tsnet"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run() error {
	addr := flag.String("listen", ":443", "tsnet listen address")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(logger)

	configDir := os.Getenv("CONFIG_DIR")
	if configDir == "" {
		return errors.New("CONFIG_DIR environment variable is required")
	}
	stateDir := os.Getenv("STATE_DIR")
	if stateDir == "" {
		return errors.New("STATE_DIR environment variable is required")
	}

	cfg, err := loadConfig(configDir)
	if err != nil {
		return err
	}
	logger.Info("loaded config", "path", filepath.Join(configDir, "config.toml"), "state_dir", stateDir)

	ts := &tsnet.Server{
		Hostname: "tgproxy",
		Dir:      stateDir,
	}
	defer ts.Close()

	ln, err := ts.ListenTLS("tcp", *addr)
	if err != nil {
		return fmt.Errorf("listen TLS on %s: %w", *addr, err)
	}

	lc, err := ts.LocalClient()
	if err != nil {
		return fmt.Errorf("tailscale local client: %w", err)
	}

	var current atomic.Pointer[Config]
	current.Store(cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go watchConfig(ctx, configDir, 15*time.Second, func(newCfg *Config) {
		current.Store(newCfg)
	})

	proxy := NewProxy(cfg.BotToken, logger)
	proxy.botToken = func() string { return current.Load().BotToken }
	proxy.allowed = func(peer Peer) bool { return current.Load().Allows(peer.Hostname) }
	proxy.whois = func(ctx context.Context, remoteAddr string) (Peer, error) {
		who, err := lc.WhoIs(ctx, remoteAddr)
		if err != nil {
			return Peer{}, err
		}
		var peer Peer
		if who.Node != nil {
			peer.Hostname = who.Node.ComputedName
			if peer.Hostname == "" {
				peer.Hostname = who.Node.Name
			}
		}
		if who.UserProfile != nil {
			peer.User = who.UserProfile.LoginName
		}
		return peer, nil
	}

	srv := &http.Server{
		Handler:           proxy,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	logger.Info("serving", "addr", *addr)
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}
