package app

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/client"
	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/proto"
)

func TestUIEnvironmentTitleUsesServerHostname(t *testing.T) {
	srv, ts, cfg := startEnv(t)
	srv.Hostname = "build-mac"
	tester, session := startAppAt(t, ts, cfg, 1100, 760, nil)
	tester.wait(t, 10*time.Second, func() bool { return session.connected }, "connect")
	field := i18n.T("Environment title")
	checkTitle := func(want string) {
		t.Helper()
		session.openSettings()
		tester.pump()
		if input, ok := tester.tt.AccessByRole(ui.RoleTextField, field); !ok || input.Value != want {
			t.Fatalf("environment title = %q, want %q (present=%v)", input.Value, want, ok)
		}
	}
	edit := func(title, want string) {
		t.Helper()
		if err := tester.tt.Click(field); err != nil {
			t.Fatal(err)
		}
		tester.tt.Key(ui.Cmd, ui.KeyA)
		if title == "" {
			tester.tt.Key(0, ui.KeyBackspace)
		} else {
			tester.tt.Type(title)
		}
		tester.pump()
		if err := tester.tt.Click(i18n.T("Save")); err != nil {
			t.Fatal(err)
		}
		tester.wait(t, 5*time.Second, func() bool {
			return srv.Service.Settings(t.Context()).Title == want
		}, "save environment title")
		session.closeSettings()
		tester.pump()
	}
	checkTitle("build-mac")
	edit("Build machine", "Build machine")
	checkTitle("Build machine")
	edit("", proto.DefaultSettings().Title)
	checkTitle("build-mac")
}

