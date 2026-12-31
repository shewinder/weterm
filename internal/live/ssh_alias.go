package live

import (
	"bufio"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Resolve only the SSH destination, not the saved session's identity. In
// particular, do not run ssh -G: config files may contain Match exec rules.
func sshDestination(host string) (string, error) {
	if _, err := netip.ParseAddr(host); err == nil {
		return host, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return host, nil
	}
	f, err := os.Open(filepath.Join(home, ".ssh", "config"))
	if os.IsNotExist(err) {
		return host, nil
	}
	if err != nil {
		return "", fmt.Errorf("读取 SSH 配置失败：%w", err)
	}
	defer f.Close()
	return lookupSSHHost(f, host)
}

// Only Host blocks and their first matching HostName are used. Keep User,
// Port and authentication under the control of the WinderShell connection form.
func lookupSSHHost(r io.Reader, host string) (string, error) {
	scanner := bufio.NewScanner(r)
	matched := false
	for scanner.Scan() {
		line, _, _ := strings.Cut(strings.TrimPrefix(scanner.Text(), "\ufeff"), "#")
		line = strings.TrimSpace(line)
		i := strings.IndexAny(line, " \t=")
		if i < 0 {
			continue
		}
		value := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line[i:]), "="))
		switch strings.ToLower(line[:i]) {
		case "host":
			matched = matchSSHHost(value, host)
		case "match":
			matched = false
		case "hostname":
			if !matched {
				continue
			}
			name := strings.ReplaceAll(strings.Trim(value, `"`), "%h", host)
			if name == "" || strings.ContainsAny(name, " \t\"/\\@[]") {
				return "", fmt.Errorf("SSH 别名 %q 的 HostName 无效", host)
			}
			return name, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("读取 SSH 配置失败：%w", err)
	}
	return host, nil
}

func matchSSHHost(patterns, host string) bool {
	matched := false
	for _, pattern := range strings.Fields(strings.ToLower(patterns)) {
		pattern, negated := strings.CutPrefix(strings.Trim(pattern, `"`), "!")
		if ok, _ := path.Match(pattern, strings.ToLower(host)); ok {
			if negated {
				return false
			}
			matched = true
		}
	}
	return matched
}
