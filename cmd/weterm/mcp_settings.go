package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// The token has a longer lifetime than the listener. Keep it outside the
// WebView profile and the per-terminal credential namespace.
type mcpPreferences struct {
	Remote         bool   `json:"remote"`
	ProtectedToken []byte `json:"protectedToken"`
}

func (b *WeTermBridge) mcpPreferencesPath() (string, error) {
	dir := b.mcpSettingsDir
	if dir == "" {
		if b.testWindow || b.smoke {
			return "", nil
		}
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(base, "WeTerm")
	}
	return filepath.Join(dir, "mcp.json"), nil
}

func (b *WeTermBridge) readMCPPreferences() (mcpPreferences, error) {
	var prefs mcpPreferences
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
		return mcpPreferences{}, fmt.Errorf("无法读取 MCP 设置：%w", err)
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
			err = b.listenMCPLocked(true, token)
			if err == nil {
				return nil
			}
		}
	}
	// A missing or unreadable secret must never create a public listener.
	return errors.Join(err, b.listenMCPLocked(false, ""))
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
		return errors.Join(err, b.listenMCPLocked(false, ""))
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
	if err = b.listenMCPLocked(true, token); err == nil {
		if err = b.writeMCPPreferences(prefs); err == nil {
			return nil
		}
		b.stopMCPLocked()
	}
	return errors.Join(err, b.listenMCPLocked(false, ""))
}
