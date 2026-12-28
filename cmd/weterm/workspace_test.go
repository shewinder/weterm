package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspacePersistence(t *testing.T) {
	b := &WeTermBridge{workspaceDir: t.TempDir()}
	if got, err := b.LoadWorkspace(); err != nil || got != "" {
		t.Fatalf("new workspace: %q, %v", got, err)
	}
	raw := `{"version":1,"groups":["office","empty"],"collapsed":["office"],"saved":[{"id":"one","protocol":"ssh","host":"test","port":22,"username":"fixture","password":"hidden","keyPassword":"hidden","group":"office"}],"recent":[],"prefs":{"font":15}}`
	if err := b.SaveWorkspace(raw); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(b.workspaceDir, "workspace.json"))
	if err != nil || strings.Contains(string(data), "hidden") || len(b.network.sshProfiles) != 1 {
		t.Fatal("bad workspace or credential persisted", err)
	}
	want := string(data)
	b = &WeTermBridge{workspaceDir: b.workspaceDir}
	if got, err := b.LoadWorkspace(); err != nil || got != want || len(b.network.sshProfiles) != 1 {
		t.Fatalf("workspace round trip: %q, %v", got, err)
	}
	for _, bad := range []string{"not json", `{}`, `{"version":2,"saved":[],"recent":[]}`, strings.Replace(raw, `"one"`, `"../bad"`, 1)} {
		if err := b.SaveWorkspace(bad); err == nil {
			t.Fatal("accepted invalid workspace")
		}
	}
	if got, err := b.LoadWorkspace(); err != nil || got != want {
		t.Fatalf("invalid save changed existing data: %q, %v", got, err)
	}
	entries, err := os.ReadDir(b.workspaceDir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "workspace.json" {
		t.Fatalf("temporary file leaked: %v, %v", entries, err)
	}
	if err := b.SaveWorkspace(`{"version":1,"saved":[],"recent":[]}`); err != nil || len(b.network.sshProfiles) != 0 {
		t.Fatal("failed to replace workspace", err)
	}
}

func TestWorkspaceRejectsCorruptAndOversizedFiles(t *testing.T) {
	b := &WeTermBridge{workspaceDir: t.TempDir()}
	path := filepath.Join(b.workspaceDir, "workspace.json")
	for _, body := range []string{"{broken", "null", `{"version":1,"saved":{},"recent":[]}`, strings.Repeat("x", maxWorkspaceBytes+1)} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := b.LoadWorkspace(); err == nil || got != "" {
			t.Fatalf("accepted corrupt document of %d bytes", len(body))
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != body {
			t.Fatal("corrupt source was modified", err)
		}
	}
}
