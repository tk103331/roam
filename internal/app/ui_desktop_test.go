package app

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/client"
	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/orchestrator"
	"github.com/tk103331/roam/internal/proto"
)

// Exercise the rendered controls and their positions, including a window
// resize: saved panel widths must describe the panel, not the transcript.
func TestUIDesktopLayout(t *testing.T) {
	_, ts, cfg := startEnv(t)
	tester, session := startAppAt(t, ts, cfg, 1280, 820, nil)
	tester.wait(t, 15*time.Second, func() bool {
		return session != nil && session.connected
	}, "the environment to connect")

	click := func(label string) {
		t.Helper()
		if err := tester.tt.Click(i18n.T(label)); err != nil {
			t.Fatalf("click %s: %v", label, err)
		}
		tester.pump()
	}
	if _, ok := tester.tt.Access(i18n.T("Search threads")); !ok {
		t.Fatal("sidebar search is missing")
	}
	click("Toggle sidebar")
	if session.sidebarOpen {
		t.Fatal("sidebar did not close")
	}
	if _, ok := tester.tt.Access(i18n.T("Search threads")); ok {
		t.Fatal("hidden sidebar still renders its search field")
	}
	click("Toggle sidebar")
	if _, ok := tester.tt.Access(i18n.T("Search threads")); !ok {
		t.Fatal("sidebar did not return")
	}

	// With no surface tabs, the panel's title marks its left edge.
	session.tabs = nil
	click("Toggle right panel")
	for _, width := range []int{900, 1280, 1600} {
		tester.tt.SetSize(width, 820)
		tester.pump()
		title, ok := tester.tt.Find(i18n.T("Surfaces"))
		if !ok {
			t.Fatal("panel title is missing")
		}
		panelWidth := float32(360)
		if width == 900 {
			panelWidth = 280
		}
		if want := float32(width) - panelWidth; math.Abs(float64(title.X-want)) > 24 {
			t.Fatalf("window %d: panel starts at %.1f, want near %.1f", width, title.X, want)
		}
	}
	if !tester.tt.HasText(i18n.T("Open a surface")) {
		t.Fatal("the empty panel does not offer a surface picker")
	}
	click("Files")
	if session.surface != "files" || len(session.tabs) != 1 {
		t.Fatal("the empty panel's Files action did not open a tab")
	}
	session.openSurface("diff")
	tester.pump()
	click("Close Files")
	if session.surface != "diff" || len(session.tabs) != 1 || session.tabs[0] != "diff" {
		t.Fatal("closing a background tab changed the active surface")
	}
	click("Close Diff")
	if !tester.tt.HasText(i18n.T("Open a surface")) {
		t.Fatal("closing the last surface did not restore the picker")
	}
	click("Close right panel")
	if session.rightOpen {
		t.Fatal("panel did not close")
	}
}

func TestUIDesktopThreadHistory(t *testing.T) {
	m := newManagerForTest(&testPost{}, memoryStorage(nil))
	for _, env := range []string{"one", "two"} {
		s := m.newSession(client.EnvironmentProfile{ID: env, Name: env})
		t.Cleanup(s.disposeEnvironmentSession)
		s.connected = true
		s.threads = []proto.Thread{{ID: "a"}, {ID: "b"}, {ID: "c"}}
		m.profiles = append(m.profiles, s.profile)
		m.sessions[env] = s
	}
	one, two := m.sessions["one"], m.sessions["two"]
	m.active, m.current = one, "one"
	app := &clientApp{manager: m}
	tt := ui.NewTester(app.root, 1440, 900)
	one.selectThread("a")
	tt.Frame()
	one.draft = "unsent in one"
	one.attachments = []proto.Attachment{{ID: "attachment"}}
	one.selectSidebarThread("one/b")
	tt.Frame()
	two.selectThread("c") // previously open in the other environment
	two.showNewThread = true
	one.selectSidebarThread("two/a")
	tt.Frame()
	if two.showNewThread || m.active != two || two.selected != "a" || two.draft != "" {
		t.Fatal("cross-environment selection did not open the requested thread")
	}
	two.draft = "unsent in two"
	if err := tt.Click(i18n.T("Previous thread")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if m.active != one || one.selected != "b" {
		t.Fatal("back visited an intermediate environment selection")
	}
	tt.Key(ui.Cmd, ui.KeyBracketLeft)
	tt.Frame()
	if one.selected != "a" || one.draft != "unsent in one" || len(one.attachments) != 1 {
		t.Fatal("keyboard back lost the draft or attachment")
	}
	one.removeThread("b")
	tt.Key(ui.Cmd, ui.KeyBracketRight)
	tt.Frame()
	if m.active != two || two.draft != "unsent in two" {
		t.Fatal("forward failed to skip a deleted thread or lost the second draft")
	}
	tt.Key(ui.Cmd, ui.KeyBracketLeft)
	tt.Frame()
	one.selectThread("c")
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyBracketRight)
	tt.Frame()
	if m.active != one || one.selected != "c" {
		t.Fatal("opening another thread after back retained the forward branch")
	}
}

