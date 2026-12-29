package ftp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportWorkspace(t *testing.T) {
	src, dir := t.TempDir(), t.TempDir()
	source := filepath.Join(src, "设备 文件.bin")
	dest := filepath.Join(dir, filepath.Base(source))
	put := func(data string) {
		t.Helper()
		if err := os.WriteFile(source, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(file, want string) {
		t.Helper()
		if got, err := os.ReadFile(file); err != nil || string(got) != want {
			t.Fatal(file, err)
		}
	}
	copyFile := func(path, policy, want string) {
		t.Helper()
		if result, err := ImportFile(t.Context(), dir, path, policy, nil); err != nil || result != want {
			t.Fatal(result, err)
		}
	}
	put("old")
	copyFile(source, "ask", "copied")
	check(source, "old")
	copyFile(dest, "replace", "skipped")
	put("new")
	copyFile(source, "ask", "exists")
	copyFile(source, "skip", "skipped")
	check(dest, "old")
	copyFile(source, "replace", "copied")
	check(dest, "new")
	check(source, "new")
	if _, err := ImportFile(t.Context(), dir, src, "ask", nil); err == nil {
		t.Fatal("folder accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	put(strings.Repeat("x", 1<<20))
	_, err := ImportFile(ctx, dir, source, "replace", func(p ImportProgress) {
		if p.Bytes <= 0 || p.Total != 1<<20 {
			t.Fatal("invalid progress", p)
		}
		files, err := DirectoryFiles(dir)
		if err != nil || len(files) != 1 || files[0].Size != 3 {
			t.Fatal("partial file visible", files, err)
		}
		cancel()
	})
	if err == nil {
		t.Fatal("cancelled copy succeeded")
	}
	check(dest, "new")
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatal("temporary file leaked", err)
	}
}

func TestImportWhileServing(t *testing.T) {
	service, cfg := fixture(t, true)
	client := login(t, service, true)
	source := filepath.Join(t.TempDir(), "firmware.bin")
	for _, body := range []string{"initial", "updated"} {
		if err := os.WriteFile(source, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if result, err := ImportFile(t.Context(), cfg.Directory, source, "replace", nil); err != nil || result != "copied" {
			t.Fatal(result, err)
		}
		if got := string(client.receive("RETR firmware.bin")); got != body {
			t.Fatal("stale download", got)
		}
	}
}
