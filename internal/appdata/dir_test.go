package appdata

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceDirectory(t *testing.T) {
	base := t.TempDir()
	current := filepath.Join(base, "WinderShell")
	legacy := filepath.Join(base, "WeTerm")
	check := func(want string) {
		t.Helper()
		if got, err := resolve(base); err != nil || got != want {
			t.Fatalf("resolve = %q, %v; want %q", got, err, want)
		}
	}
	check(current)
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	check(legacy)
	if err := os.Mkdir(current, 0700); err != nil {
		t.Fatal(err)
	}
	check(current)
}
