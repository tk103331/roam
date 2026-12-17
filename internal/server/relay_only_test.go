package server

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/tk103331/roam/internal/config"
)

func newRelayOnlyEnv(t *testing.T) *testEnv {
	t.Helper()
	home := t.TempDir()
	web := t.TempDir()
	if err := os.WriteFile(filepath.Join(web, "index.html"), []byte("relay site"), 0o644); err != nil {
		t.Fatalf("write site: %v", err)
	}
	cfg, err := config.Load(home, "127.0.0.1:0", false)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	cfg.Relay = true
	cfg.RelayOnly = true
	cfg.NoAgent = true
	cfg.WebDir = web
	srv, err := New(cfg, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("server: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		srv.Close()
	})
	return &testEnv{server: srv, http: ts, token: cfg.Token}
}

// TestRelayOnlyRefusesEnvironmentOperations checks that a relay host answers
// environment routes with a stable refusal instead of serving a workspace
// that cannot run anything.
func TestRelayOnlyRefusesEnvironmentOperations(t *testing.T) {
	e := newRelayOnlyEnv(t)
	if code := e.request(t, http.MethodGet, "/api/v1/health", nil, "", nil); code != http.StatusOK {
		t.Fatalf("health = %d, want 200", code)
	}
	for _, route := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/v1/state", nil},
		{http.MethodGet, "/api/v1/environment", nil},
		{http.MethodGet, "/api/v1/projects", nil},
		{http.MethodPost, "/api/v1/threads", map[string]string{"projectId": "missing"}},
		{http.MethodGet, "/api/v1/fs", nil},
		{http.MethodPost, "/api/v1/terminals", nil},
		{http.MethodGet, "/api/v1/settings", nil},
		{http.MethodGet, "/ws", nil},
	} {
		code, raw := e.rawRequest(t, route.method, route.path, route.body, e.token)
		if code != http.StatusForbidden {
			t.Fatalf("%s %s = %d, want 403", route.method, route.path, code)
		}
		var failure struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &failure); err != nil {
			t.Fatalf("decode %s: %v", route.path, err)
		}
		if failure.Error.Code != "relay-only" {
			t.Fatalf("%s %s error = %#v", route.method, route.path, failure.Error)
		}
	}
}

// TestRelayOnlyKeepsRelayAccountsAndSite checks the parts a relay host does
// serve: accounts, environment discovery, forwarding routes and the site.
func TestRelayOnlyKeepsRelayAccountsAndSite(t *testing.T) {
	e := newRelayOnlyEnv(t)
	// Accounts are reachable: bad credentials are rejected by the relay
	// handler, not by the relay-only gate.
	if code := e.request(t, http.MethodPost, "/api/v1/auth/login",
		map[string]string{"email": "nobody@example.com", "password": "wrong"}, "", nil); code != http.StatusUnauthorized {
		t.Fatalf("auth login = %d, want 401", code)
	}
	if code := e.request(t, http.MethodGet, "/api/v1/relay/environments", nil, "", nil); code != http.StatusUnauthorized {
		t.Fatalf("relay environments without a user token = %d, want 401", code)
	}
	var account struct {
		Token string `json:"token"`
	}
	if code := e.request(t, http.MethodPost, "/api/v1/auth/register",
		map[string]string{"email": "owner@example.com", "password": "correct horse battery", "name": "Owner"}, "", &account); code != http.StatusCreated {
		t.Fatalf("auth register = %d, want 201", code)
	}
	if account.Token == "" {
		t.Fatal("registered account has no token")
	}
	if code := e.request(t, http.MethodGet, "/api/v1/relay/environments", nil, account.Token, nil); code != http.StatusOK {
		t.Fatalf("relay environments = %d, want 200", code)
	}
	if code := e.request(t, http.MethodGet, "/", nil, "", nil); code != http.StatusOK {
		t.Fatalf("site = %d, want 200", code)
	}
}
