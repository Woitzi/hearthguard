package parent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/agent"
	"github.com/Woitzi/hearthguard/internal/agent/agenttest"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

// fakeNet schickt Befehle über den echten Weg „hearthguard-agent ssh“ →
// Socket → Agent, nur ohne ssh dazwischen. offline[host] = nicht erreichbar.
type fakeNet struct {
	mu      sync.Mutex
	sockets map[string]string
	offline map[string]bool
}

func newNet(t *testing.T, agents map[string]*agent.Agent) *fakeNet {
	n := &fakeNet{sockets: map[string]string{}, offline: map[string]bool{}}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	for host, a := range agents {
		sock := filepath.Join(t.TempDir(), "agent.sock")
		ln, err := agent.Listen(sock)
		if err != nil {
			t.Fatal(err)
		}
		go a.Serve(ctx, ln)
		n.sockets[host] = sock
	}
	return n
}

func (n *fakeNet) setOffline(host string, off bool) {
	n.mu.Lock()
	n.offline[host] = off
	n.mu.Unlock()
}

func (n *fakeNet) Call(_ context.Context, host string, req protocol.Request) (protocol.Status, error) {
	n.mu.Lock()
	sock, off := n.sockets[host], n.offline[host]
	n.mu.Unlock()
	if sock == "" || off {
		return protocol.Status{}, errors.New("nicht erreichbar")
	}
	b, _ := json.Marshal(req)
	var out bytes.Buffer
	if err := agent.Forward(bytes.NewReader(b), &out, sock); err != nil {
		return protocol.Status{}, err
	}
	return DecodeStatus(out.Bytes())
}

func at(hm string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02 15:04", "2026-03-10 "+hm, time.Local)
	return t
}

func newAgent(t *testing.T, id string, clk *agenttest.Clock) (*agent.Agent, *agenttest.Sys) {
	return agenttest.NewAgent(t, id, "", clk)
}

