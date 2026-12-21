package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/orchestrator"
	"github.com/tk103331/roam/internal/proto"
)

// TestMobileBackWalksUpSubpages presses back on each phone subpage and
// checks it returns one level instead of leaving the app.
func TestMobileBackWalksUpSubpages(t *testing.T) {
	oldBack := mobileBackKey
	mobileBackKey = func() bool { return true }
	t.Cleanup(func() { mobileBackKey = oldBack })
	srv, ts, cfg := startEnv(t)
	srv.Service.Providers.Register(sideRunner{})
	ctx := context.Background()
	project, err := srv.Service.CreateProject(ctx, "Mobile", gitRepo(t))
	if err != nil {
		t.Fatal(err)
	}
	thread, err := srv.Service.CreateThread(ctx, orchestrator.CreateThreadInput{
		ProjectID: project.ID, Title: "Mobile thread", Provider: "side-fake", Model: "side-fake-1",
		Permission: proto.PermissionFullAccess,
	})
	if err != nil {
		t.Fatal(err)
	}
	tester, session := startAppAt(t, ts, cfg, 390, 800, nil)
	tester.wait(t, 15*time.Second, func() bool {
		return session != nil && session.connected && len(session.threads) == 1
	}, "connect")
	back := func(what string, want func() bool) {
		t.Helper()
		if !session.backAvailable() {
			t.Fatalf("%s: back is unavailable", what)
		}
		tester.tt.Key(0, ui.KeyEscape)
		tester.pump()
		if !want() {
			t.Fatalf("%s: back did not return one level", what)
		}
	}

	// New thread -> home.
	session.openNewThreadIn(project.ID)
	tester.wait(t, 15*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		return session.showNewThread && !session.newThreadBranchesBusy
	}, "new thread")
	// An open menu takes the first press: it closes and the page stays.
	if err := tester.tt.Click(i18n.T("Project: ") + project.Name); err != nil {
		t.Fatalf("open the project menu: %v", err)
	}
	tester.pump()
	if !tester.tt.HasText(i18n.T("New project")) {
		t.Fatalf("the project menu did not open: %v", tester.tt.Texts())
	}
	tester.tt.Key(0, ui.KeyEscape)
	tester.pump()
	if tester.tt.HasText(i18n.T("New project")) {
		t.Fatal("back did not close the project menu")
	}
	if !session.showNewThread {
		t.Fatal("closing the menu also closed the new-thread page")
	}
	back("new thread", func() bool { return !session.showNewThread })

	// Thread -> thread list.
	session.selectThread(thread.ID)
	tester.wait(t, 15*time.Second, func() bool { return session.detail.Thread.ID == thread.ID }, "thread")
	back("thread", func() bool { return session.selected == "" })

	// Thread surface -> thread -> thread list.
	session.selectThread(thread.ID)
	tester.wait(t, 15*time.Second, func() bool { return session.detail.Thread.ID == thread.ID }, "thread again")
	session.openMobileSurface("files")
	tester.pump()
	back("thread surface", func() bool { return session.mobileSurface == "" && session.selected == thread.ID })
	back("thread after surface", func() bool { return session.selected == "" })

	// Settings detail -> settings index -> threads tab.
	session.mobilePage = "settings"
	session.mobileSettingsDetail = "general"
	tester.pump()
	back("settings detail", func() bool { return session.mobilePage == "settings" && session.mobileSettingsDetail == "" })
	back("settings index", func() bool { return session.mobilePage == "threads" })

	// Projects tab -> threads tab.
	session.mobilePage = "projects"
	tester.pump()
	back("projects tab", func() bool { return session.mobilePage == "threads" })

	// On the home screen back is left to the system.
	if session.backAvailable() {
		t.Fatal("home screen should not consume back")
	}
}

