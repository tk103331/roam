package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestFreshInstallPairsAndRestores walks the post-legacy path end to end:
// a client with no saved data pairs with an environment using its address
// and token, stores everything under that environment's identity, and a
// second manager reading the same storage reconnects from that profile.
func TestFreshInstallPairsAndRestores(t *testing.T) {
	srv, ts, cfg := startEnv(t)
	store := memoryStorage(nil)
	post := &testPost{}
	m := newManagerForTest(post, store)
	m.start()
	t.Cleanup(func() {
		for _, s := range m.sessions {
			s.disposeEnvironmentSession()
		}
	})
	session := m.active
	if session == nil {
		t.Fatal("a fresh client has no active session")
	}
	tester := &Tester{post: post, tt: ui.NewTester(func(*ui.Context) {}, 800, 600)}
	session.connect(ts.URL, cfg.Token)
	tester.wait(t, 15*time.Second, func() bool { return session.connected }, "the environment to connect")
	if session.profile.ID != srv.Identity.ID {
		t.Fatalf("profile identity = %q, want %q", session.profile.ID, srv.Identity.ID)
	}
	if _, ok := store.GetItem("token"); ok {
		t.Fatal("a fresh pairing wrote a global token")
	}
	if _, ok := store.GetItem("serverUrl"); ok {
		t.Fatal("a fresh pairing wrote a global address")
	}
	if token, _ := session.store.GetItem("token"); token != cfg.Token {
		t.Fatalf("the environment's token = %q", token)
	}
	if _, ok := store.GetItem("environments:v1"); !ok {
		t.Fatal("the paired environment was not saved")
	}

	// A second client reading the same storage reconnects from the saved
	// profile, without the old single-environment keys.
	post2 := &testPost{}
	restarted := newManagerForTest(post2, store)
	restarted.start()
	t.Cleanup(func() {
		for _, s := range restarted.sessions {
			s.disposeEnvironmentSession()
		}
	})
	restored := restarted.sessions[srv.Identity.ID]
	if restored == nil {
		t.Fatalf("the saved environment did not load: %+v", restarted.profiles)
	}
	tester2 := &Tester{post: post2, tt: ui.NewTester(func(*ui.Context) {}, 800, 600)}
	tester2.wait(t, 15*time.Second, func() bool { return restored.connected }, "the saved environment to reconnect")
	if restarted.current != srv.Identity.ID || restarted.active != restored {
		t.Fatalf("restart restored current=%q active=%v", restarted.current, restarted.active != nil)
	}
}
