package parent

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/agent"
	"github.com/Woitzi/hearthguard/internal/agent/agenttest"
)

// Switched off: a PC with the service must not keep enforcing limits nobody can see, and
// the stored rules come back when it is switched on again.
func TestScreenTimeOff(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a, sys := newAgent(t, "pc", clk)
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, newNet(t, map[string]*agent.Agent{"pc": a}))
	h.Now = clk.Now
	mia, _ := h.AddChild("Mia", 60)
	if err := h.AddDevice(ctx, "pc", mia); err != nil {
		t.Fatal(err)
	}
	if err := h.Block(ctx, mia); err != nil {
		t.Fatal(err)
	}
	a.Tick()
	if !sys.Get().Locked {
		t.Fatal("not locked with the screen time on")
	}
	h.ScreenTime = false
	if err := h.SyncAll(ctx); err != nil {
		t.Fatal(err)
	}
	a.Tick()
	if sys.Get().Locked {
		t.Error("still locked although the screen time is off")
	}
	if c := h.Children()[0]; !c.NoScreenTime || c.Blocked || !c.Rules.Office {
		t.Errorf("%+v", c)
	}
	if err := h.AddTime(ctx, mia, 5); !errors.Is(err, ErrScreenTimeOff) {
		t.Errorf("%v", err)
	}
	h.ScreenTime = true
	if c := h.Children()[0]; c.Rules.LimitSeconds != 3600 || c.Rules.Office {
		t.Errorf("rules lost: %+v", c.Rules)
	}
}
