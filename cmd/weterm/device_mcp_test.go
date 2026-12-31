package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/crypto/ssh"
	"weterm.local/weterm/internal/live"
	"weterm.local/weterm/internal/sessionview"
)

// Both protocols use ephemeral loopback listeners. No actual device, user
// host database, SSH identity or credential file participates in the test.
func deviceFixture(t *testing.T, protocol string) (live.Options, <-chan string, chan<- struct{}) {
	return deviceFixtureWithKey(t, protocol, nil)
}

func deviceFixtureWithKey(t *testing.T, protocol string, clientKey ssh.PublicKey) (live.Options, <-chan string, chan<- struct{}) {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	opts := live.Options{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Protocol: protocol, Enter: "CRLF", Encoding: "UTF-8"}
	var cfg *ssh.ServerConfig
	if protocol == "ssh" {
		t.Setenv("USERPROFILE", t.TempDir())
		t.Setenv("HOME", t.TempDir())
		t.Setenv("APPDATA", t.TempDir())
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		_, k, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			t.Fatal(e)
		}
		signer, e := ssh.NewSignerFromKey(k)
		if e != nil {
			t.Fatal(e)
		}
		opts.Username = "fixture"
		opts.Password = "fixture-only"
		opts.Fingerprint = ssh.FingerprintSHA256(signer.PublicKey())
		cfg = &ssh.ServerConfig{PasswordCallback: func(m ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			if m.User() != "fixture" || string(p) != "fixture-only" {
				return nil, errors.New("bad test auth")
			}
			return nil, nil
		}}
		if clientKey != nil {
			cfg.PasswordCallback = nil
			cfg.PublicKeyCallback = func(m ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
				if m.User() != "fixture" || ssh.FingerprintSHA256(key) != ssh.FingerprintSHA256(clientKey) {
					return nil, errors.New("wrong test key")
				}
				return nil, nil
			}
		}
		cfg.AddHostKey(signer)
	}
	received := make(chan string, 8)
	drop := make(chan struct{})
	serve := func(c net.Conn) {
		defer c.Close()
		c.SetDeadline(time.Now().Add(10 * time.Second))
		finished := make(chan struct{})
		defer close(finished)
		go func() {
			select {
			case <-drop:
				c.Close()
			case <-finished:
			}
		}()
		var rw io.ReadWriter = c
		if cfg != nil {
			sc, chans, reqs, e := ssh.NewServerConn(c, cfg)
			if e != nil {
				return
			}
			defer sc.Close()
			go ssh.DiscardRequests(reqs)
			ch, ok := <-chans
			if !ok {
				return
			}
			stream, requests, e := ch.Accept()
			if e != nil {
				return
			}
			defer stream.Close()
			for r := range requests {
				r.Reply(true, nil)
				if r.Type == "shell" {
					break
				}
			}
			go ssh.DiscardRequests(requests)
			rw = stream
		}
		io.WriteString(rw, "before-share\r\nready> ")
		buf := make([]byte, 256)
		for {
			n, e := rw.Read(buf)
			if e != nil {
				return
			}
			received <- string(buf[:n])
			io.WriteString(rw, "确认完成\r\nready> ")
		}
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go serve(c)
		}
	}()
	return opts, received, drop
}

