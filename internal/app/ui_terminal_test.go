package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/client"
	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/orchestrator"
	"github.com/tk103331/roam/internal/proto"
)

// Deliver an old shell response after leaving and re-entering a thread.
// The currently pending request must retain ownership of the toolbar.
func TestTerminalDelayedReply(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			http.Error(w, "stale error", http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, `{"sessions":[{"id":"old","threadId":"a"}]}`)
	}))
	defer server.Close()
	m := newManagerForTest(&testPost{}, memoryStorage(nil))
	s := m.newSession(client.EnvironmentProfile{ID: "local"})
	t.Cleanup(s.disposeEnvironmentSession)
	posted := make(chan func(), 2)
	s.post = func(fn func()) { posted <- fn }
	s.selected, s.cli = "a", client.New(server.URL, "")
	next := func() func() {
		t.Helper()
		select {
		case done := <-posted:
			return done
		case <-time.After(5 * time.Second):
			t.Fatal("missing terminal reply")
			return nil
		}
	}
	s.showSurface("terminal")
	old := next()
	s.setRightOpen(false)
	s.cli = nil
	s.selectThread("b")
	s.selectThread("a")
	s.cli = client.New(server.URL, "")
	s.newTerminal()
	failed := next()
	old()
	if !s.terminalBusy || s.terminalSession.ID != "" || len(s.terminals) > 0 {
		t.Fatal("delayed terminal list replaced the newer request")
	}
	s.closeSurface("terminal")
	failed()
	if s.terminalBusy || s.terminalErr != "" {
		t.Fatal("a closed tab applied its late error")
	}
}

