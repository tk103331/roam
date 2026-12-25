package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/tk103331/roam/internal/i18n"
)

func TestUIDirsHiddenFolders(t *testing.T) {
	_, ts, cfg := startEnv(t)
	tester, session := startApp(t, ts, cfg, nil)
	tester.wait(t, 15*time.Second, func() bool { return session.connected }, "connect")
	root := t.TempDir()
	hidden := filepath.Join(root, ".config")
	for _, path := range []string{filepath.Join(root, "demo.app"), filepath.Join(hidden, ".nested")} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	open := func() {
		t.Helper()
		session.newProjectPath = root
		session.openDirs()
		tester.wait(t, 5*time.Second, func() bool { return !session.dirsBusy }, "load folders")
		if !tester.tt.HasText("demo.app") || tester.tt.HasText(".config") {
			t.Fatalf("unexpected default listing: %v", tester.tt.Texts())
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tester.tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tester.pump()
	}
	open()
	toggle := i18n.T("Show hidden folders")
	click(toggle)
	click(".config")
	tester.wait(t, 5*time.Second, func() bool { return tester.tt.HasText(".nested") }, "browse hidden folders")
	click(toggle)
	if tester.tt.HasText(".nested") || !tester.tt.HasText(i18n.T("Parent folder")) {
		t.Fatalf("unexpected filtered listing: %v", tester.tt.Texts())
	}
	click(toggle)
	click(i18n.T("Use this folder"))
	if session.newProjectPath != hidden {
		t.Fatalf("selected %q, want %q", session.newProjectPath, hidden)
	}
	open()
}

// TestUIDirsBreadcrumbAndNewFolder walks the folder picker: the path it
// shows and the folder it creates.
func TestUIDirsBreadcrumbAndNewFolder(t *testing.T) {
	_, ts, cfg := startEnv(t)
	tester, session := startApp(t, ts, cfg, nil)
	tester.wait(t, 15*time.Second, func() bool {
		return session != nil && session.connected
	}, "the environment to connect")

	// A directory of the test's own, so the folder it creates is
	// removed with it.
	root := t.TempDir()
	session.showDirs = true
	session.loadDirs(root)
	tester.wait(t, 15*time.Second, func() bool {
		return session.dirs.Path != "" && !session.dirsBusy
	}, "the folder listing to arrive")
	tester.pump()
	if session.dirs.Path != root {
		t.Fatalf("the picker shows %q, want %q", session.dirs.Path, root)
	}
	// The path of the folder on screen has a way back to its parents.
	if !tester.tt.HasText(i18n.T("Parent folder")) {
		t.Fatalf("the folder picker has no parent folder: %v", tester.tt.Texts())
	}
	segments := strings.Split(strings.Trim(root, "/"), "/")
	if !tester.tt.HasText(segments[len(segments)-1]) {
		t.Fatalf("the folder picker does not show %q: %v", segments[len(segments)-1], tester.tt.Texts())
	}

	// A folder is created in the directory on screen.
	if err := tester.tt.Click(i18n.T("New folder")); err != nil {
		t.Fatalf("open the new folder form: %v", err)
	}
	tester.pump()
	if !tester.tt.HasText(i18n.T("Create folder")) {
		t.Fatalf("the new folder form did not open: %v", tester.tt.Texts())
	}
	if err := tester.tt.Click(i18n.T("Folder name")); err != nil {
		t.Fatalf("focus the folder name: %v", err)
	}
	tester.tt.Type("roam-picker-folder")
	tester.pump()
	if err := tester.tt.Click(i18n.T("Create folder")); err != nil {
		t.Fatalf("create the folder: %v", err)
	}
	tester.wait(t, 15*time.Second, func() bool {
		tester.post.drain()
		tester.tt.Frame()
		return session.dirsErr == "" && len(session.dirs.Entries) > 0
	}, "the new folder to appear")
	if _, err := os.Stat(filepath.Join(root, "roam-picker-folder")); err != nil {
		t.Fatalf("the folder was not created: %v", err)
	}
}

// TestPairingLinkFromQRImage reads a pairing code out of a picture, the
// way the client reads the picture a phone photographed.
func TestPairingLinkFromQRImage(t *testing.T) {
	link := "roam://pair?url=http://127.0.0.1:4870&token=secret-token"
	picture, err := qrcode.Encode(link, qrcode.Medium, 320)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pairingLinkFromQRImage(picture)
	if err != nil {
		t.Fatalf("read the pairing code: %v", err)
	}
	if got != link {
		t.Fatalf("the code reads %q, want %q", got, link)
	}
	// A picture without a pairing code is refused.
	other, err := qrcode.Encode("not a pairing code", qrcode.Medium, 320)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pairingLinkFromQRImage(other); err == nil {
		t.Fatal("a picture without a pairing code was accepted")
	}
	if _, err := pairingLinkFromQRImage(nil); err == nil {
		t.Fatal("an empty picture was accepted")
	}
}

// TestPairingLinkFromQRText validates the text the Android live scanner
// returns, accepting an optional leading hash and refusing unrelated QR
// codes.
func TestPairingLinkFromQRText(t *testing.T) {
	link := "roam://pair?url=http://127.0.0.1:4870&token=secret-token"
	for _, raw := range []string{link, " " + link + "\n", "#" + link} {
		got, err := pairingLinkFromQRText(raw)
		if err != nil || got != link {
			t.Fatalf("pairingLinkFromQRText(%q) = %q, %v", raw, got, err)
		}
	}
	if _, err := pairingLinkFromQRText("https://example.com"); err == nil {
		t.Fatal("a non-pairing QR code was accepted")
	}
	if _, err := pairingLinkFromQRText(""); err == nil {
		t.Fatal("empty scanner text was accepted")
	}
}
