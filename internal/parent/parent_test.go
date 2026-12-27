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

// fakeNet sends commands along the real path "hearthguard-agent ssh" → socket →
// agent, only without ssh in between. offline[host] = not reachable.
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
		return protocol.Status{}, errors.New("not reachable")
	}
	b, _ := json.Marshal(req)
	var out bytes.Buffer
	if err := agent.Forward(bytes.NewReader(b), &out, sock); err != nil {
		return protocol.Status{}, err
	}
	return protocol.DecodeStatus(out.Bytes())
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
	a1, s1 := newAgent(t, "device-a", clk)
	a2, s2 := newAgent(t, "device-b", clk)
	net := newNet(t, map[string]*agent.Agent{"pc-a": a1, "pc-b": a2})
	h, err := Open(filepath.Join(t.TempDir(), "household.json"), time.Local, net)
	if err != nil {
		t.Fatal(err)
	}
	h.Now = clk.Now
	h.GameLookup = func(string) (string, error) { return "Test Game", nil }

	// Before adding: no rules → nothing locked
	a1.Tick()
	if s1.Get().Locked {
		t.Fatal("locked without rules")
	}
	mia, _ := h.AddChild("Mia", 60)
	for _, host := range []string{"pc-a", "pc-b"} {
		if err := h.AddDevice(ctx, host, mia); err != nil {
			t.Fatal(host, err)
		}
	}
	// Both know the child's key and the other's address
	h.mu.Lock()
	key := h.d.Children[0].Key
	h.mu.Unlock()
	for ag, other := range map[*agent.Agent]string{a1: "pc-b", a2: "pc-a"} {
		pkt, hosts := ag.ReportForTest(protocol.PeerPort)
		if len(key) != 32 || len(hosts) == 0 || hosts[0] != other+":47474" { // followed by the reported IPs
			t.Fatalf("sync not set up: %d byte key, targets %v", len(key), hosts)
		}
		if _, err := protocol.OpenReport(key, pkt); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.AddDevice(ctx, "-oProxyCommand=evil", mia); err == nil {
		t.Fatal("address starting with - accepted")
	}

	// A: 40 min with a game, B: 15 min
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
		t.Fatalf("after sync left %d/%d, want 300 each (60−40−15 min)", r1, r2)
	}
	h.LookupGameNames()
	v := h.Children()[0]
	if v.UsedToday != 55*60 || v.Remaining != 300 || v.Games["Test Game"] != 40*60 {
		t.Fatalf("view: used %d, left %d, games %v", v.UsedToday, v.Remaining, v.Games)
	}

	// B plays the last 5 minutes → B locks immediately, A after the next sync
	s1.Do(func(s *agenttest.Sys) { s.Active = false })
	s2.Do(func(s *agenttest.Sys) { s.Active = true })
	clk.Add(5 * time.Minute)
	a1.Tick()
	a2.Tick()
	if g := s2.Get(); !g.Locked || g.Logouts != 1 {
		t.Fatalf("B not locked/logged out: %+v", g)
	}
	if s1.Get().Locked {
		t.Fatal("A already locked without a sync?")
	}
	h.SyncChild(ctx, mia)
	if !s1.Get().Locked {
		t.Fatal("A not locked after the sync")
	}

	// +30 min → both unlocked immediately
	if err := h.AddTime(ctx, mia, 30); err != nil {
		t.Fatal(err)
	}
	if s1.Get().Locked || s2.Get().Locked || a1.RemainingNow() != 1800 {
		t.Fatalf("bonus: locked %v/%v, left %d", s1.Get().Locked, s2.Get().Locked, a1.RemainingNow())
	}
	// syncing twice changes nothing (totals)
	h.SyncChild(ctx, mia)
	h.SyncChild(ctx, mia)
	if a1.RemainingNow() != 1800 {
		t.Fatal("syncing twice changed the time")
	}

	// Lock now → immediately; B is not reachable at that moment
	net.setOffline("pc-b", true)
	s1.Do(func(s *agenttest.Sys) { s.Active = true })
	if err := h.Block(ctx, mia); err == nil {
		t.Fatal("expected an error for an unreachable device")
	}
	if g := s1.Get(); !g.Locked || g.Logouts != 1 {
		t.Fatalf("A not locked immediately: %+v", g)
	}
	if d := h.Children()[0].Devices[1]; d.Err == "" {
		t.Fatal("error from B not recorded")
	}
	net.setOffline("pc-b", false)
	if err := h.Unblock(ctx, mia); err != nil || s1.Get().Locked || s2.Get().Locked {
		t.Fatal("Unlock", err)
	}

	// Shut down now → once, not repeated
	if err := h.Shutdown(ctx, "device-a", 0); err != nil {
		t.Fatal(err)
	}
	h.SyncChild(ctx, mia)
	if p := s1.Get().Poweroffs; p != 1 {
		t.Fatalf("shut down %d×", p)
	}
	if d := h.Children()[0].Devices[0]; d.ShutdownAt != nil {
		t.Fatalf("shutdown not completed: %+v", d)
	}

	// Load again: everything is saved
	h2, err := Open(h.Path, time.Local, net)
	if err != nil || len(h2.d.Devices) != 2 || h2.d.GameNames["570"] != "Test Game" {
		t.Fatal("household not saved", err)
	}
}

