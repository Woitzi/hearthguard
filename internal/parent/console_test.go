package parent

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/agent"
	"github.com/Woitzi/hearthguard/internal/agent/agenttest"
)

func TestConsole(t *testing.T) {
	clk := agenttest.NewClock(at("15:00"))
	a1, _ := newAgent(t, "device-a", clk)
	h, err := Open(filepath.Join(t.TempDir(), "household.json"), time.Local,
		newNet(t, map[string]*agent.Agent{"pc-a": a1}))
	if err != nil {
		t.Fatal(err)
	}
	h.Now = clk.Now
	mia, _ := h.AddChild("Mia", 60)
	if err := h.AddDevice(context.Background(), "pc-a", mia); err != nil {
		t.Fatal(err)
	}
	if _, err := h.ConsoleCommand("device-a"); !errors.Is(err, ErrNoAdmin) {
		t.Fatalf("without an admin account: %v", err)
	}
	if err := h.SetAdmin("device-a", "Papa; rm -rf /"); err == nil {
		t.Fatal("invalid account name accepted")
	}
	if err := h.SetAdminForHost("pc-a", "Papa"); err != nil {
		t.Fatal(err)
	}
	argv, err := h.ConsoleCommand("device-a")
	if err != nil || !slices.Equal(argv[len(argv)-4:], []string{"-l", "Papa", "--", "pc-a"}) {
		t.Fatalf("%v %v", argv, err)
	}

	only := func(name string) func(string) (string, error) {
		return func(n string) (string, error) {
			if n == name {
				return "/usr/bin/" + n, nil
			}
			return "", errors.New("missing")
		}
	}
	term, err := TerminalCommand(only("gnome-terminal"), argv)
	if err != nil || term[0] != "/usr/bin/gnome-terminal" || term[1] != "--" || term[2] != "sh" ||
		!strings.HasSuffix(strings.Join(term, " "), strings.Join(argv, " ")) {
		t.Fatalf("%v %v", term, err)
	}
	if term, _ := TerminalCommand(only("wezterm"), argv); term[1] != "start" || term[2] != "--" {
		t.Fatalf("wezterm: %v", term)
	}
	if _, err := TerminalCommand(only("none"), argv); err == nil {
		t.Fatal("no error without a terminal")
	}
}
