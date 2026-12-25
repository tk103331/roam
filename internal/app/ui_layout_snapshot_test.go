package app

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/orchestrator"
	"github.com/tk103331/roam/internal/proto"
)

// Opt-in images make layout changes inspectable without writing build
// artifacts into the repository during a normal test run.
func TestUILayoutSnapshots(t *testing.T) {
	out := os.Getenv("ROAM_UI_SNAPSHOT_DIR")
	if out == "" {
		t.Skip("set ROAM_UI_SNAPSHOT_DIR to save rendered layouts")
	}
	srv, ts, cfg := startEnv(t)
	srv.Service.Providers.Register(sideRunner{})
	ctx := context.Background()
	repo := gitRepo(t)
	for _, dir := range []string{"client", "server"} {
		if err := os.Mkdir(filepath.Join(repo, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, dir, "main.go"), []byte("package "+dir+"\n\nfunc Run() {\n\tprintln(\"ready\")\n}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	project, err := srv.Service.CreateProject(ctx, "Demo", repo)
	if err != nil {
		t.Fatal(err)
	}
	thread, err := srv.Service.CreateThread(ctx, orchestrator.CreateThreadInput{
		ProjectID: project.ID, Title: "Layout review", Provider: "side-fake", Model: "side-fake-1",
		Permission: proto.PermissionFullAccess,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Store.AppendMessage(ctx, proto.Message{ID: "m1", ThreadID: thread.ID, Role: proto.RoleUser, Kind: proto.KindText, Content: "hello", Status: "completed", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Store.AppendMessage(ctx, proto.Message{ID: "m2", ThreadID: thread.ID, Role: proto.RoleAssistant, Kind: proto.KindText, Content: "Hello! 👋 How can I help you today?", Status: "completed", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for _, size := range []struct {
		name string
		w, h int
		dark bool
	}{{"wide-desktop", 1800, 1040, false}, {"desktop", 1440, 960, false}, {"desktop-dark", 1440, 960, true}, {"narrow-desktop", 1000, 760, false},
		{"short-desktop", 900, 600, false}, {"phone", 390, 844, false}, {"small-phone", 320, 568, false}, {"phone-dark", 390, 844, true}} {
		t.Run(size.name, func(t *testing.T) {
			tester, session := startAppAt(t, ts, cfg, size.w, size.h, nil)
			tester.wait(t, 15*time.Second, func() bool { return session != nil && session.connected }, "connect")
			if size.dark {
				tester.manager.appearance.Theme = "dark"
			}
			app := &clientApp{manager: tester.manager}
			tester.tt = ui.NewTester(app.root, size.w, size.h)
			save := func(name string) {
				t.Helper()
				file, err := os.Create(filepath.Join(out, size.name+"-"+name+".png"))
				if err != nil {
					t.Fatal(err)
				}
				defer file.Close()
				if err := png.Encode(file, tester.tt.Image()); err != nil {
					t.Fatal(err)
				}
			}
			saveProviderMenu := func() {
				t.Helper()
				if err := tester.tt.Click(i18n.T("Agent") + " " + session.newThreadAgentLabel()); err != nil {
					t.Fatal(err)
				}
				tester.pump()
				save("provider-menu")
				tester.tt.Key(0, ui.KeyEscape)
				tester.pump()
			}
			if size.w < 760 {
				tester.tt.SetPreferences(ui.Preferences{Pointer: ui.PointerCoarse, NoHover: true, NoAnyHover: true})
			} else {
				tester.pump()
				save("welcome")
			}
			session.selectThread(thread.ID)
			tester.wait(t, 15*time.Second, func() bool { return len(session.messages) >= 2 }, "messages")
			session.rightOpen, session.surface, session.tabs = true, "", nil
			tester.pump()
			body, ok := tester.tt.Find("hello")
			if !ok || body.H != 19 {
				t.Fatalf("user message is not one line high: %+v", body)
			}
			save("conversation")
			saveUpdate := func() {
				lang := i18n.Current()
				i18n.Set(i18n.Chinese)
				tester.manager.updates.available = &mygo.Update{Version: "0.3.0"}
				tester.pump()
				save("update")
				tester.manager.updates.available = nil
				i18n.Set(lang)
				tester.pump()
			}
			if size.w >= 760 {
				saveUpdate()
				row, ok := tester.tt.Find(thread.Title)
				if !ok {
					t.Fatal("missing sidebar thread")
				}
				tester.tt.Move(row.X+6, row.Y+6)
				tester.tt.Advance(time.Second)
				tester.pump()
				save("thread-hover")
				tester.tt.Move(0, 0)
				tester.tt.Key(ui.Cmd|ui.Shift, ui.KeyL)
				tester.pump()
				save("focus")
				tester.tt.Key(ui.Cmd|ui.Shift, ui.KeyL)
				tester.tt.Key(ui.Cmd, ui.KeyF)
				tester.tt.Type("hello")
				tester.pump()
				save("find")
				tester.tt.Key(0, ui.KeyEscape)
				tester.tt.Key(ui.Cmd, ui.KeyK)
				tester.pump()
				save("palette")
				tester.tt.Key(0, ui.KeyEscape)
				session.showProjectThreads(session, project.ID)
				tester.pump()
				save("project-filter")
				session.filterInbox(inboxFilter{})
				tester.tt.Key(ui.Cmd|ui.Shift, ui.KeyJ)
				tester.pump()
				save("prompts")
				tester.tt.Key(0, ui.KeyEscape)
				tester.tt.Key(ui.Cmd, ui.KeyP)
				tester.wait(t, 5*time.Second, func() bool { return tester.tt.HasText("README.md") }, "file picker")
				save("quick-open")
				tester.tt.Key(0, ui.KeyEscape)
				session.openSurface("diff")
				tester.wait(t, 15*time.Second, func() bool { return len(session.workingFiles) == 2 }, "diff")
				tester.pump()
				save("diff")
				session.rightExpanded = true
				tester.pump()
				save("expanded")
				session.openFileTab("client/main.go")
				session.openFileTab("server/main.go")
				tester.wait(t, 5*time.Second, func() bool { return tester.accessValueHas("package server") }, "file tabs")
				save("file-tabs-expanded")
				if err := tester.tt.Click(i18n.T("Restore split view")); err != nil {
					t.Fatal(err)
				}
				tester.pump()
				save("file-tabs")
				if err := tester.tt.Click(i18n.T("Go to line")); err != nil {
					t.Fatal(err)
				}
				tester.tt.Type("4:2")
				tester.pump()
				save("go-to-line")
				tester.tt.Key(0, ui.KeyEscape)
				session.openNewThreadIn(project.ID)
				tester.wait(t, 15*time.Second, func() bool { return !session.newThreadBranchesBusy }, "branches")
				tester.pump()
				if _, ok := tester.tt.Access(i18n.T("Create thread")); !ok {
					t.Fatal("new thread action is missing")
				}
				save("new-thread")
				saveProviderMenu()
				lang := i18n.Current()
				i18n.Set(i18n.Chinese)
				tester.pump()
				save("new-thread-zh")
				// Include two projects with the same initials and a full-width pair.
				session.projects = []proto.Project{
					{ID: project.ID, Name: "数据平台"},
					{ID: "server", Name: "Roam Server"},
					{ID: "studio", Name: "Roam Studio"},
					{ID: "demo", Name: "Demo"},
				}
				tester.pump()
				save("project-icons")
				i18n.Set(lang)
			} else {
				session.openMobileSurface("files")
				tester.wait(t, 15*time.Second, func() bool { return !session.rightBusy }, "files")
				save("files")
				session.closeMobileSurface()
				session.selected, session.mobilePage = "", "threads"
				tester.pump()
				save("inbox")
				saveUpdate()
				if err := tester.tt.Click(i18n.T("Search threads")); err != nil {
					t.Fatal(err)
				}
				tester.tt.Type("hello")
				if err := tester.tt.Click(i18n.T("Messages")); err != nil {
					t.Fatal(err)
				}
				tester.wait(t, 5*time.Second, func() bool { return len(session.mobileSearch.hits) == 2 }, "message results")
				save("search")
				if err := tester.tt.Click("hello"); err != nil {
					t.Fatal(err)
				}
				tester.wait(t, 5*time.Second, func() bool { return session.find.current() == "m1" }, "selected message")
				save("find")
				session.leaveMobileThread()
				session.closeMobileThreadSearch()
				session.mobilePage = "projects"
				tester.pump()
				save("projects")
				session.openNewThreadIn(project.ID)
				tester.wait(t, 15*time.Second, func() bool { return !session.newThreadBranchesBusy }, "branches")
				save("new-thread")
				saveProviderMenu()
				lang := i18n.Current()
				i18n.Set(i18n.Chinese)
				tester.pump()
				save("new-thread-zh")
				i18n.Set(lang)
				tester.pump()
				if err := tester.tt.Click(i18n.T("Plan a feature")); err != nil {
					t.Fatal(err)
				}
				tester.tt.SetInsets(24, 0, 270, 0)
				tester.pump()
				save("new-thread-keyboard")
				tester.tt.SetInsets(0, 0, 0, 0)
			}
			session.showNewThread = false
			session.openSettings()
			tester.pump()
			save("settings")
			if size.w < 760 {
				session.openMobileSettingsSection("appearance")
			} else {
				session.setSettingsSection("appearance")
			}
			tester.pump()
			save("appearance")
			if size.w < 760 {
				session.openMobileSettingsSection("providers")
			} else {
				session.setSettingsSection("providers")
			}
			tester.pump()
			save("detected-providers")
			session.providerAddOpen, session.providerAddMode = true, "local"
			tester.pump()
			save("providers")
			session.closeSettings()
			session.openNewProject()
			tester.pump()
			save("new-project")
			session.showNewProject = false
			session.showDirs = true
			session.loadDirs(project.Path)
			tester.wait(t, 15*time.Second, func() bool { return !session.dirsBusy }, "folders")
			save("folders")
			if err := tester.tt.Click(i18n.T("Show hidden folders")); err != nil {
				t.Fatal(err)
			}
			tester.pump()
			save("folders-hidden")
		})
	}
}
