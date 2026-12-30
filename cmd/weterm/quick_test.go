package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// Let the test executable host the same isolated worker as the desktop.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == quickWorkerFlag {
		runQuickWorker()
		return
	}
	os.Exit(m.Run())
}

func quickFixture(t *testing.T, protocol string) (*WeTermBridge, string, <-chan string, chan<- struct{}) {
	t.Helper()
	opts, received, drop := deviceFixture(t, protocol)
	b := &WeTermBridge{}
	ready := make(chan struct{}, 1)
	b.network.notify = func(string) {
		select {
		case ready <- struct{}{}:
		default:
		}
	}
	t.Cleanup(b.network.shutdown)
	id, err := b.ConnectManual(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-ready:
	case <-time.After(2 * time.Second):
		t.Fatal("missing greeting")
	}
	return b, id, received, drop
}
func quickText(body string) QuickCommand {
	return QuickCommand{ID: "test", Name: "quick", Kind: "text", Body: body, Color: "default", Enter: true}
}
func quickJS(src string) QuickCommand { q := quickText(src); q.Kind = "js"; return q }
func readQuick(t *testing.T, rx <-chan string, want string) {
	t.Helper()
	var result string
	for len(result) < len(want) {
		select {
		case got := <-rx:
			result += got
		case <-time.After(3 * time.Second):
			t.Fatalf("expected %q, got %q", want, result)
		}
	}
	if result != want {
		t.Fatalf("expected %q, got %q", want, result)
	}
}

func TestQuickPlain(t *testing.T) {
	b, id, rx, _ := quickFixture(t, "telnet")
	for _, key := range []string{"ftp_ip", "unknown", "username"} {
		if err := b.RunQuick(t.Context(), id, "run", quickText("first\n{{"+key+"}}")); err == nil {
			t.Fatal("missing variable accepted")
		}
	}
	q := quickText("{{local_ip}}\n{{host}}\r\n")
	if err := b.RunQuick(t.Context(), id, "run", q); err != nil {
		t.Fatal(err)
	}
	readQuick(t, rx, "127.0.0.1\r\n127.0.0.1\r\n")
	q.Enter = false
	q.Delay = 10
	if err := b.RunQuick(t.Context(), id, "run", q); err != nil {
		t.Fatal(err)
	}
	readQuick(t, rx, "127.0.0.1\r\n127.0.0.1")
	calls := 0
	s := quickSession{ctx: t.Context(), t: b.network.lookup(id), ask: func(kind, text string) (string, error) { calls++; return "{{host}}", nil }}
	if err := s.plain(quickText("{{input:name}} {{input:name}}"), map[string]string{}); err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
	readQuick(t, rx, "{{host}} {{host}}\r\n")
	if err := b.Control(id, "offer", ""); err != nil {
		t.Fatal(err)
	}
	if err := b.RunQuick(t.Context(), id, "run", q); err == nil {
		t.Fatal("offered terminal accepted a command")
	}
}

func TestQuickJavaScript(t *testing.T) {
	b, id, rx, _ := quickFixture(t, "ssh")
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	err := b.RunQuick(ctx, id, "run", quickJS(`
 if (typeof process !== 'undefined' || typeof require !== 'undefined' || typeof window !== 'undefined') throw Error("unexpected globals");
 const out=term.exec("first",2000);
 if (out.includes("before-share")) throw Error("stale data");
 const name=out.match(/([a-z]+)>/)[1];
 term.sendLine(name+":"+term.username);
 term.wait("ready",1000);
 term.wait(">",1000);
 `))
	if err != nil {
		t.Fatal(err)
	}
	readQuick(t, rx, "first\r\nready:fixture\r\n")
	if err = b.RunQuick(ctx, id, "run", quickJS(`term.exec("timeout",60,"before-share"); term.sendLine("incorrect")`)); err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatal(err)
	}
	if err = b.RunQuick(ctx, id, "run", quickJS(`term.sendLine("invalid\nmore")`)); err == nil || !strings.Contains(err.Error(), "单行") {
		t.Fatal(err)
	}
	if err = b.RunQuick(ctx, id, "run", quickJS(`const a=;`)); err == nil || !strings.Contains(err.Error(), "SyntaxError") {
		t.Fatal(err)
	}
	if err = b.RunQuick(ctx, id, "run", quickText("after")); err != nil {
		t.Fatal(err)
	}
	readQuick(t, rx, "timeout\r\nafter\r\n")
}