func TestAgentSSHProfile(t *testing.T) {
	for _, mode := range []string{"password", "default-key", "saved-key"} {
		t.Run(mode, func(t *testing.T) {
			var public ssh.PublicKey
			var keyPEM []byte
			if mode != "password" {
				pub, priv, err := ed25519.GenerateKey(rand.Reader)
				if err != nil {
					t.Fatal(err)
				}
				public, err = ssh.NewPublicKey(pub)
				if err != nil {
					t.Fatal(err)
				}
				block, err := ssh.MarshalPrivateKey(priv, "fixture")
				if err != nil {
					t.Fatal(err)
				}
				keyPEM = pem.EncodeToMemory(block)
			}
			opts, received, stop := deviceFixtureWithKey(t, "ssh", public)
			defer close(stop)
			p := AgentSSHProfile{ID: "test-profile", Host: opts.Host, Port: opts.Port, Username: opts.Username, Fingerprint: opts.Fingerprint}
			p.Backspace = "BS"
			p.Encoding, p.Enter, p.TerminalType = "GBK", "LF", "xterm"
			if mode == "password" {
				if err := saveCredential(p.ID, opts.Password); err != nil {
					t.Fatal(err)
				}
			} else {
				dir := filepath.Join(os.Getenv("USERPROFILE"), ".ssh")
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(dir, "id_ed25519")
				if mode == "saved-key" {
					path = filepath.Join(dir, "fixture-key")
					p.KeyPath = path
				}
				if err := os.WriteFile(path, keyPEM, 0600); err != nil {
					t.Fatal(err)
				}
			}
			b := &WeTermBridge{}
			b.network.notify = func(string) {}
			defer b.network.shutdown()
			a := b.network.attach(func() {})
			resolve := func(host string, port int, user string) error {
				return a.resolveSSH(&live.Options{Host: host, Port: port, Username: user})
			}
			if resolve(p.Host, p.Port, p.Username) == nil {
				t.Fatal("matched an empty profile index")
			}
			second := p
			second.Username = "another"
			b.setAgentSSHProfiles([]AgentSSHProfile{p, second})
			if resolve(p.Host, p.Port, "") == nil || resolve(p.Host, p.Port, p.Username) != nil {
				t.Fatal("ambiguous profile resolution")
			}
			b.setAgentSSHProfiles([]AgentSSHProfile{p})
			override := live.Options{Host: p.Host, Port: p.Port, Backspace: "DEL"}
			if err := a.resolveSSH(&override); err != nil || override.Backspace != "DEL" {
				t.Fatalf("explicit backspace override was lost: %q (%v)", override.Backspace, err)
			}
			if resolve("other.example", p.Port, "") == nil || resolve(p.Host, p.Port+1, "") == nil || resolve(p.Host, p.Port, "other") == nil {
				t.Fatal("matched wrong target or account")
			}
			wait := 200
			_, out, err := a.open(t.Context(), nil, deviceOpen{Host: p.Host, Protocol: "ssh", Port: p.Port, WaitMS: &wait})
			if err != nil || out.ID == "" || !strings.Contains(out.Output, "ready>") {
				t.Fatal("profile login", err, out)
			}
			if tab := b.Tabs()[0]; tab.Encoding != p.Encoding || tab.Enter != p.Enter || tab.TerminalType != p.TerminalType || tab.Backspace != p.Backspace {
				t.Fatalf("Agent tab lost saved settings: %+v", tab)
			}
			key, zero := "Backspace", 0
			line := "中文"
			if _, _, err := a.interact(t.Context(), nil, interactArgs{ID: out.ID, Actions: []action{{Key: &key}, {Line: &line}}, WaitMS: &zero}); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-received:
				if got != "\x08\xd6\xd0\xce\xc4\n" {
					t.Fatalf("saved SSH settings sent %q, want BS, GBK and LF", got)
				}
			case <-time.After(time.Second):
				t.Fatal("missing SSH backspace")
			}
			b.setAgentSSHProfiles(nil)
			if resolve(p.Host, p.Port, p.Username) == nil {
				t.Fatal("deleted profile matched")
			}
			if _, _, err := a.close(t.Context(), nil, closeArgs{ID: out.ID}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestFirstInteractionClaimsExclusively(t *testing.T) {
	opts, received, drop := deviceFixture(t, "telnet")
	defer close(drop)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	b := &WeTermBridge{}
	n := &b.network
	n.notify = func(string) {}
	defer n.shutdown()
	id, err := b.ConnectManual(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err = b.Control(id, "offer", ""); err != nil {
		t.Fatal(err)
	}
	changes := make(chan struct{}, 8)
	notify := func() { changes <- struct{}{} }
	a, other := n.attach(notify), n.attach(notify)
	zero := 0
	read := interactArgs{ID: id, WaitMS: &zero, Actions: []action{}}
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, _, e := a.interact(stopped, nil, read); e == nil || !b.Tabs()[0].Offered {
		t.Fatal("cancelled read claimed an offer")
	}
	start := make(chan struct{})
	results := make(chan *deviceAgent, 2)
	for _, p := range []*deviceAgent{a, other} {
		go func() {
			<-start
			_, _, e := p.interact(ctx, nil, read)
			if e != nil {
				results <- nil
				return
			}
			results <- p
		}()
	}
	close(start)
	first, second := <-results, <-results
	if (first == nil) == (second == nil) {
		t.Fatal("expected one successful automatic claim")
	}
	if first == other || second == other {
		a, other = other, a
	}
	if tab := b.Tabs()[0]; tab.Peer != a.name || !tab.Managed || len(changes) != 1 {
		t.Fatal("owner notification", tab, len(changes))
	}
	line := "status"
	send := interactArgs{ID: id, Actions: []action{{Line: &line}}, WaitMS: &zero}
	if _, _, e := other.interact(ctx, nil, send); e == nil {
		t.Fatal("second client wrote to owned tab")
	}
	if _, _, e := a.release(ctx, nil, closeArgs{ID: id}); e != nil {
		t.Fatal(e)
	}
	if _, _, e := other.interact(ctx, nil, send); e != nil {
		t.Fatal(e)
	}
	select {
	case got := <-received:
		if got != "status\r\n" {
			t.Fatalf("unexpected first input: %q", got)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err = b.Control(id, "pause", other.name); err != nil {
		t.Fatal(err)
	}
	other.detach()
	if _, _, e := a.interact(ctx, nil, read); e == nil {
		t.Fatal("claimed paused offer")
	}
	if err = b.Control(id, "resume", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, e := other.interact(ctx, nil, read); e == nil {
		t.Fatal("detached agent reclaimed tab")
	}
	if _, _, e := a.interact(ctx, nil, read); e != nil {
		t.Fatal(e)
	}
	if err = b.Control(id, "recall", a.name); err != nil {
		t.Fatal(err)
	}
	if _, _, e := a.interact(ctx, nil, read); e == nil {
		t.Fatal("claimed recalled tab")
	}
}

func TestOpenOfferHandoff(t *testing.T) {
	opts, received, drop := deviceFixture(t, "telnet")
	defer close(drop)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	b := &WeTermBridge{}
	n := &b.network
	n.notify = func(string) {}
	defer n.shutdown()
	id, err := b.ConnectManual(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	control := func(op, peer string) {
		t.Helper()
		if err := b.Control(id, op, peer); err != nil {
			t.Fatal(err)
		}
	}
	control("offer", "")
	waiting := func() {
		t.Helper()
		if tab := b.Tabs()[0]; !tab.Offered || tab.Peer != "" || tab.Managed {
			t.Fatal(tab)
		}
	}
	waiting()
	a, other := n.attach(func() {}), n.attach(func() {})
	target := closeArgs{ID: id}
	zero := 0
	read := func(p *deviceAgent) error {
		_, _, err := p.interact(ctx, nil, interactArgs{ID: id, WaitMS: &zero})
		return err
	}
	count := func(p *deviceAgent) int {
		_, l, _ := p.list(ctx, nil, struct{}{})
		return len(l.Sessions)
	}
	if count(a) != 1 || count(other) != 1 {
		t.Fatal("open offer not visible")
	}
	if err := read(a); err != nil {
		t.Fatal(err)
	}
	if count(other) != 0 || count(a) != 1 {
		t.Fatal("grant not exclusive")
	}
	if _, _, err := a.release(ctx, nil, target); err != nil {
		t.Fatal(err)
	}
	waiting()
	if err := read(other); err != nil {
		t.Fatal(err)
	}
	other.detach()
	waiting()
	if read(other) == nil || read(a) != nil {
		t.Fatal("detached client reclaimed or live client blocked")
	}
	line := "status"
	send := interactArgs{ID: id, Actions: []action{{Line: &line}}, WaitMS: &zero}
	if _, _, err := a.interact(ctx, nil, send); err != nil {
		t.Fatal(err)
	}
	select {
	case text := <-received:
		if text != "status\r\n" {
			t.Fatal(text)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	control("pause", a.name)
	a.detach()
	next := n.attach(func() {})
	if count(next) != 0 || read(next) == nil {
		t.Fatal("pause lost on disconnect")
	}
	control("resume", "")
	if read(next) != nil {
		t.Fatal("resume failed")
	}
	control("recall", next.name)
	if count(next) != 0 || read(next) == nil {
		t.Fatal("recalled tab still available")
	}
	control("offer", "")
	waiting()
	longWait := 30000
	done := make(chan error, 1)
	go func() {
		_, _, e := next.interact(ctx, nil, interactArgs{ID: id, WaitMS: &longWait, QuietMS: &zero})
		done <- e
	}()
	for !b.Tabs()[0].Managed {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	next.detach()
	if !errors.Is(<-done, noGrant) {
		t.Fatal("disconnect did not cancel observation")
	}
	waiting()
	control("recall", "")
	if _, err := b.Exchange(id, "manual", 0); err != nil {
		t.Fatal(err)
	}
}

func TestLiveHTTP(t *testing.T) {
	for _, protocol := range []string{"telnet", "ssh"} {
		t.Run(protocol, func(t *testing.T) {
			opts, received, drop := deviceFixture(t, protocol)
			ctx, cancel := context.WithTimeout(t.Context(), 9*time.Second)
			defer cancel()
			b := &WeTermBridge{mcpTabsChanged: func() {}}
			b.network.notify = func(string) {}
			defer b.network.shutdown()
			handler, cleanup := newDeviceHTTP(&b.network, b.mcpTabsChanged)
			defer cleanup()
			srv := httptest.NewServer(agentHandler(handler, false, ""))
			defer srv.Close()
			client := func() *mcp.ClientSession {
				c, err := mcp.NewClient(&mcp.Implementation{Name: "fixture", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp", DisableStandaloneSSE: true}, nil)
				if err != nil {
					t.Fatal(err)
				}
				return c
			}
			a := client()
			defer a.Close()
			other := client()
			defer other.Close()
			type args = map[string]any
			call := func(c *mcp.ClientSession, name string, in args, denied bool, out any) {
				t.Helper()
				r, err := c.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: in})
				if err != nil || r.IsError != denied {
					t.Fatalf("%s: %v %+v", name, err, r)
				}
				if out != nil {
					data, e := json.Marshal(r.StructuredContent)
					if e != nil {
						t.Fatal(e)
					}
					if e = json.Unmarshal(data, out); e != nil {
						t.Fatal(e)
					}
				}
			}
			wait := func(f func() bool) {
				t.Helper()
				end := time.Now().Add(2 * time.Second)
				for !f() {
					if time.Now().After(end) {
						t.Fatal("wait timed out")
					}
					time.Sleep(5 * time.Millisecond)
				}
			}
			var owner deviceList
			call(a, "list_sessions", args{}, false, &owner)
			call(a, "open", args{"host": opts.Host}, true, nil)
			call(a, "open", args{"host": opts.Host, "protocol": "ssh", "port": opts.Port, "username": "fixture"}, true, nil)
			call(a, "open", args{"host": opts.Host, "protocol": "ssh", "port": -1}, true, nil)
			call(a, "open", args{"host": opts.Host, "protocol": "telnet", "port": opts.Port, "wait_ms": -1}, true, nil)
			if len(b.Tabs()) != 0 {
				t.Fatal("invalid open created a tab")
			}

			// A second independent loopback server is dialed entirely through MCP.
			auto, inputs, stop := deviceFixture(t, protocol)
			defer close(stop)
			open := args{"host": auto.Host, "protocol": protocol, "port": auto.Port, "wait_ms": 200}
			if protocol == "ssh" {
				open["username"], open["password"] = auto.Username, auto.Password
			}
			var opened result
			call(a, "open", open, false, &opened)
			if opened.ID == "" || opened.State != "open" || !strings.Contains(opened.Output, "ready>") {
				t.Fatal("open did not return initial output", opened)
			}
			if tabs := b.Tabs(); len(tabs) != 1 || tabs[0].ID != opened.ID || !tabs[0].Managed || tabs[0].Peer != owner.Client || tabs[0].Host != auto.Host || tabs[0].Port != auto.Port || tabs[0].Protocol != protocol {
				t.Fatal("missing desktop tab", tabs)
			}
			var owned deviceList
			call(a, "list_sessions", args{}, false, &owned)
			if len(owned.Sessions) != 1 || !owned.Sessions[0].CanClose {
				t.Fatal(owned)
			}
			var isolated deviceList
			call(other, "list_sessions", args{}, false, &isolated)
			if len(isolated.Sessions) != 0 {
				t.Fatal("agent tab visible to another client")
			}
			autoTarget := args{"session_id": opened.ID}
			autoSend := args{"session_id": opened.ID, "actions": []args{{"line": "status"}}, "wait_ms": 0}
			call(other, "close", autoTarget, true, nil)
			call(other, "interact", autoSend, true, nil)
			var sequence result
			call(a, "interact", args{"session_id": opened.ID, "wait_ms": 1500, "actions": []args{
				{"line": "first"}, {"expect": []string{"ready>", "确认"}}, {"expect": []string{"完成\nready>"}},
				{"line": "second"}, {"expect": []string{"missing", "ready>"}},
			}}, false, &sequence)
			if sequence.Stop != "expect" || sequence.Matched != "ready>" || sequence.Completed == nil || *sequence.Completed != 5 || strings.Count(sequence.Output, "确认完成") < 2 {
				t.Fatalf("sequence: %+v", sequence)
			}
			for _, cmd := range []string{"first", "second"} {
				select {
				case got := <-inputs:
					if strings.TrimRight(got, "\r\n") != cmd {
						t.Fatalf("wrong step: %q", got)
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
			call(a, "interact", autoSend, false, nil)
			select {
			case got := <-inputs:
				want := "status\r\n"
				if protocol == "ssh" {
					want = "status\r"
				}
				if got != want {
					t.Fatalf("direct input %q, want %q", got, want)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			call(a, "close", autoTarget, false, nil)
			if len(b.Tabs()) != 0 {
				t.Fatal("agent tab not removed")
			}
			call(a, "interact", autoSend, true, nil)
			id, err := b.ConnectManual(ctx, opts)
			if err != nil {
				t.Fatal(err)
			}
			call(a, "list_sessions", args{}, false, &isolated)
			if len(isolated.Sessions) != 0 {
				t.Fatal("unoffered desktop tab visible to Agent")
			}
			call(a, "interact", args{"session_id": id, "wait_ms": 0}, true, nil)
			call(a, "close", args{"session_id": id}, true, nil)
			var first live.Delta
			wait(func() bool { first, _ = b.Exchange(id, "", 0); return strings.Contains(first.Output, "ready>") })
			publish := func(rev int, text string) {
				t.Helper()
				if _, e := b.Publish(id, sessionview.Screen{Revision: rev, Cols: 80, Rows: 1, Text: text}); e != nil {
					t.Fatal(e)
				}
			}
			publish(first.Revision, "ready> ")
			target := args{"session_id": id}
			read := args{"session_id": id, "since": 0, "actions": []args{}, "wait_ms": 0, "agent_metadata": "ignored"}
			var list deviceList
			call(a, "list_sessions", args{}, false, &list)
			if len(list.Sessions) != 0 || list.Client != owner.Client {
				t.Fatal("private tab visible")
			}
			call(a, "interact", read, true, nil)

			control := func(op string) {
				t.Helper()
				if err := b.Control(id, op, owner.Client); err != nil {
					t.Fatal(err)
				}
			}
			control("offer")
			call(other, "list_sessions", args{}, false, &list)
			call(other, "interact", read, true, nil)
			if len(list.Sessions) != 0 {
				t.Fatal("cross-client list")
			}

			call(a, "list_sessions", args{}, false, &list)
			if len(list.Sessions) != 1 || list.Sessions[0].Protocol != protocol || !list.Sessions[0].Offered || list.Sessions[0].CanClose {
				t.Fatal(list)
			}

			call(a, "interact", read, false, nil)
			call(other, "interact", read, true, nil)
			if _, err = b.Exchange(id, "manual", 0); err == nil {
				t.Fatal("manual input raced grant")
			}
			var snap result
			call(a, "interact", read, false, &snap)
			if !snap.Truncated || snap.Output != "" || snap.Screen != "ready> " || snap.Pending {
				t.Fatal(snap)
			}
			// The first valid batch claims the tab. Validate even the last action
			// before sending anything, then preserve text/key order on the wire.
			control("recall")
			call(a, "interact", read, true, nil)
			control("offer")
			for _, bad := range []args{
				{"expect": []string{}}, {"expect": []string{""}}, {"line": "a", "expect": []string{"b"}},
				{}, {"key": "Unknown"}, {"text": "x", "key": "Enter"},
				{"line": "", "text": ""}, {"line": "x", "key": "Enter"},
				{"text": "bad\nline"}, {"line": "bad\nline"}, {"line": "extra\r"},
			} {
				call(a, "interact", args{"session_id": id, "actions": []args{{"line": "must not send"}, bad}}, true, nil)
			}
			if !b.Tabs()[0].Offered {
				t.Fatal("invalid batch claimed the tab")
			}
			batch := args{"session_id": id, "since": first.Revision, "wait_ms": 1500, "quiet_ms": 1, "actions": []args{
				{"key": "Ctrl+C"}, {"text": "sta"}, {"key": "Tab"}, {"key": "Enter"},
				{"key": "Up"}, {"key": "Enter"}, {"line": ""}, {"line": "first"}, {"line": "second"}, {"text": "end"},
			}}
			done := make(chan bool, 1)
			go func() {
				r, e := a.CallTool(ctx, &mcp.CallToolParams{Name: "interact", Arguments: batch})
				if e != nil || r.IsError {
					done <- false
					return
				}
				raw, _ := json.Marshal(r.StructuredContent)
				var v result
				_ = json.Unmarshal(raw, &v)
				done <- v.Screen == "ready again" && strings.Contains(v.Output, "确认完成") && v.Stop == "quiet"
			}()
			const want = "\x03sta\t\r\n\x1b[A\r\n\r\nfirst\r\nsecond\r\nend"
			var got string
			for len(got) < len(want) {
				select {
				case chunk := <-received:
					got += chunk
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
			if got != want {
				t.Fatalf("batch input %q, want %q", got, want)
			}
			var d live.Delta
			wait(func() bool {
				d, _ = b.Exchange(id, "", first.Revision)
				return strings.Contains(d.Output, "确认完成")
			})
			publish(d.Revision, "ready again")
			if !<-done {
				t.Fatal("missing batch output or screen")
			}
			control("recall")
			control("offer")
			direct := args{"session_id": id, "actions": []args{{"line": "auto"}}, "wait_ms": 0}
			call(other, "interact", direct, true, nil)
			// Unknown fields are ignored, while known arguments remain validated.
			call(a, "interact", args{"session_id": id, "actions": []args{}, "since": -1}, true, nil)
			if !b.Tabs()[0].Offered {
				t.Fatal("invalid interaction claimed the tab")
			}
			call(a, "interact", read, false, &snap)
			if tab := b.Tabs()[0]; !tab.Managed || tab.Offered || tab.Peer != owner.Client {
				t.Fatal("read did not claim", tab)
			}
			call(other, "interact", direct, true, nil)
			control("pause")
			call(a, "interact", direct, true, nil)
			control("resume")
			if _, err = b.Exchange(id, "manual", 0); err == nil {
				t.Fatal("manual input accepted during full control")
			}
			call(a, "interact", args{"session_id": id, "actions": []args{{"line": strings.Repeat("a", 4096)}}}, true, nil)
			call(a, "interact", direct, false, nil)
			select {
			case got := <-received:
				if got != "auto\r\n" {
					t.Fatal("unexpected direct input", got)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			call(a, "interact", args{"session_id": id, "actions": []args{{"line": ""}}, "wait_ms": 0}, false, nil)
			select {
			case got := <-received:
				if got != "\r\n" {
					t.Fatalf("empty line sent %q", got)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			control("recall")
			call(a, "interact", direct, true, nil)
			control("offer")

			call(a, "interact", read, false, nil)
			call(a, "close", target, true, nil)
			call(a, "release_session", target, false, nil)
			if _, err = b.Exchange(id, "manual", 0); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-received:
				if got != "manual" {
					t.Fatal(got)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			control("offer")

			call(a, "interact", read, false, nil)
			a.Close()
			wait(func() bool { tab := b.Tabs()[0]; return !tab.Managed && !tab.Offered })
			close(drop)
			wait(func() bool { d, _ := b.Exchange(id, "", 0); return d.Offline })
			if b.Control(id, "offer", b.Peers()[0]) == nil {
				t.Fatal("offered disconnected tab")
			}
		})
	}
}
