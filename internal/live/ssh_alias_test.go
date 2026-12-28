package live

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLookupSSHHost(t *testing.T) {
	config := "\ufeffHost \"example\" lab\r\n\tHostName = 192.0.2.10 # alias\r\n" + `
Host example
    HostName ignored.example
Host edge-* !edge-skip
    hostname %h.example
Host next
    User tester
Match all
    HostName ignored.example
Host v6
    HostName="2001:db8::1"
`
	for host, want := range map[string]string{
		"example": "192.0.2.10", "LAB": "192.0.2.10", "edge-1": "edge-1.example",
		"edge-skip": "edge-skip", "next": "next", "other": "other", "v6": "2001:db8::1",
	} {
		if got, err := lookupSSHHost(strings.NewReader(config), host); err != nil || got != want {
			t.Errorf("alias %q: got %q, %v; want %q", host, got, err, want)
		}
	}
}

func TestSSHDestination(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("USERPROFILE", dir)
	t.Setenv("HOME", dir)
	if got, err := sshDestination("local"); err != nil || got != "local" {
		t.Fatalf("missing config: %q, %v", got, err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".ssh"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, dest := range []string{"192.0.2.1", "192.0.2.2"} {
		if err := os.WriteFile(filepath.Join(dir, ".ssh", "config"), []byte("Host *\nHostName "+dest), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := sshDestination("local"); err != nil || got != dest {
			t.Fatalf("reload: %q, %v", got, err)
		}
		if got, err := sshDestination("127.0.0.1"); err != nil || got != "127.0.0.1" {
			t.Fatalf("literal IP was remapped: %q, %v", got, err)
		}
	}
}