func TestTwoDevicesOneChild(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a1, s1 := newAgent(t, "geraet-a", clk)
	a2, s2 := newAgent(t, "geraet-b", clk)
	net := newNet(t, map[string]*agent.Agent{"pc-a": a1, "pc-b": a2})
	h, err := Open(filepath.Join(t.TempDir(), "household.json"), time.Local, net)
	if err != nil {
		t.Fatal(err)
	}
	h.Now = clk.Now
	h.GameLookup = func(string) (string, error) { return "Testspiel", nil }

	// Vor dem Hinzufügen: keine Regeln → nichts gesperrt
	a1.Tick()
	if s1.Get().Locked {
		t.Fatal("ohne Regeln gesperrt")
	}
	mia, _ := h.AddChild("Mia", 60)
	for _, host := range []string{"pc-a", "pc-b"} {
		if err := h.AddDevice(ctx, host, mia); err != nil {
			t.Fatal(host, err)
		}
	}
	// Schritt C: beide kennen Schlüssel des Kindes und Adresse des anderen
	h.mu.Lock()
	key := h.d.Children[0].Key
	h.mu.Unlock()
	for ag, other := range map[*agent.Agent]string{a1: "pc-b", a2: "pc-a"} {
		pkt, hosts := ag.ReportForTest(protocol.PeerPort)
		if len(key) != 32 || len(hosts) == 0 || hosts[0] != other+":47474" { // dahinter die gemeldeten IPs
			t.Fatalf("Abgleich nicht eingerichtet: %d Byte Schlüssel, Ziele %v", len(key), hosts)
		}
		if _, err := protocol.OpenReport(key, pkt); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.AddDevice(ctx, "-oProxyCommand=boese", mia); err == nil {
		t.Fatal("Adresse mit - am Anfang angenommen")
	}

	// A: 40 Min mit Spiel, B: 15 Min
	s1.Do(func(s *agenttest.Sys) { s.Game = "570" })
	clk.Add(15 * time.Minute)
	a1.Tick()
	a2.Tick()
	s2.Do(func(s *agenttest.Sys) { s.Active = false })
	clk.Add(25 * time.Minute)
	a1.Tick()
	a2.Tick()
	if err := h.SyncChild(ctx, mia); err != nil {
		t.Fatal(err)
	}
	if r1, r2 := a1.RemainingNow(), a2.RemainingNow(); r1 != 300 || r2 != 300 {
		t.Fatalf("nach Abgleich Rest %d/%d, erwartet je 300 (60−40−15 Min)", r1, r2)
	}
	h.LookupGameNames()
	v := h.Children()[0]
	if v.UsedToday != 55*60 || v.Remaining != 300 || v.Games["Testspiel"] != 40*60 {
		t.Fatalf("Ansicht: genutzt %d, Rest %d, Spiele %v", v.UsedToday, v.Remaining, v.Games)
	}

	// B spielt die letzten 5 Minuten → B sperrt sofort, A nach dem nächsten Abgleich
	s1.Do(func(s *agenttest.Sys) { s.Active = false })
	s2.Do(func(s *agenttest.Sys) { s.Active = true })
	clk.Add(5 * time.Minute)
	a1.Tick()
	a2.Tick()
	if g := s2.Get(); !g.Locked || g.Logouts != 1 {
		t.Fatalf("B nicht gesperrt/abgemeldet: %+v", g)
	}
	if s1.Get().Locked {
		t.Fatal("A ohne Abgleich schon gesperrt?")
	}
	h.SyncChild(ctx, mia)
	if !s1.Get().Locked {
		t.Fatal("A nach Abgleich nicht gesperrt")
	}

	// +30 Min → beide sofort frei
	if err := h.AddTime(ctx, mia, 30); err != nil {
		t.Fatal(err)
	}
	if s1.Get().Locked || s2.Get().Locked || a1.RemainingNow() != 1800 {
		t.Fatalf("Bonus: gesperrt %v/%v, Rest %d", s1.Get().Locked, s2.Get().Locked, a1.RemainingNow())
	}
	// doppelter Abgleich ändert nichts (Gesamtstände)
	h.SyncChild(ctx, mia)
	h.SyncChild(ctx, mia)
	if a1.RemainingNow() != 1800 {
		t.Fatal("doppelter Abgleich hat Zeit verändert")
	}

	// Jetzt sperren → sofort; B ist dabei nicht erreichbar
	net.setOffline("pc-b", true)
	s1.Do(func(s *agenttest.Sys) { s.Active = true })
	if err := h.Block(ctx, mia); err == nil {
		t.Fatal("Fehler für nicht erreichbares Gerät erwartet")
	}
	if g := s1.Get(); !g.Locked || g.Logouts != 1 {
		t.Fatalf("A nicht sofort gesperrt: %+v", g)
	}
	if d := h.Children()[0].Devices[1]; d.Err == "" {
		t.Fatal("Fehler von B nicht vermerkt")
	}
	net.setOffline("pc-b", false)
	if err := h.Unblock(ctx, mia); err != nil || s1.Get().Locked || s2.Get().Locked {
		t.Fatal("Freigeben", err)
	}

	// Ausschalten sofort → einmal, nicht wiederholt
	if err := h.Shutdown(ctx, "geraet-a", 0); err != nil {
		t.Fatal(err)
	}
	h.SyncChild(ctx, mia)
	if p := s1.Get().Poweroffs; p != 1 {
		t.Fatalf("ausgeschaltet %d×", p)
	}
	if d := h.Children()[0].Devices[0]; d.ShutdownAt != nil {
		t.Fatalf("Termin nicht erledigt: %+v", d)
	}

	// Neu laden: alles gespeichert
	h2, err := Open(h.Path, time.Local, net)
	if err != nil || len(h2.d.Devices) != 2 || h2.d.GameNames["570"] != "Testspiel" {
		t.Fatal("Haushalt nicht gespeichert", err)
	}
}

func TestRulesValidation(t *testing.T) {
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, &fakeNet{})
	id, _ := h.AddChild("Ben", 60)
	for _, c := range []struct {
		lim      int
		from, to string
	}{{-1, "", ""}, {2000, "", ""}, {60, "08:00", ""}, {60, "8 Uhr", "20:00"}} {
		if err := h.SetRules(context.Background(), id, c.lim, c.from, c.to); err == nil {
			t.Errorf("%+v angenommen", c)
		}
	}
	if _, err := h.AddChild("  ", 60); err == nil {
		t.Error("leerer Name angenommen")
	}
}

