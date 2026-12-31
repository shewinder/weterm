package main

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"weterm.local/weterm/internal/live"
)

func TestExpectPlanLimits(t *testing.T) {
	text := strings.Repeat("a", 2048)
	for _, actions := range [][]action{
		{{Line: &text}, {Expect: []string{"ok"}}, {Text: &text}},
		{{Expect: []string{text, text}}, {Expect: []string{"x"}}},
		{{Expect: []string{""}}},
		{{Key: &text, Expect: []string{"ok"}}},
	} {
		if _, err := (interactArgs{Actions: actions}).plan(); err == nil {
			t.Fatal("invalid batch accepted")
		}
	}
}

func TestExpectGatesInput(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	b := &WeTermBridge{}
	b.network.notify = func(string) {}
	defer b.network.shutdown()
	agent := b.network.attach(func() {})
	opts := live.Options{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Protocol: "telnet", Encoding: "UTF-8", Enter: "CRLF"}
	id, err := b.ConnectManual(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	peer, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	if err = b.Control(id, "offer", agent.name); err != nil {
		t.Fatal(err)
	}
	send := func(s string) {
		t.Helper()
		if _, err := io.WriteString(peer, s); err != nil {
			t.Fatal(err)
		}
	}
	read := func(want string) {
		t.Helper()
		peer.SetReadDeadline(time.Now().Add(time.Second))
		buf := make([]byte, len(want))
		if _, err := io.ReadFull(peer, buf); err != nil || string(buf) != want {
			t.Fatalf("read %q, want %q: %v", buf, want, err)
		}
	}
	noInput := func() {
		t.Helper()
		peer.SetReadDeadline(time.Now().Add(65 * time.Millisecond))
		n, err := peer.Read(make([]byte, 16))
		if e, ok := err.(net.Error); n != 0 || !ok || !e.Timeout() {
			t.Fatalf("unexpected input: %d bytes, %v", n, err)
		}
	}
	send("ready>")
	zero := 0
	_, initial, err := agent.interact(ctx, nil, interactArgs{ID: id, Since: &zero, Actions: []action{{Expect: []string{"ready>"}}}})
	if err != nil || initial.Stop != "expect" {
		t.Fatal(initial, err)
	}
	first, second, blocked := "one", "two", "blocked"
	args := interactArgs{ID: id, Since: &zero, Actions: []action{{Line: &first}, {Expect: []string{"ready>", "  确认完成"}}, {Expect: []string{"\nnext"}}, {Line: &second}, {Expect: []string{"ready>"}}, {Line: &blocked}}}
	done := make(chan error, 1)
	go func() { _, _, err := agent.interact(ctx, nil, args); done <- err }()
	read("one\r\n")
	noInput() // The prompt before the write must not satisfy the first wait.
	if _, _, err := agent.interact(ctx, nil, interactArgs{ID: id, WaitMS: &zero}); err == nil || !strings.Contains(err.Error(), "pending") {
		t.Fatal("concurrent interaction accepted", err)
	}
	send("  确\x1b[3")
	noInput()
	send("2m认完成\x1b[0m\r\nnext")
	read("two\r\n")
	if err := b.Control(id, "recall", agent.name); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, noGrant) {
		t.Fatalf("recall: %v", err)
	}
	send("ready>")
	noInput()
}
