package agent_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/agent"
	"github.com/Woitzi/hearthguard/internal/agent/agenttest"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

func at(day, hm string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02 15:04", day+" "+hm, time.Local)
	return t
}

func newAgent(t *testing.T, clk *agenttest.Clock, state string) (*agent.Agent, *agenttest.Sys) {
	return agenttest.NewAgent(t, "dev", state, clk)
}

// want: Soll-Zustand mit Eltern-Zeit jetzt.
func want(clk *agenttest.Clock, d protocol.Desired) protocol.Request {
	d.ParentTime = clk.Now()
	return protocol.Request{Seq: clk.Now().UnixMilli(), Desired: &d}
}

// Eltern-PC aus: Regeln gelten weiter – Sperrzeit, neuer Tag, verfallener Termin.
func TestOfflineAndClock(t *testing.T) {
	clk := agenttest.NewClock(at("2026-03-10", "15:00"))
	state := filepath.Join(t.TempDir(), "state.json")
	a, sys := newAgent(t, clk, state)
	off := at("2026-03-10", "19:00")
	a.Handle(want(clk, protocol.Desired{ShutdownAt: &off,
		Rules: protocol.ChildRules{LimitSeconds: 3600, From: "08:00", Until: "20:00"}}))

	clk.Add(30 * time.Minute)
	a.Tick()
	if r := a.RemainingNow(); r != 1800 {
		t.Fatalf("Rest %d, erwartet 1800", r)
	}
	// Kind stellt die PC-Uhr einen Tag vor – im selben Systemlauf ohne Wirkung
	a.Now = func() time.Time { return clk.Now().Add(24 * time.Hour) }
	clk.Add(time.Minute)
	a.Tick()
	if r := a.RemainingNow(); r != 1740 {
		t.Fatalf("Uhr vorgestellt: Rest %d, erwartet 1740", r)
	}
	a.Now = clk.Now
	sys.Do(func(s *agenttest.Sys) { s.Active = false })

	// PC über Nacht aus, Neustart am nächsten Morgen (neuer Systemlauf)
	clk.Set(at("2026-03-11", "06:30"))
	a2, sys2 := newAgent(t, clk, state)
	sys2.Do(func(s *agenttest.Sys) { s.Boot = "lauf2" })
	a2.Tick()
	if g := sys2.Get(); !g.Locked || g.Poweroffs != 0 {
		t.Fatalf("06:30: gesperrt %v, ausgeschaltet %d (Termin 19:00 von gestern muss verfallen)", g.Locked, g.Poweroffs)
	}
	clk.Set(at("2026-03-11", "08:30"))
	a2.Tick()
	if g := sys2.Get(); g.Locked || a2.RemainingNow() != 3600 {
		t.Fatalf("08:30: gesperrt %v, Rest %d (neuer Tag → volles Limit)", g.Locked, a2.RemainingNow())
	}
	clk.Set(at("2026-03-11", "20:01"))
	a2.Tick()
	if !sys2.Get().Locked {
		t.Fatal("20:01: Sperrzeit greift nicht")
	}
}

func TestPeersAndStaleRequests(t *testing.T) {
	clk := agenttest.NewClock(at("2026-03-10", "15:00"))
	a, sys := newAgent(t, clk, "")
	sys.Do(func(s *agenttest.Sys) { s.Active = false }) // zählt hier nicht mit
	day := "2026-03-10"
	rules := protocol.ChildRules{LimitSeconds: 3600}
	a.Handle(want(clk, protocol.Desired{Rules: rules, Peers: map[string]map[string]int{"b": {day: 1200}}}))
	old := want(clk, protocol.Desired{Rules: rules, BlockedDay: day}) // „sperren“ …
	clk.Add(time.Second)
	a.Handle(want(clk, protocol.Desired{Rules: rules, Peers: map[string]map[string]int{"b": {day: 600}, "dev": {day: 9999}}}))
	if r := a.RemainingNow(); r != 2400 {
		t.Fatalf("Rest %d – alter Peer-Stand oder eigener Eintrag zählte", r)
	}
	a.Handle(old) // … kommt verspätet nach einem neueren Befehl an
	if sys.Get().Locked {
		t.Fatal("veralteter Befehl übernommen")
	}
	late := want(clk, protocol.Desired{Rules: rules, BlockedDay: day})
	late.Seq += 10 // war schon unterwegs, kommt nach der Freigabe an
	if st := a.Handle(protocol.Request{Seq: late.Seq + 1, Release: true}); st.Stale {
		t.Fatal("Freigabe verworfen")
	}
	if st := a.Handle(late); !st.Stale || sys.Get().Locked {
		t.Fatal("Befehl von vor der Freigabe hat das Gerät wieder eingerichtet")
	}
}

