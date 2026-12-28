package live

import (
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func loginFixture(t *testing.T, username, password string) (*Terminal, net.Conn) {
	t.Helper()
	return loginWithPrompts(t, username, password, nil, nil)
}

func loginWithPrompts(t *testing.T, username, password string, users, passwords []string) (*Terminal, net.Conn) {
	t.Helper()
	l, o := fixture(t)
	o.Encoding, o.Enter = "UTF-8", "CR"
	o.Username, o.Password = username, password
	o.UserPrompts, o.PasswordPrompts = users, passwords
	tr, err := Connect(t.Context(), o, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tr.Close)
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	go tr.Run()
	return tr, c
}

func TestCustomTelnetPrompts(t *testing.T) {
	tr, c := loginWithPrompts(t, "fixture", "test-only", []string{"Account:", "Account ID:"}, []string{"Access [PIN]:"})
	expect := func(want string) {
		t.Helper()
		got := make([]byte, len(want))
		if _, err := io.ReadFull(c, got); err != nil || string(got) != want {
			t.Fatalf("custom login response %q, want %q: %v", got, want, err)
		}
	}
	_, _ = io.WriteString(c, "Welcome\r\n\x1b[32mACCOUNT ")
	await(t, tr, "ACCOUNT")
	_, _ = io.WriteString(c, "ID:\x1b[0m ")
	expect("fixture\r")
	_, _ = io.WriteString(c, "\r\nAccess P:\r\nAccess [")
	await(t, tr, "Access [")
	_, _ = io.WriteString(c, "PIN]: ")
	expect("test-only\r")
	_, _ = io.WriteString(c, "\r\nAccess [PIN]:")
	await(t, tr, "Access [PIN]:")
	if _, err := tr.Exchange("manual\r", 0); err != nil {
		t.Fatal(err)
	}
	expect("manual\r")
	l := telnetLogin{user: "fixture", userPrompts: []string{"Account:"}}
	if reply, _ := l.next("Username:"); reply != "fixture" {
		t.Fatal("custom prompts replaced built-in prompts")
	}
}

func TestTelnetSavedLogin(t *testing.T) {
	tr, c := loginFixture(t, "fixture", "test only!")
	expect := func(want string) {
		t.Helper()
		got := make([]byte, len(want))
		if _, err := io.ReadFull(c, got); err != nil || string(got) != want {
			t.Fatalf("received %q, want %q: %v", got, want, err)
		}
	}
	_, _ = io.WriteString(c, "Welcome\r\n\x1b[32mUser")
	await(t, tr, "User")
	_, _ = io.WriteString(c, " Name:\x1b[0m ")
	expect("fixture\r")
	_, _ = io.WriteString(c, "fixture\r\n")
	await(t, tr, "fixture")
	_, _ = io.WriteString(c, "Pass")
	await(t, tr, "Pass")
	_, _ = io.WriteString(c, "word: ")
	expect("test only!\r")
	_, _ = io.WriteString(c, "test")
	await(t, tr, "****")
	_, _ = io.WriteString(c, " only!")
	_, _ = io.WriteString(c, "\r\nLogin failed\r\nUsername:")
	if d := await(t, tr, "Login failed"); strings.Contains(d.Output, "test only!") || !strings.Contains(d.Output, "**********") {
		t.Fatal("outgoing password included in terminal history")
	}
	// A repeated prompt must wait for the user, never replay the credentials.
	if _, err := tr.Exchange("manual\r", 0); err != nil {
		t.Fatal(err)
	}
	expect("manual\r")
}

func TestTelnetPasswordOnly(t *testing.T) {
	_, c := loginFixture(t, "", "secret")
	_, _ = io.WriteString(c, "User Access Verification\r\n密码：")
	got := make([]byte, len("secret\r"))
	if _, err := io.ReadFull(c, got); err != nil || string(got) != "secret\r" {
		t.Fatalf("password-only login: %v", err)
	}
}

func TestTelnetManualInputCancelsLogin(t *testing.T) {
	tr, c := loginFixture(t, "fixture", "secret")
	_, _ = io.WriteString(c, "Welcome\r\nAccount ID:")
	await(t, tr, "Account ID:")
	if _, err := tr.Exchange("manual\r", 0); err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(c, "\r\nUsername:")
	await(t, tr, "Username:")
	if _, err := tr.Exchange("next\r", 0); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len("manual\rnext\r"))
	if _, err := io.ReadFull(c, got); err != nil || string(got) != "manual\rnext\r" {
		t.Fatal("login continued after manual input", err)
	}
}

func TestTelnetPromptRules(t *testing.T) {
	for _, prompt := range []string{"Username:", "login: ", "edge-1 login:", "USER NAME :", "用户名："} {
		l := telnetLogin{user: "fixture", password: "secret"}
		if v, done := l.next(prompt); v != "fixture" || done {
			t.Fatalf("unrecognized %q", prompt)
		}
		if v, done := l.next("\r\n" + prompt); v != "" || !done {
			t.Fatal("repeated username prompt")
		}
	}
	for _, prompt := range []string{"Last login: yesterday", "New password:", "Confirm password:", "Password expired", "Enter enable password:"} {
		l := telnetLogin{password: "secret"}
		if v, _ := l.next(prompt); v != "" {
			t.Fatalf("unexpected response to %q", prompt)
		}
	}
	_, o := fixture(t)
	o.Password = "invalid\rinput"
	if o.validate() == nil {
		t.Fatal("control characters accepted")
	}
}
