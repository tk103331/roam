package app

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/orchestrator"
	"github.com/tk103331/roam/internal/proto"
)

func TestMobileMessageSearchAndBack(t *testing.T) {
	old := mobileBackKey
	mobileBackKey = func() bool { return true }
	t.Cleanup(func() { mobileBackKey = old })
	srv, ts, cfg := startEnv(t)
	ctx := context.Background()
	project, err := srv.Service.CreateProject(ctx, "Phone", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	thread, err := srv.Service.CreateThread(ctx, orchestrator.CreateThreadInput{
		ProjectID: project.ID, Title: "Long conversation", Provider: "claude", Model: "test-model", Permission: proto.PermissionFullAccess,
	})
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-time.Hour)
	for i := range 40 {
		content := fmt.Sprintf("Line %d", i)
		if i == 2 || i == 36 {
			content = fmt.Sprintf("搜索中文 %d", i)
		}
		if _, err := srv.Store.AppendMessage(ctx, proto.Message{ID: fmt.Sprintf("m%d", i), ThreadID: thread.ID,
			Role: proto.RoleUser, Kind: proto.KindText, Content: content, CreatedAt: base.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	tester, s := startAppAt(t, ts, cfg, 320, 568, nil)
	tt := tester.tt
	tt.SetPreferences(ui.Preferences{Pointer: ui.PointerCoarse, NoHover: true})
	tt.SetInsets(24, 0, 20, 0)
	tester.wait(t, 10*time.Second, func() bool { return s.connected && len(s.threads) == 1 }, "inbox")
	tap := func(label string) {
		t.Helper()
		if err := tt.Click(i18n.T(label)); err != nil {
			t.Fatalf("%v, visible %v", err, tt.Texts())
		}
		tester.pump()
	}
	tap("Search threads")
	tt.Type("中文")
	tap("Messages")
	tester.wait(t, 5*time.Second, func() bool { return tt.HasText("搜索中文 2") && tt.HasText("搜索中文 36") }, "both message results")
	tap("搜索中文 2")
	tester.wait(t, 5*time.Second, func() bool {
		box, ok := tt.Find("搜索中文 2")
		return s.selected == thread.ID && tt.HasText("1 / 2") && ok && box.Y >= 76 && box.Y+box.H <= 548
	}, "the older hit to be visible in the thread")
	if tt.Focused(i18n.T("Find in thread")) {
		t.Fatal("opening a result should not bring up the keyboard")
	}
	for _, label := range []string{"Close search", "Previous matching message", "Next matching message"} {
		a, ok := tt.Access(i18n.T(label))
		b := a.Bounds
		if !ok || b.W < 44 || b.H < 44 || b.X < 0 || b.X+b.W > 320 || b.Y < 24 {
			t.Fatalf("%s is not reachable on a small phone: %+v", label, b)
		}
	}
	tap("Next matching message")
	if !tt.HasText("2 / 2") || !tt.HasText("搜索中文 36") {
		t.Fatalf("next match is missing: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tester.pump()
	if s.find.open || s.selected != thread.ID || !s.mobileThreadSearch {
		t.Fatal("back did not close just the thread find bar")
	}
	tap("Message")
	tt.Type("unsent draft")
	tt.Key(0, ui.KeyEscape)
	tester.pump()
	if s.selected != "" || !tt.HasText("搜索中文 2") || s.mobileQuery != "中文" || tt.Focused(i18n.T("Search messages")) {
		t.Fatalf("back lost the search results or reopened the keyboard: %v", tt.Texts())
	}
	tap("Clear thread search")
	tt.Type("missing")
	tester.wait(t, 5*time.Second, func() bool { return tt.HasText(i18n.T("No messages match your search.")) }, "empty search results")
	tt.Type(" again")
	tt.Key(0, ui.KeyEscape)
	tester.pump()
	if s.mobileThreadSearch || s.mobileSearch.busy || s.mobileQuery != "" || !tt.HasText(i18n.T("Draft")) {
		t.Fatalf("search state or draft marker after closing: %v", tt.Texts())
	}
	tap(thread.Title)
	if s.draft != "unsent draft" {
		t.Fatalf("draft lost: %q", s.draft)
	}
}

func TestMobileFindFromThreadActions(t *testing.T) {
	tester, s, _ := mobileTestEnv(t, 390, 844)
	tt := tester.tt
	s.messages = []proto.Message{
		{ID: "step", RunID: "run", Role: proto.RoleAssistant, Kind: proto.KindTool, Title: "Read", Content: "Hidden result"},
		{ID: "final", RunID: "run", Role: proto.RoleAssistant, Kind: proto.KindText, Content: "Done"},
	}
	s.draft = "unfinished"
	tester.pump()
	if err := tt.Click(i18n.T("Thread actions")); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(i18n.T("Find in thread")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	tt.Type("hidden")
	tester.pump()
	if !tt.HasText("Hidden result") || !tt.HasText("1 / 1") {
		t.Fatalf("folded match not found: %v", tt.Texts())
	}
	if err := tt.Click(i18n.T("Close search")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if s.find.open || s.draft != "unfinished" || !tester.accessValueHas("unfinished") {
		t.Fatalf("closing search did not restore the draft: draft=%q, %v", s.draft, tt.Texts())
	}
	s.threads[0].Settled = true
	s.threads[0].Title = "Settled task"
	s.mobileSettledClosed = true
	if err := tt.Click(i18n.T("Back to the thread list")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if err := tt.Click(i18n.T("Search threads")); err != nil {
		t.Fatal(err)
	}
	tt.Type("Android")
	tester.pump()
	if !tt.HasText("Settled task") || !s.mobileSettledClosed {
		t.Fatalf("search did not reveal a settled thread: %v", tt.Texts())
	}
}
