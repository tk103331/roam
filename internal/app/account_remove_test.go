package app

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tk103331/roam/internal/client"
	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/proto"
)

// TestUIAccountRemovesStaleEnvironment restores the account page's trash
// action: a discovered registration this machine no longer answers on can
// be removed, while a separately paired environment keeps its access.
func TestUIAccountRemovesStaleEnvironment(t *testing.T) {
	var removals atomic.Int32
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/api/v1/relay/environments/stale" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer account-test-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		removals.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer relay.Close()

	_, ts, cfg := startEnv(t)
	tester, session := startAppAt(t, ts, cfg, 1280, 820, nil)
	tester.wait(t, 15*time.Second, func() bool { return session != nil && session.connected }, "the environment to connect")

	m := tester.manager
	stale := client.RelayEnvironment{EnvironmentID: "stale", Name: "Stale registration"}
	paired := client.RelayEnvironment{EnvironmentID: "paired", Name: "Paired machine"}
	m.accountServer = relay.URL
	m.accountAllowHTTP = true
	m.accountSession = proto.RelayUserSession{
		Token: "account-test-token", ExpiresAt: time.Now().Add(time.Hour),
		User: proto.RelayUser{Email: "ui@example.com"},
	}
	m.accountEnvs = []client.RelayEnvironment{stale, paired}
	pairedProfile := client.EnvironmentProfile{
		ID: paired.EnvironmentID, Name: paired.Name, Token: "paired-token",
		Routes: []client.Route{{URL: ts.URL, Kind: "direct"}},
	}
	m.profiles = append(m.profiles,
		client.RelayAccountProfile(relay.URL, "account-test-token", stale),
		pairedProfile)

	session.openSettings()
	tester.pump()
	if err := tester.tt.Click(i18n.T("Account")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	// The confirmation is inline; removing needs both the trash action and
	// the explicit confirmation.
	click := func(label string) {
		t.Helper()
		if err := tester.tt.Click(label); err != nil {
			tester.tt.Scroll(1000, 570, 0, 400)
			if err := tester.tt.Click(label); err != nil {
				t.Fatalf("click %s: %v", label, err)
			}
		}
		tester.pump()
	}
	click(i18n.T("Remove environment") + " " + stale.Name)
	if m.accountRemoveID != stale.EnvironmentID {
		t.Fatalf("trash did not ask for confirmation: %q", m.accountRemoveID)
	}
	click(i18n.T("Remove"))
	tester.wait(t, 10*time.Second, func() bool {
		return removals.Load() == 1 && len(m.accountEnvs) == 1 && !m.accountBusy
	}, "the stale discovery to be removed")
	if m.accountEnvs[0].EnvironmentID != paired.EnvironmentID {
		t.Fatalf("remaining discoveries = %+v", m.accountEnvs)
	}
	if m.find(stale.EnvironmentID).ID != "" {
		t.Fatal("the removed discovery kept an account-made profile")
	}
	if m.find(paired.EnvironmentID).ID != paired.EnvironmentID {
		t.Fatal("a separately paired environment was forgotten")
	}
}
