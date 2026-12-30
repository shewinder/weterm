package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"weterm.local/weterm/internal/live"
)

func TestSessionLogRenderedText(t *testing.T) {
	dir := t.TempDir()
	opts := live.Options{Host: "2001:db8::7", Protocol: "ssh", Port: 22}
	l := openSessionLog(dir, "net-01", opts)
	t.Cleanup(l.close)
	if l.err != nil {
		t.Fatal(l.err)
	}
	if filepath.Ext(l.path) != ".txt" || !strings.Contains(filepath.Base(l.path), "2001_db8__7_ssh-22") {
		t.Fatal(l.path)
	}
	for _, frame := range []struct{ fixed, screen, want string }{
		{"", "设备> sho", "设备> sho"},
		{"", "设备> show\r\n测试结果\r\n进度 100%", "设备> show\r\n测试结果\r\n进度 100%"},
		{"设备> show\r\n", "测试结果\r\n完成", "设备> show\r\n测试结果\r\n完成"},
		{"测试结果\r\n完成\r\n", "", "设备> show\r\n测试结果\r\n完成\r\n"},
		{"", "设备>", "设备> show\r\n测试结果\r\n完成\r\n设备>"},
	} {
		if err := l.update(frame.fixed, frame.screen); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(l.path)
		if err != nil || string(data) != frame.want {
			t.Fatalf("got %q, want %q (%v)", data, frame.want, err)
		}
	}
}

func TestSessionLogTabLifetime(t *testing.T) {
	opts, _, drop := deviceFixture(t, "telnet")
	b := &WeTermBridge{workspaceDir: t.TempDir()}
	b.network.notify = func(string) {}
	t.Cleanup(b.network.shutdown)
	if _, err := b.LoadWorkspace(); err != nil {
		t.Fatal(err)
	}
	id, err := b.ConnectManual(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	l := b.tabLog(id)
	if l == nil || l.err != nil || !b.Tabs()[0].Logging {
		t.Fatal("missing default log")
	}
	if err = b.SaveSessionLog(id, "first\r\n", ""); err != nil {
		t.Fatal(err)
	}
	select {
	case drop <- struct{}{}:
	case <-time.After(3 * time.Second):
		t.Fatal("missing connection")
	}
	until := time.Now().Add(3 * time.Second)
	for {
		if _, closed := b.network.lookup(id).Position(); closed {
			break
		}
		if time.Now().After(until) {
			t.Fatal("not disconnected")
		}
		time.Sleep(time.Millisecond)
	}
	if err = b.ReconnectManual(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if b.tabLog(id) != l {
		t.Fatal("reconnect replaced log")
	}
	other, err := b.DuplicateTab(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if b.tabLog(other) == nil || b.tabLog(other).path == l.path {
		t.Fatal("duplicate shared log")
	}
	if err = b.SaveWorkspace(`{"version":2,"saved":[],"recent":[],"prefs":{"autoLog":false}}`); err != nil {
		t.Fatal(err)
	}
	disabled, err := b.DuplicateTab(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if b.tabLog(disabled) != nil || b.OpenSessionLog(disabled) == nil {
		t.Fatal("new tab ignored logging preference")
	}
	if err = b.SaveSessionLog(id, "", "second"); err != nil {
		t.Fatal(err)
	}
	if err = b.CloseSession(id); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(l.path)
	if err != nil || string(data) != "first\r\nsecond" {
		t.Fatal(string(data), err)
	}
	restarted := &WeTermBridge{workspaceDir: b.workspaceDir}
	if _, err = restarted.LoadWorkspace(); err != nil || restarted.network.logDir != "" {
		t.Fatal("logging preference lost", err)
	}
}
