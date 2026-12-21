package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/orchestrator"
	"github.com/tk103331/roam/internal/proto"
)

func filesActionsEnv(t *testing.T) (*Tester, *Session, string) {
	t.Helper()
	return filesActionsEnvWithRepo(t, gitRepo(t))
}

func filesActionsEnvWithRepo(t *testing.T, repo string) (*Tester, *Session, string) {
	t.Helper()
	srv, ts, cfg := startEnv(t)
	srv.Service.Providers.Register(sideRunner{})
	ctx := context.Background()
	project, err := srv.Service.CreateProject(ctx, "Files", repo)
	if err != nil {
		t.Fatal(err)
	}
	thread, err := srv.Service.CreateThread(ctx, orchestrator.CreateThreadInput{
		ProjectID: project.ID, Title: "Files thread", Provider: "side-fake", Model: "side-fake-1",
		Permission: proto.PermissionFullAccess,
	})
	if err != nil {
		t.Fatal(err)
	}
	tester, session := startAppAt(t, ts, cfg, 1000, 760, nil)
	tester.wait(t, 15*time.Second, func() bool {
		return session != nil && session.connected && len(session.threads) == 1
	}, "connect")
	session.selectThread(thread.ID)
	tester.wait(t, 15*time.Second, func() bool { return session.detail.Thread.ID == thread.ID }, "thread")
	session.showSurface("files")
	tester.wait(t, 15*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		return !session.rightBusy && len(session.filesEntries) > 0
	}, "the files to load")
	return tester, session, repo
}

func filesEntryNamed(session *Session, name string) bool {
	for _, entry := range session.filesEntries {
		if entry.Name == name {
			return true
		}
	}
	return false
}

