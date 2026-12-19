package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testToken = "123456:super-secret-token"

func newTestProxy(t *testing.T, upstream http.HandlerFunc) (*Proxy, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(upstream)
	t.Cleanup(srv.Close)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	p := NewProxy(testToken, logger)
	p.apiBase = srv.URL
	p.client = srv.Client()
	return p, srv
}

func TestProxyGetMe(t *testing.T) {
	var gotPath, gotMethod string
	p, _ := newTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true,"result":{"username":"test_bot"}}`)
	})

	req := httptest.NewRequest(http.MethodPost, "https://tgproxy.tailnet.ts.net/bot/getMe", nil)
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if gotPath != "/bot"+testToken+"/getMe" {
		t.Errorf("upstream path = %q", gotPath)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("upstream method = %q", gotMethod)
	}
	if strings.Contains(rec.Body.String(), testToken) {
		t.Errorf("response leaked token: %s", rec.Body.String())
	}
}

func TestProxyForwardsQueryAndBody(t *testing.T) {
	var gotQuery, gotBody, gotContentType string
	p, _ := newTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		gotContentType = r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		_, _ = io.WriteString(w, `{"ok":true}`)
	})

	body := `{"chat_id":42,"text":"hi"}`
	req := httptest.NewRequest(http.MethodPost, "https://tgproxy/bot/sendMessage?disable_notification=true", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if gotQuery != "disable_notification=true" {
		t.Errorf("query = %q", gotQuery)
	}
	if gotBody != body {
		t.Errorf("body = %q, want %q", gotBody, body)
	}
	if gotContentType != "application/json" {
		t.Errorf("content-type = %q", gotContentType)
	}
}

func TestProxyMultipartUpload(t *testing.T) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("chat_id", "42")
	fw, err := mw.CreateFormFile("photo", "photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte("fake-jpeg"))
	_ = mw.Close()

	var gotBody, gotContentType string
	p, _ := newTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		_, _ = io.WriteString(w, `{"ok":true}`)
	})

	wantBody := buf.String()
	req := httptest.NewRequest(http.MethodPost, "https://tgproxy/bot/sendPhoto", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if gotContentType != mw.FormDataContentType() {
		t.Errorf("content-type = %q, want %q", gotContentType, mw.FormDataContentType())
	}
	if gotBody != wantBody {
		t.Errorf("body mismatch")
	}
}

func TestProxyFileDownload(t *testing.T) {
	var gotPath string
	p, _ := newTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = io.WriteString(w, "jpeg-bytes")
	})

	req := httptest.NewRequest(http.MethodGet, "https://tgproxy/file/photos/file_1.jpg", nil)
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if gotPath != "/file/bot"+testToken+"/photos/file_1.jpg" {
		t.Errorf("upstream path = %q", gotPath)
	}
	if rec.Body.String() != "jpeg-bytes" {
		t.Errorf("body = %q", rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("content-type = %q", ct)
	}
}

func TestProxyRejectsBadPaths(t *testing.T) {
	p, _ := newTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("upstream must not be called, got %s", r.URL.Path)
	})

	tests := []struct {
		name string
		path string
		want int
	}{
		{"invalid method", "/bot/bad-method", http.StatusBadRequest},
		{"empty method", "/bot/", http.StatusBadRequest},
		{"empty file path", "/file/", http.StatusBadRequest},
		{"file traversal", "/file/photos/../secret", http.StatusBadRequest},
		{"file empty segment", "/file/photos//file.jpg", http.StatusBadRequest},
		{"unknown route", "/nope", http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "https://tgproxy"+tt.path, nil)
			rec := httptest.NewRecorder()
			p.ServeHTTP(rec, req)
			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
		})
	}
}

func TestProxyUpstreamErrorHidesToken(t *testing.T) {
	p := NewProxy(testToken, slog.New(slog.NewTextHandler(io.Discard, nil)))
	p.apiBase = "http://127.0.0.1:1"

	req := httptest.NewRequest(http.MethodPost, "https://tgproxy/bot/getMe", nil)
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	if strings.Contains(rec.Body.String(), testToken) {
		t.Errorf("response leaked token: %s", rec.Body.String())
	}
	if p.redact("http://x/bot"+testToken+"/getMe") != "http://x/bot[REDACTED]/getMe" {
		t.Errorf("redact failed")
	}
}

func TestRootRedirectsToLLMsTxt(t *testing.T) {
	p, _ := newTestProxy(t, func(w http.ResponseWriter, r *http.Request) {})
	req := httptest.NewRequest(http.MethodGet, "https://tgproxy/", nil)
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/llms.txt" {
		t.Errorf("location = %q, want /llms.txt", loc)
	}
}

func TestLLMsTxt(t *testing.T) {
	p, _ := newTestProxy(t, func(w http.ResponseWriter, r *http.Request) {})
	req := httptest.NewRequest(http.MethodGet, "https://tgproxy.tailnet.ts.net/llms.txt", nil)
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"# tgproxy",
		"https://tgproxy.tailnet.ts.net/bot/",
		"/bot/<method>",
		"/file/<file_path>",
		"sendMessage",
		"getFile",
		"curl",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("llms.txt missing %q", want)
		}
	}
	if strings.Contains(body, testToken) {
		t.Errorf("llms.txt leaked token")
	}
}

func TestProxyLogsPeerIdentity(t *testing.T) {
	var logs bytes.Buffer
	p, _ := newTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	p.logger = slog.New(slog.NewTextHandler(&logs, nil))
	p.whois = func(ctx context.Context, remoteAddr string) (Peer, error) {
		if remoteAddr != "100.64.0.9:12345" {
			t.Errorf("remoteAddr = %q", remoteAddr)
		}
		return Peer{Hostname: "gals-laptop", User: "gal@example.com"}, nil
	}

	req := httptest.NewRequest(http.MethodPost, "https://tgproxy/bot/getMe", nil)
	req.RemoteAddr = "100.64.0.9:12345"
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)

	out := logs.String()
	if !strings.Contains(out, "peer_host=gals-laptop") {
		t.Errorf("log missing peer host: %s", out)
	}
	if !strings.Contains(out, "peer_user=gal@example.com") {
		t.Errorf("log missing peer user: %s", out)
	}
}

func TestProxyEnforcesPermissions(t *testing.T) {
	var calls int
	p, _ := newTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	cfg := &Config{
		Allowed:   false,
		Hostnames: map[string]HostRule{"my-host": {Allowed: true}},
	}
	p.allowed = func(peer Peer) bool { return cfg.Allows(peer.Hostname) }

	peerHost := "my-host"
	p.whois = func(ctx context.Context, remoteAddr string) (Peer, error) {
		return Peer{Hostname: peerHost}, nil
	}

	send := func() int {
		req := httptest.NewRequest(http.MethodPost, "https://tgproxy/bot/getMe", nil)
		rec := httptest.NewRecorder()
		p.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := send(); code != http.StatusOK {
		t.Errorf("allowed host status = %d, want 200", code)
	}
	if calls != 1 {
		t.Errorf("upstream calls = %d, want 1", calls)
	}

	peerHost = "other-host"
	if code := send(); code != http.StatusForbidden {
		t.Errorf("denied host status = %d, want 403", code)
	}
	if calls != 1 {
		t.Errorf("denied host reached upstream, calls = %d", calls)
	}

	p.whois = func(ctx context.Context, remoteAddr string) (Peer, error) {
		return Peer{}, context.DeadlineExceeded
	}
	if code := send(); code != http.StatusForbidden {
		t.Errorf("whois failure status = %d, want 403", code)
	}
}

func TestConfigLoading(t *testing.T) {
	dir := t.TempDir()
	if err := writeTestConfig(dir, `
