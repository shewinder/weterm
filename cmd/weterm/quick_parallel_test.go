package main

import (
	"context"
	"testing"
	"time"
)

func TestQuickIndependentRuns(t *testing.T) {
	b, a, rx, _ := quickFixture(t, "telnet")
	opts, second, _ := deviceFixture(t, "telnet")
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	id, err := b.ConnectManual(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	start := func(tab, body string) <-chan error {
		done := make(chan error, 1)
		go func() { done <- b.RunQuick(ctx, tab, tab, quickJS(body)) }()
		return done
	}
	one := start(a, `term.sendLine('a');term.expect(['never'],Infinity);term.sendLine('wrong')`)
	readQuick(t, rx, "a\r\n")
	two := start(id, `term.sendLine('b');term.wait('never',Infinity);term.sendLine('wrong')`)
	readQuick(t, second, "b\r\n")
	b.StopQuick(a, a)
	if err := <-one; err != nil {
		t.Fatal(err)
	}
	if _, err := b.Exchange(id, "bad", 0); err == nil {
		t.Fatal("other tab unlocked")
	}
	if err := b.RunQuick(ctx, a, "new", quickJS(`term.sendLine('ok');term.wait('ready>',600000)`)); err != nil {
		t.Fatal(err)
	}
	readQuick(t, rx, "ok\r\n")
	b.StopQuick(id, id)
	if err := <-two; err != nil {
		t.Fatal(err)
	}
	if _, err := b.Exchange(id, "ok", 0); err != nil {
		t.Fatal(err)
	}
	readQuick(t, second, "ok")
}

func TestQuickNoCallQuota(t *testing.T) {
	b, id, rx, _ := quickFixture(t, "telnet")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := b.RunQuick(ctx, id, "many", quickJS(`for(let i=0;i<1050;i++) term.sleep(0); term.exec('ok',Infinity,'ready>')`)); err != nil {
		t.Fatal(err)
	}
	readQuick(t, rx, "ok\r\n")
}
