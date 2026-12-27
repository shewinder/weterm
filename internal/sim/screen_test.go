package sim

import "testing"

func TestScreenRevisionAndResize(t *testing.T) {
	var s Session
	if _, ok := s.CurrentScreen(); ok {
		t.Fatal("no initial screen expected")
	}
	n := s.Exchange("progress\r", 0).Revision
	v := Screen{Revision: n, Cols: 80, Rows: 2, CursorX: 4, CursorY: 1, Text: "\n界  "}
	if ack, err := s.Publish(v); err != nil || ack != n {
		t.Fatal(ack, err)
	}
	v.Cols = 120
	if _, err := s.Publish(v); err != nil {
		t.Fatal(err)
	}
	if got, ok := s.CurrentScreen(); !ok || got != v {
		t.Fatal(got, ok)
	}
	s.Tick()
	if _, ok := s.CurrentScreen(); ok {
		t.Fatal("outdated screen advertised as current")
	}
	next := v
	next.Revision = s.Exchange("", n).Revision
	if _, err := s.Publish(next); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish(v); err == nil {
		t.Fatal("accepted stale snapshot")
	}
	next.Revision++
	if _, err := s.Publish(next); err == nil {
		t.Fatal("accepted future revision")
	}
}
func TestScreenGeometry(t *testing.T) {
	var s Session
	for _, v := range []Screen{{}, {Rows: 1, Cols: 80, CursorY: 1}, {Rows: 2, Cols: 80, Text: "single row"}, {Rows: 1, Cols: 80, CursorX: 81}} {
		if _, err := s.Publish(v); err == nil {
			t.Fatalf("accepted %+v", v)
		}
	}
}
