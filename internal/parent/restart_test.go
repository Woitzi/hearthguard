package parent

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/agent"
	"github.com/Woitzi/hearthguard/internal/agent/agenttest"
)

// Restart by timer: warns, restarts exactly once, can be cancelled, and a shutdown ordered
// afterwards is a shutdown again.
func TestRestart(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a, sys := newAgent(t, "pc", clk)
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, newNet(t, map[string]*agent.Agent{"pc": a}))
	h.Now = clk.Now
	mia, _ := h.AddChild("Mia", 300)
	if err := h.AddDevice(ctx, "pc", mia); err != nil {
		t.Fatal(err)
	}
	if err := h.Restart(ctx, "pc", 5); err != nil {
		t.Fatal(err)
	}
	if err := h.CancelShutdown(ctx, "pc"); err != nil {
		t.Fatal(err)
	}
	clk.Add(6 * time.Minute)
	a.Tick()
	if s := sys.Get(); s.Reboots+s.Poweroffs != 0 {
		t.Fatalf("not cancelled: %+v", s)
	}
	h.Restart(ctx, "pc", 5)
	clk.Add(5 * time.Minute)
	a.Tick()
	h.SyncAll(ctx)
	h.SyncAll(ctx)
	if s := sys.Get(); s.Reboots != 1 || s.Poweroffs != 0 {
		t.Fatalf("restarted %d×, shut down %d×", s.Reboots, s.Poweroffs)
	}
	if d := h.Children()[0].Devices[0]; d.ShutdownAt != nil {
		t.Fatalf("restart not completed: %+v", d)
	}
	clk.Add(time.Minute)
	h.Shutdown(ctx, "pc", 0)
	if s := sys.Get(); s.Reboots != 1 || s.Poweroffs != 1 {
		t.Fatalf("shutdown after a restart: restarted %d×, shut down %d×", s.Reboots, s.Poweroffs)
	}
	for range 100 { // notices are shown in the background
		if slices.Contains(sys.Get().Notes, "PC will restart soon") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("no warning: %v", sys.Get().Notes)
}

// Agents before 0.10.0 would shut down instead: refuse, and do not leave anything planned.
func TestOldAgentRestart(t *testing.T) {
	ctx := context.Background()
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, agent08{})
	mia, _ := h.AddChild("Mia", 60)
	if err := h.AddDevice(ctx, "pc", mia); err != nil {
		t.Fatal(err)
	}
	if err := h.Restart(ctx, "pc", 0); err == nil || !strings.Contains(err.Error(), "0.8.0") {
		t.Errorf("%v", err)
	}
	if d := h.Children()[0].Devices[0]; d.ShutdownAt != nil {
		t.Errorf("still planned: %+v", d)
	}
}
