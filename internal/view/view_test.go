package view

import (
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

func child(rem int, mod func(*parent.ChildView)) parent.ChildView {
	v := parent.ChildView{Child: parent.Child{ID: "k", Name: "Mia", Rules: protocol.ChildRules{LimitSeconds: 3600}},
		LimitToday: 5400, UsedToday: 5400 - rem, Remaining: rem, Games: map[string]int{}}
	if mod != nil {
		mod(&v)
	}
	return v
}

func TestChild(t *testing.T) {
	cases := []struct {
		v        parent.ChildView
		headline string
		kind     Kind
	}{
		{child(2100, nil), "Noch 35 Min", OK},
		{child(600, nil), "Noch 10 Min", Low},
		{child(4000, nil), "Noch 1 Std 6 Min", OK},
		{child(0, nil), "Zeit aufgebraucht", Blocked},
		{child(0, func(v *parent.ChildView) { v.Blocked = true }), "Für heute gesperrt", Blocked},
		{child(0, func(v *parent.ChildView) { v.OutsideWindow = true }), "Sperrzeit", Blocked},
	}
	for _, c := range cases {
		s := Child(c.v)
		if s.Headline != c.headline || s.Kind != c.kind {
			t.Errorf("%q/%d, erwartet %q/%d", s.Headline, s.Kind, c.headline, c.kind)
		}
	}
	s := Child(child(600, func(v *parent.ChildView) {
		v.Rules.From, v.Rules.Until = "08:00", "20:00"
		v.Games = map[string]int{"Dota 2": 2400, "Minecraft": 600}
	}))
	if !strings.Contains(s.Detail, "(+30 heute)") || !strings.Contains(s.Detail, "08:00–20:00") {
		t.Errorf("Detail: %s", s.Detail)
	}
	if s.Games != "Heute gespielt: Dota 2 40 Min, Minecraft 10 Min" {
		t.Errorf("Spiele: %s", s.Games)
	}
}

func TestDeviceAndNotices(t *testing.T) {
	at := time.Date(2026, 3, 10, 20, 15, 0, 0, time.Local)
	on := parent.DeviceView{Device: parent.Device{ID: "d", Name: "PC", ShutdownAt: &at}, Game: "Dota 2",
		Status: &protocol.Status{Active: true, GameAppID: "570", ChildIsAdmin: true}}
	s := Device(on, time.Local)
	if s.Line != "spielt Dota 2" || !s.Online || s.Warning == "" || s.Shutdown != "Geht aus um 20:15" {
		t.Errorf("%+v", s)
	}
	off := on
	off.Err = "ssh: Zeitüberschreitung"
	if s := Device(off, time.Local); s.Online || !strings.HasPrefix(s.Line, "nicht erreichbar") || s.Error == "" {
		t.Errorf("%+v", s)
	}

	prev := []parent.ChildView{child(60, func(v *parent.ChildView) { v.Devices = []parent.DeviceView{on} })}
	cur := []parent.ChildView{child(0, func(v *parent.ChildView) { v.Devices = []parent.DeviceView{off} })}
	n := Notices(prev, cur)
	if len(n) != 2 || n[0].Title != "Zeit ist um" || n[1].Title != "Gerät nicht erreichbar" {
		t.Fatalf("%+v", n)
	}
	if m, ok := Merge(n); !ok || !strings.Contains(m.Text, "\n") {
		t.Fatalf("zusammengefasst: %+v", m)
	}
	if len(Notices(cur, cur)) != 0 {
		t.Fatal("Meldung wiederholt")
	}
	if Layout(prev) != Layout(cur) || Layout(prev) == Layout(nil) {
		t.Fatal("Layout-Kennung")
	}
}

func TestLoads(t *testing.T) {
	if Loads(nil) != nil {
		t.Fatal("ohne Messung")
	}
	l := &protocol.Load{CPU: 23.4, GPU: -1, MemUsed: 6 << 30, MemTotal: 16 << 30}
	got := LoadLine(l)
	if got != "Prozessor 23 % · Arbeitsspeicher 6,0 von 16,0 GB" {
		t.Fatalf("%q", got)
	}
}
