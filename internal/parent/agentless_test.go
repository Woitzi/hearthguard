package parent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/agent"
	"github.com/Woitzi/hearthguard/internal/agent/agenttest"
	"github.com/Woitzi/hearthguard/internal/protocol"
	"github.com/Woitzi/hearthguard/internal/remote"
)

type noAgent struct{ t *testing.T }

func (n noAgent) Call(_ context.Context, host string, _ protocol.Request) (protocol.Status, error) {
	n.t.Errorf("asked the agent on %s, but none is installed there", host)
	return protocol.Status{}, errors.New("no agent")
}

func TestSSHDevice(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "h.json")
	h, _ := Open(path, time.Local, noAgent{t})
	var ran string
	down := false
	h.pc = func(d Device) remote.PC {
		return remote.PC{Shell: func(_ context.Context, s string) (string, string, error) {
			switch {
			case down:
				return "", "no route", errors.New("exit 255")
			case strings.Contains(s, "@@machine"):
				return "@@machine\n0123abc\n@@host\nlaptop\n@@users\nmia\n@@end\n", "", nil
			case strings.Contains(s, "updater power") && !strings.Contains(s, "pw="): // no helper there
				return "", "", exec.Command("sh", "-c", "exit 95").Run()
			case strings.Contains(s, "sudo -n shutdown"): // and no rule
				return "", "", exec.Command("sh", "-c", "exit 96").Run()
			case !strings.Contains(s, "pw="): // only asks which PC it is
				return "", "", nil
			case strings.Contains(s, "pw=''"):
				return "", "", exec.Command("sh", "-c", "exit 91").Run()
			case !strings.Contains(s, "pw='secret'"):
				return "", "", exec.Command("sh", "-c", "exit 92").Run()
			}
			ran = s
			return "", "", nil
		}}
	}
	mia, _ := h.AddChild("Mia", 60)
	id, err := h.AddSSHDevice(ctx, "pc", "boss", mia)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := h.AddSSHDevice(ctx, "pc2", "boss", mia); err != nil || again != id || len(h.Children()[0].Devices) != 1 {
		t.Errorf("the same PC was added twice: %v", err)
	}
	if err := h.SyncAll(ctx); err != nil {
		t.Fatal(err)
	}
	d := h.Children()[0].Devices[0]
	if d.Name != "laptop" || d.Status == nil || !d.NoTimeRules || strings.Contains(d.ID, "0123abc") {
		t.Errorf("%+v", d)
	}

	var need *PasswordError
	if err := h.Restart(ctx, id, 5); !errors.As(err, &need) || need.Wrong {
		t.Fatalf("no question for the password: %v", err)
	}
	h.SetPassword(id, "nope")
	if err := h.Restart(ctx, id, 5); !errors.As(err, &need) || !need.Wrong {
		t.Fatalf("wrong password: %v", err)
	}
	h.SetPassword(id, "secret")
	if err := h.Restart(ctx, id, 5); err != nil || !strings.Contains(ran, "power reboot 5 ") {
		t.Errorf("%v %s", err, ran)
	}
	if err := h.ShutdownGroup(ctx, mia, 7); err != nil || !strings.Contains(ran, "power poweroff 7 ") {
		t.Errorf("group: %v %s", err, ran)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "secret") || strings.Contains(string(b), "0123abc") {
		t.Error("password or machine ID saved")
	}

	if err := h.EmergencyOff(ctx, id, true); !errors.Is(err, ErrAgentless) {
		t.Errorf("%v", err)
	}
	down = true
	h.PollLoad(ctx, id)
	if e := h.Children()[0].Devices[0].Err; e != "" {
		t.Errorf("one failed load query counts as unreachable: %s", e)
	}
	if err := h.SyncAll(ctx); err == nil || h.Children()[0].Devices[0].Err == "" {
		t.Errorf("unreachable PC not shown: %v", err)
	}
	past := time.Now().Add(-5 * time.Minute)
	h.change(func() error { h.device(id).ShutdownAt = &past; return nil })
	h.SyncAll(ctx)
	if h.Children()[0].Devices[0].ShutdownAt != nil {
		t.Error("still announces a shutdown that is over")
	}
	if err := h.RemoveDevice(ctx, id, false); err != nil { // works even if it is off
		t.Errorf("%v", err)
	}
}

// "Set up PC" on a PC that was managed over SSH only: one entry, the admin account is kept.
func TestSSHDeviceGetsService(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a, _ := newAgent(t, "pc", clk)
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, newNet(t, map[string]*agent.Agent{"pc": a}))
	h.Now = clk.Now
	h.pc = func(Device) remote.PC {
		return remote.PC{Shell: func(context.Context, string) (string, string, error) {
			return "@@machine\n0123abc\n@@host\nlaptop\n@@end\n", "", nil
		}}
	}
	mia, _ := h.AddChild("Mia", 60)
	if _, err := h.AddSSHDevice(ctx, "pc", "boss", mia); err != nil {
		t.Fatal(err)
	}
	if err := h.AddDevice(ctx, "pc", mia); err != nil {
		t.Fatal(err)
	}
	if d := h.Children()[0].Devices; len(d) != 1 || d[0].SSH || d[0].Admin != "boss" {
		t.Errorf("%+v", d)
	}
	if _, err := h.AddSSHDevice(ctx, "pc", "boss", mia); err == nil {
		t.Error("PC with the service added again over SSH")
	}
}

func TestEditDevice(t *testing.T) {
	ctx := context.Background()
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, noAgent{t})
	machine := "0123abc"
	h.pc = func(Device) remote.PC {
		return remote.PC{Shell: func(_ context.Context, script string) (string, string, error) {
			sum := sha256.Sum256([]byte("hearthguard:" + machine))
			if strings.Contains(script, "sha256sum") && !strings.Contains(script, hex.EncodeToString(sum[:9])) {
				return "", "", exec.Command("sh", "-c", "exit 93").Run()
			}
			return "@@machine\n" + machine + "\n@@host\nlaptop\n@@end\n", "", nil
		}}
	}
	a, _ := h.AddOffice("A")
	b, _ := h.AddOffice("B")
	id, err := h.AddSSHDevice(ctx, "pc", "boss", a)
	if err != nil {
		t.Fatal(err)
	}
	h.SetPassword(id, "secret")
	if err := h.EditDevice(id, " Living room ", "pc2", "chef", b); err != nil {
		t.Fatal(err)
	}
	d := h.Children()[1].Devices[0]
	if d.Name != "Living room" || d.Host != "pc2" || d.Admin != "chef" || h.passwords[id] != "" {
		t.Errorf("%+v", d.Device)
	}
	for _, bad := range [][2]string{{"-oProxyCommand=x", "boss"}, {"pc", "a b"}, {"", "boss"}, {"pc", ""}} {
		if err := h.EditDevice(id, "x", bad[0], bad[1], b); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	machine = "another" // the router gave the address to a different PC
	if err := h.SyncAll(ctx); !errors.Is(err, remote.ErrOtherPC) {
		t.Error("a different PC was accepted")
	}
	if h.RenameChild(a, " ") == nil || h.RenameChild(a, "Family") != nil || h.Children()[0].Name != "Family" {
		t.Error("rename")
	}
}
