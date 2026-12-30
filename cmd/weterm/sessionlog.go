package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"weterm.local/weterm/internal/live"
)

// Bytes before offset are permanent. Only the editable end of the rendered
// screen can change (e.g. a prompt, backspace or progress indicator).
type sessionLogger struct {
	mu           sync.Mutex
	file         *os.File
	path         string
	offset, size int64
	err          error
}

func (b *WeTermBridge) sessionLogDir() (string, error) {
	path, err := b.workspacePath()
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", os.ErrPermission
	}
	return filepath.Join(filepath.Dir(path), "logs"), nil
}

func openSessionLog(dir, id string, o live.Options) *sessionLogger {
	l := &sessionLogger{}
	if l.err = os.MkdirAll(dir, 0700); l.err != nil {
		return l
	}
	host := strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, o.Host)
	chars := []rune(host)
	name := fmt.Sprintf("%s_%s_%s-%d_%s_*.txt", time.Now().Format("2006-01-02_150405"), string(chars[:min(80, len(chars))]), o.Protocol, o.Port, id)
	l.file, l.err = os.CreateTemp(dir, name)
	if l.err == nil {
		l.path = l.file.Name()
	}
	return l
}

func (l *sessionLogger) update(completed, screen string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err != nil {
		return l.err
	}
	if l.file == nil {
		return os.ErrClosed
	}
	data := completed + screen
	end := l.offset + int64(len(data))
	if len(data) > 0 {
		if _, l.err = l.file.WriteAt([]byte(data), l.offset); l.err != nil {
			return l.err
		}
	}
	if end < l.size {
		if l.err = l.file.Truncate(end); l.err != nil {
			return l.err
		}
	}
	l.size = end
	l.offset += int64(len(completed))
	return nil
}

func (l *sessionLogger) close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
}

func (b *WeTermBridge) tabLog(id string) *sessionLogger {
	n := &b.network
	n.mu.Lock()
	defer n.mu.Unlock()
	if c := n.find(id); c != nil {
		return c.log
	}
	return nil
}

func (b *WeTermBridge) SaveSessionLog(id, completed, screen string) error {
	if l := b.tabLog(id); l != nil {
		return l.update(completed, screen)
	}
	return nil // disabled or a final frame arrived after closing the tab
}

func (b *WeTermBridge) OpenSessionLog(id string) error {
	l := b.tabLog(id)
	if l == nil {
		return errors.New("此会话没有日志")
	}
	if l.path == "" {
		return l.err
	}
	if b.testWindow {
		return os.ErrPermission
	}
	return mygo.Shell.OpenPath(l.path)
}

func (b *WeTermBridge) OpenSessionLogDirectory() error {
	if b.testWindow {
		return os.ErrPermission
	}
	dir, err := b.sessionLogDir()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return mygo.Shell.OpenPath(dir)
}
