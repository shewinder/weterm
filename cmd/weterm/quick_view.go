package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"weterm.local/weterm/internal/appdata"
)

func scriptDir() (string, error) {
	dir, err := appdata.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "scripts"), nil
}

func (b *WeTermBridge) OpenScriptDir() error {
	if b.testWindow {
		return os.ErrPermission
	}
	dir, err := scriptDir()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err = installQuickTypes(dir); err != nil {
		return err
	}
	return mygo.Shell.OpenPath(dir)
}

// Wait for xterm to acknowledge the exact connection's received output.
// Reading a published snapshot must not advance the script's wait cursor.
func (n *networkTabs) quickView(ctx context.Context, c *connection, lineOnly bool) (string, error) {
	timeout := time.NewTimer(2 * time.Second)
	defer timeout.Stop()
	tick := time.NewTicker(15 * time.Millisecond)
	defer tick.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n.mu.Lock()
		screen := c.screen
		revision, closed := c.t.Position()
		n.mu.Unlock()
		if closed {
			return "", errors.New("会话已断开")
		}
		if screen.Rows > 0 && screen.Revision == revision {
			if !lineOnly {
				return screen.Text, nil
			}
			rows := strings.Split(screen.Text, "\n")
			if screen.CursorY < 0 || screen.CursorY >= len(rows) {
				return "", errors.New("终端光标位置无效")
			}
			return rows[screen.CursorY], nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-timeout.C:
			return "", errors.New("等待终端屏幕同步超时，已停止快捷命令")
		case <-tick.C:
		}
	}
}