// TestUIEnvironmentCredentialsAndAlias opens the environments section of
// the settings and uses its entries: the name an environment carries and
// the token that lets this client ask it for work.
func TestUIEnvironmentCredentialsAndAlias(t *testing.T) {
	_, ts, cfg := startEnv(t)
	tester, session := startApp(t, ts, cfg, nil)
	tester.wait(t, 15*time.Second, func() bool {
		return session != nil && session.connected
	}, "the environment to connect")

	session.openSettings()
	tester.pump()
	if err := tester.tt.Click(i18n.T("Environments")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if !tester.tt.HasText(i18n.T("Add environment")) {
		t.Fatalf("the environments section did not open: %v", tester.tt.Texts())
	}

	// The alias editor names the environment on this client.
	if err := tester.tt.Click(i18n.T("Edit alias")); err != nil {
		t.Fatalf("open the alias editor: %v", err)
	}
	tester.pump()
	if !tester.tt.HasText(i18n.T("Save alias")) {
		t.Fatalf("the alias editor did not open: %v", tester.tt.Texts())
	}
	if err := tester.tt.Click(i18n.T("Alias")); err != nil {
		t.Fatalf("focus the alias field: %v", err)
	}
	tester.tt.Type("Work laptop")
	tester.pump()
	if err := tester.tt.Click(i18n.T("Save alias")); err != nil {
		t.Fatalf("save the alias: %v", err)
	}
	tester.pump()
	m := tester.manager
	profile := m.find(m.current)
	if profile.Alias != "Work laptop" {
		t.Fatalf("the environment's alias is %q, want %q", profile.Alias, "Work laptop")
	}
	if m.environmentNames()[profile.ID] != "Work laptop" {
		t.Fatalf("the environment is still named %q", m.environmentNames()[profile.ID])
	}

	// The token dialog changes the token the environment answers to.
	if err := tester.tt.Click(i18n.T("Update token")); err != nil {
		t.Fatalf("open the token dialog: %v", err)
	}
	tester.pump()
	if !tester.tt.HasText(i18n.T("Environment token")) {
		t.Fatalf("the token dialog did not open: %v", tester.tt.Texts())
	}
	if !tester.tt.HasText(i18n.T("Save and reconnect")) {
		t.Fatalf("the token dialog has no save action: %v", tester.tt.Texts())
	}
	// An empty token is refused, and the dialog stays open.
	if err := tester.tt.Click(i18n.T("Save and reconnect")); err != nil {
		t.Fatalf("save an empty token: %v", err)
	}
	tester.pump()
	if !tester.tt.HasText(i18n.T("Environment token")) {
		t.Fatal("the token dialog closed on an empty token")
	}
	if !tester.tt.HasText(i18n.T("Enter the environment token.")) {
		t.Fatalf("the token dialog did not report the empty token: %v", tester.tt.Texts())
	}
}

func TestUIAddAndForgetEnvironment(t *testing.T) {
	for _, size := range []struct {
		name          string
		width, height int
	}{{"desktop", 1100, 760}, {"mobile", 390, 700}} {
		t.Run(size.name, func(t *testing.T) {
			_, first, firstConfig := startEnv(t)
			secondServer, second, secondConfig := startEnv(t)
			tester, session := startAppAt(t, first, firstConfig, size.width, size.height, nil)
			tester.wait(t, 5*time.Second, func() bool { return session.connected }, "first environment")
			m := tester.manager
			click := func(label string) {
				t.Helper()
				tester.pump()
				if err := tester.tt.Click(i18n.T(label)); err != nil {
					t.Fatal(err)
				}
			}
			openSettings := func() {
				session.openSettings()
				if size.name == "mobile" {
					session.openMobileSettingsSection("environments")
				} else {
					session.setSettingsSection("environments")
				}
			}
			openSettings()
			click("Add environment")
			tester.pump()
			pending := m.pending
			if pending == nil || !tester.tt.HasText(i18n.T("Server address")) {
				t.Fatal("add environment did not open its form")
			}
			click("Cancel")
			if m.pending != nil || pending.lifetime.Err() == nil {
				t.Fatal("cancel did not dispose the pending session")
			}
			openSettings()
			click("Add environment")
			click("Server address")
			tester.tt.Type(second.URL)
			click("Token")
			tester.tt.Type(secondConfig.Token)
			click("Connect")
			id := secondServer.Identity.ID
			tester.wait(t, 5*time.Second, func() bool { return m.sessions[id] != nil && m.sessions[id].connected }, "second environment")
			if m.active != session || m.pending != nil {
				t.Fatal("adding an environment changed the active workspace or left the form open")
			}
			added := m.sessions[id]
			openSettings()
			click("Set as default")
			if m.defaultID != id || m.active != session {
				t.Fatal("setting the default changed the active environment or did not apply")
			}
			saved := newManagerForTest(tester.post, m.store)
			if saved.defaultID != id || saved.current != session.profile.ID {
				t.Fatal("default and active environments were not persisted independently")
			}
			added.openCredentials()
			tester.pump()
			if !tester.tt.HasText(i18n.T("Environment token")) || m.active != session {
				t.Fatal("opening another environment's credentials switched workspaces or did not open the dialog")
			}
			click("Cancel")

			added.drafts["thread"] = "keep me"
			m.forgetID, m.forgetOpen = id, true
			click("Cancel")
			if m.sessions[id] != added {
				t.Fatal("cancel removed the environment")
			}
			m.forgetID, m.forgetOpen = id, true
			click("Forget")
			added.post(func() { t.Error("callback ran for a forgotten session") })
			tester.pump()
			if m.sessions[id] != nil || m.find(id).ID != "" {
				t.Fatal("the forgotten environment is still saved")
			}
			if _, ok := added.store.GetItem("token"); ok {
				t.Fatal("forget kept the saved token")
			}
			if draft, _ := added.store.GetItem("drafts"); draft != `{"thread":"keep me"}` {
				t.Fatalf("forget changed the saved draft: %q", draft)
			}
		})
	}
}

func TestInvalidReplacementTokenKeepsConnection(t *testing.T) {
	_, ts, cfg := startEnv(t)
	tester, session := startApp(t, ts, cfg, nil)
	tester.wait(t, 5*time.Second, func() bool { return session.connected }, "environment")
	before := session.client()
	session.openCredentials()
	session.credentialToken = "invalid-replacement-token"
	session.updateCredentials()
	tester.wait(t, 5*time.Second, func() bool { return session.credentialError != "" }, "replacement token rejection")
	if session.client() != before || !session.settingsConnectionReady() || session.profile.Token != cfg.Token {
		t.Fatal("a rejected replacement token changed the working connection")
	}
}

func TestDirectRouteRejectionKeepsHealthyRelay(t *testing.T) {
	server, ts, cfg := startEnv(t)
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/state" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		server.Handler().ServeHTTP(w, r)
	}))
	t.Cleanup(direct.Close)
	tester, session := startApp(t, ts, cfg, nil)
	tester.wait(t, 5*time.Second, func() bool { return session.connected }, "healthy environment")
	profile := session.profile
	profile.Routes = []client.Route{{URL: ts.URL, Kind: "relay"}, {URL: direct.URL, Kind: "direct"}}
	tester.manager.update(profile)
	session.routeRecovery.enter(time.Now().Add(-relayResidence), "relay")
	before := session.client()
	session.tryAlternateRoute(before, true)
	if !session.routing {
		t.Fatal("direct route probe did not start")
	}
	tester.wait(t, 5*time.Second, func() bool { return !session.routing }, "direct route rejection")
	if session.client() != before || !session.settingsConnectionReady() {
		t.Fatal("direct route rejection interrupted a healthy Relay connection")
	}
}

