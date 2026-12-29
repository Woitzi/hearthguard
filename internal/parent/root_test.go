package parent

import (
	"context"
	"errors"
	"os"
	"os/exec"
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

// Removing a PC must not open root's account first, only because a password was entered.
func TestRemoveOpensNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.Mkdir(filepath.Join(home, ".ssh"), 0o700)
	os.WriteFile(filepath.Join(home, ".ssh/id_ed25519.pub"), []byte("ssh-ed25519 AAAA me\n"), 0o600)
	ctx := t.Context()
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, noAgent{t})
	taken := false
	h.pc = func(Device) remote.PC {
		return remote.PC{Shell: func(_ context.Context, script string) (string, string, error) {
			switch {
			case strings.Contains(script, "tail -c1"):
				t.Error("stored a key")
			case strings.Contains(script, "echo helper"):
				return "helper\n", "", nil
			case strings.Contains(script, "--follow-symlinks"):
				if !strings.Contains(script, "secret") {
					return "", "", exec.Command("sh", "-c", "exit 91").Run() // as the script ends when it needs one
				}
				taken = true
			}
			return "@@machine\nm\n@@host\npc\n@@end\n", "", nil
		}, RootShell: func(context.Context, string) (string, string, error) {
			return "", "Permission denied", errors.New("exit 255")
		}}
	}
	g, _ := h.AddOffice("A")
	id, err := h.AddSSHDevice(ctx, "pc", "boss", g)
	if err != nil {
		t.Fatal(err)
	}
	var need *PasswordError
	if err := h.RemoveAndTakeBack(ctx, id); !errors.As(err, &need) || need.Notice() != "" || !h.isSSH(id) {
		t.Fatalf("%v %+v", err, need)
	}
	h.SetPassword(id, "secret")
	if err := h.RemoveAndTakeBack(ctx, id); err != nil || !taken || h.isSSH(id) {
		t.Error(err, taken)
	}
}
