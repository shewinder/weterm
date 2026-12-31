package main

import (
	"errors"
	"strings"

	"weterm.local/weterm/internal/live"
)

// Supplied by the desktop only. MCP callers cannot select a credential ID
// or key file, and the index never contains decrypted passwords.
type AgentSSHProfile struct {
	ID           string `json:"id"`
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Username     string `json:"username"`
	Fingerprint  string `json:"fingerprint"`
	KeyPath      string `json:"keyPath"`
	Backspace    string `json:"backspace"`
	Encoding     string `json:"encoding"`
	Enter        string `json:"enter"`
	TerminalType string `json:"terminalType"`
}

func (b *WeTermBridge) setAgentSSHProfiles(profiles []AgentSSHProfile) {
	n := &b.network
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sshProfiles = profiles
}

func (a *deviceAgent) resolveSSH(o *live.Options) error {
	if o.Password != "" {
		if o.Username == "" {
			return errors.New("SSH username required with explicit password")
		}
		o.NoDefaultKeys = true
		return nil
	}

	n := a.n
	n.mu.Lock()
	profiles := n.sshProfiles
	active := n.agents[a.name] == a && !n.shuttingDown
	n.mu.Unlock()
	if !active {
		return errors.New("client disconnected")
	}
	var match *AgentSSHProfile
	for i := range profiles {
		p := &profiles[i]
		if p.Username == "" || p.Port != o.Port || !strings.EqualFold(p.Host, o.Host) ||
			(o.Username != "" && o.Username != p.Username) {
			continue
		}
		if match != nil {
			return errors.New("multiple saved SSH profiles match; specify username or resolve duplicate saved profiles")
		}
		match = p
	}
	if match == nil {
		return errors.New("no matching saved SSH profile; save the SSH account in WinderShell or provide username and password")
	}
	password, err := loadCredential(match.ID)
	if err != nil {
		return errors.New("cannot read the saved SSH credential")
	}
	o.Host, o.Username, o.Password = match.Host, match.Username, password
	o.Fingerprint, o.KeyPath = match.Fingerprint, match.KeyPath
	o.TerminalType = match.TerminalType
	if match.Encoding != "" {
		o.Encoding = match.Encoding
	}
	if match.Enter != "" {
		o.Enter = match.Enter
	}
	if o.Backspace == "" {
		o.Backspace = match.Backspace
	}
	return nil
}
