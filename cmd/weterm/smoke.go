package main

import (
	"context"
	"os"
	"time"

	"github.com/egoist/mygo"
	"weterm.local/weterm/internal/sim"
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

// SmokeScreen lets the hidden WebView test inspect the acknowledged Go copy,
// not the frontend buffer that produced it. A zero grid means not current yet.
func (b *WeTermBridge) SmokeScreen(id string) sim.Screen {
	if b.smoke {
		if v, ok := b.sessions.CurrentScreen(id); ok {
			return v
		}
	}
	return sim.Screen{}
}

// Drives the operator controls only inside the isolated --smoke instance.
func (b *WeTermBridge) SmokeClaim(id string) error {
	if b.smoke && b.smokeClient != nil {
		if err := b.smokeClient.Claim(id); err != nil {
			return err
		}
		tabsChanged.Broadcast(true)
		return nil
	}
	return nil
}
