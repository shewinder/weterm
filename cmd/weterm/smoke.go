package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"weterm.local/weterm/internal/live"
	"weterm.local/weterm/internal/sessionview"
)

// Capture only the isolated test window, never a user's workspace.
func (b *WeTermBridge) SmokePreview(ctx context.Context, page string) error {
	if !b.smoke || os.Getenv("WETERM_UI_PREVIEW") != "1" {
		return nil
	}
	switch page {
	case "start", "session", "ftp":
	default:
		return os.ErrInvalid
	}
	time.Sleep(250 * time.Millisecond)
	png, err := mygo.CallerWindow(ctx).CapturePage()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(".desktop", 0700); err != nil {
		return err
	}
	return os.WriteFile(".desktop/"+page+".png", png, 0600)
}

// The initial tab and its duplicates each get an independent echo stream.
func (b *WeTermBridge) SmokeTerminal(ctx context.Context) (string, error) {
	if !b.smoke {
		return "", os.ErrPermission
	}
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return "", err
	}
	opts := live.Options{Protocol: "telnet", Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Encoding: "UTF-8", Enter: "CRLF"}
	echo := func(c net.Conn) {
		defer c.Close()
		if _, err := io.WriteString(c, "Loopback terminal\r\n"); err == nil {
			_, _ = io.Copy(c, c)
		}
	}
	go func() {
		for first := true; ; first = false {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				if first {
					defer l.Close()
				}
				echo(c)
			}()
		}
	}()
	id, err := b.network.connect(ctx, opts, nil, nil)
	if err != nil {
		_ = l.Close()
		return "", err
	}
	b.mcpTabsChanged()
	return id, nil
}

// SmokeDisconnect closes only the transport, leaving its tab available for redial.
func (b *WeTermBridge) SmokeDisconnect(id string) error {
	if !b.smoke {
		return os.ErrPermission
	}
	t := b.network.lookup(id)
	if t == nil {
		return errors.New("missing fixture tab")
	}
	t.Close()
	return nil
}

// SmokeScreen inspects the acknowledged snapshot, not the frontend buffer.
func (b *WeTermBridge) SmokeScreen(id string) sessionview.Screen {
	if b.smoke {
		n := &b.network
		n.mu.Lock()
		defer n.mu.Unlock()
		if c := n.find(id); c != nil {
			if rev, _ := c.t.Position(); c.screen.Revision == rev {
				return c.screen
			}
		}
	}
	return sessionview.Screen{}
}

// The hidden test drives the same HTTP listener and manual tab renderer as
// the desktop. The target and the only accepted input are fixed here.
func (b *WeTermBridge) SmokeDevice(ctx context.Context, mode string) error {
	if !b.smoke || b.mcpTabsChanged == nil {
		return os.ErrPermission
	}
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(9 * time.Second))
		_, _ = io.WriteString(c, "loopback> ")
		buf := make([]byte, len("status\r\n"))
		if _, err := io.ReadFull(c, buf); err == nil && string(buf) == "status\r\n" {
			_, _ = io.WriteString(c, "\r\n\x1b[32mOK\x1b[0m\r\nloopback> ")
			_, _ = io.Copy(io.Discard, c)
		}
	}()
	opts := live.Options{Protocol: "telnet", Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Encoding: "UTF-8", Enter: "CRLF"}
	id := "net-fixture"
	preOffer := mode == "pre-offer"
	if mode != "open" {
		if _, err := b.network.connectTab(ctx, opts, id, b.network.notify, nil, b.mcpTabsChanged); err != nil {
			return err
		}
		b.mcpTabsChanged()
	}
	// Exercise an offer before any HTTP client connects.
	if preOffer {
		for {
			var offered bool
			for _, tab := range b.Tabs() {
				if tab.ID == id && tab.Offered && tab.Peer == "" {
					offered = true
				}
			}
			if offered {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(20 * time.Millisecond):
			}
		}
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "smoke", Version: "1"}, nil)
	ss, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: b.GetAgentAccess().URLs[0], DisableStandaloneSSE: true}, nil)
	if err != nil {
		return err
	}
	defer ss.Close()
	call := func(name string, args any, out any) error {
		r, err := ss.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			return err
		}
		if r.IsError {
			return errors.New("HTTP smoke: " + name + " failed")
		}
		data, err := json.Marshal(r.StructuredContent)
		if err != nil {
			return err
		}
		return json.Unmarshal(data, out)
	}
	if mode == "open" {
		var first result
		if err := call("open", deviceOpen{Host: opts.Host, Protocol: opts.Protocol, Port: opts.Port}, &first); err != nil {
			return err
		}
		if first.ID == "" || first.Pending || !strings.Contains(first.Screen, "loopback> ") || !strings.Contains(first.Output, "loopback> ") {
			return errors.New("HTTP smoke: missing first screen on agent connection")
		}
		id = first.ID
	}
	for mode != "open" {
		var list deviceList
		if err := call("list_sessions", struct{}{}, &list); err != nil {
			return err
		}
		if len(list.Sessions) == 1 && list.Sessions[0].ID == id && list.Sessions[0].Offered {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(30 * time.Millisecond):
		}
	}
	var state closed
	// Exercise first-write claiming for both targeted and open offers.
	var observation result
	text := "status"
	if err := call("interact", interactArgs{ID: id, Actions: []action{{Line: &text}}}, &observation); err != nil {
		return err
	}
	if observation.Pending || !strings.Contains(observation.Screen, "\nOK\nloopback> ") || !strings.Contains(observation.Output, "\x1b[32mOK") {
		return errors.New("HTTP smoke: inconsistent device output and WebView screen")
	}
	if mode == "open" {
		return call("close", closeArgs{ID: id}, &state)
	}
	return call("release_session", closeArgs{ID: id}, &state)
}
