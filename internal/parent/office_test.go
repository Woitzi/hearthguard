package parent

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/agent"
	"github.com/Woitzi/hearthguard/internal/agent/agenttest"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

// Office group: no time rules, no usage times (also none from before); shutdown for all.
func TestOfficeGroup(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a, sys := newAgent(t, "pc1", clk)
	b, sysB := newAgent(t, "pc2", clk)
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, newNet(t, map[string]*agent.Agent{"pc1": a, "pc2": b}))
	h.Now = clk.Now
	mia, _ := h.AddChild("Mia", 60)
	office, err := h.AddOffice("Accounting")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.AddDevice(ctx, "pc1", mia); err != nil {
		t.Fatal(err)
	}
	clk.Add(30 * time.Minute)
	h.SyncAll(ctx)
	for _, host := range []string{"pc1", "pc2"} { // pc1 moves from home to the office
		if err := h.AddDevice(ctx, host, office); err != nil {
			t.Fatal(err)
		}
	}
	clk.Add(5 * time.Hour)
	if err := h.SyncAll(ctx); err != nil {
		t.Fatal(err)
	}
	c := h.Children()[1]
	if c.UsedToday != 0 || len(c.Games) != 0 || c.Remaining == 0 || sys.Get().Locked {
		t.Fatalf("%+v", c)
	}
	for _, d := range c.Devices {
		if len(d.Totals) != 0 || len(d.Status.Totals) != 0 || d.PeerWarning != "" {
			t.Errorf("usage times recorded: %+v", d)
		}
	}
	if h.SetRules(ctx, office, 60, "", "") == nil || h.AddTime(ctx, office, 15) == nil || h.Block(ctx, office) == nil {
		t.Error("time rules possible in the office")
	}
	if err := h.ShutdownGroup(ctx, office, 0); err != nil {
		t.Fatal(err)
	}
	if sys.Get().Poweroffs != 1 || sysB.Get().Poweroffs != 1 {
		t.Error("not all switched off")
	}
}

func TestEmergencyOff(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a, sys := newAgent(t, "pc1", clk)
	b, sysB := newAgent(t, "pc2", clk)
	net := newNet(t, map[string]*agent.Agent{"pc1": a, "pc2": b})
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, net)
	h.Now = clk.Now
	if h.EmergencyOffAll(ctx, true) == nil {
		t.Error("success without any PC")
	}
	mia, _ := h.AddChild("Mia", 0)
	h.AddDevice(ctx, "pc1", mia)
	h.AddDevice(ctx, "pc2", mia)
	if !sys.Get().Locked || !sysB.Get().Locked {
		t.Fatal("not locked")
	}
	net.setOffline("pc2", true)
	err := h.EmergencyOffAll(ctx, true)
	if err == nil || !strings.Contains(err.Error(), "sudo hearthguard-agent emergency-off") {
		t.Errorf("no hint for the unreachable PC: %v", err)
	}
	h.SyncAll(ctx)
	if sys.Get().Locked || !h.Children()[0].Devices[0].Status.EmergencyOff {
		t.Error("emergency off has no effect or does not last")
	}
	if err := h.EmergencyOff(ctx, "pc1", false); err != nil || !sys.Get().Locked {
		t.Errorf("not switched on again: %v", err)
	}
}

// Agents before 0.9.0 ignore the new fields: say so instead of pretending it worked, and do
// not let them record usage times in an office.
func TestOldAgentOfficeAndEmergency(t *testing.T) {
	ctx := context.Background()
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, agent08{})
	mia, _ := h.AddChild("Mia", 60)
	office, _ := h.AddOffice("Accounting")
	if err := h.AddDevice(ctx, "pc", office); err == nil {
		t.Error("old agent accepted in the office")
	}
	if err := h.AddDevice(ctx, "pc", mia); err != nil {
		t.Fatal(err)
	}
	if err := h.EmergencyOff(ctx, "pc", true); err == nil || !strings.Contains(err.Error(), "0.8.0") {
		t.Errorf("%v", err)
	}
}

type agent08 struct{}

func (agent08) Call(context.Context, string, protocol.Request) (protocol.Status, error) {
	return protocol.Status{DeviceID: "pc", Version: "0.8.0"}, nil
}
