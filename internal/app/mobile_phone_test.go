package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/orchestrator"
	"github.com/tk103331/roam/internal/proto"
)

func mobileTestEnv(t *testing.T, width, height int) (*Tester, *Session, string) {
	t.Helper()
	srv, ts, cfg := startEnv(t)
	srv.Service.Providers.Register(sideRunner{})
	ctx := context.Background()
	repo := gitRepo(t)
	project, err := srv.Service.CreateProject(ctx, "Android", repo)
	if err != nil {
		t.Fatal(err)
	}
	thread, err := srv.Service.CreateThread(ctx, orchestrator.CreateThreadInput{
		ProjectID: project.ID, Title: "Android thread", Provider: "side-fake", Model: "side-fake-1",
		Permission: proto.PermissionFullAccess,
	})
	if err != nil {
		t.Fatal(err)
	}
	tester, session := startAppAt(t, ts, cfg, width, height, nil)
	tester.tt.SetPreferences(ui.Preferences{Pointer: ui.PointerCoarse, NoHover: true})
	tester.wait(t, 15*time.Second, func() bool {
		return session != nil && session.connected && len(session.threads) == 1
	}, "connect")
	session.selectThread(thread.ID)
	tester.wait(t, 15*time.Second, func() bool { return session.detail.Thread.ID == thread.ID }, "thread")
	return tester, session, repo
}

// A phone cannot show a side-by-side diff: it opens unified even when a
// desktop last saved the split preference, and offers no split switch.
func TestUIMobileDiffStaysSingleColumn(t *testing.T) {
	tester, session, repo := mobileTestEnv(t, 390, 844)
	// Change the fixture's README so the working tree has a diff.
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("demo\nchanged on phone\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	session.diffSplit = true
	session.openMobileSurface("diff")
	tester.wait(t, 15*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		return session.surface == "diff" && !session.rightBusy && session.diffState != nil &&
			session.workingDiff != ""
	}, "the phone diff to load")
	tester.pump()
	if session.diffState.Layout != editor.DiffUnified {
		t.Fatalf("phone diff layout = %v, want unified", session.diffState.Layout)
	}
	if !session.diffState.Wrap {
		t.Fatal("the phone diff does not wrap long lines")
	}
	if _, ok := tester.tt.Access(i18n.T("Two columns")); ok {
		t.Fatalf("the phone diff still shows the desktop split switch: %v", tester.tt.Texts())
	}
}

// On a phone a single tap opens a file inside Files, with a large row
// target and a back button to the list, instead of switching to a file
// tab with no way back.
func TestUIMobileFilesOpenWithinFilesSurface(t *testing.T) {
	tester, session, _ := mobileTestEnv(t, 390, 844)
	session.openMobileSurface("files")
	tester.wait(t, 15*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		return !session.rightBusy && len(session.filesEntries) > 0
	}, "the phone files to load")
	tester.pump()
	row, ok := tester.tt.Access("README.md")
	if !ok || row.Bounds.H < 40 {
		t.Fatalf("file row is missing or too small to tap: %+v", row.Bounds)
	}
	if err := tester.tt.Click("README.md"); err != nil {
		t.Fatal(err)
	}
	tester.wait(t, 15*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		return session.fileSelected == "README.md" && session.file.Content != "" && !session.rightBusy
	}, "the file to open in Files")
	tester.pump()
	if session.surface != "files" || session.fileTabPath != "" {
		t.Fatalf("the phone file left the Files surface: surface=%q tab=%q", session.surface, session.fileTabPath)
	}
	if !tester.tt.HasText("Back to files") {
		t.Fatalf("the open file has no back button: %v", tester.tt.Texts())
	}
	if err := tester.tt.Click(i18n.T("Back to files")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if session.fileSelected != "" {
		t.Fatal("Back to files did not return to the file list")
	}
}

// A settings section is a detail page on a phone: its own header replaces
// the tab bar, and the section heading is not repeated inside the page.
func TestUIMobileSettingsDetailHasOneHeader(t *testing.T) {
	tester, session, _ := mobileTestEnv(t, 390, 844)
	session.selected = ""
	session.mobilePage = "settings"
	tester.pump()
	if err := tester.tt.Click(i18n.T("Appearance")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if session.mobileSettingsDetail != "appearance" {
		t.Fatal("Appearance did not open")
	}
	if !tester.tt.HasText(i18n.T("Saved automatically on this client, across all environments.")) {
		t.Fatalf("Appearance lost its description: %v", tester.tt.Texts())
	}
	if tester.tt.HasText(i18n.T("Chats")) {
		t.Fatalf("the tab bar is still visible on a settings detail page: %v", tester.tt.Texts())
	}
	appearances := 0
	for _, a := range tester.tt.AccessAll() {
		if a.Name == i18n.T("Appearance") {
			appearances++
		}
	}
	if appearances != 1 {
		t.Fatalf("Appearance is labelled %d times on its page, want one header", appearances)
	}
}
