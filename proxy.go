package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const defaultAPIBase = "https://api.telegram.org"

var methodRe = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// Peer is the tailnet identity of the client that sent a request.
type Peer struct {
	Hostname string
	User     string
}

// Proxy serves the public HTTP surface of tgproxy and forwards requests to the
// Telegram Bot API using the configured bot token.
type Proxy struct {
	botToken func() string
	apiBase  string
	client   *http.Client
	logger   *slog.Logger
	whois    func(ctx context.Context, remoteAddr string) (Peer, error)
	allowed  func(Peer) bool
}

func NewProxy(botToken string, logger *slog.Logger) *Proxy {
	return &Proxy{
		botToken: func() string { return botToken },
		apiBase:  defaultAPIBase,
		client:   &http.Client{},
		logger:   logger,
	}
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	attrs := []any{"method", r.Method, "path", r.URL.Path}

	var peer Peer
	if p.whois != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		var err error
		peer, err = p.whois(ctx, r.RemoteAddr)
		cancel()
		if err != nil {
			p.logger.Debug("whois failed", "remote_addr", r.RemoteAddr, "error", err)
			peer = Peer{}
		} else {
			attrs = append(attrs, "peer_host", peer.Hostname, "peer_user", peer.User)
		}
	}

	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	if p.allowed != nil && !p.allowed(peer) {
		writeError(rec, http.StatusForbidden, "forbidden")
	} else {
		p.route(rec, r)
	}
	attrs = append(attrs, "status", rec.status, "duration_ms", time.Since(start).Milliseconds())
	p.logger.Info("request", attrs...)
}

func (p *Proxy) route(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/llms.txt":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, llmsTxt(baseURL(r)))
	case r.URL.Path == "/":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		http.Redirect(w, r, "/llms.txt", http.StatusFound)
	case strings.HasPrefix(r.URL.Path, "/bot/"):
		method := strings.TrimPrefix(r.URL.Path, "/bot/")
		if !methodRe.MatchString(method) {
			writeError(w, http.StatusBadRequest, "invalid method name")
			return
		}
		token := p.botToken()
		p.forward(w, r, "/bot"+token+"/"+method, token)
	case strings.HasPrefix(r.URL.Path, "/file/"):
		filePath, ok := filePathFromURL(r.URL.Path)
		if !ok {
			writeError(w, http.StatusBadRequest, "invalid file path")
			return
		}
		token := p.botToken()
		p.forward(w, r, "/file/bot"+token+"/"+filePath, token)
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

// filePathFromURL converts "/file/a/b.jpg" into URL-escaped path segments.
// It rejects traversal and empty segments.
func filePathFromURL(path string) (string, bool) {
	rest := strings.TrimPrefix(path, "/file/")
	if rest == "" {
		return "", false
	}
	segments := strings.Split(rest, "/")
	for i, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return "", false
		}
		segments[i] = url.PathEscape(seg)
	}
	return strings.Join(segments, "/"), true
}

func (p *Proxy) forward(w http.ResponseWriter, r *http.Request, upstreamPath, token string) {
	upstreamURL := strings.TrimRight(p.apiBase, "/") + upstreamPath
	if r.URL.RawQuery != "" {
		upstreamURL += "?" + r.URL.RawQuery
	}

	req, err := http.NewRequestWithContext(r.Context(), r.Method, upstreamURL, r.Body)
	if err != nil {
		p.logger.Error("build upstream request", "error", redactToken(err.Error(), token))
		writeError(w, http.StatusInternalServerError, "failed to build upstream request")
		return
	}
	req.Header.Set("User-Agent", "tgproxy")
	if ct := r.Header.Get("Content-Type"); ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	if accept := r.Header.Get("Accept"); accept != "" {
		req.Header.Set("Accept", accept)
	}
	req.ContentLength = r.ContentLength

	resp, err := p.client.Do(req)
	if err != nil {
		p.logger.Error("upstream request failed", "error", redactToken(err.Error(), token))
		writeError(w, http.StatusBadGateway, "upstream request failed")
		return
	}
	defer resp.Body.Close()

	for _, h := range []string{"Content-Type", "Content-Length", "Content-Disposition"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	if r.Method != http.MethodHead {
		if _, err := io.Copy(w, resp.Body); err != nil {
			p.logger.Warn("copy upstream response", "error", redactToken(err.Error(), token))
		}
	}
}

func (p *Proxy) redact(s string) string {
	return redactToken(s, p.botToken())
}

func redactToken(s, token string) string {
	if token == "" {
		return s
	}
	return strings.ReplaceAll(s, token, "[REDACTED]")
}

func baseURL(r *http.Request) string {
	return "https://" + r.Host
}

func writeError(w http.ResponseWriter, status int, description string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":          false,
		"error_code":  status,
		"description": description,
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}
