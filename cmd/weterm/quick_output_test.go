package main

import (
	"strings"
	"testing"
	"time"
)

func TestQuickOutputWorker(t *testing.T) {
	b, id, rx, _ := quickFixture(t, "telnet")
	var got []QuickLogLine
	session := quickSession{ctx: t.Context(), t: b.network.lookup(id), print: func(level, text string) { got = append(got, QuickLogLine{Level: level, Text: text}) }}
	err := session.script(`
 term.log("hello", 2, true, {n:1}, [1,"中文"], null, undefined);
 const a={}; a.self=a;term.warn(a);
 term.error("not fatal");
 if(term.wait("ready>",1000).includes("hello")) throw Error("contaminated output");
 term.sendLine("after");
 term.log("结".repeat(20000));
 `, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got[0].Level != "log" || got[0].Text != `hello 2 true {"n":1} [1,"中文"] null undefined` || got[1].Level != "warn" || got[1].Text != "[无法序列化]" || got[2].Level != "error" || !strings.HasSuffix(got[3].Text, "[已截断]") {
		t.Fatalf("unexpected output: %d entries", len(got))
	}
	readQuick(t, rx, "after\r\n")
}

func TestQuickLogBatch(t *testing.T) {
	batches := make(chan []QuickLogLine, 3)
	b := quickLogBuffer{emit: func(lines []QuickLogLine) { batches <- lines }}
	b.append("warn", "start")
	select {
	case lines := <-batches:
		if len(lines) != 1 || lines[0].Text != "start" {
			t.Fatal(lines)
		}
	case <-time.After(time.Second):
		t.Fatal("batch delayed until script completion")
	}
	b.append("log", "end")
	b.flush()
	b.flush()
	if len(batches) != 1 || (<-batches)[0].Text != "end" {
		t.Fatal("lost or duplicated last batch")
	}
}

func TestQuickLogBurst(t *testing.T) {
	b, id, rx, _ := quickFixture(t, "telnet")
	lines := 0
	s := quickSession{ctx: t.Context(), t: b.network.lookup(id), print: func(string, string) { lines++ }}
	if err := s.script(`for(let i=0;i<1200;i++) term.log(i); term.sendLine("ok")`, nil); err != nil {
		t.Fatal(err)
	}
	if lines != 1200 {
		t.Fatalf("got %d lines", lines)
	}
	readQuick(t, rx, "ok\r\n")
}