func TestUIEnvironmentRouteChangeVerifiesIdentity(t *testing.T) {
	server, original, cfg := startEnv(t)
	other, _, _ := startEnv(t)
	var receivedToken atomic.Bool
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			receivedToken.Store(true)
		}
		other.Handler().ServeHTTP(w, r)
	}))
	t.Cleanup(foreign.Close)
	moved := httptest.NewServer(server.Handler())
	t.Cleanup(moved.Close)
	tester, session := startApp(t, original, cfg, nil)
	tester.wait(t, 5*time.Second, func() bool { return session.connected }, "original address")
	m := tester.manager
	id := session.profile.ID
	// The test transport binds to loopback, while this scenario edits a
	// manually paired remote profile.
	m.localID = ""
	m.store.RemoveItem(localEnvironmentID)
	profile := session.profile
	m.update(profile)
	session.drafts["thread"] = "keep this draft"
	session.openSettings()
	session.setSettingsSection("environments")
	tester.pump()
	if err := tester.tt.Click(i18n.T("Routes")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if !tester.tt.HasText(i18n.T("In use")) || !tester.tt.HasText(original.URL) {
		t.Fatal("route dialog does not show the active address")
	}
	editor := m.routeEditor
	editor.address = foreign.URL
	editor.removed[original.URL] = true
	editor.preference = "direct-only"
	editor.save()
	tester.wait(t, 5*time.Second, func() bool { return editor.err != "" }, "wrong environment to be rejected")
	if receivedToken.Load() || session.client().BaseURL != original.URL || len(session.profile.Routes) != 1 || session.profile.Routes[0].URL != original.URL {
		t.Fatal("rejected edit sent credentials or changed the existing connection")
	}
	editor.address = moved.URL
	editor.save()
	tester.wait(t, 5*time.Second, func() bool { return !editor.open }, "verified address to be saved")
	saved := newManagerForTest(tester.post, m.store).find(id)
	if saved.Preference != "direct-only" || len(saved.Routes) != 1 || saved.Routes[0].URL != moved.URL || session.client().BaseURL != moved.URL {
		t.Fatalf("the route edit did not persist: %#v", saved.Routes)
	}
	if m.active != session || m.sessions[id] != session || session.drafts["thread"] != "keep this draft" {
		t.Fatal("changing the route replaced the workspace or its draft")
	}
}

// TestGraphLanes lays a history out in lanes: a commit takes the lane
// that waited for it, and a merge opens a lane of its own.
func TestGraphLanes(t *testing.T) {
	commits := []proto.GraphCommit{
		{Hash: "c3", Parents: []string{"c2"}},
		{Hash: "c2", Parents: []string{"c1", "b1"}},
		{Hash: "c1", Parents: []string{"root"}},
		{Hash: "b1", Parents: []string{"root"}},
		{Hash: "root"},
	}
	rows, lanes := graphLanes(commits)
	if len(rows) != len(commits) {
		t.Fatalf("the graph has %d rows, want %d", len(rows), len(commits))
	}
	if lanes != 2 {
		t.Fatalf("the graph has %d lanes, want 2", lanes)
	}
	if rows[0].lane != 0 {
		t.Fatalf("the newest commit sits in lane %d, want 0", rows[0].lane)
	}
	if rows[1].lane != 0 {
		t.Fatalf("the merge sits in lane %d, want 0", rows[1].lane)
	}
	// The side branch takes a lane of its own and passes the merge.
	found := false
	for i := range rows {
		if rows[i].lane == 1 {
			found = true
			if i >= 2 && !rows[2].lanes[1] {
				t.Fatal("the side branch's lane does not pass the merge")
			}
		}
	}
	if !found {
		t.Fatal("the side branch took no lane of its own")
	}
}
