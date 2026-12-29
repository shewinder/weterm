package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceTerminalProfiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "workspace.json")
	old := `{"version":1,"saved":[{"id":"one","host":"edge","protocol":"ssh","port":22,"username":"fixture","encoding":"GBK","enter":"LF","backspace":"BS"}],"recent":[{"protocol":"telnet","host":"other","port":23}]}`
	if err := os.WriteFile(path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	b := &WeTermBridge{workspaceDir: dir}
	load := func() workspaceDocument {
		t.Helper()
		got, err := b.LoadWorkspace()
		var doc workspaceDocument
		if err != nil || json.Unmarshal([]byte(got), &doc) != nil || doc.Version != 2 {
			t.Fatalf("invalid upgraded workspace: %s, %v", got, err)
		}
		return doc
	}
	doc := load()
	if got, _ := os.ReadFile(path); string(got) != old {
		t.Fatal("loading rewrote the original workspace")
	}
	if p := doc.Saved[0]; p.Encoding != "GBK" || p.Enter != "LF" || p.Backspace != "BS" || p.TerminalType != "vt100" {
		t.Fatalf("changed legacy SSH options: %+v", p)
	}
	if p := doc.Recent[0]; p.Encoding != "UTF-8" || p.Enter != "CRLF" || p.Backspace != "DEL" {
		t.Fatalf("wrong legacy Telnet defaults: %+v", p)
	}
	doc.Saved[0].TerminalType = "vt220"
	doc.Recent[0].UserPrompts = []string{"Account ID:"}
	doc.TerminalProfiles = []terminalProfile{
		{ID: "default", Name: "默认", Protocol: "any", Encoding: "GBK", Enter: "CR", Backspace: "BS", TerminalType: "vt220"},
		{ID: "base", Name: "Lab", Protocol: "any", Encoding: "UTF-8", Enter: "CR", Backspace: "BS",
			TerminalType: "xterm", UserPrompts: []string{"Account ID:"}, PasswordPrompts: []string{"PIN:"}},
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	raw := strings.Replace(string(data), `"id":"base"`, `"id":"base","password":"hidden","keyPath":"hidden"`, 1)
	if err := b.SaveWorkspace(raw); err != nil {
		t.Fatal(err)
	}
	b = &WeTermBridge{workspaceDir: dir}
	got := load()
	if stored, err := os.ReadFile(path); err != nil || strings.Contains(string(stored), "hidden") {
		t.Fatal("template persisted credentials", err)
	}
	if len(got.TerminalProfiles) != 2 || got.TerminalProfiles[0].ID != "default" || got.TerminalProfiles[0].Enter != "CR" || got.TerminalProfiles[0].Encoding != "GBK" ||
		got.TerminalProfiles[1].PasswordPrompts[0] != "PIN:" ||
		got.Recent[0].UserPrompts[0] != "Account ID:" || b.network.sshProfiles[0].TerminalType != "vt220" {
		t.Fatal("lost template, session snapshot, or recent history", got)
	}
	for _, bad := range []string{
		strings.Replace(raw, `"xterm"`, `"bad-term"`, 1),
		strings.Replace(raw, `"PIN:"`, `"pin\ncode"`, 1),
		strings.Replace(raw, `"PIN:"`, `"Account ID:"`, 1),
		strings.Replace(raw, `"Lab"`, `"默认"`, 1),
		strings.Replace(raw, `"any"`, `"ftp"`, 1),
	} {
		if err := b.SaveWorkspace(bad); err == nil {
			t.Fatal("invalid template accepted", bad)
		}
	}
	if len(load().TerminalProfiles) != 2 {
		t.Fatal("bad save damaged workspace")
	}
}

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
	for _, bad := range []string{"not json", `{}`, `{"version":3,"saved":[],"recent":[]}`, strings.Replace(raw, `"one"`, `"../bad"`, 1)} {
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

func TestRememberedDesktopLoginNotIndexedForAgent(t *testing.T) {
	b := &WeTermBridge{workspaceDir: t.TempDir()}
	raw := `{"version":2,"saved":[{"id":"auto","desktopOnly":true,"host":"desk.example.test","port":22,"protocol":"ssh","username":"operator","encoding":"UTF-8","enter":"CR"},{"id":"manual","host":"saved.example.test","port":22,"protocol":"ssh","username":"operator","encoding":"UTF-8","enter":"CR"}],"recent":[]}`
	if err := b.SaveWorkspace(raw); err != nil {
		t.Fatal(err)
	}
	b = &WeTermBridge{workspaceDir: b.workspaceDir}
	got, err := b.LoadWorkspace()
	if err != nil || !strings.Contains(got, `"desktopOnly":true`) || len(b.network.sshProfiles) != 1 || b.network.sshProfiles[0].ID != "manual" {
		t.Fatal("desktop login entered the Agent index or lost its scope", err)
	}
}
