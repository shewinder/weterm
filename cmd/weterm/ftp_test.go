package main

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"

	"weterm.local/weterm/internal/ftp"
)

func TestFTPSettings(t *testing.T) {
	dir := t.TempDir()
	b := &WeTermBridge{workspaceDir: dir}
	p, err := b.FTPSettings()
	if err != nil || p.Port != 21 || p.AutoStart || p.Password != "" || p.User != "" {
		t.Fatal("unexpected initial FTP settings", err)
	}
	p.Config = ftp.Config{Directory: t.TempDir(), IP: "0.0.0.0", Port: 2121}
	p.AutoStart = true
	p.User, p.Password = "operator", "fixture-only-password"
	if err := b.SaveFTPSettings(p); err != nil {
		t.Fatal(err)
	}
	if b.FTPStatus().Running {
		t.Fatal("saving settings started the listener")
	}
	path := filepath.Join(dir, "ftp.json")
	raw, err := os.ReadFile(path)
	if err != nil || !json.Valid(raw) || bytes.Contains(raw, []byte(p.Password)) {
		t.Fatal("missing FTP settings or plaintext password", err)
	}
	b = &WeTermBridge{workspaceDir: dir}
	if restored, err := b.FTPSettings(); err != nil || restored != p {
		t.Fatal("FTP settings did not survive restart", err)
	}
	for _, edit := range []func(*ftp.Preferences){
		func(v *ftp.Preferences) { v.User = "bad\nuser" },
		func(v *ftp.Preferences) { v.Password = "bad\rpass" },
		func(v *ftp.Preferences) { v.Directory = ".." },
		func(v *ftp.Preferences) { v.Port = 65536 },
	} {
		bad := p
		edit(&bad)
		if b.SaveFTPSettings(bad) == nil {
			t.Fatal("invalid settings accepted")
		}
	}
	if restored, err := b.FTPSettings(); err != nil || restored != p {
		t.Fatal("invalid save overwrote the preset", err)
	}
	p.IP, p.User, p.Password, p.AutoStart = "", "", "", false
	if err := b.SaveFTPSettings(p); err != nil {
		t.Fatal(err)
	}
	if restored, err := b.FTPSettings(); err != nil || restored != p {
		t.Fatal("failed to clear fixed credentials", err)
	}
}

func TestFTPAutoStart(t *testing.T) {
	dir := t.TempDir()
	b := &WeTermBridge{workspaceDir: dir}
	defer b.ftp.Close()
	if err := b.restoreFTP(); err != nil || b.FTPStatus().Running {
		t.Fatal("auto-start should be off by default", err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	p := ftp.Preferences{Config: ftp.Config{IP: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, Directory: t.TempDir()}, User: "test-user", Password: "fixture-only", AutoStart: true}
	if err := b.SaveFTPSettings(p); err != nil {
		t.Fatal(err)
	}
	if err := b.restoreFTP(); err == nil || b.FTPStatus().Running {
		t.Fatal("port conflict must not change the listener")
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	isolated := &WeTermBridge{workspaceDir: dir, testWindow: true, smoke: true}
	defer isolated.ftp.Close()
	if err := isolated.restoreFTP(); err != nil || isolated.FTPStatus().Running {
		t.Fatal("smoke window must ignore presets", err)
	}
	next := &WeTermBridge{workspaceDir: dir}
	defer next.ftp.Close()
	if err := next.restoreFTP(); err != nil {
		t.Fatal(err)
	}
	if v := next.FTPStatus(); !v.Running || v.Config != p.Config || v.Config.ReadOnly || v.User != p.User || next.FTPPassword() != p.Password {
		t.Fatal("auto-start ignored saved settings")
	}
	next.StopFTP()
	p.IP = ""
	if err := next.SaveFTPSettings(p); err == nil {
		t.Fatal("auto-start without a listener accepted")
	}
	p.IP = "127.0.0.1"
	p.AutoStart = false
	if err := next.SaveFTPSettings(p); err != nil {
		t.Fatal(err)
	}
	if err := b.restoreFTP(); err != nil || b.FTPStatus().Running {
		t.Fatal("disabled preset started", err)
	}
}
