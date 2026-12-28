package parent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/remote"
)

// One password is enough for good, even if the PC was queried without one before.
func TestPasswordOnlyOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.Mkdir(filepath.Join(home, ".ssh"), 0o700)
	os.WriteFile(filepath.Join(home, ".ssh/id_ed25519.pub"), []byte("ssh-ed25519 AAAA me\n"), 0o600)
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "h.json")
	stored := 0
	open := func() *Household {
		h, _ := Open(file, time.Local, noAgent{t})
		h.pc = func(Device) remote.PC {
			return remote.PC{Shell: func(_ context.Context, script string) (string, string, error) {
				switch {
				case strings.Contains(script, "authorized_keys") && strings.Contains(script, "tail -c1"):
					stored++
					return "", "", nil
				case strings.Contains(script, "shutdown -c"):
					return "", "", errors.New("not as root")
				}
				return "@@machine\nm\n@@host\npc\n@@end\n", "", nil
			}, RootShell: func(_ context.Context, script string) (string, string, error) {
				if stored == 0 {
					return "", "Permission denied", errors.New("exit 255")
				}
				if strings.Contains(script, "echo root:") {
					return "root:0\n", "", nil
				}
				return "", "", nil
			}}
		}
		return h
	}
	h := open()
	g, _ := h.AddOffice("A")
	id, err := h.AddSSHDevice(ctx, "pc", "boss", g)
	if err != nil {
		t.Fatal(err)
	}
	h.probe(ctx, id, true)
	h.SetPassword(id, "secret")
	if err := h.EndPasswords(ctx, id); err != nil || stored != 1 {
		t.Fatalf("%d %v", stored, err)
	}
	h = open() // started again, without a password
	if err := h.CancelShutdown(ctx, id); err != nil || stored != 1 {
		t.Errorf("%d %v", stored, err)
	}
	// connected again without a password: root's key is still there
	if err := h.RemoveDevice(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if id, err = h.AddSSHDevice(ctx, "pc", "boss", g); err != nil {
		t.Fatal(err)
	}
	if err := h.CancelShutdown(ctx, id); err != nil || stored != 1 {
		t.Errorf("%d %v", stored, err)
	}
}