func TestMoveAndRemoveDevice(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a1, s1 := newAgent(t, "geraet-a", clk)
	a2, _ := newAgent(t, "geraet-b", clk)
	net := newNet(t, map[string]*agent.Agent{"pc-a": a1, "pc-b": a2})
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, net)
	h.Now = clk.Now
	max, _ := h.AddChild("Max", 60)
	lena, _ := h.AddChild("Lena", 60)
	h.AddDevice(ctx, "pc-a", max)
	h.AddDevice(ctx, "pc-b", max)
	// gleicher Rechnername: Name ist mehrdeutig, Adresse eindeutig
	hostname, _ := os.Hostname() // beide Test-Agenten laufen auf diesem Rechner
	if _, err := h.FindDevice(hostname); err == nil {
		t.Fatal("mehrdeutiger Gerätename nicht erkannt")
	}
	if id, err := h.FindDevice("pc-b"); err != nil || id != "geraet-b" {
		t.Fatal("Gerät über Adresse nicht gefunden", err)
	}
	s1.Do(func(s *agenttest.Sys) { s.Active = false })
	clk.Add(50 * time.Minute)
	a2.Tick() // Max spielt 50 Min an B, A ist aus
	h.AddTime(ctx, max, 30)
	if a1.RemainingNow() != 40*60 {
		t.Fatalf("A: Rest %d, erwartet 40 Min", a1.RemainingNow())
	}
	// A wechselt zu Lena: Max' Zeit und Bonus dürfen dort nicht zählen
	if err := h.AddDevice(ctx, "pc-a", lena); err != nil {
		t.Fatal(err)
	}
	if r := a1.RemainingNow(); r != 3600 {
		t.Fatalf("nach Wechsel zu Lena: Rest %d, erwartet 3600", r)
	}
	// Sperren, dann entfernen → Konto wieder frei, Regeln weg
	h.Block(ctx, lena)
	if !s1.Get().Locked {
		t.Fatal("nicht gesperrt")
	}
	net.setOffline("pc-a", true)
	if err := h.RemoveDevice(ctx, "geraet-a", false); err == nil || len(h.Children()[1].Devices) != 1 {
		t.Fatal("nicht erreichbares Gerät ohne Erzwingen entfernt")
	}
	net.setOffline("pc-a", false)
	if err := h.RemoveDevice(ctx, "geraet-a", false); err != nil {
		t.Fatal(err)
	}
	if s1.Get().Locked || len(h.Children()[1].Devices) != 0 {
		t.Fatal("nach Entfernen noch gesperrt oder eingetragen")
	}
	a1.Tick()
	if s1.Get().Locked {
		t.Fatal("entferntes Gerät sperrt wieder")
	}
	if _, err := h.FindChild("max"); err != nil {
		t.Fatal(err)
	}
	h.AddChild("MAX", 30)
	if _, err := h.FindChild("max"); err == nil {
		t.Fatal("mehrdeutiger Name nicht erkannt")
	}
}

// Zwei Eltern-Programme (z. B. App und Terminal) auf derselben Datei.
func TestTwoParentProcesses(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a1, _ := newAgent(t, "geraet-a", clk)
	net := newNet(t, map[string]*agent.Agent{"pc-a": a1})
	path := filepath.Join(t.TempDir(), "h.json")
	app, _ := Open(path, time.Local, net)
	term, _ := Open(path, time.Local, net)
	app.Now, term.Now = clk.Now, clk.Now
	mia, _ := app.AddChild("Mia", 60)
	if err := term.AddDevice(ctx, "pc-a", mia); err != nil {
		t.Fatal("Terminal kennt das Kind aus der App nicht:", err)
	}
	term.AddTime(ctx, mia, 30)
	app.SyncAll(ctx) // App hatte die Zusatzzeit nicht im Speicher
	if r := a1.RemainingNow(); r != 90*60 {
		t.Fatalf("Zusatzzeit vom Terminal verloren: Rest %d", r)
	}
	if v := app.Children(); len(v) != 1 || len(v[0].Devices) != 1 || v[0].LimitToday != 90*60 {
		t.Fatalf("App-Ansicht nicht aktuell: %+v", v)
	}
	// Ansicht ist eine Kopie: Ändern der Ansicht ändert den Haushalt nicht
	v := app.Children()
	v[0].Devices[0].Totals["x"] = 1
	if _, ok := app.Children()[0].Devices[0].Totals["x"]; ok {
		t.Fatal("Ansicht teilt sich Daten mit dem Haushalt")
	}
}

// Adressen getauscht und Zustand verloren: nichts landet beim falschen Gerät,
// verlorene Zeit kommt nicht zurück.
func TestWrongDeviceAndLostState(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a1, _ := newAgent(t, "geraet-a", clk)
	a2, s2 := newAgent(t, "geraet-b", clk)
	net := newNet(t, map[string]*agent.Agent{"pc-a": a1, "pc-b": a2})
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, net)
	h.Now = clk.Now
	mia, _ := h.AddChild("Mia", 60)
	h.AddDevice(ctx, "pc-a", mia)
	clk.Add(50 * time.Minute)
	if err := h.SyncChild(ctx, mia); err != nil { // A meldet 50 Min
		t.Fatal(err)
	}
	// Mias Adresse zeigt plötzlich auf Toms PC (B, noch ohne Regeln)
	net.mu.Lock()
	net.sockets["pc-a"] = net.sockets["pc-b"]
	net.mu.Unlock()
	if err := h.Block(ctx, mia); err == nil || s2.Get().Locked {
		t.Fatalf("Sperre bei fremdem Gerät angekommen (Fehler: %v)", err)
	}
	// A verliert seinen Zustand (neue Zustandsdatei, gleiche Geräte-ID)
	a1b, _ := agenttest.NewAgent(t, "geraet-a", "", clk)
	net.mu.Lock()
	net.sockets["pc-a"] = filepath.Join(t.TempDir(), "neu.sock")
	ln, _ := agent.Listen(net.sockets["pc-a"])
	net.mu.Unlock()
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go a1b.Serve(cctx, ln)
	h.Unblock(ctx, mia)
	if r := a1b.RemainingNow(); r != 10*60 {
		t.Fatalf("nach Zustandsverlust Rest %d, erwartet 600 (50 Min schon genutzt)", r)
	}
}

