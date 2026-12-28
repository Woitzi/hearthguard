package view

import (
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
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
		{child(2100, nil), "35 min left", OK},
		{child(600, nil), "10 min left", Low},
		{child(4000, nil), "1 h 6 min left", OK},
		{child(0, nil), "Time used up", Blocked},
		{child(0, func(v *parent.ChildView) { v.Blocked = true }), "Locked for today", Blocked},
		{child(0, func(v *parent.ChildView) { v.OutsideWindow = true }), "Outside allowed hours", Blocked},
	}
	for _, c := range cases {
		s := Child(c.v)
		if s.Headline != c.headline || s.Kind != c.kind {
			t.Errorf("%q/%d, want %q/%d", s.Headline, s.Kind, c.headline, c.kind)
		}
	}
	s := Child(child(600, func(v *parent.ChildView) {
		v.Rules.From, v.Rules.Until = "08:00", "20:00"
		v.Games = map[string]int{"Dota 2": 2400, "Minecraft": 600}
	}))
	if !strings.Contains(s.Detail, "(+30 today)") || !strings.Contains(s.Detail, "08:00–20:00") {
		t.Errorf("Detail: %s", s.Detail)
	}
	if s.Games != "Played today: Dota 2 40 min, Minecraft 10 min" {
		t.Errorf("games: %s", s.Games)
	}
}

func TestDeviceAndNotices(t *testing.T) {
	at := time.Date(2026, 3, 10, 20, 15, 0, 0, time.Local)
	on := parent.DeviceView{Device: parent.Device{ID: "d", Name: "PC", ShutdownAt: &at}, Game: "Dota 2",
		Status: &protocol.Status{Active: true, GameAppID: "570", ChildIsAdmin: true}}
	s := Device(on, time.Local)
	if s.Line != "playing Dota 2" || !s.Online || s.Warning == "" || s.Shutdown != "Shuts down at 20:15" {
		t.Errorf("%+v", s)
	}
	restart := on
	restart.Restart = true
	if s := Device(restart, time.Local); s.Shutdown != "Restarts at 20:15" {
		t.Errorf("%+v", s)
	}
	old := on
	old.Version = "0.6.0"
	if s := Device(old, time.Local); !strings.Contains(s.Warning, "Set up PC") {
		t.Errorf("no warning about the old agent: %+v", s)
	}
	off := on
	off.Err = "ssh: timeout"
	if s := Device(off, time.Local); s.Online || !strings.HasPrefix(s.Line, "not reachable") || s.Error == "" {
		t.Errorf("%+v", s)
	}

	prev := []parent.ChildView{child(60, func(v *parent.ChildView) { v.Devices = []parent.DeviceView{on} })}
	cur := []parent.ChildView{child(0, func(v *parent.ChildView) { v.Devices = []parent.DeviceView{off} })}
	n := Notices(prev, cur)
	if len(n) != 2 || n[0].Title != "Time is up" || n[1].Title != "Device not reachable" {
		t.Fatalf("%+v", n)
	}
	if m, ok := Merge(n); !ok || !strings.Contains(m.Text, "\n") {
		t.Fatalf("merged: %+v", m)
	}
	if len(Notices(cur, cur)) != 0 {
		t.Fatal("notice repeated")
	}
	if Layout(prev) != Layout(cur) || Layout(prev) == Layout(nil) {
		t.Fatal("layout identifier")
	}
}

func TestLoads(t *testing.T) {
	if Loads(nil) != nil {
		t.Fatal("without a measurement")
	}
	l := &protocol.Load{CPU: 23.4, GPU: -1, MemUsed: 6 << 30, MemTotal: 16 << 30}
	got := LoadLine(l)
	if got != "CPU 23 % · Memory 6.0 of 16.0 GB" {
		t.Fatalf("%q", got)
	}
}

func TestStorage(t *testing.T) {
	if Storage(nil) != nil || Storage(&protocol.SysInfo{}) != nil {
		t.Error("bar without values")
	}
	b := Storage(&protocol.SysInfo{DiskFree: 120e9, DiskTotal: 480e9})
	if len(b) != 1 || b[0] != (LoadBar{"Storage", 75, "360 of 480 GB used"}) {
		t.Errorf("%+v", b)
	}
}

func TestGerman(t *testing.T) {
	i18n.Use("de")
	defer i18n.Use("en")
	if s := Child(child(35*60, nil)); s.Headline != "Noch 35 Min" {
		t.Errorf("%+v", s)
	}
	if s := LoadLine(&protocol.Load{CPU: 23, GPU: -1, MemUsed: 6 << 30, MemTotal: 16 << 30}); s != "Prozessor 23 % · Arbeitsspeicher 6,0 von 16,0 GB" {
		t.Error(s)
	}
}

// With the screen time switched off a group is just its name.
func TestNoScreenTime(t *testing.T) {
	c := parent.ChildView{Child: parent.Child{Name: "Mia"}, NoScreenTime: true, Blocked: true}
	if s := Child(c); s != (ChildState{}) {
		t.Errorf("%+v", s)
	}
	if got := Tooltip([]parent.ChildView{c}); got != "Hearthguard\nMia" {
		t.Errorf("%q", got)
	}
}

func TestSize(t *testing.T) {
	for b, want := range map[float64]string{0: "0 B", 999: "999 B", 1000: "1.0 KB", 1536: "1.5 KB", 200 << 20: "200 MB", 15.3 * (1 << 30): "15.3 GB"} {
		if got := strings.Replace(Size(b), ",", ".", 1); got != want {
			t.Errorf("%v: %q, want %q", b, got, want)
		}
	}
}