func TestUIDesktopQuickOpen(t *testing.T) {
	tester, s, repo := filesActionsEnv(t)
	for _, name := range []string{"a/old-main.go", "b/main.go", "c/main.go"} {
		file := filepath.Join(repo, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("// "+name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s.setRightOpen(false)
	tt := ui.NewTester((&clientApp{manager: tester.manager}).root, 1100, 760)
	tester.tt = tt
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyL)
	tt.Type("请检查")
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("MAIN.go")
	tester.wait(t, 5*time.Second, func() bool { return tt.HasText("old-main.go") }, "file matches")
	if !tt.HasText("b/") || !tt.HasText("c/") || s.paletteSearch.busy || s.draft != "请检查" {
		t.Fatalf("file results did not distinguish paths or leaked input: %q %v", s.draft, tt.Texts())
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tester.wait(t, 5*time.Second, func() bool { return tester.accessValueHas("// c/main.go") }, "second exact file match")
	if !s.rightOpen || s.surface != "file:c/main.go" || s.showPalette || s.draft != "请检查" {
		t.Fatalf("file did not open beside the draft: %v", tt.Texts())
	}
	s.rightExpanded = true
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type(i18n.T("Quick open file"))
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Type("./b/main")
	tt.Frame()
	if s.paletteQuery != "./b/main" || !tt.HasText("b/") || tt.HasText("old-main.go") {
		t.Fatalf("command did not hand focus to file search: %q %v", s.paletteQuery, tt.Texts())
	}
	tt.Key(ui.Shift, ui.KeyEnter)
	tester.pump()
	tt.Type("谢谢")
	if !tt.Focused(i18n.T("Message")) || s.draft != "请检查 @b/main.go 谢谢" || s.surface != "file:c/main.go" || s.rightExpanded {
		t.Fatalf("adding a reference did not resume writing after it: draft=%q expanded=%t", s.draft, s.rightExpanded)
	}
	s.rightExpanded = true
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyL)
	tt.Frame()
	if s.rightExpanded || !tt.Focused(i18n.T("Message")) {
		t.Fatal("Cmd+L did not restore the split and focus the message from the file viewer")
	}
}

func TestUIDesktopQuickOpenRefresh(t *testing.T) {
	tester, s, repo := filesActionsEnv(t)
	tt := tester.tt
	if err := tt.Click(i18n.T("Quick open file")); err != nil {
		t.Fatal(err)
	}
	tt.Type("新增")
	tester.wait(t, 5*time.Second, func() bool { return tt.HasText(i18n.T("No files match your search.")) }, "no files")
	if err := os.WriteFile(filepath.Join(repo, "新增 文件.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(i18n.T("Refresh files")); err != nil {
		t.Fatal(err)
	}
	tester.wait(t, 5*time.Second, func() bool { return tt.HasText("新增 文件.txt") }, "external file creation")
	if s.paletteQuery != "新增" || !tt.Focused(i18n.T("Quick open file")) {
		t.Fatal("refresh lost the filter or keyboard focus")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if s.paletteQuery != "" || !s.showPalette {
		t.Fatal("Escape did not clear the search before dismissing quick open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if s.showPalette || s.filePicker != nil || s.surface != "files" || s.draft != "" {
		t.Fatalf("after dismissal: open=%t picker=%t surface=%q draft=%q", s.showPalette, s.filePicker != nil, s.surface, s.draft)
	}
	if err := tt.RightClick("README.md"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(i18n.T("Add to draft")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if !tt.Focused(i18n.T("Message")) || s.draft != "@README.md " {
		t.Fatal("the file menu did not add a reference to the draft")
	}
	const draft = "Review @README.md first\n  Then check  "
	s.setDraft(draft)
	s.openFilePicker()
	tester.pump()
	tt.Type("新增")
	tt.Key(ui.Shift, ui.KeyEnter)
	tester.pump()
	if s.draft != draft+`@"新增 文件.txt" ` || !tt.HasText("新增 文件.txt") {
		t.Fatalf("file with spaces did not produce a single reference: %q", s.draft)
	}
	if err := tt.Click(i18n.T("Remove 新增 文件.txt")); err != nil {
		t.Fatal(err)
	}
	if s.draft != draft {
		t.Fatalf("removing the reference changed the original draft: %q", s.draft)
	}
}

// The file tree's toolbar adds a file and a folder through its dialogs.
func TestUIFilesToolbarCreatesEntries(t *testing.T) {
	tester, session, repo := filesActionsEnv(t)

	if err := tester.tt.Click(i18n.T("New file or folder")); err != nil {
		t.Fatal(err)
	}
	if err := tester.tt.ChooseMenuItem(i18n.T("New file")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if !tester.tt.HasText(i18n.T("New file")) {
		t.Fatal("the new file dialog did not open")
	}
	tester.tt.Type("created.txt")
	if err := tester.tt.Click(i18n.T("Create")); err != nil {
		t.Fatal(err)
	}
	tester.wait(t, 15*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		return filesEntryNamed(session, "created.txt")
	}, "the new file to appear")
	if _, err := os.Stat(filepath.Join(repo, "created.txt")); err != nil {
		t.Fatalf("the server did not create the file: %v", err)
	}

	if err := tester.tt.Click(i18n.T("New file or folder")); err != nil {
		t.Fatal(err)
	}
	if err := tester.tt.ChooseMenuItem(i18n.T("New folder")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	tester.tt.Type("newdir")
	if err := tester.tt.Click(i18n.T("Create")); err != nil {
		t.Fatal(err)
	}
	tester.wait(t, 15*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		return filesEntryNamed(session, "newdir")
	}, "the new folder to appear")
	info, err := os.Stat(filepath.Join(repo, "newdir"))
	if err != nil || !info.IsDir() {
		t.Fatalf("the server did not create the folder: %v", err)
	}
}

// Rename and delete run from the same dialogs the context menu opens.
func TestUIFilesRenameAndDelete(t *testing.T) {
	tester, session, repo := filesActionsEnv(t)
	session.openFileTab("README.md")
	tester.wait(t, 5*time.Second, func() bool { return tester.tt.HasText("demo") }, "README preview")
	session.openSurface("files")
	tester.pump()
	session.openFileEntry("rename", "README.md", "README.md")
	tester.pump()
	tester.tt.Key(ui.Cmd, ui.KeyA)
	tester.tt.Type("renamed.md")
	clickDialogButton(t, tester, i18n.T("Rename"))
	tester.wait(t, 15*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		return filesEntryNamed(session, "renamed.md")
	}, "the file to rename")
	if _, err := os.Stat(filepath.Join(repo, "renamed.md")); err != nil {
		t.Fatalf("the server did not rename the file: %v", err)
	}
	if !slices.Equal(session.tabs, []string{"files", "file:renamed.md"}) || session.surface != "files" {
		t.Fatalf("rename moved the tab or stole focus: %v %q", session.tabs, session.surface)
	}
	session.openSurface("file:renamed.md")
	tester.pump()
	if !tester.tt.HasText("demo") || !tester.tt.HasText("renamed.md") {
		t.Fatal("renamed tab lost the document")
	}
	session.openSurface("files")
	tester.pump()

	session.openFileEntry("delete", "renamed.md", "")
	tester.pump()
	clickDialogButton(t, tester, i18n.T("Delete"))
	tester.wait(t, 15*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		return !filesEntryNamed(session, "renamed.md")
	}, "the file to be deleted")
	if _, err := os.Stat(filepath.Join(repo, "renamed.md")); !os.IsNotExist(err) {
		t.Fatalf("the server did not delete the file: %v", err)
	}
	if len(session.fileTabs) != 0 || !slices.Equal(session.tabs, []string{"files"}) {
		t.Fatalf("deleted file kept its tab: %v", session.tabs)
	}
}

func TestUIDesktopFileTabs(t *testing.T) {
	repo := gitRepo(t)
	for _, dir := range []string{"client", "server"} {
		if err := os.Mkdir(filepath.Join(repo, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		content := "package " + dir + "\n" + strings.Repeat("// more source\n", 100) + "func Run() {}\n"
		if err := os.WriteFile(filepath.Join(repo, dir, "main.go"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tester, s, _ := filesActionsEnvWithRepo(t, repo)
	tt := ui.NewTester((&clientApp{manager: tester.manager}).root, 1100, 760)
	tester.tt = tt
	s.setRightWidth(320)
	s.openFileTab("client/main.go")
	tester.wait(t, 5*time.Second, func() bool { return tester.accessValueHas("package client") }, "first editor")
	first := s.fileTabs[s.surface].view.editor
	first.Find("Run")
	tester.pump()
	first.ScrollTo(75)
	tester.pump()
	place := first.ScrollY()
	if place == 0 || first.SelectedText() != "Run" {
		t.Fatalf("could not set up a scrolled search: %v %q", place, first.SelectedText())
	}
	s.openFileTab("server/main.go")
	tester.wait(t, 5*time.Second, func() bool { return tester.accessValueHas("package server") }, "second editor")
	second := s.fileTabs[s.surface].view.editor
	second.Select(0, 7)
	tester.pump()
	if matches, _ := second.FindMatches(); second == first || second.ScrollY() != 0 || matches != 0 {
		t.Fatalf("second document: scroll=%v matches=%d same editor=%v", second.ScrollY(), matches, second == first)
	}
	if err := tt.Click(i18n.T("Open tabs")); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("client/main.go"); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if matches, _ := first.FindMatches(); !tester.accessValueHas("package client") || first.SelectedText() != "Run" || matches != 1 || first.ScrollY() != place {
		t.Fatalf("returning lost the selection, find bar, or scroll: %q %v -> %v %v", first.SelectedText(), place, first.ScrollY(), tt.Texts())
	}
	s.openFileTab("client/main.go")
	tester.pump()
	if len(s.tabs) != 3 || s.fileTabs[s.surface].view.editor != first {
		t.Fatalf("opening the same file replaced or duplicated its tab: %v", s.tabs)
	}
	tt.Key(ui.Ctrl, ui.KeyTab)
	tester.pump()
	if !tester.accessValueHas("package server") || second.SelectedText() != "package" {
		t.Fatalf("Ctrl+Tab lost the other file: %q %q", s.surface, second.SelectedText())
	}
	tt.Key(ui.Ctrl, ui.KeyTab)
	tester.pump()
	if s.surface != "files" {
		t.Fatalf("Ctrl+Tab did not wrap to Files: %q", s.surface)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyTab)
	tester.pump()
	if s.surface != "file:server/main.go" {
		t.Fatalf("reverse cycling did not wrap to the last file: %q", s.surface)
	}
	s.rightExpanded = true
	tester.pump()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("Run")
	tester.pump()
	if count, _ := second.FindMatches(); count != 1 || s.find.open || s.draft != "" {
		t.Fatalf("expanded file search did not receive Cmd+F and typing: count=%d draft=%q", count, s.draft)
	}
	tt.Key(0, ui.KeyEscape)
	tester.pump()
	if err := tt.RightClick("client/main.go"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(i18n.T("Close other files")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if !slices.Equal(s.tabs, []string{"files", "file:client/main.go"}) || !tester.accessValueHas("package client") || len(s.fileTabs) != 1 {
		t.Fatalf("close other files discarded the wrong tabs: %v", s.tabs)
	}
	if err := os.WriteFile(filepath.Join(repo, "client", "main.go"), []byte("package updated\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.applyEvent(proto.Event{Type: proto.EventRunFinished, ThreadID: s.selected})
	tester.wait(t, 5*time.Second, func() bool { return tester.accessValueHas("package updated") }, "agent changes in the active tab")
	if err := tt.Click(i18n.T("Close ") + "main.go"); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if s.surface != "files" || len(s.fileTabs) != 0 {
		t.Fatalf("closing the last document did not return to Files: %v", s.tabs)
	}
}

func TestUIDesktopMarkdownTabScroll(t *testing.T) {
	tester, s, repo := filesActionsEnv(t)
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte(strings.Repeat("Read this paragraph.\n\n", 100)), 0o644); err != nil {
		t.Fatal(err)
	}
	s.openFileTab("README.md")
	tester.wait(t, 5*time.Second, func() bool { return tester.tt.HasText("Read this paragraph.") }, "long Markdown file")
	box, ok := tester.tt.Find("Read this paragraph.")
	if !ok {
		t.Fatal("missing preview text")
	}
	tester.tt.Scroll(box.X+5, box.Y+5, 0, 360)
	tester.pump()
	before := s.fileTabs[s.surface].view.scroll.Y
	if before <= 0 {
		t.Fatal("Markdown did not scroll")
	}
	s.openFileTab("other.md")
	tester.wait(t, 5*time.Second, func() bool { return tester.tt.HasText(i18n.T("Retry")) }, "missing file error")
	s.openSurface("file:README.md")
	tester.pump()
	if after := s.fileTabs[s.surface].view.scroll.Y; after != before || !tester.tt.HasText("Read this paragraph.") || tester.tt.HasText(i18n.T("Retry")) {
		t.Fatalf("Markdown moved from %v to %v or inherited another tab's error", before, after)
	}
}

// Right-clicking a file offers the tree's actions, including the
// file-only ones.
func TestUIFilesContextMenu(t *testing.T) {
	tester, session, _ := filesActionsEnv(t)
	if err := tester.tt.RightClick("README.md"); err != nil {
		t.Fatal(err)
	}
	menu := tester.tt.Menu()
	for _, want := range []string{i18n.T("Open"), i18n.T("Open externally"), i18n.T("Copy path"),
		i18n.T("Rename"), i18n.T("Delete")} {
		found := false
		for _, label := range menu {
			if label == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("the file menu is missing %q: %v", want, menu)
		}
	}
	if err := tester.tt.ChooseMenuItem(i18n.T("Rename")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if session.fileEntryMode != "rename" || session.fileEntryTarget != "README.md" {
		t.Fatalf("the Rename item opened %q for %q", session.fileEntryMode, session.fileEntryTarget)
	}
	session.closeFileEntry()
}

func TestUIFilesPreviewSurvivesToolSwitch(t *testing.T) {
	tester, session, _ := filesActionsEnv(t)
	session.openFile("README.md")
	tester.wait(t, 10*time.Second, func() bool { return session.fileSelected == "README.md" }, "file preview")
	session.showSurface("graph")
	session.showSurface("files")
	tester.pump()
	if session.rightBusy || session.fileSelected != "README.md" || !tester.tt.HasText("demo") {
		t.Fatal("returning to Files discarded the preview")
	}
	session.openFileTab("README.md")
	session.openCommitDiffTab("HEAD", "initial", "HEAD")
	session.setRightOpen(false)
	session.selectThread("")
	tester.pump()
	if len(session.fileTabs) != 0 || session.patchDiffRev != "" || session.fileSelected != "" || len(session.tabs) != 2 {
		t.Fatal("leaving a thread retained its file or commit content")
	}
}

// Double-clicking a file opens it in its own tab, beside the tree.
func TestUIFilesDoubleClickOpensFileTab(t *testing.T) {
	tester, session, _ := filesActionsEnv(t)
	if err := tester.tt.Click("README.md"); err != nil {
		t.Fatal(err)
	}
	if err := tester.tt.Click("README.md"); err != nil {
		t.Fatal(err)
	}
	tester.wait(t, 15*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		return session.surface == "file:README.md" && tester.tt.HasText("demo")
	}, "the file tab to load")
	tester.pump()
	if title := session.surfaceTitle(session.surface); title != "README.md" {
		t.Fatalf("the file tab is titled %q", title)
	}
	if !tester.tt.HasText("README.md") || !tester.tt.HasText("demo") {
		t.Fatalf("the file tab does not show the file: %v", tester.tt.Texts())
	}
}

// A code file's tab shows the source in a laid-out editor, not a blank
// pane with only its size known.
func TestUIFilesCodeTabShowsSource(t *testing.T) {
	repo := gitRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "main.go"),
		[]byte("package main\n\nfunc main() {\n\tprintln(\"hello\")\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tester, session, _ := filesActionsEnvWithRepo(t, repo)
	if err := tester.tt.Click("main.go"); err != nil {
		t.Fatal(err)
	}
	if err := tester.tt.Click("main.go"); err != nil {
		t.Fatal(err)
	}
	tester.wait(t, 15*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		return session.surface == "file:main.go" && tester.accessValueHas("package main")
	}, "the code file tab to load")
	tester.pump()
	found := false
	for _, a := range tester.tt.AccessAll() {
		if strings.Contains(a.Value, "package main") && a.Bounds.W > 100 && a.Bounds.H > 100 {
			found = true
		}
	}
	if !found {
		t.Fatalf("the code editor has no visible area: %v", tester.tt.Texts())
	}
}

// The file tab keeps its editor across frames, so a selection survives,
// and offers find and line wrapping.
func TestUIFileTabSelectionWrapAndFind(t *testing.T) {
	repo := gitRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "main.go"),
		[]byte("package main\n\nfunc main() {\n\tprintln(\"hello\")\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tester, session, _ := filesActionsEnvWithRepo(t, repo)
	session.openFileTab("main.go")
	tab := session.fileTabs[session.surface]
	tester.wait(t, 15*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		return tab != nil && tab.view.editor != nil && !tab.busy
	}, "the file editor")
	tester.pump()

	// A selection made in the editor is still there a frame later, as the
	// state is not rebuilt under it.
	tab.view.editor.Select(0, len("package"))
	tester.pump()
	if got := tab.view.editor.SelectedText(); got != "package" {
		t.Fatalf("the selection did not survive: %q", got)
	}

	// Find opens the editor's find bar, and searches the file.
	if err := tester.tt.Click(i18n.T("Find in file")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	tester.tt.Type("main")
	tester.pump()
	if count, _ := tab.view.editor.FindMatches(); count == 0 {
		t.Fatal("finding a word in the file found no matches")
	}

	// Wrap toggles the editor's soft wrap and rebuilds it once.
	view := tab.view.editor
	if err := tester.tt.Click(i18n.T("Wrap")); err != nil {
		t.Fatal(err)
	}
	tester.wait(t, 5*time.Second, func() bool {
		tester.tt.Frame()
		return !session.fileWrap
	}, "line wrapping to turn off")
	if tab.view.editor == view {
		t.Fatal("turning wrap off did not rebuild the editor")
	}
	if err := tester.tt.Click(i18n.T("Wrap")); err != nil {
		t.Fatal(err)
	}
	tester.wait(t, 5*time.Second, func() bool {
		tester.tt.Frame()
		return session.fileWrap
	}, "line wrapping to turn back on")
}

// clickDialogButton clicks the button a dialog labels, where its title
// carries the same words as a text element.
func clickDialogButton(t *testing.T, tester *Tester, name string) {
	t.Helper()
	for _, a := range tester.tt.AccessAll() {
		if a.Name == name && a.Role == ui.RoleButton && a.Bounds.W > 0 && a.Bounds.H > 0 {
			tester.tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			return
		}
	}
	t.Fatalf("dialog button %q is missing", name)
}