// TestUITerminalExitedShell opens the thread's terminal, ends the shell,
// and restarts it from the surface's banner.
func TestUITerminalExitedShell(t *testing.T) {
	if err := terminal.Load(); err != nil {
		t.Skipf("terminal library unavailable: %v", err)
	}
	srv, ts, cfg := startEnv(t)
	ctx := context.Background()
	project, err := srv.Service.CreateProject(ctx, "Repo", gitRepo(t))
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	thread, err := srv.Service.CreateThread(ctx, orchestrator.CreateThreadInput{
		ProjectID: project.ID, Title: "Shell", Provider: "claude", Model: "test-model", Permission: proto.PermissionFullAccess,
	})
	if err != nil {
		t.Fatalf("thread: %v", err)
	}

	tester, session := startApp(t, ts, cfg, nil)
	tester.wait(t, 15*time.Second, func() bool {
		return session != nil && session.connected
	}, "the environment to connect")
	tester.wait(t, 15*time.Second, func() bool {
		return len(session.threads) == 1
	}, "the thread list to arrive")
	session.selectThread(thread.ID)
	tester.wait(t, 10*time.Second, func() bool {
		return session.detail.Thread.ID == thread.ID
	}, "the detail to load")

	// The terminal surface opens the shell and attaches to it.
	session.showSurface("terminal")
	tester.wait(t, 20*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		return session.terminalSession.ID != "" && !session.terminalBusy
	}, "the terminal session to open")
	attached := false
	tester.wait(t, 20*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		term := session.terminalHub.get(session.terminalSession.ID)
		attached = term != nil
		return attached
	}, "the terminal to attach")

	first := session.terminalSession.ID
	attachedTerm := session.terminalHub.get(first)
	session.showSurface("files")
	tester.pump()
	session.showSurface("terminal")
	tester.pump()
	if session.terminalHub.get(first) != attachedTerm || session.terminalBusy {
		t.Fatal("switching tools detached the shell")
	}
	if _, ok := tester.tt.Access(i18n.T("Switch terminal")); ok {
		t.Fatal("the terminal still has a second tab bar")
	}
	click := func(label string) {
		t.Helper()
		if err := tester.tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tester.pump()
	}
	choose := func(label string) {
		t.Helper()
		if err := tester.tt.ChooseMenuItem(label); err != nil {
			t.Fatal(err)
		}
		tester.pump()
	}
	click(i18n.T("Add surface"))
	choose(i18n.T("New terminal"))
	tester.wait(t, 10*time.Second, func() bool {
		return len(session.terminals) == 2 && session.terminalSession.ID != first && !session.terminalBusy
	}, "second shell")
	second := session.terminalSession.ID
	one, two := i18n.T("Terminal %d", 1), i18n.T("Terminal %d", 2)
	session.closeSurface("files")
	tester.tt = ui.NewTester((&clientApp{manager: tester.manager}).root, 800, 600)
	tester.pump()
	for _, title := range []string{one, two} {
		button, found := tester.tt.Access(title)
		closeButton, closeFound := tester.tt.Access(i18n.T("Close ") + title)
		menu, menuFound := tester.tt.Access(i18n.T("Open tabs"))
		if !found || !closeFound || !menuFound || button.Bounds.Y >= 44 || closeButton.Bounds.X+closeButton.Bounds.W > menu.Bounds.X {
			t.Fatalf("%s does not fit in the panel header: %+v %+v %+v", title, button.Bounds, closeButton.Bounds, menu.Bounds)
		}
	}
	tester.tt.Key(ui.Ctrl, ui.KeyTab)
	tester.pump()
	if session.terminalSession.ID != first {
		t.Fatal("Ctrl+Tab did not cycle between terminals")
	}
	tester.tt.Key(ui.Ctrl|ui.Shift, ui.KeyTab)
	tester.pump()
	if session.terminalSession.ID != second {
		t.Fatal("Ctrl+Shift+Tab did not return to the second terminal")
	}
	tester.tt.SetSize(1100, 760)
	tester.pump()
	click(i18n.T("Open tabs"))
	choose(one)
	if session.terminalSession.ID != first || session.terminalHub.get(first) != attachedTerm {
		t.Fatal("switching shells replaced the original terminal")
	}
	click(i18n.T("Expand right panel"))
	click(two)
	if session.terminalSession.ID != second {
		t.Fatal("clicking the second tab did not select its shell")
	}
	click(i18n.T("Close ") + two)
	if _, alive := srv.Terminals.Get(second); !alive || session.terminalHub.get(second) != nil || session.terminalSession.ID != first {
		t.Fatal("closing a terminal tab should detach just that shell")
	}
	click(i18n.T("Add surface"))
	choose(i18n.T("Reopen") + " " + two)
	if session.terminalSession.ID != second || len(session.terminals) != 2 {
		t.Fatal("reopening a detached tab should reuse its shell")
	}
	if err := tester.tt.RightClick(two); err != nil {
		t.Fatal(err)
	}
	choose(i18n.T("End shell"))
	tester.wait(t, 10*time.Second, func() bool {
		_, alive := srv.Terminals.Get(second)
		return !alive && session.terminalHub.get(second) == nil && session.terminalSession.ID == first
	}, "only the second shell to close")

	// Ending the shell shows the restart banner.
	tester.wait(t, 15*time.Second, func() bool {
		list := srv.Terminals.List(thread.ID)
		if len(list) == 0 {
			return false
		}
		list[0].Write([]byte("exit\n"))
		return true
	}, "the shell to end")
	tester.wait(t, 15*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		return session.terminalHub.exited(session.terminalSession.ID)
	}, "the exit to show")

	// Restarting brings a fresh shell.
	if err := tester.tt.Click(i18n.T("Restart")); err != nil {
		t.Fatal(err)
	}
	tester.wait(t, 20*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		return session.terminalSession.ID != "" && session.terminalSession.ID != first && !session.terminalSession.Exited && !session.terminalBusy
	}, "the shell to restart")
	if session.terminalHub.get(first) != nil {
		t.Fatal("restart retained the exited terminal")
	}
	restarted := session.terminalSession.ID
	session.showSurface("files")
	session.closeSurface("terminal")
	if _, alive := srv.Terminals.Get(restarted); !alive || session.terminalHub.get(restarted) != nil {
		t.Fatal("closing the background terminal tab should only detach the client")
	}
}
