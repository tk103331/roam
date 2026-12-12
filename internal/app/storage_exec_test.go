//go:build !(js && wasm)

package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDesktopStorageMigration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", home)
	t.Setenv("XDG_DATA_HOME", home)
	t.Setenv("ROAM_CLIENT_DATA", "")
	t.Setenv("T3GO_CLIENT_DATA", "")

	oldDir := storageDirs(runtime.GOOS, "dev.nsgo.t3go")
	if err := os.MkdirAll(oldDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldDir, "storage.json"), []byte(`{"draft":"saved draft"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store := openStorage(appID)
	draft, _ := store.GetItem("draft")
	store.Close()
	if draft != "saved draft" {
		t.Fatalf("imported draft = %q", draft)
	}

	path := filepath.Join(storageDirs(runtime.GOOS, appID), "storage.json")
	if data, err := os.ReadFile(path); err != nil || string(data) != `{"draft":"saved draft"}` {
		t.Fatalf("Roam storage = %q, %v", data, err)
	}
}
