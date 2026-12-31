package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"weterm.local/weterm/internal/appdata"
	"weterm.local/weterm/internal/live"
)

const maxWorkspaceBytes = 4 << 20
const workspaceVersion = 2

// Keep the on-disk model independent of live.Options: never persist password
// or keyPassword, even if they arrive in an old WebView document.
type workspaceProfile struct {
	AgentSSHProfile
	DesktopOnly     bool     `json:"desktopOnly,omitempty"` // Implicitly remembered logins are not Agent accounts.
	Protocol        string   `json:"protocol"`
	Name            string   `json:"name"`
	Group           string   `json:"group"`
	Favorite        bool     `json:"favorite"`
	UserPrompts     []string `json:"userPrompts,omitempty"`
	PasswordPrompts []string `json:"passwordPrompts,omitempty"`
}

type terminalProfile struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Protocol        string   `json:"protocol"`
	Encoding        string   `json:"encoding"`
	Enter           string   `json:"enter"`
	Backspace       string   `json:"backspace"`
	TerminalType    string   `json:"terminalType"`
	UserPrompts     []string `json:"userPrompts,omitempty"`
	PasswordPrompts []string `json:"passwordPrompts,omitempty"`
}

type workspaceDocument struct {
	Commands         []QuickCommand     `json:"commands,omitempty"`
	Version          int                `json:"version"`
	Saved            []workspaceProfile `json:"saved"`
	Recent           []workspaceProfile `json:"recent"`
	TerminalProfiles []terminalProfile  `json:"terminalProfiles,omitempty"`
	Groups           []string           `json:"groups"`
	Collapsed        []string           `json:"collapsed"`
	Prefs            struct {
		AutoLog        *bool `json:"autoLog,omitempty"`
		HideCommands   bool  `json:"hideCommands,omitempty"`
		Font           int   `json:"font"`
		RightClickMenu bool  `json:"rightClickMenu"`
	} `json:"prefs"`
}

func parseWorkspace(data []byte) (workspaceDocument, error) {
	var doc workspaceDocument
	if len(data) > maxWorkspaceBytes || json.Unmarshal(data, &doc) != nil ||
		(doc.Version != 1 && doc.Version != workspaceVersion) || doc.Saved == nil || doc.Recent == nil || len(doc.Recent) > 20 {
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
	for _, entries := range [][]workspaceProfile{doc.Saved, doc.Recent} {
		for i := range entries {
			p := &entries[i]
			if doc.Version == 1 {
				// Older workspaces relied on the connection form to supply defaults.
				if p.Encoding != "GBK" {
					p.Encoding = "UTF-8"
				}
				if p.Enter != "CR" && p.Enter != "LF" && p.Enter != "CRLF" {
					p.Enter = "CRLF"
					if p.Protocol == "ssh" {
						p.Enter = "CR"
					}
				}
				if p.Backspace != "BS" {
					p.Backspace = "DEL"
				}
				p.TerminalType = "vt100"
			}
			if err := (live.Options{Encoding: p.Encoding, Enter: p.Enter, Backspace: p.Backspace,
				TerminalType: p.TerminalType, UserPrompts: p.UserPrompts, PasswordPrompts: p.PasswordPrompts}).ValidateTerminalSettings(); err != nil {
				return doc, fmt.Errorf("会话终端设置无效：%w", err)
			}
		}
	}
	for i := range doc.Recent {
		doc.Recent[i].Fingerprint = ""
	}
	commandIDs := map[string]bool{}
	for _, q := range doc.Commands {
		if err := q.validate(); err != nil {
			return doc, err
		}
		if commandIDs[q.ID] {
			return doc, errors.New("重复的快捷命令 ID")
		}
		commandIDs[q.ID] = true
	}
	presetIDs := map[string]bool{}
	presetNames := map[string]bool{}
	for _, p := range doc.TerminalProfiles {
		name := strings.ToLower(strings.TrimSpace(p.Name))
		isDefault := p.ID == "default" && name == "默认" && p.Protocol == "any"
		if !credentialID.MatchString(p.ID) || presetIDs[p.ID] || name == "" || (!isDefault && (p.ID == "default" || name == "默认" || name == "自定义")) ||
			presetNames[name] || utf8.RuneCountInString(p.Name) > 64 ||
			(p.Protocol != "any" && p.Protocol != "ssh" && p.Protocol != "telnet") ||
			p.Backspace == "" || p.TerminalType == "" {
			return doc, errors.New("终端方案中存在无效或重复的配置")
		}
		presetIDs[p.ID] = true
		presetNames[name] = true
		if err := (live.Options{Encoding: p.Encoding, Enter: p.Enter, Backspace: p.Backspace,
			TerminalType: p.TerminalType, UserPrompts: p.UserPrompts, PasswordPrompts: p.PasswordPrompts}).ValidateTerminalSettings(); err != nil {
			return doc, fmt.Errorf("终端方案无效：%w", err)
		}
	}
	doc.Version = workspaceVersion
	return doc, nil
}

func (b *WeTermBridge) indexWorkspace(doc workspaceDocument) {
	var profiles []AgentSSHProfile
	for _, p := range doc.Saved {
		if !p.DesktopOnly && p.Protocol == "ssh" && p.Username != "" {
			profiles = append(profiles, p.AgentSSHProfile)
		}
	}
	b.setAgentSSHProfiles(profiles)
	var dir string
	if doc.Prefs.AutoLog == nil || *doc.Prefs.AutoLog {
		dir, _ = b.sessionLogDir()
	}
	b.network.mu.Lock()
	b.network.logDir = dir
	b.network.mu.Unlock()
}

func (b *WeTermBridge) workspacePath() (string, error) {
	if b.workspaceDir != "" {
		return filepath.Join(b.workspaceDir, "workspace.json"), nil
	}
	if b.testWindow || b.smoke {
		return "", nil
	}
	dir, err := appdata.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "workspace.json"), nil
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
		b.indexWorkspace(workspaceDocument{})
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