func TestRulesValidation(t *testing.T) {
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, &fakeNet{})
	id, _ := h.AddChild("Ben", 60)
	for _, c := range []struct {
		lim      int
		from, to string
	}{{-1, "", ""}, {2000, "", ""}, {60, "08:00", ""}, {60, "8 am", "20:00"}} {
		if err := h.SetRules(context.Background(), id, c.lim, c.from, c.to); err == nil {
			t.Errorf("%+v accepted", c)
		}
	}
	if _, err := h.AddChild("  ", 60); err == nil {
		t.Error("empty name accepted")
	}
}

func TestMoveAndRemoveDevice(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a1, s1 := newAgent(t, "device-a", clk)
	a2, _ := newAgent(t, "device-b", clk)
	net := newNet(t, map[string]*agent.Agent{"pc-a": a1, "pc-b": a2})
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, net)
	h.Now = clk.Now
	max, _ := h.AddChild("Max", 60)
	lena, _ := h.AddChild("Lena", 60)
	h.AddDevice(ctx, "pc-a", max)
	h.AddDevice(ctx, "pc-b", max)
	// same host name: the name is ambiguous, the address is not
	hostname, _ := os.Hostname() // both test agents run on this machine
	if _, err := h.FindDevice(hostname); err == nil {
		t.Fatal("ambiguous device name not detected")
	}
	if id, err := h.FindDevice("pc-b"); err != nil || id != "device-b" {
		t.Fatal("device not found by address", err)
	}
	s1.Do(func(s *agenttest.Sys) { s.Active = false })
	clk.Add(50 * time.Minute)
	a2.Tick() // Max plays 50 min on B, A is off
	h.AddTime(ctx, max, 30)
	if a1.RemainingNow() != 40*60 {
		t.Fatalf("A: left %d, want 40 min", a1.RemainingNow())
	}
	// A moves to Lena: Max's time and bonus must not count there
	if err := h.AddDevice(ctx, "pc-a", lena); err != nil {
		t.Fatal(err)
	}
	if r := a1.RemainingNow(); r != 3600 {
		t.Fatalf("after moving to Lena: left %d, want 3600", r)
	}
	// Lock, then remove → account free again, rules gone
	h.Block(ctx, lena)
	if !s1.Get().Locked {
		t.Fatal("not locked")
	}
	net.setOffline("pc-a", true)
	if err := h.RemoveDevice(ctx, "device-a", false); err == nil || len(h.Children()[1].Devices) != 1 {
		t.Fatal("unreachable device removed without force")
	}
	net.setOffline("pc-a", false)
	if err := h.RemoveDevice(ctx, "device-a", false); err != nil {
		t.Fatal(err)
	}
	if s1.Get().Locked || len(h.Children()[1].Devices) != 0 {
		t.Fatal("still locked or registered after removal")
	}
	a1.Tick()
	if s1.Get().Locked {
		t.Fatal("removed device locks again")
	}
	if _, err := h.FindChild("max"); err != nil {
		t.Fatal(err)
	}
	h.AddChild("MAX", 30)
	if _, err := h.FindChild("max"); err == nil {
		t.Fatal("ambiguous name not detected")
	}
}

// Two parent programs (e.g. app and terminal) on the same file.
func TestTwoParentProcesses(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a1, _ := newAgent(t, "device-a", clk)
	net := newNet(t, map[string]*agent.Agent{"pc-a": a1})
	path := filepath.Join(t.TempDir(), "h.json")
	app, _ := Open(path, time.Local, net)
	term, _ := Open(path, time.Local, net)
	app.Now, term.Now = clk.Now, clk.Now
	mia, _ := app.AddChild("Mia", 60)
	if err := term.AddDevice(ctx, "pc-a", mia); err != nil {
		t.Fatal("the terminal does not know the child from the app:", err)
	}
	term.AddTime(ctx, mia, 30)
	app.SyncAll(ctx) // the app did not have the extra time in memory
	if r := a1.RemainingNow(); r != 90*60 {
		t.Fatalf("extra time from the terminal lost: left %d", r)
	}
	if v := app.Children(); len(v) != 1 || len(v[0].Devices) != 1 || v[0].LimitToday != 90*60 {
		t.Fatalf("app view not up to date: %+v", v)
	}
	// The view is a copy: changing it does not change the household
	v := app.Children()
	v[0].Devices[0].Totals["x"] = 1
	if _, ok := app.Children()[0].Devices[0].Totals["x"]; ok {
		t.Fatal("the view shares data with the household")
	}
}