func TestSaveOnlyOncePerMinuteForCounters(t *testing.T) {
	clk := agenttest.NewClock(at("2026-03-10", "15:00"))
	state := filepath.Join(t.TempDir(), "s.json")
	a, _ := newAgent(t, clk, state)
	a.Handle(want(clk, protocol.Desired{Rules: protocol.ChildRules{LimitSeconds: 3600}}))
	fi, _ := os.Stat(state)
	for range 3 { // nur Zähler ändern sich
		clk.Add(15 * time.Second)
		a.Tick()
	}
	if fi2, _ := os.Stat(state); !fi2.ModTime().Equal(fi.ModTime()) {
		t.Fatal("reine Zähleränderung sofort geschrieben")
	}
	clk.Add(time.Minute)
	a.Tick()
	if fi2, _ := os.Stat(state); fi2.ModTime().Equal(fi.ModTime()) {
		t.Fatal("nach einer Minute nicht geschrieben")
	}
}

func TestSocket(t *testing.T) {
	clk := agenttest.NewClock(at("2026-03-10", "15:00"))
	a, sys := newAgent(t, clk, filepath.Join(t.TempDir(), "s.json"))
	sock := filepath.Join(t.TempDir(), "run", "agent.sock")
	ln, err := agent.Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(sock); fi.Mode().Perm() != 0o600 {
		t.Fatalf("Socket-Rechte %v", fi.Mode().Perm())
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Serve(ctx, ln)

	var out bytes.Buffer
	if err := agent.Forward(strings.NewReader(""), &out, sock); err != nil {
		t.Fatal(err)
	}
	var st protocol.Status
	if err := json.Unmarshal(out.Bytes(), &st); err != nil || st.DeviceID != "dev" || st.Locked {
		t.Fatalf("Stand: %+v %v", st, err)
	}
	day := "2026-03-10"
	out.Reset()
	agent.Forward(strings.NewReader(`{"desired":{"parent_time":"2026-03-10T15:00:00+01:00","rules":{"limit_seconds":600},"blocked_day":"`+day+`"}}`), &out, sock)
	if !sys.Get().Locked {
		t.Fatal("Sperre über Socket nicht sofort gesetzt")
	}
	out.Reset()
	// unbekannte Felder (neuere Eltern-App) werden ignoriert, kaputtes JSON nicht
	agent.Forward(strings.NewReader(`{"neu_in_spaeterer_version":1}`), &out, sock)
	st = protocol.Status{}
	if json.Unmarshal(out.Bytes(), &st); st.Error != "" || st.DeviceID != "dev" {
		t.Fatalf("unbekanntes Feld nicht ignoriert: %s", out.String())
	}
	out.Reset()
	agent.Forward(strings.NewReader(`{"desired":`), &out, sock)
	st = protocol.Status{}
	if json.Unmarshal(out.Bytes(), &st); !strings.Contains(st.Error, "ungültiger Befehl") {
		t.Fatalf("kaputter Befehl angenommen: %s", out.String())
	}
	if err := agent.Forward(strings.NewReader(strings.Repeat(" ", 70<<10)), &out, sock); err == nil {
		t.Fatal("zu großer Befehl angenommen")
	}
}

func TestSetup(t *testing.T) {
	me, _ := user.Current()
	root := t.TempDir()
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGVsdGVybi1zY2hsdWVzc2VsLXRlc3QtMTIzNDU2Nzg5 eltern@pc"
	ak := filepath.Join(root, "root", ".ssh", "authorized_keys")
	os.MkdirAll(filepath.Dir(ak), 0o700)
	os.WriteFile(ak, []byte("ssh-ed25519 AAAAandererSchluessel admin\n"+key+"\n"), 0o600)
	var ran []string
	o := agent.SetupOptions{User: me.Username, Key: key, Root: root,
		Run: func(n string, a ...string) error { ran = append(ran, n+" "+strings.Join(a, " ")); return nil }}
	if err := agent.Setup(o); err != nil {
		t.Fatal(err)
	}
	var cfg agent.Config
	b, _ := os.ReadFile(filepath.Join(root, agent.ConfigPath))
	json.Unmarshal(b, &cfg)
	if err := agent.Setup(o); err != nil { // zweimal einrichten
		t.Fatal(err)
	}
	var cfg2 agent.Config
	b, _ = os.ReadFile(filepath.Join(root, agent.ConfigPath))
	json.Unmarshal(b, &cfg2)
	if cfg.DeviceID == "" || cfg.DeviceID != cfg2.DeviceID || cfg2.User != me.Username {
		t.Fatalf("Geräte-ID: %q → %q", cfg.DeviceID, cfg2.DeviceID)
	}
	// Konto wechseln: altes entsperren, neue Geräte-ID
	cfg2.User = "altes-konto"
	b, _ = json.Marshal(cfg2)
	os.WriteFile(filepath.Join(root, agent.ConfigPath), b, 0o600)
	ran = nil
	agent.Setup(o)
	var cfg3 agent.Config
	b, _ = os.ReadFile(filepath.Join(root, agent.ConfigPath))
	json.Unmarshal(b, &cfg3)
	if cfg3.DeviceID == cfg2.DeviceID || !strings.Contains(strings.Join(ran, "\n"), "usermod --expiredate  altes-konto") {
		t.Fatalf("Kontowechsel: ID %q, Befehle %v", cfg3.DeviceID, ran)
	}
	keys, _ := os.ReadFile(ak)
	want := `command="/usr/local/bin/hearthguard-agent ssh",restrict ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGVsdGVybi1zY2hsdWVzc2VsLXRlc3QtMTIzNDU2Nzg5 hearthguard-eltern`
	if got := string(keys); got != "ssh-ed25519 AAAAandererSchluessel admin\n"+want+"\n" {
		t.Fatalf("authorized_keys:\n%s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "/etc/ssh/sshd_config.d/00-hearthguard.conf")); !strings.Contains(string(b), "forced-commands-only") {
		t.Fatal("sshd-Einstellung fehlt")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "/etc/systemd/system/hearthguard-agent.service")); !strings.Contains(string(b), "RuntimeDirectory=hearthguard") {
		t.Fatal("Dienstdatei fehlt")
	}
	if !strings.Contains(strings.Join(ran, "\n"), "sshd -t") {
		t.Fatalf("sshd-Prüfung fehlt: %v", ran)
	}
	for _, bad := range []string{"", "ssh-ed25519", "ssh-dss AAAA", `ssh-ed25519 AAAA" x`, "ssh-ed25519 AAAA\nssh-rsa BBBB", "ssh-ed25519 !!!"} {
		o.Key = bad
		if err := agent.Setup(o); err == nil {
			t.Errorf("Schlüssel %q angenommen", bad)
		}
	}
}

func TestUninstallResumesAfterReboot(t *testing.T) {
	clk := agenttest.NewClock(time.Now())
	state := filepath.Join(t.TempDir(), "state.json")
	a, first := agenttest.NewAgent(t, "geraet-a", state, clk)
	if st := a.Handle(protocol.Request{Seq: 1, DeviceID: "geraet-a", Uninstall: true}); !st.Uninstalling {
		t.Fatal("nicht bestätigt")
	}
	first.Do(func(s *agenttest.Sys) { s.Removed = false }) // erster Versuch gescheitert
	if st := a.Handle(protocol.Request{Seq: 2, DeviceID: "geraet-a", Uninstall: true}); !st.Uninstalling || !first.Get().Removed {
		t.Error("Wiederholen startet die Deinstallation nicht erneut")
	}
	b, sys := agenttest.NewAgent(t, "geraet-a", state, clk) // PC war zwischendurch aus
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	b.Run(ctx)
	sys.Do(func(s *agenttest.Sys) {
		if !s.Removed {
			t.Error("Deinstallation nach Neustart nicht fortgesetzt")
		}
	})
}
