package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"weterm.local/weterm/internal/sessionview"
)

func TestQuickModules(t *testing.T) {
	b, id, rx, _ := quickFixture(t, "telnet")
	t.Setenv("APPDATA", t.TempDir())
	dir, err := scriptDir()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Join(dir, "lib"), 0700); err != nil {
		t.Fatal(err)
	}
	save := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	save("lib/view.js", `import {mode} from '../mode.js'; export default function check(){return term.currentLine().trim()===mode}`)
	save("mode.js", `export const mode='[~SW1]';`)
	rev, _ := b.network.lookup(id).Position()
	if _, err := b.Publish(id, sessionview.Screen{Rows: 3, Cols: 80, CursorY: 1, Text: "old\n  [~SW1]\nunused", Revision: rev}); err != nil {
		t.Fatal(err)
	}
	q := quickJS(`import check from './lib/view.js';import * as view from './lib/view.js';import {mode as x} from './mode.js'; if(!check()||view.default!==check||x!=='[~SW1]'||term.screen()!=='old\n  [~SW1]\nunused')throw Error('wrong view');`)
	if err := b.RunQuick(t.Context(), id, "run", q); err != nil {
		t.Fatal(err)
	}
	save("mode.js", `export const mode='changed';term.send('init');`)
	if err := b.RunQuick(t.Context(), id, "run", quickJS(`import './mode.js';import {mode} from './mode.js';term.sendLine(mode)`)); err != nil {
		t.Fatal(err)
	}
	readQuick(t, rx, "initchanged\r\n")
	save("lib/bad.js", "export function fail(){\n throw Error('broken');\n}")
	save("a.js", `import './b.js'`)
	save("b.js", `import './a.js'`)
	for _, code := range []string{
		`import './a.js'`,
		`import '../outside.js'`,
		`import 'fs'`,
		`import 'https://example.org/a.js'`,
		`import './missing.js'`,
		`import('./mode.js')`,
		`const file='./mode.js'; import(file)`,
		`import {missing} from './mode.js'; missing()`,
		`import {fail} from './lib/bad.js';fail()`,
	} {
		err := b.RunQuick(t.Context(), id, "run", quickJS(code))
		if err == nil {
			t.Fatalf("accepted %s", code)
		}
		if strings.Contains(code, "bad.js") {
			if !strings.Contains(err.Error(), "bad.js:2") {
				t.Fatal("missing module location")
			}
		}
	}
}

func TestQuickViewSync(t *testing.T) {
	b, id, rx, _ := quickFixture(t, "telnet")
	conn := b.network.lookup(id)
	rev, _ := conn.Position()
	if _, err := b.Publish(id, sessionview.Screen{Rows: 1, Cols: 80, Text: "old", Revision: rev}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- b.RunQuick(t.Context(), id, "run", quickJS(`term.sendLine('check');term.wait('确认',1000); if(term.currentLine()!=='  [SW1]')throw Error('stale');term.wait('完成',1000);`))
	}()
	readQuick(t, rx, "check\r\n")
	select {
	case err := <-done:
		t.Fatalf("returned before sync: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	next, _ := conn.Position()
	if next <= rev {
		t.Fatal("no response")
	}
	if _, err := b.Publish(id, sessionview.Screen{Rows: 1, Cols: 80, Text: "  [SW1]", Revision: next}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestQuickScriptBoundary(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	dir, err := scriptDir()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "big.js"), []byte(strings.Repeat(" ", 1<<20+1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := bundleQuick(`import './big.js'`); err == nil || !strings.Contains(err.Error(), "1 MiB") {
		t.Fatal(err)
	}
	if _, _, err := bundleQuick("export const x=1;\n//# sourceMappingURL=outside.map"); err == nil {
		t.Fatal("accepted external source map")
	}
	if err = os.Symlink(filepath.Join(dir, "big.js"), filepath.Join(dir, "link.js")); err != nil {
		t.Skip(err)
	}
	if _, _, err := bundleQuick(`import './link.js'`); err == nil || !strings.Contains(err.Error(), "链接") {
		t.Fatal(err)
	}
}
