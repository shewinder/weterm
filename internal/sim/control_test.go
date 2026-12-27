package sim

import (
	"strings"
	"testing"
)

func TestOneShotOffer(t *testing.T) {
	var m Manager
	id := m.Create()
	a, b := m.NewClient(), m.NewClient()
	name, _ := a.Visible()
	m.Exchange(id, "echo retained\r", 0)
	if a.Claim(id) == nil {
		t.Fatal("implicit grant")
	}
	if err := m.Control(id, "offer", name); err != nil {
		t.Fatal(err)
	}
	if _, tabs := b.Visible(); len(tabs) != 0 || b.Claim(id) == nil {
		t.Fatal("stolen offer")
	}
	if err := a.Claim(id); err != nil {
		t.Fatal(err)
	}
	if a.Close(id) == nil {
		t.Fatal("borrower deleted desktop tab")
	}
	if _, err := m.Exchange(id, "help\r", 0); err == nil {
		t.Fatal("concurrent manual input")
	}
	_, unlock, err := a.Begin(id, "status\r", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Control(id, "pause", name); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = a.Read(id, 0, true); err == nil {
		t.Fatal("paused observation still valid")
	}
	if m.Control(id, "resume", name) == nil {
		t.Fatal("old observation resurrected")
	}
	unlock()
	if _, _, err = a.Begin(id, "help\r", nil); err == nil {
		t.Fatal("pause failed")
	}
	if err = m.Control(id, "resume", name); err != nil {
		t.Fatal(err)
	}
	if err = m.Control(id, "recall", name); err != nil {
		t.Fatal(err)
	}
	if a.Claim(id) == nil {
		t.Fatal("reusable offer")
	}
	out, err := m.Exchange(id, "echo manual\r", 0)
	if err != nil || !strings.Contains(out.Output, "retained") || !strings.Contains(out.Output, "SIMULATED") || !strings.Contains(out.Output, "manual") {
		t.Fatal(out, err)
	}
}
func TestDisconnectCancelsOfferAndLoan(t *testing.T) {
	var m Manager
	a := m.NewClient()
	name, _ := a.Visible()
	x, y := m.Create(), m.Create()
	for _, id := range []string{x, y} {
		if err := m.Control(id, "offer", name); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Claim(x); err != nil {
		t.Fatal(err)
	}
	a.Detach()
	if len(m.Peers()) != 0 {
		t.Fatal("client retained")
	}
	for _, v := range m.Tabs() {
		if v.Managed || v.Offered || v.Peer != "" {
			t.Fatal(v)
		}
	}
	b := m.NewClient()
	if b.Claim(y) == nil || a.Claim(x) == nil {
		t.Fatal("stale loan")
	}
}
