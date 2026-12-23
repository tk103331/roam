package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/orchestrator"
	"github.com/tk103331/roam/internal/proto"
)

func TestUIPaletteMessageNavigation(t *testing.T) {
	srv, ts, cfg := startEnv(t)
	ctx := context.Background()
	project, err := srv.Service.CreateProject(ctx, "Search", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	thread, err := srv.Service.CreateThread(ctx, orchestrator.CreateThreadInput{
		ProjectID: project.ID, Title: "Long transcript", Provider: "claude", Model: "test-model", Permission: proto.PermissionFullAccess,
	})
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-time.Hour)
	for i := 0; i < 60; i++ {
		content := fmt.Sprintf("Message %d", i)
		if i == 3 || i == 55 {
			content = fmt.Sprintf("定位到第 %d 条消息", i)
		}
		if _, err := srv.Store.AppendMessage(ctx, proto.Message{ID: fmt.Sprintf("m%d", i), ThreadID: thread.ID, Role: proto.RoleUser,
			Kind: proto.KindText, Content: content, CreatedAt: base.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	tester, s := startApp(t, ts, cfg, nil)
	tester.wait(t, 10*time.Second, func() bool { return s.connected && len(s.threads) == 1 }, "connection")
	app := &clientApp{manager: tester.manager}
	tt := ui.NewTester(app.root, 1100, 760)
	tester.tt = tt
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("定位")
	tester.wait(t, 5*time.Second, func() bool { return tt.HasText("定位到第 3 条消息") && tt.HasText("定位到第 55 条消息") }, "two message hits")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	visible := func(text string) bool {
		box, ok := tt.Find(text)
		return ok && box.Y > 70 && box.Y+box.H < 640
	}
	tester.wait(t, 5*time.Second, func() bool {
		return !s.showPalette && s.selected == thread.ID && tt.HasText("1 / 2") && visible("定位到第 3 条消息")
	}, "the chosen older message to appear above the composer")
	tt.Key(0, ui.KeyEnter)
	tester.pump()
	if !tt.HasText("2 / 2") || !visible("定位到第 55 条消息") {
		t.Fatalf("Enter did not move to the newer hit: %v", tt.Texts())
	}
	tt.Key(ui.Shift, ui.KeyEnter)
	tester.pump()
	if !visible("定位到第 3 条消息") {
		t.Fatalf("Shift+Enter did not go back: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tester.pump()
	if s.find.open || !visible("定位到第 3 条消息") {
		t.Fatal("closing find should leave the reader at the chosen message")
	}
}

func TestUIDesktopSidebarSearchKeys(t *testing.T) {
	tester, s := composerControlsEnv(t)
	app := &clientApp{manager: tester.manager}
	tt := ui.NewTester(app.root, 1200, 800)
	s.setSidebarOpen(false)
	s.setStatusSectionCollapsed("settled", true)
	s.threads = append(s.threads, proto.Thread{ID: "older", Title: "Older work", ProjectID: s.projects[0].ID, Settled: true})
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Type("Composer")
	tt.Frame()
	if !s.sidebarOpen || s.sidebarQuery != "Composer" || !tt.HasText("Older work") {
		t.Fatalf("search didn't show a collapsed project's thread: %q %v", s.sidebarQuery, tt.Texts())
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if s.selected != "older" || !tt.Focused(i18n.T("Message")) || !s.statusSectionCollapsed("settled") {
		t.Fatalf("Enter did not select the second thread and focus its composer: %q", s.selected)
	}
	tt.Type("unfinished message")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Type("older")
	tt.Frame()
	if s.sidebarQuery != "older" || s.draft != "unfinished message" {
		t.Fatalf("search did not replace the previous filter cleanly: filter=%q draft=%q", s.sidebarQuery, s.draft)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if s.sidebarQuery != "" || tt.HasText("Older work") {
		t.Fatal("Escape did not restore the original collapsed groups")
	}
}

func TestUIDesktopPromptNavigation(t *testing.T) {
	tester, s := composerControlsEnv(t)
	tt := ui.NewTester((&clientApp{manager: tester.manager}).root, 900, 600)
	tester.tt = tt
	s.draft = "继续编辑"
	for i := 0; i < 65; i++ {
		id := fmt.Sprintf("run%d", i)
		s.messages = append(s.messages,
			proto.Message{ID: "q" + id, RunID: id, Role: proto.RoleUser, Kind: proto.KindText, Content: fmt.Sprintf("提问 %d", i)},
			proto.Message{ID: "a" + id, RunID: id, Role: proto.RoleAssistant, Kind: proto.KindText, Content: "提问的回复"})
	}
	s.messages = append(s.messages, proto.Message{ID: "file", Role: proto.RoleUser, Attachments: []proto.Attachment{{Name: "log.txt"}}})
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyL)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyJ)
	tt.Frame()
	items := s.paletteItems()
	if !s.showPalette || len(items) != 66 || items[0].label != "log.txt" || items[1].label != "提问 64" {
		t.Fatalf("prompt picker did not list user messages newest first: %v", tt.Texts())
	}
	tt.Type("提问 3")
	tt.Frame()
	if s.paletteSearch.busy || len(s.paletteItems()) != 11 {
		t.Fatal("prompt search should filter locally")
	}
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyEnter)
	tester.wait(t, 3*time.Second, func() bool {
		box, ok := tt.Find("提问 3")
		return !s.showPalette && ok && box.Y > 40 && box.Y+box.H < 450
	}, "chosen prompt to be visible in the conversation")
	if s.find.open || s.draft != "继续编辑" || s.transcriptState().AtEnd() {
		t.Fatal("jumping to an earlier prompt changed the draft, opened Find or followed new messages")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("提问")
	if err := tt.Click(i18n.T("Commands")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.paletteQuery != "提问" || s.paletteSearch.busy || len(s.paletteSearch.hits) != 0 || !tt.Focused(i18n.T("Search commands")) {
		t.Fatal("switching to commands did not preserve the focused query or cancel message search")
	}
	if err := tt.Click(i18n.T("Prompts")); err != nil {
		t.Fatal(err)
	}
	tt.Type(" 42")
	tt.Frame()
	if items := s.paletteItems(); len(items) != 1 || items[0].id != "prompt:qrun42" {
		t.Fatalf("changing scope lost the query or the focused search field: %q", s.paletteQuery)
	}
	tt.Key(ui.Ctrl, ui.KeyTab)
	tt.Frame()
	if s.paletteScope != "" || s.paletteQuery != "提问 42" {
		t.Fatal("Ctrl+Tab did not wrap back to all results")
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyTab)
	tt.Frame()
	if s.paletteScope != "Prompts" || s.paletteSearch.busy || !tt.Focused(i18n.T("Search commands")) {
		t.Fatal("reverse tab lost the prompt filter or focus")
	}
}

func TestUIPaletteOpensTool(t *testing.T) {
	tester, s := composerControlsEnv(t)
	s.openPalette()
	tester.pump()
	tester.tt.Type(i18n.T("Git graph"))
	tester.tt.Key(0, ui.KeyEnter)
	tester.pump()
	if s.showPalette || !s.rightOpen || s.surface != "graph" {
		t.Fatal("palette did not open the Git graph")
	}
}

func TestUIFindFoldedThreadMessages(t *testing.T) {
	tester, s := composerControlsEnv(t)
	app := &clientApp{manager: tester.manager}
	tt := ui.NewTester(app.root, 1150, 760)
	s.draft = "draft to keep"
	s.messages = []proto.Message{
		{ID: "progress", RunID: "run", Role: proto.RoleAssistant, Kind: proto.KindText, Content: "Needle inside a folded turn"},
		{ID: "tool", RunID: "run", Role: proto.RoleAssistant, Kind: proto.KindTool, Title: "Read", Content: "Needle in tool output"},
		{ID: "final", RunID: "run", Role: proto.RoleAssistant, Kind: proto.KindText, Content: "Final answer"},
	}
	tt.Frame()
	if tt.HasText("Needle inside a folded turn") {
		t.Fatal("expected the run's process to start folded")
	}
	if err := tt.Click(i18n.T("Message")); err != nil {
		t.Fatal(err)
	}
	if !tt.Focused(i18n.T("Message")) {
		t.Fatal("the draft did not receive focus")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("needle")
	tt.Frame()
	if !tt.HasText("2 / 2") || !tt.HasText("Needle in tool output") || s.draft != "draft to keep" {
		t.Fatalf("find did not reveal the matching tool output or changed the draft: %v", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyG)
	tt.Frame()
	if !tt.HasText("1 / 2") || !tt.HasText("Needle inside a folded turn") {
		t.Fatal("Cmd+G did not wrap to the first match")
	}
	s.applyDelta(proto.MessageDelta{MessageID: "final", Delta: " with needle"})
	tt.Frame()
	if !tt.HasText("1 / 3") {
		t.Fatal("a streamed match did not update the count while keeping the selected message")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyG)
	tt.Frame()
	if !tt.HasText("3 / 3") || s.find.current() != "final" {
		t.Fatal("previous did not wrap to the newest match")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("unknown")
	tt.Frame()
	if s.find.query != "unknown" || !tt.HasText("0 / 0") {
		t.Fatal("reopening find did not select the old query for replacement")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.Focused(i18n.T("Message")) || s.draft != "draft to keep" {
		t.Fatalf("closing find did not restore focus to the original draft: open=%t draft=%q", s.find.open, s.draft)
	}
	s.applyMessage(proto.Message{ID: "tool", RunID: "run", Role: proto.RoleAssistant, Kind: proto.KindTool, Title: "Read",
		Content: strings.Repeat("行", 6200) + "定位末尾"})
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("定位")
	tt.Frame()
	if !tt.HasText("…\n" + strings.Repeat("行", 100) + "定位末尾") {
		t.Fatal("a result beyond the tool preview cutoff stayed hidden")
	}
	s.selectThread("")
	tt.Frame()
	if s.find.open || s.find.query != "" {
		t.Fatal("leaving the conversation kept its search open")
	}
}
