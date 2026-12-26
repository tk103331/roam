package config

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestHomeAndDatabasePaths(t *testing.T) {
	home := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", home)
	} else {
		t.Setenv("HOME", home)
	}
	t.Setenv("ROAM_HOME", "")

	roam := filepath.Join(home, ".roam")
	if got := HomeDir(); got != roam {
		t.Fatalf("fresh home = %q, want %q", got, roam)
	}
	if got, want := DBPath(roam), filepath.Join(roam, "roam.sqlite"); got != want {
		t.Fatalf("fresh database = %q, want %q", got, want)
	}

	custom := filepath.Join(home, "custom")
	t.Setenv("ROAM_HOME", "  "+custom+"  ")
	if got := HomeDir(); got != custom {
		t.Fatalf("Roam override = %q, want %q", got, custom)
	}
	if got, want := DBPath(HomeDir()), filepath.Join(custom, "roam.sqlite"); got != want {
		t.Fatalf("database override = %q, want %q", got, want)
	}
}
