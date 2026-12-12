package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestHomeAndDatabaseAfterRename(t *testing.T) {
	home := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", home)
	} else {
		t.Setenv("HOME", home)
	}
	t.Setenv("ROAM_HOME", "")
	t.Setenv("T3GO_HOME", "")

	roam := filepath.Join(home, ".roam")
	if got := HomeDir(); got != roam {
		t.Fatalf("fresh home = %q, want %q", got, roam)
	}
	if got, want := DBPath(roam), filepath.Join(roam, "roam.sqlite"); got != want {
		t.Fatalf("fresh database = %q, want %q", got, want)
	}

	legacy := filepath.Join(home, ".t3go")
	if err := os.Mkdir(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	legacyDB := filepath.Join(legacy, "t3go.sqlite")
	if err := os.WriteFile(legacyDB, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := HomeDir(); got != legacy {
		t.Fatalf("existing home = %q, want %q", got, legacy)
	}
	if got := DBPath(legacy); got != legacyDB {
		t.Fatalf("existing database = %q, want %q", got, legacyDB)
	}

	t.Setenv("T3GO_HOME", legacy)
	t.Setenv("ROAM_HOME", roam)
	if got := HomeDir(); got != roam {
		t.Fatalf("Roam override = %q, want %q", got, roam)
	}
}
