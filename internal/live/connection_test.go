package live

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestNegotiation(t *testing.T) {
	tel := &telnet{cols: 255, rows: 24}
	var data, reply []byte
	for _, v := range []byte{'a', iac, will, echo, iac, will, echo, iac, do, ttype, iac, sb, ttype, 1, iac, se, iac, do, naws, iac, will, 99, iac, do, 88, iac, iac, 'b'} {
		d, r := tel.decode([]byte{v})
		data = append(data, d...)
		reply = append(reply, r...)
	}
	want := []byte{iac, do, echo, iac, will, ttype, iac, sb, ttype, 0, 'V', 'T', '1', '0', '0', iac, se, iac, will, naws, iac, sb, naws, 0, 255, 255, 0, 24, iac, se, iac, dont, 99, iac, wont, 88}
	if !bytes.Equal(data, []byte{'a', 255, 'b'}) || !bytes.Equal(reply, want) {
		t.Fatal(data, reply)
	}
	if len(tel.resize(120, 40)) == 0 || len(tel.resize(120, 40)) != 0 {
		t.Fatal("resize")
	}
}
func fixture(t *testing.T) (net.Listener, Options) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, Options{Protocol: "telnet", Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Enter: "CRLF", Encoding: "GBK"}
}
func await(t *testing.T, tr *Terminal, needle string) Delta {
	t.Helper()
	end := time.Now().Add(4 * time.Second)
	for {
		d, err := tr.Exchange("", 0)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(d.Output, needle) {
			return d
		}
		if time.Now().After(end) {
			t.Fatalf("missing %q: %+v", needle, d)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
func TestLoopbackTelnet(t *testing.T) {
	l, o := fixture(t)
	got := make(chan string, 1)
	go func() {
		c, e := l.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(4 * time.Second))
		c.Write([]byte{255, 251, 1, 0xc4})
		c.Write([]byte{0xe3, 0xba, 0xc3})
		p := make([]byte, 9)
		_, e = io.ReadFull(c, p)
		if e == nil {
			got <- string(p)
		}
		c.Write([]byte("end"))
	}()
	tr, err := Connect(t.Context(), o, func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	go tr.Run()
	await(t, tr, "你好")
	if _, err = tr.Exchange("你好\r", 0); err != nil {
		t.Fatal(err)
	}
	await(t, tr, "end")
	select {
	case p := <-got:
		if p != "\xff\xfd\x01\xc4\xe3\xba\xc3\r\n" {
			t.Fatal([]byte(p))
		}
	case <-time.After(time.Second):
		t.Fatal("no bytes")
	}
}

func TestBackspaceWireByte(t *testing.T) {
	for _, tc := range []struct{ mode, want string }{
		{"", "x\x7f\r\n"}, {"DEL", "x\x7f\r\n"}, {"BS", "x\x08\r\n"},
	} {
		t.Run("mode="+tc.mode, func(t *testing.T) {
			l, opts := fixture(t)
			opts.Backspace = tc.mode
			tr, err := Connect(t.Context(), opts, func() {})
			if err != nil {
				t.Fatal(err)
			}
			defer tr.Close()
			conn, err := l.Accept()
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if _, err := tr.Exchange("x\x7f\r", 0); err != nil {
				t.Fatal(err)
			}
			_ = conn.SetReadDeadline(time.Now().Add(time.Second))
			got := make([]byte, len(tc.want))
			if _, err := io.ReadFull(conn, got); err != nil || string(got) != tc.want {
				t.Fatalf("received %q, want %q: %v", got, tc.want, err)
			}
		})
	}
}

func TestSSHLoopback(t *testing.T) {
	for _, tc := range []struct {
		term, want string
		match      bool
	}{
		{"", "vt100", true}, {"xterm", "xterm", true}, {"vt220", "vt220", true}, {"", "", false},
	} {
		t.Run(tc.want+"-"+strconv.FormatBool(tc.match), func(t *testing.T) {
			l, o := fixture(t)
			o.Protocol = "ssh"
			o.TerminalType = tc.term
			o.Enter = "CR"
			o.Encoding = "UTF-8"
			o.Username = "fixture"
			o.Password = "local-only"
			_, key, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			signer, err := ssh.NewSignerFromKey(key)
			if err != nil {
				t.Fatal(err)
			}
			o.Fingerprint = ssh.FingerprintSHA256(signer.PublicKey())
			if !tc.match {
				o.Fingerprint = "SHA256:" + strings.Repeat("A", 43)
			}
			var auth atomic.Bool
			cfg := &ssh.ServerConfig{PasswordCallback: func(m ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
				auth.Store(true)
				if m.User() != o.Username || string(p) != o.Password {
					return nil, fmt.Errorf("wrong test credentials")
				}
				return nil, nil
			}}
			cfg.AddHostKey(signer)
			go func() {
				c, e := l.Accept()
				if e != nil {
					return
				}
				defer c.Close()
				c.SetDeadline(time.Now().Add(6 * time.Second))
				sc, chans, req, e := ssh.NewServerConn(c, cfg)
				if e != nil {
					return
				}
				defer sc.Close()
				go ssh.DiscardRequests(req)
				incoming, ok := <-chans
				if !ok {
					return
				}
				ch, requests, e := incoming.Accept()
				if e != nil {
					return
				}
				defer ch.Close()
				pty := false
				for r := range requests {
					switch r.Type {
					case "pty-req":
						var request struct {
							Term                      string
							Cols, Rows, Width, Height uint32
							Modes                     string
						}
						pty = ssh.Unmarshal(r.Payload, &request) == nil && request.Term == tc.want
						r.Reply(pty, nil)
					case "shell":
						r.Reply(pty, nil)
						ch.Write([]byte("ready> "))
					case "window-change":
						p := make([]byte, 4)
						if _, e := io.ReadFull(ch, p); e == nil && string(p) == "abc\r" {
							ch.Write([]byte("中文完成"))
						}
						ch.CloseWrite()
						io.Copy(io.Discard, ch)
						return
					default:
						r.Reply(false, nil)
					}
				}
			}()
			ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
			defer cancel()
			tr, err := Connect(ctx, o, func() {})
			if !tc.match {
				if err == nil || auth.Load() || (!strings.Contains(err.Error(), "主机密钥已变化") && !strings.Contains(err.Error(), "指纹不匹配")) {
					t.Fatal("expected pin rejection before password", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer tr.Close()
			go tr.Run()
			v := await(t, tr, "ready>")
			if err = tr.Resize(123, 37); err != nil {
				t.Fatal(err)
			}
			if _, err = tr.Exchange("abc\r", v.Revision); err != nil {
				t.Fatal(err)
			}
			await(t, tr, "中文完成")
		})
	}
}

func TestTrustedHostReplacement(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	const addr = "device.example:22"
	if err := trustedHost(addr, "SHA256:old", "", false); err != nil {
		t.Fatal(err)
	}
	err := trustedHost(addr, "SHA256:new", "", false)
	var changed *HostKeyChangedError
	if !errors.As(err, &changed) || changed.Address != addr || changed.Old != "SHA256:old" || changed.New != "SHA256:new" {
		t.Fatalf("unexpected host key error: %v", err)
	}
	if err := trustedHost(addr, "SHA256:new", "", true); err != nil {
		t.Fatal(err)
	}
	if err := trustedHost(addr, "SHA256:new", "", false); err != nil {
		t.Fatal(err)
	}
}

func TestSSHRootPasswordWithDefaultKeyPresent(t *testing.T) {
	l, o := fixture(t)
	o.Protocol = "ssh"
	o.Enter = "CR"
	o.Encoding = "UTF-8"
	o.Username = "root"
	o.Password = "local-only"
	_, hostKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	o.Fingerprint = ssh.FingerprintSHA256(hostSigner.PublicKey())

	temp := t.TempDir()
	t.Setenv("USERPROFILE", temp)
	t.Setenv("HOME", temp)
	sshDir := filepath.Join(temp, ".ssh")
	if err := os.MkdirAll(sshDir, 0700); err != nil {
		t.Fatal(err)
	}
	// The reserved .invalid name cannot reach the fixture via ordinary DNS.
	o.Host = "example.invalid"
	config := "Host example.invalid\r\n    HostName 127.0.0.1\r\n    User other\r\n    Port 1\r\n"
	if err := os.WriteFile(filepath.Join(sshDir, "config"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	_, wrongKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	wrongPEM, err := ssh.MarshalPrivateKey(wrongKey, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "id_ed25519"), pem.EncodeToMemory(wrongPEM), 0600); err != nil {
		t.Fatal(err)
	}

	var gotUser atomic.Value
	cfg := &ssh.ServerConfig{PasswordCallback: func(m ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		gotUser.Store(m.User())
		if m.User() != "root" || string(p) != o.Password {
			return nil, fmt.Errorf("wrong credentials")
		}
		return nil, nil
	}}
	cfg.AddHostKey(hostSigner)
	go func() {
		c, e := l.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(6 * time.Second))
		sc, chans, req, e := ssh.NewServerConn(c, cfg)
		if e != nil {
			return
		}
		defer sc.Close()
		go ssh.DiscardRequests(req)
		incoming, ok := <-chans
		if !ok {
			return
		}
		ch, requests, e := incoming.Accept()
		if e != nil {
			return
		}
		defer ch.Close()
		pty := false
		for r := range requests {
			switch r.Type {
			case "pty-req":
				pty = true
				r.Reply(true, nil)
			case "shell":
				r.Reply(pty, nil)
				ch.Write([]byte("root ready> "))
			default:
				r.Reply(false, nil)
			}
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	tr, err := Connect(ctx, o, func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	go tr.Run()
	await(t, tr, "root ready>")
	if got := gotUser.Load(); got != "root" {
		t.Fatalf("SSH user=%v, want root", got)
	}
}