func TestUIDesktopInboxFilters(t *testing.T) {
	m := newManagerForTest(&testPost{}, memoryStorage(nil))
	for _, env := range []string{"home", "work"} {
		s := m.newSession(client.EnvironmentProfile{ID: env, Name: env})
		t.Cleanup(s.disposeEnvironmentSession)
		s.connected = true
		s.projects = []proto.Project{{ID: "main", Name: "Main"}, {ID: "demo", Name: "Demo"}}
		s.threads = []proto.Thread{
			{ID: "recent", Title: env + " recent", ProjectID: "main", UpdatedAt: time.Now()},
			{ID: "running", Title: env + " running", ProjectID: "demo", Status: proto.ThreadRunning},
			{ID: "saved", Title: env + " saved", ProjectID: "demo"},
		}
		s.pinned = map[string]bool{"saved": true}
		s.attachmentDrafts["saved"] = []proto.Attachment{{Name: "report.md"}}
		m.profiles = append(m.profiles, s.profile)
		m.sessions[env] = s
	}
	home, work := m.sessions["home"], m.sessions["work"]
	m.active, m.current = home, "home"
	tt := ui.NewTester((&clientApp{manager: m}).root, 1100, 800)
	tt.Frame()
	var groups []string
	for _, row := range home.sidebarRows {
		if row.header {
			groups = append(groups, row.status)
		}
	}
	if strings.Join(groups, ",") != "pinned,working,threads,projects" {
		t.Fatalf("unexpected inbox order %v", groups)
	}
	home.showProjectThreads(work, "demo")
	tt.Frame()
	click := func(name string) {
		t.Helper()
		if err := tt.Click(i18n.T(name)); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("Filter threads")
	click("Drafts")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Type("REPORT.MD")
	tt.Frame()
	if len(home.sidebarRows) != 1 || home.sidebarLabel(0) != "work saved" || !tt.HasText(i18n.T("Draft: ")+"report.md") {
		t.Fatalf("combined project and draft filters did not isolate the attachment draft: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	if m.active != work || !work.showNewThread || work.newThreadProj != "demo" || work.sidebarFilter != home.sidebarFilter {
		t.Fatal("new thread did not follow the filtered project across environments")
	}
	click("Clear filters")
	if !tt.HasText("home running") || !tt.HasText("work running") {
		t.Fatal("clearing filters did not restore the full inbox")
	}
}

func TestUIDesktopExpandedPanel(t *testing.T) {
	tester, s := composerControlsEnv(t)
	app := &clientApp{manager: tester.manager}
	tt := ui.NewTester(app.root, 1440, 900)
	s.setRightWidth(410)
	for _, tab := range []string{"files", "diff", "graph", "browser"} {
		s.showSurface(tab)
	}
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(i18n.T(label)); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("Expand right panel")
	if _, ok := tt.Access(i18n.T("Send")); ok || !s.rightExpanded {
		t.Fatal("expanded panel did not take the conversation's space")
	}
	click("Diff")
	click("Close Diff")
	if s.surface != "graph" {
		t.Fatalf("closing a middle tab moved to %q, want graph", s.surface)
	}
	click("Restore split view")
	if _, ok := tt.Access(i18n.T("Send")); !ok || s.rightWidth != 410 {
		t.Fatal("split view did not restore the saved width and composer")
	}
	click("Expand right panel")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	tt.Frame()
	if s.rightOpen || s.rightExpanded {
		t.Fatal("shortcut did not dismiss the expanded panel")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	tt.Frame()
	if !s.rightOpen || s.rightExpanded || s.surface != "graph" {
		t.Fatal("reopening the panel did not restore the active tab in split view")
	}
}

func TestUIDesktopNewThreadWorkspace(t *testing.T) {
	srv, ts, cfg := startEnv(t)
	srv.Service.Providers.Register(sideRunner{})
	project, err := srv.Service.CreateProject(context.Background(), "Desktop workspace", gitRepo(t))
	if err != nil {
		t.Fatal(err)
	}
	tester, session := startAppAt(t, ts, cfg, 1000, 760, nil)
	tester.wait(t, 15*time.Second, func() bool {
		return session != nil && session.connected && len(session.projects) == 1 && len(session.providers) > 0
	}, "the project and providers to arrive")
	session.openNewThreadIn(project.ID)
	session.newThreadProv, session.newThreadModel = "side-fake", "side-fake-1"
	tester.wait(t, 10*time.Second, func() bool {
		return !session.newThreadBranchesBusy && len(session.newThreadBranches) > 0
	}, "the branches to arrive")
	field, ok := tester.tt.Access(i18n.T("New thread message"))
	if !ok || field.Bounds.H < 40 || field.Bounds.H > 90 {
		t.Fatalf("new thread field is not compact: %+v", field.Bounds)
	}
	if _, ok := tester.tt.Access(i18n.T("Project: ") + project.Name); !ok {
		t.Fatal("selected project is not named before opening its menu")
	}
	if _, ok := tester.tt.Access(i18n.T("Branch")); !ok {
		t.Fatal("Git project's branch picker is missing")
	}
	if err := tester.tt.Click(i18n.T("Worktree: ") + i18n.T("Current checkout")); err != nil {
		t.Fatal(err)
	}
	if err := tester.tt.ChooseMenuItem(i18n.T("New worktree")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if !session.newThreadWT {
		t.Fatal("worktree selection did not change")
	}
	// The create action must stay inside the conversation even with the
	// sidebar and a right panel taking space on a smaller desktop.
	session.rightOpen, session.tabs = true, nil
	tester.pump()
	create, ok := tester.tt.Access(i18n.T("Create thread"))
	if !ok || create.Bounds.W < 26 || create.Bounds.H < 28 || create.Bounds.X+create.Bounds.W > 720 {
		t.Fatalf("create action is clipped by the right panel: %+v", create.Bounds)
	}
	for _, label := range []string{i18n.T("Agent") + " " + session.newThreadAgentLabel(), i18n.T("Model"), session.newThreadPermissionOption().pillLabel()} {
		control, ok := tester.tt.Access(label)
		sharesLine := control.Bounds.Y < create.Bounds.Y+create.Bounds.H && control.Bounds.Y+control.Bounds.H > create.Bounds.Y
		if !ok || control.Bounds.W < 40 || control.Bounds.X+control.Bounds.W > create.Bounds.X+create.Bounds.W ||
			(sharesLine && control.Bounds.X+control.Bounds.W > create.Bounds.X-4) {
			t.Fatalf("%s overlaps the create action: %+v, send %+v", label, control.Bounds, create.Bounds)
		}
	}
	// Close the panel and create an empty thread through the actual button.
	if err := tester.tt.Click(i18n.T("Close right panel")); err != nil {
		t.Fatal(err)
	}
	if err := tester.tt.Click(i18n.T("Create thread")); err != nil {
		t.Fatal(err)
	}
	tester.wait(t, 15*time.Second, func() bool {
		return !session.threadBusy && session.detail.Thread.ID != ""
	}, "the created thread to open")
	if session.detail.Thread.WorktreePath == "" || session.detail.Thread.ProjectID != project.ID {
		t.Fatalf("thread did not use the selected workspace: %+v", session.detail.Thread)
	}
}

func TestUIDesktopLongTitleActions(t *testing.T) {
	srv, ts, cfg := startEnv(t)
	srv.Service.Providers.Register(sideRunner{})
	ctx := context.Background()
	project, err := srv.Service.CreateProject(ctx, "Desktop", gitRepo(t))
	if err != nil {
		t.Fatal(err)
	}
	thread, err := srv.Service.CreateThread(ctx, orchestrator.CreateThreadInput{
		ProjectID: project.ID, Title: strings.Repeat("Long thread title ", 12),
		Provider: "side-fake", Model: "side-fake-1", Permission: proto.PermissionFullAccess,
	})
	if err != nil {
		t.Fatal(err)
	}
	tester, session := startAppAt(t, ts, cfg, 900, 760, nil)
	tester.wait(t, 15*time.Second, func() bool {
		return session != nil && session.connected && len(session.threads) == 1
	}, "the thread to arrive")
	session.selectThread(thread.ID)
	tester.wait(t, 10*time.Second, func() bool {
		return session.detail.Thread.ID == thread.ID
	}, "the thread to open")
	session.rightOpen, session.tabs = true, nil
	tester.pump()
	for _, label := range []string{"Toggle sidebar", "Thread actions", "Toggle right panel", "Send"} {
		action, ok := tester.tt.Access(i18n.T(label))
		if !ok || action.Bounds.W < 28 || action.Bounds.H < 28 || action.Bounds.X+action.Bounds.W > 620 {
			t.Fatalf("%s is clipped with a long title: %+v", label, action.Bounds)
		}
	}
	if err := tester.tt.Click(i18n.T("Thread actions")); err != nil {
		t.Fatal(err)
	}
	if err := tester.tt.ChooseMenuItem(i18n.T("Rename thread…")); err != nil {
		t.Fatal(err)
	}
	if !session.renameOpen {
		t.Fatal("thread action did not open the rename dialog")
	}
}

func TestUIDesktopWorkspaceCard(t *testing.T) {
	tester, session := composerControlsEnv(t)
	session.messages = []proto.Message{{ID: "short", Role: proto.RoleUser, Content: "Short message", CreatedAt: time.Now()}}
	tester.pump()
	click := func(label string) {
		t.Helper()
		if err := tester.tt.Click(i18n.T(label)); err != nil {
			t.Fatal(err)
		}
		tester.pump()
	}
	// A short thread starts at the top and leaves the composer at the
	// bottom, whether the card shares the space or not.
	checkLayout := func(w int, card bool) {
		t.Helper()
		tester.tt.SetSize(w, 900)
		tester.pump()
		message, ok := tester.tt.Find("Short message")
		if !ok || message.Y > 120 {
			t.Fatalf("%d: first message not at the top: %+v", w, message)
		}
		send, ok := tester.tt.Find(i18n.T("Send"))
		if !ok || send.Y < 820 || send.Y+send.H > 900 {
			t.Fatalf("%d: composer not anchored to the bottom: %+v", w, send)
		}
		files, visible := tester.tt.Find(i18n.T("Browse the checkout"))
		if visible != card || (card && (send.X+send.W > files.X || message.X+message.W > files.X)) {
			t.Fatalf("%d: workspace card visible=%v, files=%+v send=%+v message=%+v", w, visible, files, send, message)
		}
	}
	checkLayout(1440, true)
	message, _ := tester.tt.Find("Short message")
	tester.tt.Move(message.X+4, message.Y+4)
	tester.pump()
	click("Edit message")
	if session.editDraft != "Short message" {
		t.Fatal("hover action did not open the selected message")
	}
	click("Cancel")
	click("Toggle workspace details")
	checkLayout(1440, false)
	click("Toggle workspace details")
	click("Choose editor")
	if err := tester.tt.ChooseMenuItem("Zed"); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if saved, _ := session.store.GetItem("editorChoice"); saved != "zed" || !tester.tt.HasText(i18n.T("Open in %s", "Zed")) {
		t.Fatalf("editor choice was not reflected in the workspace: %q", saved)
	}
	click("Browse the checkout")
	if !session.rightOpen || session.surface != "files" {
		t.Fatal("workspace folder did not open Files")
	}
	checkLayout(1000, false)
	checkLayout(1440, true)
	click("Review changes")
	if session.surface != "diff" {
		t.Fatal("workspace changes did not open Diff")
	}
}

func TestUIDesktopRestoresThreadScrollAndFocus(t *testing.T) {
	srv, ts, cfg := startEnv(t)
	ctx := context.Background()
	project, err := srv.Service.CreateProject(ctx, "Review", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-time.Hour)
	create := func(name string) string {
		t.Helper()
		thread, err := srv.Service.CreateThread(ctx, orchestrator.CreateThreadInput{
			ProjectID: project.ID, Title: name, Provider: "ui-fake", Model: "ui-fake-1", Permission: proto.PermissionFullAccess,
		})
		if err != nil {
			t.Fatal(err)
		}
		for i := range 36 {
			text := fmt.Sprintf("%s message %02d", name, i)
			if _, err := srv.Store.AppendMessage(ctx, proto.Message{ID: fmt.Sprintf("%s-%d", name, i), ThreadID: thread.ID,
				Role: proto.RoleUser, Kind: proto.KindText, Content: text, CreatedAt: base.Add(time.Duration(i) * time.Second)}); err != nil {
				t.Fatal(err)
			}
		}
		return thread.ID
	}
	a, b := create("First"), create("Second")
	tester, s := startApp(t, ts, cfg, nil)
	tt := ui.NewTester((&clientApp{manager: tester.manager}).root, 1200, 760)
	tester.tt = tt
	tester.wait(t, 10*time.Second, func() bool { return s.connected && len(s.threads) == 2 }, "both threads")
	s.selectThread(a)
	tester.wait(t, 5*time.Second, func() bool { return tt.HasText("First message 35") && s.transcriptState().AtEnd() }, "latest turn")
	s.transcriptState().ScrollTo(12, ui.Start)
	tester.pump()
	before, ok := tt.Find("First message 12")
	if !ok || before.Y < 40 || before.Y > 180 {
		t.Fatalf("message did not scroll into view: %+v", before)
	}
	s.selectThread(b)
	tester.wait(t, 5*time.Second, func() bool { return tt.HasText("Second message 35") && s.transcriptState().AtEnd() }, "other thread's latest turn")
	tt.Key(ui.Cmd, ui.KeyBracketLeft)
	tester.wait(t, 5*time.Second, func() bool { return s.detail.Thread.ID == a && tt.HasText("First message 12") }, "reading position after back")
	after, _ := tt.Find("First message 12")
	if before.Y != after.Y || s.transcriptState().AtEnd() {
		t.Fatalf("message moved from y=%v to y=%v on return", before.Y, after.Y)
	}
	tt.Key(ui.Cmd, ui.KeyL)
	tt.Frame()
	if !tt.Focused(i18n.T("Message")) {
		t.Fatal("Cmd+L did not focus the desktop message composer")
	}
	tt.Key(ui.Cmd, ui.KeyBracketRight)
	tester.wait(t, 5*time.Second, func() bool { return s.detail.Thread.ID == b && tt.HasText("Second message 35") }, "latest turn after forward")
	s.removeThread(a)
	if s.transcriptByID[a] != nil {
		t.Fatal("deleted thread retained its scroll state")
	}
}

// Single keys open a surface on desktop when no text field takes them,
// and the picker shows the same keys.
func TestUIDesktopSurfaceShortcuts(t *testing.T) {
	srv, ts, cfg := startEnv(t)
	srv.Service.Providers.Register(sideRunner{})
	ctx := context.Background()
	project, err := srv.Service.CreateProject(ctx, "Shortcuts", gitRepo(t))
	if err != nil {
		t.Fatal(err)
	}
	thread, err := srv.Service.CreateThread(ctx, orchestrator.CreateThreadInput{
		ProjectID: project.ID, Title: "Shortcut thread", Provider: "side-fake", Model: "side-fake-1",
		Permission: proto.PermissionFullAccess,
	})
	if err != nil {
		t.Fatal(err)
	}
	tester, session := startAppAt(t, ts, cfg, 1280, 820, nil)
	tester.wait(t, 15*time.Second, func() bool {
		return session != nil && session.connected && len(session.threads) == 1
	}, "the thread to arrive")
	session.selectThread(thread.ID)
	tester.wait(t, 10*time.Second, func() bool { return session.detail.Thread.ID == thread.ID }, "thread open")
	session.rightOpen, session.surface, session.tabs = true, "", nil
	// Shortcuts live on the client root; render it so the keys reach them.
	app := &clientApp{manager: tester.manager}
	tt := ui.NewTester(app.root, 1280, 820)
	tt.Frame()
	if !tt.HasText("F") || !tt.HasText("D") {
		t.Fatal("surface shortcut hints missing from picker")
	}
	for _, tc := range []struct {
		key     ui.Key
		surface string
	}{
		{ui.KeyF, "files"},
		{ui.KeyD, "diff"},
		{ui.KeyB, "browser"},
	} {
		tt.Key(0, tc.key)
		tt.Frame()
		if session.surface != tc.surface {
			t.Fatalf("key opened %q, want %q", session.surface, tc.surface)
		}
	}
	if _, ok := tt.Access(i18n.T("Open a surface")); ok {
		t.Fatal("the picker stayed open while a surface is showing")
	}
	// A visible browser keeps its own keystrokes.
	tt.Key(0, ui.KeyD)
	tt.Frame()
	if session.surface != "browser" {
		t.Fatalf("browser handed a plain key to a surface shortcut: %q", session.surface)
	}
	// A key still opens a surface while the panel is closed, and the
	// visible terminal then keeps its own keys.
	session.rightOpen = false
	tt.Frame()
	tt.Key(0, ui.KeyT)
	tt.Frame()
	if !session.rightOpen || session.surface != "terminal" {
		t.Fatalf("shortcut did not open the terminal: open=%v surface=%q", session.rightOpen, session.surface)
	}
	tt.Key(0, ui.KeyF)
	tt.Frame()
	if session.surface != "terminal" {
		t.Fatalf("terminal handed a plain key to a surface shortcut: %q", session.surface)
	}
	// Typing in a field never triggers a surface.
	session.openSurface("diff")
	tt.Frame()
	if err := tt.Click(i18n.T("Search threads")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("f")
	before := session.surface
	tt.Key(0, ui.KeyF)
	tt.Frame()
	if session.surface != before {
		t.Fatal("a surface shortcut fired while typing in a field")
	}
}

func TestUIDesktopSettingsSections(t *testing.T) {
	_, ts, cfg := startEnv(t)
	tester, session := startAppAt(t, ts, cfg, 1000, 640, nil)
	tester.wait(t, 15*time.Second, func() bool {
		return session != nil && session.connected
	}, "the environment to connect")
	session.openSettings()
	tester.pump()
	for _, key := range []string{"appearance", "shortcuts", "general", "about"} {
		for _, section := range settingsSections() {
			if section.key != key {
				continue
			}
			if err := tester.tt.Click(section.label); err != nil {
				t.Fatalf("click %s: %v", key, err)
			}
			tester.pump()
			if session.settingsSection != key {
				t.Fatalf("section = %s, want %s", session.settingsSection, key)
			}
		}
		close, ok := tester.tt.Access(i18n.T("Close settings"))
		if !ok || close.Bounds.W < 28 || close.Bounds.H < 28 || close.Bounds.Y+close.Bounds.H > 640 {
			t.Fatalf("settings close button is not visible and usable: %+v", close.Bounds)
		}
	}
	if err := tester.tt.Click(i18n.T("Close settings")); err != nil {
		t.Fatal(err)
	}
	if session.showSettings {
		t.Fatal("settings did not close")
	}
}

func TestUIDesktopNavigationWhileTyping(t *testing.T) {
	_, ts, cfg := startEnv(t)
	tester, session := startApp(t, ts, cfg, nil)
	tester.wait(t, 15*time.Second, func() bool {
		return session != nil && session.connected
	}, "the environment to connect")
	app := &clientApp{manager: tester.manager}
	tt := ui.NewTester(app.root, 1280, 820)
	for _, key := range []ui.Key{ui.KeyComma, ui.KeyK} {
		if err := tt.Click(i18n.T("Search threads")); err != nil {
			t.Fatal(err)
		}
		tt.Type("draft")
		before := session.sidebarQuery
		tt.Key(ui.Cmd, key)
		if key == ui.KeyComma && !session.showSettings {
			t.Fatal("Cmd+, did not open settings while typing")
		}
		if key == ui.KeyK && !session.showPalette {
			t.Fatal("Cmd+K did not open the command palette while typing")
		}
		if session.sidebarQuery != before {
			t.Fatal("navigation changed the field's text")
		}
		tt.Key(0, ui.KeyEscape)
	}
}

func TestUIDesktopFocusMode(t *testing.T) {
	tester, s := composerControlsEnv(t)
	tt := ui.NewTester((&clientApp{manager: tester.manager}).root, 1440, 840)
	tester.tt = tt
	s.showSurface("files")
	s.openFileTab("README.md")
	tester.wait(t, 5*time.Second, func() bool { return !s.fileTabs[s.surface].busy }, "file loaded")
	tab := s.fileTabs[s.surface]
	tt.Key(ui.Cmd, ui.KeyL)
	tt.Type("keep 这句")
	tt.Key(ui.Shift, ui.KeyLeft)
	tt.Key(ui.Shift, ui.KeyLeft)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyL)
	tester.pump()
	for _, label := range []string{"Search threads", "Close right panel", "Browse the checkout"} {
		if _, ok := tt.Access(i18n.T(label)); ok {
			t.Fatalf("%s is still visible in focus mode", label)
		}
	}
	tt.Type("typing")
	if !tt.Focused(i18n.T("Message")) || s.draft != "keep typing" {
		t.Fatalf("entering focus mode interrupted typing: %q", s.draft)
	}
	if err := tt.Click(i18n.T("Exit focus mode")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if !s.sidebarVisible() || !s.panelVisible() || s.fileTabs[s.surface] != tab || s.draft != "keep typing" {
		t.Fatal("leaving focus mode did not restore the original workspace")
	}
	s.setSidebarOpen(false)
	s.setRightOpen(false)
	tester.pump()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyL)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyL)
	tester.pump()
	if s.sidebarVisible() || s.panelVisible() {
		t.Fatal("focus mode opened a previously closed pane")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyL)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Type("Composer")
	if !s.sidebarVisible() || s.sidebarQuery != "Composer" || s.panelVisible() {
		t.Fatal("sidebar search did not leave focus mode and reveal only the sidebar")
	}
}

func TestUIDesktopStartFromDraft(t *testing.T) {
	tester, s := composerControlsEnv(t)
	tt := ui.NewTester((&clientApp{manager: tester.manager}).root, 1000, 760)
	tester.tt = tt
	tester.pump()
	tt.Key(ui.Cmd, ui.KeyL)
	tt.Type("keep this draft")
	tt.Key(ui.Cmd, ui.KeyN)
	tester.pump()
	if !tt.Focused(i18n.T("New thread message")) {
		t.Fatal("new thread shortcut did not focus the opening prompt")
	}
	if err := tt.Click(i18n.T("Plan a feature")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	tt.Type("文件搜索")
	want := i18n.T("Help me plan this feature: ") + "文件搜索"
	if s.newThreadPrompt != want || s.threadBusy || len(s.threads) != 1 || tt.HasText(i18n.T("Explore project")) {
		t.Fatalf("starter did not remain an editable draft: %q", s.newThreadPrompt)
	}
	if err := tt.Click(i18n.T("Cancel")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if s.draft != "keep this draft" || s.showNewThread {
		t.Fatal("cancel did not restore the original conversation draft")
	}
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Type("!")
	if s.newThreadPrompt != want+"!" {
		t.Fatal("reopening the new thread did not resume its draft")
	}
}

func TestUIDesktopMinimumSplit(t *testing.T) {
	tester, s := composerControlsEnv(t)
	tt := ui.NewTester((&clientApp{manager: tester.manager}).root, 760, 480)
	tester.tt = tt
	tt.SetTitleBar(ui.TitleBar{Right: 138, Height: 48})
	s.setSidebarWidth(350)
	s.showSurface("files")
	s.openFileTab("README.md")
	tester.pump()
	thread := s.detail.Thread
	model := i18n.T("Choose model: ") + s.modelDisplayName(thread.Provider, thread.Model)
	last := float32(220)
	for _, label := range []string{i18n.T("Attach files"), model, i18n.T("Config"), i18n.T("Send")} {
		a, ok := tt.Access(label)
		if !ok || a.Bounds.X < last || a.Bounds.W < 28 || a.Bounds.X+a.Bounds.W > 480 || a.Bounds.Y < 400 {
			t.Fatalf("%s overlaps or wraps in the narrow conversation: %+v", label, a.Bounds)
		}
		last = a.Bounds.X + a.Bounds.W
	}
	for _, name := range []string{"Open tabs", "Close README.md", "Close right panel"} {
		a, ok := tt.Access(i18n.T(name))
		if !ok || a.Bounds.X < 480 || a.Bounds.X+a.Bounds.W > 760 || (a.Bounds.Y < 48 && a.Bounds.X+a.Bounds.W > 622) {
			t.Fatalf("%s overlaps the window controls: %+v", name, a.Bounds)
		}
	}
	tt.SetSize(1440, 900)
	tester.pump()
	if search, ok := tt.Access(i18n.T("Search threads")); !ok || search.Bounds.W < 210 || s.sidebarWidth != 350 {
		t.Fatal("temporary compression changed the saved sidebar width")
	}
}

func TestUIDesktopResumeRecentThread(t *testing.T) {
	tester, s := composerControlsEnv(t)
	thread := s.detail.Thread
	s.setSidebarOpen(false)
	s.selectThread("")
	for _, item := range []struct {
		title             string
		age               int
		archived, settled bool
	}{
		{"Archived work", -2, true, false}, {"Finished work", -1, false, true},
		{"Oldest work", 3, false, false}, {"Recent work", 1, false, false}, {"Older work", 2, false, false},
	} {
		s.upsertThread(proto.Thread{ID: item.title, Title: item.title, ProjectID: thread.ProjectID,
			UpdatedAt: thread.UpdatedAt.Add(-time.Duration(item.age) * time.Hour), Archived: item.archived, Settled: item.settled})
	}
	tester.pump()
	for _, title := range []string{"Archived work", "Finished work", "Oldest work"} {
		if tester.tt.HasText(title) {
			t.Fatalf("welcome screen included %s", title)
		}
	}
	if !tester.tt.HasText("Recent work") || !tester.tt.HasText("Older work") {
		t.Fatal("recent list did not include the three newest active threads")
	}
	if err := tester.tt.Click(thread.Title); err != nil {
		t.Fatal(err)
	}
	tester.wait(t, 5*time.Second, func() bool { return s.detail.Thread.ID == thread.ID }, "resume recent thread")
}
