package app

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/i18n"
)

// The new thread's choices share the Create thread row on a wide page and
// take their own row above it when the page is narrow, instead of mixing
// a wrapped permission pill with the actions.
func TestUINewThreadResponsiveControls(t *testing.T) {
	srv, ts, cfg := startEnv(t)
	project, err := srv.Service.CreateProject(context.Background(), "Desktop workspace", gitRepo(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		w, h   int
		oneRow bool
	}{
		{"wide", 1440, 900, true},
		{"narrow", 780, 760, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tester, session := startAppAt(t, ts, cfg, tc.w, tc.h, nil)
			tester.wait(t, 15*time.Second, func() bool {
				return session != nil && session.connected && len(session.projects) == 1
			}, "connect")
			session.openNewThreadIn(project.ID)
			tester.wait(t, 15*time.Second, func() bool {
				tester.post.drain()
				tester.tt.Frame()
				return !session.newThreadBranchesBusy
			}, "branches")
			tester.pump()

			create, ok := tester.tt.Access(i18n.T("Create thread"))
			if !ok || create.Bounds.W < 26 || create.Bounds.H < 28 ||
				create.Bounds.X+create.Bounds.W > float32(tc.w) {
				t.Fatalf("the create action is clipped: %+v", create.Bounds)
			}
			controls := []string{
				i18n.T("Agent") + " " + session.newThreadAgentLabel(),
				i18n.T("Model"),
				session.newThreadPermissionOption().pillLabel(),
			}
			for _, label := range controls {
				control, ok := tester.tt.Access(label)
				if !ok || control.Bounds.W < 40 || control.Bounds.H < 28 {
					t.Fatalf("%s is missing or clipped: %+v", label, control.Bounds)
				}
				if tc.oneRow {
					if !verticalOverlap(control.Bounds, create.Bounds) {
						t.Fatalf("%s is not on the Create thread row: %+v vs %+v",
							label, control.Bounds, create.Bounds)
					}
					continue
				}
				if control.Bounds.Y+control.Bounds.H > create.Bounds.Y {
					t.Fatalf("%s did not take its own row above the actions: %+v vs %+v",
						label, control.Bounds, create.Bounds)
				}
			}
		})
	}
}

func TestMobileNewThreadStarter(t *testing.T) {
	srv, ts, cfg := startEnv(t)
	project, err := srv.Service.CreateProject(context.Background(), "A workspace with a long name", gitRepo(t))
	if err != nil {
		t.Fatal(err)
	}
	tester, s := startAppAt(t, ts, cfg, 320, 568, nil)
	tt := ui.NewTester((&clientApp{manager: tester.manager}).root, 320, 568)
	tester.tt = tt
	tt.SetPreferences(ui.Preferences{Pointer: ui.PointerCoarse, NoHover: true})
	tt.SetInsets(24, 0, 20, 0)
	tester.wait(t, 10*time.Second, func() bool { return s.connected && len(s.projects) == 1 }, "project")
	s.openNewThreadIn(project.ID)
	tester.wait(t, 10*time.Second, func() bool { return !s.newThreadBranchesBusy }, "branches")
	s.newThreadBase = "feature/a-very-long-branch"
	tester.pump()
	for _, label := range []string{i18n.T("Project: ") + project.Name, i18n.T("Branch: ") + s.newThreadBase, i18n.T("Explore project"), i18n.T("Plan a feature")} {
		b, ok := tt.Access(label)
		if !ok || b.Bounds.H < 44 || b.Bounds.X < 0 || b.Bounds.X+b.Bounds.W > 320 {
			t.Fatalf("%q is missing or clipped on the small phone: %+v", label, b.Bounds)
		}
	}
	if err := tt.Click(i18n.T("Plan a feature")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if !tt.Focused(i18n.T("New thread message")) || s.threadBusy || len(s.threads) != 0 || !s.showNewThread {
		t.Fatal("starter should focus the new draft for editing without creating a thread")
	}
	tt.SetInsets(24, 0, 270, 0)
	tester.pump()
	tt.Type("文档搜索")
	tester.pump()
	if s.newThreadPrompt != i18n.T("Help me plan this feature: ")+"文档搜索" || tt.HasText(i18n.T("Explore project")) {
		t.Fatalf("draft changed as the keyboard opened: %q", s.newThreadPrompt)
	}
	for range 5 {
		tt.Key(ui.Shift, ui.KeyEnter)
		tt.Type("more details")
	}
	tester.pump()
	for _, label := range []string{"Create thread", "Attach files", "New thread message", "Config"} {
		b, ok := tt.Access(i18n.T(label))
		if !ok || b.Bounds.Y < 24 || b.Bounds.Y+b.Bounds.H > 298 {
			t.Fatalf("%q is under the keyboard: %+v", label, b.Bounds)
		}
	}
}
