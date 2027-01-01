package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQuickExpectAndKeys(t *testing.T) {
	b, id, rx, _ := quickFixture(t, "telnet")
	err := b.RunQuick(t.Context(), id, "run", quickJS(`
 term.sendLine('show');
 const a=term.expect(['ready>', '确认', '确认完成'],2000);
 if(a.index!==1 || a.matched!=='确认' || a.output!=='确认' || a.timedOut) throw Error(JSON.stringify(a));
 if(term.wait('完成',1000)!=='完成') throw Error('lost remainder');
 const b=term.expect(['ready>']);
 if(b.index!==0 || b.output!=='\nready>') throw Error(JSON.stringify(b));
 const c=term.expect(['ready>'],50);
 if(!c.timedOut || c.index!==-1 || c.matched!=='' || c.output!==' ') throw Error(JSON.stringify(c));
 term.sendKey('Space');term.sendKey('Enter');term.sendKey('Ctrl+C');term.sendKey('Up');
 `))
	if err != nil {
		t.Fatal(err)
	}
	readQuick(t, rx, "show\r\n \r\n\x03\x1b[A")
}

func TestQuickExpectValidation(t *testing.T) {
	for _, code := range []string{`term.expect([])`, `term.expect('x')`, `term.expect([''])`, `term.expect(['x',42])`, `term.expect(['a'],0.5)`, `term.expect(['a'],-1)`, `term.expect(['a'],Number.MAX_VALUE)`, `term.expect(['a'.repeat(4097)])`, `term.expect(Array(33).fill('a'))`, `term.sendKey('space')`} {
		err := evaluateQuick(quickSource{Body: code}, func(c quickCall) string { t.Fatalf("invalid call dispatched: %s", code); return "" })
		if err == nil {
			t.Fatal(code)
		}
	}
	b, id, _, _ := quickFixture(t, "telnet")
	session := quickSession{ctx: t.Context(), t: b.network.lookup(id), pending: "  one\x1b[32m二\x1b[0m\r\nthree"}
	d := session.t
	session.cursor, _ = d.Position()
	match, err := session.waitFor([]string{"二\n", "one二"}, 0)
	if err != nil || match.Index != 1 || match.Output != "  one二" {
		t.Fatal(match, err)
	}
	next, err := session.waitFor([]string{"three"}, 0)
	if err != nil || next.Output != "\nthree" {
		t.Fatal(next, err)
	}
}

func TestQuickEditorTypes(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "jsconfig.json")
	if err := os.WriteFile(cfg, []byte("custom"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := installQuickTypes(dir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(cfg)
	if err != nil || string(data) != "custom" {
		t.Fatal("overwrote user config", err)
	}
	data, err = os.ReadFile(filepath.Join(dir, "windershell.d.ts"))
	if err != nil {
		t.Fatal(err)
	}
	for key := range terminalKeys {
		if !strings.Contains(string(data), "'"+key+"'") {
			t.Fatal("missing key", key)
		}
	}
}
