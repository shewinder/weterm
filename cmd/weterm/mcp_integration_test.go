//go:build windows && mcpintegration

package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"weterm.local/weterm/internal/localpipe"
)

// Run the packaged desktop and two separate stdio bridges on a private test
// pipe. Never connect to an interactive WeTerm instance during this test.
func TestDesktopMCP(t *testing.T) {
	bridge := filepath.Join(t.TempDir(), "weterm-mcp.exe")
	build := exec.CommandContext(t.Context(), filepath.Join(runtime.GOROOT(), "bin", "go.exe"), "build", "-o", bridge, "../weterm-mcp")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build test bridge: %v\n%s", err, output)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	app := exec.CommandContext(ctx, filepath.Join(dir, "..", "..", "dist", "WeTerm.exe"), "--mcp-smoke")
	app.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = app.Wait() }()
	pid := app.Process.Pid
	for {
		conn, err := localpipe.Dial(ctx, pid)
		if err == nil {
			conn.Close()
			break
		}
		if ctx.Err() != nil {
			t.Fatal("desktop pipe not available", err)
		}
		time.Sleep(80 * time.Millisecond)
	}
	connect := func() *mcp.ClientSession {
		t.Helper()
		cmd := exec.CommandContext(ctx, bridge, "--test-pid", strconv.Itoa(pid))
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		cmd.Stderr = os.Stderr
		client := mcp.NewClient(&mcp.Implementation{Name: "weterm-integration", Version: "1"}, nil)
		conn, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return conn
	}
	a := connect()
	defer a.Close()
	b := connect()
	defer b.Close()
	tools, err := a.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 6 {
		t.Fatal("tools/list", tools, err)
	}
	type args = map[string]any
	call := func(c *mcp.ClientSession, name string, input args, denied bool) result {
		t.Helper()
		r, err := c.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: input})
		if err != nil {
			t.Fatal(name, err)
		}
		if r.IsError != denied {
			t.Fatalf("%s: unexpected result %+v", name, r.Content)
		}
		var out result
		if !denied {
			data, err := json.Marshal(r.StructuredContent)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(data, &out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	labels := map[string]bool{}
	for _, client := range []*mcp.ClientSession{a, b} {
		r, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "list_sessions", Arguments: args{}})
		if err != nil || r.IsError {
			t.Fatal("list_sessions", err)
		}
		data, err := json.Marshal(r.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var l sessionList
		if err = json.Unmarshal(data, &l); err != nil || l.Client == "" || labels[l.Client] || len(l.Sessions) != 0 {
			t.Fatal("unexpected client visibility", l, err)
		}
		labels[l.Client] = true
		call(client, "claim_session", args{"session_id": "lab-01"}, true)
	}
	first := call(a, "open", args{"wait_ms": 5000}, false)
	if first.ID == "" || first.Pending || !strings.Contains(first.Screen, first.ID+"> ") {
		t.Fatalf("initial screen: %+v", first)
	}
	second := call(b, "open", args{"wait_ms": 5000}, false)
	if second.ID == first.ID || second.Pending || !strings.Contains(second.Screen, second.ID+"> ") {
		t.Fatalf("second tab: %+v", second)
	}
	t.Log("Two independent WebView tabs:", first.ID, second.ID)
	for _, id := range []string{"lab-01", second.ID} {
		call(a, "interact", args{"session_id": id, "actions": []args{}}, true)
		call(a, "close", args{"session_id": id}, true)
	}
	send := func(id, cmd string, since int) args {
		return args{"session_id": id, "since": since, "actions": []args{{"line": cmd}}}
	}
	out := call(a, "interact", send(first.ID, "echo 你好", first.Revision), false)
	if out.Pending || !strings.Contains(out.Screen, "\n你好\n") || strings.Count(out.Output, "你好") != 2 || out.Revision <= first.Revision {
		t.Fatalf("echo: %+v", out)
	}
	out = call(a, "interact", send(first.ID, "progress", out.Revision), false)
	// Include asynchronous output emitted between calls, without replaying input.
	time.Sleep(300 * time.Millisecond)
	out = call(a, "interact", args{"session_id": first.ID, "since": out.Revision, "actions": []args{}, "wait_ms": 2600, "quiet_ms": 0}, false)
	if out.Pending || !strings.Contains(out.Screen, "Progress 100%\nDone") || !strings.Contains(out.Output, "Done") || out.Stop != "timeout" {
		t.Fatalf("async continuation: %+v", out)
	}
	untouched := call(b, "interact", args{"session_id": second.ID, "since": second.Revision, "actions": []args{}, "wait_ms": 0}, false)
	if untouched.Output != "" || untouched.Screen != second.Screen || untouched.Revision != second.Revision {
		t.Fatal("session cross-talk")
	}
	if r := call(a, "close", args{"session_id": first.ID}, false); r.State != "closed" {
		t.Fatal(r)
	}
	call(a, "interact", send(first.ID, "status", 0), true)
	released := call(b, "release_session", args{"session_id": second.ID}, false)
	if released.State != "released" {
		t.Fatal(released)
	}
	call(b, "claim_session", args{"session_id": second.ID}, true)
	call(b, "interact", send(second.ID, "status", 0), true)
	t.Log("PASS: stdio, pipe isolation, screen, delta, asynchronous output, close")
}
