package app

import (
	"fmt"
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

func TestUISidebarThreadTooltip(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/threads/thread/terminals" {
			t.Errorf("unexpected request on hover: %s %s", r.Method, r.URL.Path)
			return
		}
		requests.Add(1)
		fmt.Fprint(w, `{"sessions":[{"id":"active"},{"id":"old","exited":true}]}`)
	}))
	defer server.Close()
	post := &testPost{}
	m := newManagerForTest(post, memoryStorage(nil))
	for _, env := range []string{"home", "work"} {
		s := m.newSession(client.EnvironmentProfile{ID: env, Hostname: env + "-host"})
		t.Cleanup(s.disposeEnvironmentSession)
		s.connected = true
		s.projects = []proto.Project{{ID: "repo", Name: env + " project"}}
		s.threads = []proto.Thread{{ID: "thread", ProjectID: "repo", Title: env + " thread", Branch: env + "-branch", Provider: "opencode", Model: "flash"}}
		s.models = []proto.Model{{ID: "flash", Name: env + " model", Provider: "opencode"}}
		m.profiles = append(m.profiles, s.profile)
		m.sessions[env] = s
	}
	m.active, m.current = m.sessions["home"], "home"
	m.sessions["work"].cli = client.New(server.URL, "")
	tt := ui.NewTester((&clientApp{manager: m}).root, 960, 580)
	tester := &Tester{tt: tt, post: post, manager: m}
	tester.pump()
	row, ok := tt.Find("work thread")
	if !ok {
		t.Fatal("missing remote thread")
	}
	tt.Move(row.X+4, row.Y+4)
	if tt.HasText("work-branch") || requests.Load() != 0 {
		t.Fatal("preview opened before the hover delay")
	}
	tt.Advance(time.Second)
	tester.pump()
	model, ok := tt.Find("work model · OpenCode")
	if !ok || model.X < 260 || !tt.HasText("work-branch") {
		t.Fatalf("missing remote details beside the sidebar: %+v %v", model, tt.Texts())
	}
	tester.wait(t, 3*time.Second, func() bool { return tt.HasText(i18n.T("1 terminal running")) }, "live shell count")
	tt.Move(row.X+8, row.Y+24)
	tt.Advance(time.Second)
	if !tt.HasText("work-branch") || requests.Load() != 1 || m.current != "home" || m.active.selected != "" {
		t.Fatal("moving within a row reset the preview or changed the active thread")
	}
	home, ok := tt.Find("home thread")
	if !ok {
		t.Fatal("missing local thread")
	}
	tt.Move(home.X+4, home.Y+4)
	tt.Advance(time.Second)
	tester.pump()
	if !tt.HasText("home-branch") || tt.HasText("work-branch") || tt.HasText(i18n.T("1 terminal running")) {
		t.Fatal("preview mixed details from different environments")
	}
	tt.Move(620, 400)
	tester.pump()
	if tt.HasText("home-branch") {
		t.Fatal("preview stayed visible after leaving the row")
	}
}