bot_token = "abc:def"
allowed = false
hostnames.my-host.allowed = true
hostnames.denied-host.allowed = false
`); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig(dir)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.BotToken != "abc:def" {
		t.Errorf("bot_token = %q", cfg.BotToken)
	}
	if !cfg.Allows("my-host") {
		t.Error("my-host should be allowed")
	}
	if !cfg.Allows("MY-HOST.tailnet.ts.net.") {
		t.Error("host rule should match FQDN and ignore case and trailing dot")
	}
	if cfg.Allows("other-host") {
		t.Error("other-host should be denied by default")
	}
	if cfg.Allows("") {
		t.Error("empty hostname should be denied by default")
	}
}

func TestConfigGlobalAllowWithDenyOverride(t *testing.T) {
	dir := t.TempDir()
	if err := writeTestConfig(dir, `
bot_token = "abc:def"
allowed = true
hostnames.denied-host.allowed = false
`); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig(dir)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if !cfg.Allows("any-host") {
		t.Error("any-host should be allowed by default")
	}
	if cfg.Allows("denied-host") {
		t.Error("denied-host should be denied by override")
	}
}

func TestConfigRejectsDuplicateHostnames(t *testing.T) {
	dir := t.TempDir()
	if err := writeTestConfig(dir, `
bot_token = "abc:def"
hostnames.My-Host.allowed = true
hostnames.my-host.allowed = false
`); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfig(dir); err == nil {
		t.Fatal("expected error for duplicate hostnames")
	}
}

func TestWatchConfigReloadsAndKeepsLastGood(t *testing.T) {
	dir := t.TempDir()
	if err := writeTestConfig(dir, `
bot_token = "abc:old"
allowed = false
`); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	applied := make(chan *Config, 4)
	go watchConfig(ctx, dir, 10*time.Millisecond, func(cfg *Config) {
		applied <- cfg
	})
	time.Sleep(50 * time.Millisecond)

	if err := writeTestConfig(dir, `
bot_token = "abc:new"
allowed = true
hostnames.blocked.allowed = false
`); err != nil {
		t.Fatal(err)
	}
	select {
	case cfg := <-applied:
		if cfg.BotToken != "abc:new" {
			t.Errorf("bot_token = %q, want abc:new", cfg.BotToken)
		}
		if !cfg.Allows("any-host") || cfg.Allows("blocked") {
			t.Errorf("reloaded access rules not applied")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for config reload")
	}

	if err := writeTestConfig(dir, `bot_token = ""`); err != nil {
		t.Fatal(err)
	}
	select {
	case cfg := <-applied:
		t.Fatalf("invalid config was applied: %+v", cfg)
	case <-time.After(100 * time.Millisecond):
	}

	if err := writeTestConfig(dir, `
bot_token = "abc:final"
allowed = false
`); err != nil {
		t.Fatal(err)
	}
	select {
	case cfg := <-applied:
		if cfg.BotToken != "abc:final" {
			t.Errorf("bot_token = %q, want abc:final", cfg.BotToken)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for recovery reload")
	}
}

func writeTestConfig(dir, content string) error {
	return os.WriteFile(filepath.Join(dir, "config.toml"), []byte(content), 0o600)
}
