package main

import (
	"bufio"
	"context"
	"io"
	"net"
	"testing"
	"time"

	"weterm.local/weterm/internal/live"
)

func TestDuplicateTemporarySSH(t *testing.T) {
	opts, received, stop := deviceFixture(t, "ssh")
	defer close(stop)
	opts.Enter, opts.Backspace = "LF", "BS"
	b := &WeTermBridge{}
	b.network.notify = func(string) {}
	defer b.network.shutdown()
	first, err := b.ConnectManual(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Control(first, "offer", ""); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := b.DuplicateTab(cancelled, first); err == nil || len(b.Tabs()) != 1 {
		t.Fatal("cancelled duplicate changed tabs")
	}
	second, err := b.DuplicateTab(t.Context(), first)
	if err != nil {
		t.Fatal(err)
	}
	if tabs := b.Tabs(); len(tabs) != 2 || second == first || tabs[1].ID != second ||
		!tabs[0].Offered || tabs[1].Offered || tabs[1].Managed || tabs[1].Peer != "" {
		t.Fatalf("unexpected duplicate ownership: %+v", tabs)
	}
	if err := b.CloseSession(first); err != nil {
		t.Fatal(err)
	}
	if _, err := b.DuplicateTab(t.Context(), first); err == nil {
		t.Fatal("closed tab still available")
	}
	if _, err := b.Exchange(second, "abc\x7f\r", 0); err != nil {
		t.Fatal(err)
	}
	select {
	case data := <-received:
		if data != "abc\x08\n" {
			t.Fatalf("duplicate lost terminal settings: %q", data)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("second connection did not survive source close")
	}
}

func TestDuplicateTemporaryTelnet(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	b := &WeTermBridge{}
	b.network.notify = func(string) {}
	defer b.network.shutdown()
	o := live.Options{Host: "127.0.0.1", Protocol: "telnet", Port: l.Addr().(*net.TCPAddr).Port,
		Encoding: "UTF-8", Enter: "CRLF", Username: "operator", Password: "test-only",
		UserPrompts: []string{"Account:"}, PasswordPrompts: []string{"PIN:"}}
	id, err := b.ConnectManual(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	first, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if _, err = b.DuplicateTab(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	second, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	_ = second.SetDeadline(time.Now().Add(3 * time.Second))
	reader := bufio.NewReader(second)
	for _, step := range []struct{ prompt, want string }{
		{"Account: ", "operator\r\n"}, {"\r\nPIN: ", "test-only\r\n"},
	} {
		if _, err = io.WriteString(second, step.prompt); err != nil {
			t.Fatal(err)
		}
		if got, err := reader.ReadString('\n'); err != nil || got != step.want {
			t.Fatal("duplicate did not use original login settings", err)
		}
	}
}

func TestRememberedTelnetLogin(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	b := &WeTermBridge{}
	b.network.notify = func(string) {}
	defer b.network.shutdown()
	const id = "telnet-fixture"
	if err := b.SaveCredential(id, "fixture-only"); err != nil {
		t.Fatal(err)
	}
	password, err := b.LoadCredential(id)
	if err != nil || password != "fixture-only" {
		t.Fatal("credential round trip failed", err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	opts := live.Options{Protocol: "telnet", Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port,
		Encoding: "UTF-8", Enter: "CRLF", Username: "operator", Password: password}
	if _, err := b.ConnectManual(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	reader := bufio.NewReader(c)
	for _, step := range []struct{ prompt, want string }{
		{"Login: ", "operator\r\n"}, {"\r\nPassword: ", "fixture-only\r\n"},
	} {
		if _, err := io.WriteString(c, step.prompt); err != nil {
			t.Fatal(err)
		}
		if line, err := reader.ReadString('\n'); err != nil || line != step.want {
			t.Fatal("unexpected response to", step.prompt, err)
		}
	}
	if err := b.DeleteCredential(id); err != nil {
		t.Fatal(err)
	}
	if value, err := b.LoadCredential(id); err != nil || value != "" {
		t.Fatal("forgotten password still available", err)
	}
}