// Addresses swapped and state lost: nothing ends up on the wrong device, lost time does
// not come back.
func TestWrongDeviceAndLostState(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a1, _ := newAgent(t, "device-a", clk)
	a2, s2 := newAgent(t, "device-b", clk)
	net := newNet(t, map[string]*agent.Agent{"pc-a": a1, "pc-b": a2})
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, net)
	h.Now = clk.Now
	mia, _ := h.AddChild("Mia", 60)
	h.AddDevice(ctx, "pc-a", mia)
	clk.Add(50 * time.Minute)
	if err := h.SyncChild(ctx, mia); err != nil { // A reports 50 min
		t.Fatal(err)
	}
	// Mia's address suddenly points to Tom's PC (B, no rules yet)
	net.mu.Lock()
	net.sockets["pc-a"] = net.sockets["pc-b"]
	net.mu.Unlock()
	if err := h.Block(ctx, mia); err == nil || s2.Get().Locked {
		t.Fatalf("lock arrived at a foreign device (error: %v)", err)
	}
	// A loses its state (new state file, same device ID)
	a1b, _ := agenttest.NewAgent(t, "device-a", "", clk)
	net.mu.Lock()
	net.sockets["pc-a"] = filepath.Join(t.TempDir(), "new.sock")
	ln, _ := agent.Listen(net.sockets["pc-a"])
	net.mu.Unlock()
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go a1b.Serve(cctx, ln)
	h.Unblock(ctx, mia)
	if r := a1b.RemainingNow(); r != 10*60 {
		t.Fatalf("left %d after losing the state, want 600 (50 min already used)", r)
	}
}

// oldAgent imitates an agent before 0.3.0: it refuses commands with sync fields like the
// old strict JSON reader.
type oldAgent struct{ Transport }

func (o oldAgent) Call(ctx context.Context, host string, req protocol.Request) (protocol.Status, error) {
	if req.Desired != nil && (req.Desired.GroupKey != nil || req.Desired.PeerHosts != nil) {
		return protocol.Status{}, errors.New(`invalid command: json: unknown field "group_key"`)
	}
	return o.Transport.Call(ctx, host, req)
}

func TestOldAgentStillGetsRules(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a1, _ := newAgent(t, "old", clk)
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
		t.Fatalf("old agent did not get the rules: left %d", r)
	}
}

func TestUninstall(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a1, s1 := newAgent(t, "device-a", clk)
	a2, s2 := newAgent(t, "device-b", clk)
	a3, s3 := newAgent(t, "device-c", clk)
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
	if err := h.UninstallDevice(ctx, "device-a"); err != nil {
		t.Fatal(err)
	}
	if !removed(s1) || s1.Get().Locked || removed(s2) {
		t.Fatal("A not released/uninstalled, or B affected")
	}
	// Rules that were still on their way do not set up the PC again
	st := a1.Handle(protocol.Request{Seq: 1 << 60, DeviceID: "device-a", Desired: &protocol.Desired{BlockedDay: "2026-03-10"}})
	if !st.Uninstalling || s1.Get().Locked {
		t.Fatal("device accepts rules during the uninstall")
	}
	net.setOffline("pc-c", true)
	if err := h.UninstallAll(ctx); err == nil {
		t.Fatal("unreachable device not reported")
	}
	devs := h.Children()[0].Devices
	if !removed(s2) || removed(s3) || len(devs) != 1 || devs[0].ID != "device-c" {
		t.Fatalf("B should be gone, C should stay registered: %+v", devs)
	}
}

// oldNet: agent before 0.6.0 – ignores "uninstall" and only reports its state.
type oldNet struct{ *fakeNet }

func (n oldNet) Call(ctx context.Context, host string, req protocol.Request) (protocol.Status, error) {
	req.Uninstall = false
	return n.fakeNet.Call(ctx, host, req)
}

func TestUninstallOldAgent(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a1, _ := newAgent(t, "device-a", clk)
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, oldNet{newNet(t, map[string]*agent.Agent{"pc-a": a1})})
	h.Now = clk.Now
	mia, _ := h.AddChild("Mia", 60)
	h.AddDevice(ctx, "pc-a", mia)
	if err := h.UninstallDevice(ctx, "device-a"); err == nil || len(h.Children()[0].Devices) != 1 {
		t.Fatalf("old agent: expected an error, the device must stay (%v)", err)
	}
}
