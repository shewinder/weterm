package sim

import (
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestManagerIsolation(t *testing.T) {
	var m Manager
	a, b := m.Create(), m.Create()
	if !slices.Equal(m.List(), []string{a, b}) {
		t.Fatal("creation order lost")
	}
	first, err := m.Exchange(a, "progress\r", 0)
	if err != nil || !strings.Contains(first.Output, a) {
		t.Fatal(first, err)
	}
	second, err := m.Exchange(b, "echo pending", 0)
	if err != nil || !strings.Contains(second.Output, b) {
		t.Fatal(second, err)
	}
	grid := Screen{Rows: 1, Cols: 80, Revision: second.Revision, Text: "pending"}
	if _, err := m.Publish(b, grid); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if changed := m.Tick(); !slices.Equal(changed, []string{a}) {
			t.Fatalf("unexpected changed sessions: %v", changed)
		}
	}
	if v, ok := m.CurrentScreen(b); !ok || v != grid {
		t.Fatal("background ticks invalidated unrelated screen", v)
	}
	if _, ok := m.CurrentScreen(a); ok {
		t.Fatal("screen leaked across sessions")
	}
	delta, err := m.Exchange(b, "\r", second.Revision)
	if err != nil || !strings.HasPrefix(delta.Output, "\r\npending\r\n") || strings.Contains(delta.Output, "Progress") {
		t.Fatal(delta, err)
	}
}

func TestManagerRejectsClosedID(t *testing.T) {
	var m Manager
	id := m.Create()
	if _, err := m.Exchange(id, "progress\r", 0); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(id); err != nil {
		t.Fatal(err)
	}
	next := m.Create()
	if next == id || m.Close(id) == nil || len(m.Tick()) != 0 {
		t.Fatal("closed session still reachable")
	}
	if _, err := m.Exchange(id, "echo late\r", 0); err == nil {
		t.Fatal("accepted stale input")
	}
	if _, err := m.Publish(id, Screen{Cols: 80, Rows: 1}); err == nil {
		t.Fatal("accepted stale screen")
	}
	if v, err := m.Exchange(next, "", 0); err != nil || strings.Contains(v.Output, "late") {
		t.Fatal(v, err)
	}
}

func TestManagerParallelLifecycle(t *testing.T) {
	var m Manager
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			id := m.Create()
			out, err := m.Exchange(id, "echo "+id+"\r", 0)
			if err != nil || !strings.Contains(out.Output, "\r\n"+id+"\r\n") {
				t.Errorf("%s: %v %v", id, out, err)
			}
			m.Tick()
			if err := m.Close(id); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if len(m.List()) != 0 {
		t.Fatal("live sessions after close")
	}
}