func TestQuickExample(t *testing.T) {
	// Execute the documented example against a fixed response, not a user's device.
	doc, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(string(doc), "```js\n")
	if !ok {
		_, after, ok = strings.Cut(string(doc), "```js\r\n")
	}
	example, _, end := strings.Cut(after, "```")
	if !ok || !end {
		t.Fatal("missing example")
	}
	const line = "Startup saved-configuration file: flash:/vrpcfg.zip\n"
	for _, output := range []string{line, line + line, "missing"} {
		var calls []quickCall
		err := evaluateQuick(quickSource{Body: example}, func(c quickCall) string { calls = append(calls, c); return output })
		if err != nil || len(calls) != 2 || calls[0].Op != "exec" {
			t.Fatal(calls, err)
		}
		if output == line {
			if calls[1].Op != "exec" || calls[1].Text != "dir flash:/vrpcfg.zip" {
				t.Fatal(calls)
			}
		} else if calls[1].Op != "message" {
			t.Fatal(calls)
		}
	}
}

func TestQuickStop(t *testing.T) {
	for _, mode := range []string{"loop", "sleep", "wait", "disconnect", "close"} {
		t.Run(mode, func(t *testing.T) {
			b, id, rx, drop := quickFixture(t, "telnet")
			body := `term.wait("missing")`
			if mode == "loop" {
				body = `for (;;) {}`
			} else if mode == "sleep" {
				body = `term.sleep(10000)`
			}
			done := make(chan error, 1)
			go func() {
				done <- b.RunQuick(t.Context(), id, "run", quickJS(`term.sendLine("start");`+body+`; term.sendLine("wrong")`))
			}()
			readQuick(t, rx, "start\r\n")
			b.StopQuick(id, "stale")
			if _, err := b.Exchange(id, "manual", 0); err == nil {
				t.Fatal("manual write not blocked")
			}
			if _, err := b.Exchange(id, "", 0); err != nil {
				t.Fatal("read blocked", err)
			}
			if err := b.Control(id, "offer", ""); err == nil {
				t.Fatal("offer allowed")
			}
			if err := b.RunQuick(t.Context(), id, "another", quickText("second")); err == nil {
				t.Fatal("concurrent run allowed")
			}
			switch mode {
			case "disconnect":
				close(drop)
			case "close":
				if err := b.CloseSession(id); err != nil {
					t.Fatal(err)
				}
			default:
				b.StopQuick(id, "run")
			}
			select {
			case err := <-done:
				if mode == "disconnect" || mode == "close" {
					if err == nil {
						t.Fatal("missing disconnect error")
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				t.Fatal("slow cancellation")
			}
			if _, err := b.Exchange(id, "after\r", 0); err != nil {
				t.Fatal(err)
			}
			readQuick(t, rx, "after\r\n")
		})
	}
}

func TestQuickWorkspace(t *testing.T) {
	b := &WeTermBridge{workspaceDir: t.TempDir()}
	const raw = `{"version":2,"saved":[],"recent":[],"prefs":{"hideCommands":true},"commands":[{"id":"abc","name":"name","color":"green","kind":"js","body":"term.sleep(5)","confirm":true}]}`
	if err := b.SaveWorkspace(raw); err != nil {
		t.Fatal(err)
	}
	if err := b.SaveWorkspace(strings.Replace(raw, `"js"`, `"bad"`, 1)); err == nil {
		t.Fatal("invalid script kind")
	}
	data, err := b.LoadWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parseWorkspace([]byte(data))
	if err != nil || !doc.Prefs.HideCommands || len(doc.Commands) != 1 || doc.Commands[0].Body != "term.sleep(5)" || !doc.Commands[0].Confirm {
		t.Fatal(data, err)
	}
}

func TestQuickOutput(t *testing.T) {
	if got := cleanOutput("\x1b]0;title\x07\x1b[32m文件t\b\x1b[0m\r\n<device> "); got != "文件\n<device> " || !cliPrompt.MatchString(got) {
		t.Fatal(got)
	}
	s := quickSession{ctx: t.Context(), ask: func(string, string) (string, error) { return "", errors.New("cancel") }}
	if s.plain(quickText("a\n{{input:name}}"), map[string]string{}) == nil {
		t.Fatal("expected cancellation")
	}
}
