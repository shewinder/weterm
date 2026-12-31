package appdata

import (
	"path/filepath"
	"testing"
)

func TestWorkspaceDirectory(t *testing.T) {
	base := t.TempDir()
	t.Setenv("APPDATA", base)
	t.Setenv("XDG_CONFIG_HOME", base)
	want := filepath.Join(base, "WinderShell")
	if got, err := Dir(); err != nil || got != want {
		t.Fatalf("Dir() = %q, %v; want %q", got, err, want)
	}
}
