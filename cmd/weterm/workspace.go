package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const maxWorkspaceBytes = 4 << 20

// Keep the on-disk model independent of live.Options: never persist password
// or keyPassword, even if they arrive in an old WebView document.
type workspaceProfile struct {
	AgentSSHProfile
	Protocol string `json:"protocol"`
	Name     string `json:"name"`
	Group    string `json:"group"`
	Favorite bool   `json:"favorite"`
	Encoding string `json:"encoding"`
	Enter    string `json:"enter"`
}

type workspaceDocument struct {
	Version   int                `json:"version"`
	Saved     []workspaceProfile `json:"saved"`
	Recent    []workspaceProfile `json:"recent"`
	Groups    []string           `json:"groups"`
	Collapsed []string           `json:"collapsed"`
	Prefs     struct {
		Font           int  `json:"font"`
		RightClickMenu bool `json:"rightClickMenu"`
	} `json:"prefs"`
}

func parseWorkspace(data []byte) (workspaceDocument, error) {
	var doc workspaceDocument
	if len(data) > maxWorkspaceBytes || json.Unmarshal(data, &doc) != nil ||
		doc.Version != 1 || doc.Saved == nil || doc.Recent == nil || len(doc.Recent) > 20 {
		return doc, errors.New("会话库文件无效或版本不支持，原文件已保留")
	}
	seen := map[string]bool{}
	for _, p := range doc.Saved {
		if !credentialID.MatchString(p.ID) || seen[p.ID] || strings.TrimSpace(p.Host) == "" ||
			(p.Protocol != "ssh" && p.Protocol != "telnet") || p.Port < 1 || p.Port > 65535 {
			return doc, errors.New("会话库中存在无效或重复的会话")
		}
		seen[p.ID] = true
	}
	for i := range doc.Recent {
		doc.Recent[i].Fingerprint = ""
	}
	return doc, nil
}

func (b *WeTermBridge) indexWorkspace(doc workspaceDocument) {
	var profiles []AgentSSHProfile
	for _, p := range doc.Saved {
		if p.Protocol == "ssh" && p.Username != "" {
			profiles = append(profiles, p.AgentSSHProfile)
		}
	}
	b.setAgentSSHProfiles(profiles)
}

func (b *WeTermBridge) workspacePath() (string, error) {
	if b.workspaceDir != "" {
		return filepath.Join(b.workspaceDir, "workspace.json"), nil
	}
	if b.testWindow || b.smoke {
		return "", nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "WeTerm", "workspace.json"), nil
}

// LoadWorkspace returns the saved workspace document, or an empty string when
// a new installation has no document yet.
func (b *WeTermBridge) LoadWorkspace() (string, error) {
	b.workspaceMu.Lock()
	defer b.workspaceMu.Unlock()
	path, err := b.workspacePath()
	if err != nil || path == "" {
		return "", err
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxWorkspaceBytes+1))
	if err != nil {
		return "", err
	}
	doc, err := parseWorkspace(data)
	if err != nil {
		return "", err
	}
	b.indexWorkspace(doc)
	data, err = json.Marshal(doc)
	return string(data), err
}

// SaveWorkspace validates the document and replaces it atomically. Credentials
// are kept separately in DPAPI protected files and never enter this document.
func (b *WeTermBridge) SaveWorkspace(raw string) error {
	doc, err := parseWorkspace([]byte(raw))
	if err != nil {
		return err
	}
	data, err := json.Marshal(doc)
	if err != nil || len(data) > maxWorkspaceBytes {
		return errors.New("会话库数据无效或过大")
	}
	b.workspaceMu.Lock()
	defer b.workspaceMu.Unlock()
	path, err := b.workspacePath()
	if err != nil || path == "" {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".workspace-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("无法替换会话库：%w", err)
	}
	b.indexWorkspace(doc)
	return nil
}