// oldAgent spielt einen Agenten vor 0.3.0: Befehle mit Abgleich-Feldern
// lehnt er ab wie der alte strenge JSON-Leser.
type oldAgent struct{ Transport }

func (o oldAgent) Call(ctx context.Context, host string, req protocol.Request) (protocol.Status, error) {
	if req.Desired != nil && (req.Desired.GroupKey != nil || req.Desired.PeerHosts != nil) {
		return protocol.Status{}, errors.New(`ungültiger Befehl: json: unknown field "group_key"`)
	}
	return o.Transport.Call(ctx, host, req)
}

func TestOldAgentStillGetsRules(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a1, _ := newAgent(t, "alt", clk)
	h, err := Open(filepath.Join(t.TempDir(), "household.json"), time.Local, oldAgent{newNet(t, map[string]*agent.Agent{"pc": a1})})
	if err != nil {
		t.Fatal(err)
	}
	h.Now = clk.Now
	mia, _ := h.AddChild("Mia", 30)
	if err := h.AddDevice(ctx, "pc", mia); err != nil {
		t.Fatal(err)
	}
	if r := a1.RemainingNow(); r != 1800 {
		t.Fatalf("alter Agent hat die Regeln nicht bekommen: Rest %d", r)
	}
}

func TestUninstall(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a1, s1 := newAgent(t, "geraet-a", clk)
	a2, s2 := newAgent(t, "geraet-b", clk)
	a3, s3 := newAgent(t, "geraet-c", clk)
	net := newNet(t, map[string]*agent.Agent{"pc-a": a1, "pc-b": a2, "pc-c": a3})
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, net)
	h.Now = clk.Now
	mia, _ := h.AddChild("Mia", 60)
	for _, host := range []string{"pc-a", "pc-b", "pc-c"} {
		if err := h.AddDevice(ctx, host, mia); err != nil {
			t.Fatal(err)
		}
	}
	h.Block(ctx, mia)
	removed := func(s *agenttest.Sys) (r bool) { s.Do(func(s *agenttest.Sys) { r = s.Removed }); return }
	if err := h.UninstallDevice(ctx, "geraet-a"); err != nil {
		t.Fatal(err)
	}
	if !removed(s1) || s1.Get().Locked || removed(s2) {
		t.Fatal("A nicht freigegeben/deinstalliert oder B betroffen")
	}
	// Regeln, die noch unterwegs waren, richten den PC nicht wieder ein
	st := a1.Handle(protocol.Request{Seq: 1 << 60, DeviceID: "geraet-a", Desired: &protocol.Desired{BlockedDay: "2026-03-10"}})
	if !st.Uninstalling || s1.Get().Locked {
		t.Fatal("Gerät nimmt während der Deinstallation Regeln an")
	}
	net.setOffline("pc-c", true)
	if err := h.UninstallAll(ctx); err == nil {
		t.Fatal("nicht erreichbares Gerät nicht gemeldet")
	}
	devs := h.Children()[0].Devices
	if !removed(s2) || removed(s3) || len(devs) != 1 || devs[0].ID != "geraet-c" {
		t.Fatalf("B soll weg sein, C eingetragen bleiben: %+v", devs)
	}
}

// oldNet: Agent vor 0.6.0 – ignoriert „uninstall“ und meldet nur den Stand.
type oldNet struct{ *fakeNet }

func (n oldNet) Call(ctx context.Context, host string, req protocol.Request) (protocol.Status, error) {
	req.Uninstall = false
	return n.fakeNet.Call(ctx, host, req)
}

func TestUninstallOldAgent(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a1, _ := newAgent(t, "geraet-a", clk)
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, oldNet{newNet(t, map[string]*agent.Agent{"pc-a": a1})})
	h.Now = clk.Now
	mia, _ := h.AddChild("Mia", 60)
	h.AddDevice(ctx, "pc-a", mia)
	if err := h.UninstallDevice(ctx, "geraet-a"); err == nil || len(h.Children()[0].Devices) != 1 {
		t.Fatalf("alter Agent: Fehler erwartet, Gerät muss bleiben (%v)", err)
	}
}