// TestMobileNewThreadWorkspaceRow keeps the project, checkout and branch
// choices visible on one line on a phone, and drops the desktop
// "Enter to send" hint from the phone's new-thread composer.
func TestMobileNewThreadWorkspaceRow(t *testing.T) {
	srv, ts, cfg := startEnv(t)
	ctx := context.Background()
	project, err := srv.Service.CreateProject(ctx, "Mobile workspace", gitRepo(t))
	if err != nil {
		t.Fatal(err)
	}
	tester, session := startAppAt(t, ts, cfg, 390, 800, nil)
	tester.wait(t, 15*time.Second, func() bool {
		return session != nil && session.connected && len(session.projects) == 1
	}, "connect")
	session.openNewThreadIn(project.ID)
	tester.wait(t, 15*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		return session.showNewThread && !session.newThreadBranchesBusy
	}, "branches")
	tester.pump()

	projectBtn, ok := tester.tt.Access(i18n.T("Project: ") + project.Name)
	if !ok {
		t.Fatalf("the project choice is missing: %v", tester.tt.Texts())
	}
	worktreeBtn, ok := tester.tt.Access(i18n.T("Worktree: ") + i18n.T("Checkout"))
	if !ok {
		t.Fatalf("the checkout choice is missing: %v", tester.tt.Texts())
	}
	branchBtn, ok := tester.tt.Access(i18n.T("Branch: ") + session.newThreadBase)
	if !ok {
		t.Fatalf("the branch choice is missing: %v", tester.tt.Texts())
	}
	for _, tc := range []struct {
		name string
		rect ui.Rect
	}{{"project", projectBtn.Bounds}, {"checkout", worktreeBtn.Bounds}, {"branch", branchBtn.Bounds}} {
		if tc.rect.H < 28 || tc.rect.H > 48 {
			t.Fatalf("%s pill height = %.1f, want a compact button", tc.name, tc.rect.H)
		}
		if tc.rect.Y+tc.rect.H > worktreeBtn.Bounds.Y+worktreeBtn.Bounds.H+1 {
			t.Fatalf("%s wrapped onto another row: %+v vs %+v", tc.name, tc.rect, worktreeBtn.Bounds)
		}
		if tc.rect.X < 0 || tc.rect.X+tc.rect.W > 390 {
			t.Fatalf("%s extends outside the window: %+v", tc.name, tc.rect)
		}
	}
	if tester.tt.HasText(i18n.T("Enter to send")) {
		t.Fatal("the phone's new-thread composer still shows the desktop Enter hint")
	}
	hero, ok := tester.tt.Access(i18n.T("What should we build?"))
	if !ok || hero.Bounds.Y < 150 || hero.Bounds.Y+hero.Bounds.H > worktreeBtn.Bounds.Y {
		t.Fatalf("the greeting is not centered above the composer: %+v (present=%v)", hero.Bounds, ok)
	}
	create, ok := tester.tt.Access(i18n.T("Create thread"))
	if !ok || create.Bounds.X+create.Bounds.W > 390 {
		t.Fatalf("the create action is clipped: %+v (present=%v)", create.Bounds, ok)
	}
	// The workspace choices and composer sit at the bottom of the page,
	// not right under the header with blank room under the composer.
	if worktreeBtn.Bounds.Y < 400 {
		t.Fatalf("the workspace choices stay at the top: %+v", worktreeBtn.Bounds)
	}
	if create.Bounds.Y+create.Bounds.H < 740 {
		t.Fatalf("the composer is not pinned to the bottom: %+v", create.Bounds)
	}
	// Agent, model and the Config button share one row in the composer;
	// the permission lives inside Config as it does in a conversation.
	controls := []struct {
		name string
		rect ui.Rect
	}{}
	for _, label := range []string{
		i18n.T("Agent") + " " + session.newThreadAgentLabel(),
		i18n.T("Model"),
		i18n.T("Config"),
	} {
		item, ok := tester.tt.Access(label)
		if !ok {
			t.Fatalf("composer control %q is missing: %v", label, tester.tt.Texts())
		}
		controls = append(controls, struct {
			name string
			rect ui.Rect
		}{label, item.Bounds})
	}
	for _, item := range controls[1:] {
		if !verticalOverlap(item.rect, controls[0].rect) {
			t.Fatalf("%s wrapped below %s: %+v vs %+v", item.name, controls[0].name, item.rect, controls[0].rect)
		}
	}
	if config := controls[2].rect; config.X < 0 || config.X+config.W > 390 {
		t.Fatalf("the Config button is clipped: %+v", config)
	}
	if permission := session.newThreadPermissionOption().pillLabel(); tester.tt.HasText(permission) {
		t.Fatalf("the permission pill %q is still shown outside Config", permission)
	}
	if err := tester.tt.Click(i18n.T("Config")); err != nil {
		t.Fatalf("open the Config popover: %v", err)
	}
	tester.pump()
	if !tester.tt.HasText(i18n.T("Set what the agent may change in this thread.")) {
		t.Fatalf("the Config popover did not open: %v", tester.tt.Texts())
	}
	if err := tester.tt.Click(string(proto.PermissionSupervised)); err != nil {
		t.Fatalf("choose a permission in Config: %v", err)
	}
	tester.pump()
	if session.newThreadPerm != proto.PermissionSupervised {
		t.Fatalf("new thread permission = %q, want supervised", session.newThreadPerm)
	}
}

// TestMobileConnectionNoticeSitsAtBottom keeps connection state and errors
// out of the phone's header: the notice docks at the bottom of the view.
func TestMobileConnectionNoticeSitsAtBottom(t *testing.T) {
	_, ts, cfg := startEnv(t)
	tester, session := startAppAt(t, ts, cfg, 390, 800, nil)
	tester.wait(t, 15*time.Second, func() bool {
		return session != nil && session.connected
	}, "connect")

	session.blockTransport(errors.New("unauthorized"))
	tester.pump()
	action, ok := tester.tt.Access(i18n.T("Update token"))
	if !ok {
		t.Fatalf("the authorization action is missing: %v", tester.tt.Texts())
	}
	if action.Bounds.Y < 600 || action.Bounds.Y+action.Bounds.H > 800 {
		t.Fatalf("the authorization notice is not docked at the bottom: %+v", action.Bounds)
	}

	session.transportBlocked = false
	session.offline = false
	session.connErr = "network unreachable"
	tester.pump()
	notice, ok := tester.tt.Access("network unreachable")
	if !ok {
		t.Fatalf("the connection error is missing: %v", tester.tt.Texts())
	}
	if notice.Bounds.Y < 600 {
		t.Fatalf("the error notice stayed at the top: %+v", notice.Bounds)
	}
	if header, ok := tester.tt.Access(i18n.T("Search threads")); !ok || header.Bounds.Y > 120 {
		t.Fatalf("the notice pushed the header down: %+v (present=%v)", header.Bounds, ok)
	}

	session.connErr = ""
	tester.pump()
	if tester.tt.HasText("network unreachable") {
		t.Fatal("the error notice stays after it was cleared")
	}
}
