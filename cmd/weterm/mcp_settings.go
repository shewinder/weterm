package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"

	"weterm.local/weterm/internal/appdata"
)

const defaultMCPPort = 18765

// The token has a longer lifetime than the listener. Keep it outside the
// WebView profile and the per-terminal credential namespace.
type mcpPreferences struct {
	Port           int    `json:"port"`
	Remote         bool   `json:"remote"`
	ProtectedToken []byte `json:"protectedToken"`
}

func (b *WeTermBridge) mcpPreferencesPath() (string, error) {
	dir := b.mcpSettingsDir
	if dir == "" {
		if b.testWindow || b.smoke {
			return "", nil
		}
		var err error
		dir, err = appdata.Dir()
		if err != nil {
			return "", err
		}
	}
	return filepath.Join(dir, "mcp.json"), nil
}

func (b *WeTermBridge) readMCPPreferences() (mcpPreferences, error) {
	defaults := mcpPreferences{Port: defaultMCPPort}
	if b.testWindow || b.smoke {
		defaults.Port = 0 // Isolated tests choose a free loopback port.
	}
	prefs := defaults
	path, err := b.mcpPreferencesPath()
	if err != nil || path == "" {
		return prefs, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return prefs, nil
	}
	if err != nil {
		return prefs, err
	}
	if err = json.Unmarshal(data, &prefs); err != nil {
		return defaults, fmt.Errorf("无法读取 MCP 设置：%w", err)
	}
	if prefs.Port < 1 || prefs.Port > 65535 {
		prefs.Port = defaults.Port
	}
	return prefs, nil
}

func (b *WeTermBridge) writeMCPPreferences(prefs mcpPreferences) error {
	path, err := b.mcpPreferencesPath()
	if err != nil || path == "" {
		return err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".mcp-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(prefs)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func (p *mcpPreferences) token(rotate bool) (string, error) {
	if !rotate && len(p.ProtectedToken) > 0 {
		plain, err := protectCredential(p.ProtectedToken, false)
		if err != nil || len(plain) != 43 {
			return "", errors.New("无法读取已保存的 MCP 令牌")
		}
		defer clear(plain)
		return string(plain), nil
	}
	if !rotate && p.Remote {
		return "", errors.New("已保存的 MCP 令牌缺失")
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	encrypted, err := protectCredential([]byte(token), true)
	if err != nil {
		return "", err
	}
	p.ProtectedToken = encrypted
	return token, nil
}

func (b *WeTermBridge) restoreMCP() error {
	b.mcpMu.Lock()
	defer b.mcpMu.Unlock()
	prefs, err := b.readMCPPreferences()
	if err == nil && prefs.Remote {
		var token string
		token, err = prefs.token(false)
		if err == nil {
			return b.listenMCPLocked(true, token, prefs.Port)
		}
	}
	// A missing or unreadable secret must never create a public listener.
	return errors.Join(err, b.listenMCPLocked(false, "", prefs.Port))
}

// Bind the replacement before retiring the old endpoint. A conflict or a
// failed settings write must not disconnect clients using the current port.
func (b *WeTermBridge) SetAgentPort(port int) error {
	if port < 1 || port > 65535 {
		return errors.New("MCP 端口必须是 1–65535 的整数")
	}
	if b.mcpTabsChanged != nil {
		defer b.mcpTabsChanged()
	}
	b.mcpMu.Lock()
	defer b.mcpMu.Unlock()
	prefs, err := b.readMCPPreferences()
	if err != nil {
		return err
	}
	var token string
	if s := b.mcp; s != nil {
		if s.listener.Addr().(*net.TCPAddr).Port == port {
			return nil
		}
		prefs.Remote, token = s.remote, s.token
	} else if prefs.Remote {
		token, err = prefs.token(false)
		if err != nil {
			return err
		}
	}
	l, err := b.bindMCP(prefs.Remote, port)
	if err != nil {
		return err
	}
	prefs.Port = port
	if err := b.writeMCPPreferences(prefs); err != nil {
		_ = l.Close()
		return fmt.Errorf("无法保存 MCP 端口：%w", err)
	}
	b.stopMCPLocked()
	b.serveMCPLocked(l, prefs.Remote, token)
	return nil
}

func (b *WeTermBridge) updateMCP(remote, rotate bool) error {
	if b.mcpTabsChanged != nil {
		defer b.mcpTabsChanged()
	}
	b.mcpMu.Lock()
	defer b.mcpMu.Unlock()
	if rotate && (b.mcp == nil || !b.mcp.remote) {
		return errors.New("请先开启远程接入")
	}
	if !rotate && b.mcp != nil && b.mcp.remote == remote {
		return nil
	}
	prefs, err := b.readMCPPreferences()
	if !remote {
		// Stop remote access even when the preferences directory is unavailable.
		b.stopMCPLocked()
		if err == nil && prefs.Remote {
			prefs.Remote = false
			err = b.writeMCPPreferences(prefs)
		}
		if err != nil {
			err = fmt.Errorf("无法保存远程开关，重启后请检查：%w", err)
		}
		return errors.Join(err, b.listenMCPLocked(false, "", prefs.Port))
	}
	if err != nil {
		return err
	}
	token, err := prefs.token(rotate)
	if err != nil {
		return err
	}
	prefs.Remote = true
	b.stopMCPLocked()
	if err = b.listenMCPLocked(true, token, prefs.Port); err == nil {
		if err = b.writeMCPPreferences(prefs); err == nil {
			return nil
		}
		b.stopMCPLocked()
	}
	return errors.Join(err, b.listenMCPLocked(false, "", prefs.Port))
}
