package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/proto"
)

func TestFilePositionLinks(t *testing.T) {
	for _, name := range []string{"main.go:", "main.go:0", "main.go:3:0", "main.go:-1", "main.go:abc", "main.go:99999999999999999999999999", ":12"} {
		if file, pos := splitFilePosition(name); file != name || pos.line != 0 {
			t.Errorf("invalid position changed %q to %q at %v", name, file, pos)
		}
	}
	root := t.TempDir()
	for _, dest := range []string{"../main.go:8", "%2E%2E/main.go#L2", "//example.org/a.go", "javascript:alert(1)", "/outside/main.go:3", "file:///outside/main.go", "https://example.org/a.go:2"} {
		if name, _ := messageFile(root, dest, false); name != "" {
			t.Errorf("%q was treated as a checkout file %q", dest, name)
		}
	}
	if name, pos := messageFile(root, filepath.Join(root, "path%20here.go#L42"), false); name != "path here.go" || pos != (filePosition{42, 1}) {
		t.Fatalf("workspace URL resolved to %q at %v", name, pos)
	}
}

func TestUIDesktopFilePosition(t *testing.T) {
	tester, s, repo := filesActionsEnv(t)
	content := strings.Repeat("// context\n", 120) + "中文🚀target\nlast\n"
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester((&clientApp{manager: tester.manager}).root, 1000, 760)
	tester.tt = tt
	s.setRightWidth(320)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyL)
	tt.Type("draft")
	quickOpen := func(query string, mods ui.Modifiers) {
		t.Helper()
		tt.Key(ui.Cmd, ui.KeyP)
		tt.Type(query)
		tester.wait(t, 5*time.Second, func() bool { return s.paletteRow >= 0 }, "file search for "+query)
		tt.Key(mods, ui.KeyEnter)
		tester.pump()
	}
	quickOpen("main.go:121:4", 0)
	tester.wait(t, 5*time.Second, func() bool { return tester.accessValueHas("中文🚀target") }, "positioned file")
	code := s.fileTabs[s.surface].view.editor
	if p := code.CursorPos(); p.Line != 120 || p.Col != len("中文🚀") || code.ScrollY() == 0 || !tt.HasText("121:4") {
		t.Fatalf("wrong initial position %+v, scroll %v, toolbar %v", p, code.ScrollY(), tt.Texts())
	}
	tt.Key(ui.Ctrl, ui.KeyG)
	tt.Type("8:3")
	tt.Key(0, ui.KeyEnter)
	tester.pump()
	if got := cursorPosition(code); got != (filePosition{8, 3}) || s.draft != "draft" {
		t.Fatalf("Ctrl+G landed at %v, draft %q", got, s.draft)
	}
	if err := tt.Click(i18n.T("Go to line")); err != nil {
		t.Fatal(err)
	}
	tt.Type("100")
	tt.Key(0, ui.KeyEscape)
	tester.pump()
	if got := cursorPosition(code); got.line != 8 {
		t.Fatalf("Escape moved to %v", got)
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("target")
	tester.pump()
	if count, _ := code.FindMatches(); count != 1 || s.find.open {
		t.Fatal("file lost search focus after canceling Go to line")
	}
	quickOpen("main.go:900:200", 0)
	if s.fileTabs[s.surface].view.editor != code || cursorPosition(code) != (filePosition{122, 5}) {
		t.Fatalf("reopening failed to clamp position in the same editor: %v", cursorPosition(code))
	}
	quickOpen("main.go:2", ui.Shift)
	if s.draft != "draft @main.go " || cursorPosition(code).line != 122 {
		t.Fatalf("reference leaked a position or moved the editor: %q %v", s.draft, cursorPosition(code))
	}
}

func TestUIDesktopPendingFilePosition(t *testing.T) {
	tester, s, repo := filesActionsEnv(t)
	if err := os.WriteFile(filepath.Join(repo, "notes.txt"), []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Let the second request supersede the first before the UI receives
	// the file. Refreshing the checkout also replaces the in-flight tab.
	s.openFileAt("notes.txt", filePosition{2, 1})
	s.openFileAt("notes.txt", filePosition{3, 2})
	s.checkoutChanged()
	s.openFileTab("README.md")
	tester.wait(t, 5*time.Second, func() bool { return !s.fileTabs["file:notes.txt"].busy && tester.tt.HasText("demo") }, "background file load")
	if s.surface != "file:README.md" {
		t.Fatal("late response stole the active tab")
	}
	s.openSurface("file:notes.txt")
	tester.pump()
	code := s.fileTabs[s.surface].view.editor
	if code == nil || cursorPosition(code) != (filePosition{3, 2}) {
		t.Fatal("reopening the tab lost its latest requested position")
	}
	code.Select(0, 3)
	s.openFileTab("README.md")
	tester.pump()
	s.openFileTab("notes.txt")
	tester.pump()
	if code.SelectedText() != "one" {
		t.Fatal("returning to a file replayed an already consumed jump")
	}
}

func TestUIDesktopMessageFileLinks(t *testing.T) {
	tester, s, repo := filesActionsEnv(t)
	for name, content := range map[string]string{"main.go": "package main\nfunc hello() {}\n", "a b.json": "{\"one\":1,\n\"two\":2}\n"} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s.applyMessage(proto.Message{ID: "links", Role: proto.RoleAssistant, Kind: proto.KindText, Content: "See `main.go:2:6` and [data](a%20b.json#L2) or [docs](https://example.org)."})
	tester.pump()
	click := func(label string) {
		t.Helper()
		if err := tester.tt.Click(label); err != nil {
			t.Fatalf("%v in %v", err, tester.tt.Texts())
		}
	}
	click("main.go:2:6")
	tester.wait(t, 5*time.Second, func() bool { return tester.accessValueHas("func hello") }, "inline file link")
	if pos := cursorPosition(s.fileTabs[s.surface].view.editor); pos != (filePosition{2, 6}) {
		t.Fatalf("inline link opened at %v", pos)
	}
	click("data")
	tester.wait(t, 5*time.Second, func() bool { return tester.accessValueHas(`"two":2`) }, "raw JSON link")
	if pos := cursorPosition(s.fileTabs[s.surface].view.editor); pos.line != 2 {
		t.Fatalf("JSON opened at %v", pos)
	}
	click("docs")
	if !slices.Equal(tester.tt.OpenedURLs(), []string{"https://example.org"}) || len(s.fileTabs) != 2 {
		t.Fatal("external link did not open separately")
	}
}

func TestUIDesktopDiffFilePosition(t *testing.T) {
	tester, s, repo := filesActionsEnv(t)
	s.openFileTab("README.md")
	tester.wait(t, 5*time.Second, func() bool { return tester.tt.HasText("demo") }, "original README")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("demo\n# Added heading\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.showSurface("diff")
	label := i18n.T("Open %s in workspace", "README.md")
	tester.wait(t, 5*time.Second, func() bool { _, ok := tester.tt.Access(label); return ok }, "open source action")
	if err := tester.tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tester.wait(t, 5*time.Second, func() bool { return tester.accessValueHas("# Added heading") }, "Markdown source")
	view := &s.fileTabs[s.surface].view
	if cursorPosition(view.editor).line != 2 {
		t.Fatal("opened context instead of the first changed line")
	}
	if err := tester.tt.Click(i18n.T("File actions")); err != nil {
		t.Fatal(err)
	}
	if err := tester.tt.ChooseMenuItem(i18n.T("Show source")); err != nil {
		t.Fatal(err)
	}
	tester.pump()
	if view.source || !tester.tt.HasText("Added heading") {
		t.Fatal("could not return to rendered Markdown")
	}
}

func TestFilePositionDeletion(t *testing.T) {
	files, err := editor.ParsePatch("--- a/main.go\n+++ b/main.go\n@@ -12,2 +11,0 @@\n-first\n-second\n")
	if err != nil || len(files) != 1 || firstChange(files[0]).line != 12 {
		t.Fatalf("deletion without context should open the next surviving line: %v %v", files, err)
	}
}
