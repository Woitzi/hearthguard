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

// rootPC answers like a PC whose root login is "open", "refused", "down" (a disturbance) or
// "stored": open as soon as the key was stored with the password.
// Its sudo wants the password "secret".
type rootPC struct {
	login  string
	logins int      // attempts as root
	root   []string // scripts that ran as root
	stored bool
	noPW   bool // sudo wants none
}

func (r *rootPC) household(t *testing.T) (*Household, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.Mkdir(filepath.Join(home, ".ssh"), 0o700)
	os.WriteFile(filepath.Join(home, ".ssh/hearthguard_ed25519"), nil, 0o600)
	os.WriteFile(filepath.Join(home, ".ssh/hearthguard_ed25519.pub"), []byte("ssh-ed25519 AAAA hearthguard\n"), 0o600)
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, noAgent{t})
	h.pc = func(Device) remote.PC {
		return remote.PC{Shell: func(_ context.Context, s string) (string, string, error) {
			if strings.Contains(s, "as_root") && !r.noPW && !strings.Contains(s, "pw='secret'") {
				return "", "", exit("91")
			}
			if strings.Contains(s, "hearthguard-root") {
				r.stored = !strings.Contains(s, "grep -v") // else it is taken out again
				return "added\n", "", nil
			}
			return "@@machine\nm\n@@host\npc\n@@end\n", "", nil
		}, RootShell: func(_ context.Context, s string) (string, string, error) {
			r.logins++
			login := r.login
			if login == "stored" && !r.stored {
				login = "refused"
			}
			switch login {
			case "refused":
				return "", "root@pc: Permission denied (publickey).", exit("255")
			case "down":
				return "", "ssh: connect to host pc port 22: Connection timed out", exit("255")
			}
			if strings.Contains(s, "echo root:") {
				return "root:0\n", "", nil
			}
			r.root = append(r.root, s)
			return "", "", nil
		}}
	}
	g, _ := h.AddOffice("A")
	id, err := h.AddSSHDevice(t.Context(), "pc", "boss", g)
	if err != nil {
		t.Fatal(err)
	}
	return h, id
}

func access(h *Household, id string) RootAccess {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.device(id).RootAccess()
}

// A short disturbance is no reason to forget that root's key works.
func TestDisturbanceKeepsRoot(t *testing.T) {
	r := &rootPC{login: "open"}
	h, id := r.household(t)
	r.login = "down"
	if err := h.CancelShutdown(t.Context(), id); err == nil || isPasswordError(err) || !strings.Contains(err.Error(), "timed out") {
		t.Errorf("%v", err)
	}
	if access(h, id) != RootOpen {
		t.Error("forgotten")
	}
	r.login = "open"
	if err := h.CancelShutdown(t.Context(), id); err != nil {
		t.Error(err)
	}
}

func TestRefusedKeyIsForgotten(t *testing.T) {
	r := &rootPC{login: "open"}
	h, id := r.household(t)
	r.login = "refused"
	if err := h.CancelShutdown(t.Context(), id); !isPasswordError(err) || access(h, id) != RootMissing {
		t.Errorf("%v %v", err, access(h, id))
	}
}

// Somebody stored the key for root by hand after the PC was connected.
func TestKeyByHandIsNoticed(t *testing.T) {
	r := &rootPC{login: "refused"}
	h, id := r.household(t)
	r.login = "open"
	if err := h.CancelShutdown(t.Context(), id); err != nil || len(r.root) != 1 || access(h, id) != RootOpen {
		t.Errorf("%v %q %v", err, r.root, access(h, id))
	}
}

// Many refused logins in a short time could get this PC locked out there.
func TestRootIsNotTriedAllTheTime(t *testing.T) {
	r := &rootPC{login: "refused"}
	h, id := r.household(t)
	now := time.Now()
	h.Now = func() time.Time { return now }
	r.logins = 0
	for range 5 {
		if err := h.CancelShutdown(t.Context(), id); !isPasswordError(err) {
			t.Fatal(err)
		}
	}
	if r.logins != 1 {
		t.Error(r.logins)
	}
	now = now.Add(rootPause)
	h.CancelShutdown(t.Context(), id)
	if r.logins != 2 {
		t.Error(r.logins)
	}
}

// Giving the key to a PC is only done once root accepts it as well.
func TestShareKeyIncludesRoot(t *testing.T) {
	r := &rootPC{login: "refused"}
	h, id := r.household(t)
	if _, err := h.ShareKey(t.Context(), id); !isPasswordError(err) {
		t.Errorf("%v", err)
	}
	h.SetPassword(id, "secret")
	if _, err := h.ShareKey(t.Context(), id); !errors.Is(err, remote.ErrNoRootLogin) || access(h, id) != RootBlocked {
		t.Errorf("%v %v", err, access(h, id))
	}
	r.login = "open"
	if _, err := h.ShareKey(t.Context(), id); err != nil || access(h, id) != RootOpen {
		t.Errorf("%v %v", err, access(h, id))
	}
}

func TestCheckRootAccess(t *testing.T) {
	r := &rootPC{login: "refused"}
	h, id := r.household(t)
	for _, x := range []struct {
		login string
		want  RootAccess
		fails bool
	}{{"refused", RootMissing, false}, {"open", RootOpen, false}, {"down", RootOpen, true}, {"refused", RootMissing, false}} {
		r.login = x.login
		if got, err := h.CheckRootAccess(t.Context(), id); got != x.want || (err != nil) != x.fails || access(h, id) != x.want {
			t.Errorf("%+v: %v %v", x, got, err)
		}
	}
}

// What another main PC gets must include root, also if this PC has not noticed yet that root is open.
func TestTellMainPCNoticesRoot(t *testing.T) {
	r := &rootPC{login: "refused"}
	h, id := r.household(t)
	tell := func() string {
		t.Helper()
		h.change(func() error {
			h.d.MainPCs = []*MainPC{{Name: "second", Key: "ssh-ed25519 BBBB", Waiting: []string{id}}}
			return nil
		})
		note, err := h.TellMainPC(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		return note
	}
	if note := tell(); !strings.Contains(note, "password") {
		t.Errorf("%q", note)
	}
	r.login = "open"
	if note := tell(); strings.Contains(note, "password") || len(r.root) != 1 || !strings.Contains(r.root[0], "BBBB") {
		t.Errorf("%q %q", note, r.root)
	}
}

// The SSH server was set up to let root in after all: the same password has to do it now.
func TestShareKeyAfterUnblocking(t *testing.T) {
	r := &rootPC{login: "refused"}
	h, id := r.household(t)
	h.SetPassword(id, "secret")
	if _, err := h.ShareKey(t.Context(), id); !errors.Is(err, remote.ErrNoRootLogin) || r.stored {
		t.Fatalf("%v %v", err, r.stored)
	}
	r.login = "stored"
	if _, err := h.ShareKey(t.Context(), id); err != nil || access(h, id) != RootOpen {
		t.Errorf("%v %v", err, access(h, id))
	}
}

func TestShareKeyWithoutSudoPassword(t *testing.T) {
	r := &rootPC{login: "stored", noPW: true}
	h, id := r.household(t)
	if _, err := h.ShareKey(t.Context(), id); err != nil || access(h, id) != RootOpen {
		t.Errorf("%v %v", err, access(h, id))
	}
}

// What another main PC knew about root says nothing as long as this one does not get in.
func TestAccessOfAwaitedPC(t *testing.T) {
	if got := (Device{Root: true, Admin: "root", AwaitKey: true}).RootAccess(); got != RootAwaited {
		t.Error(got)
	}
}

func TestNewAddressForgetsBlock(t *testing.T) {
	r := &rootPC{login: "refused"}
	h, id := r.household(t)
	h.changeRoot(id, func(d *Device) { d.RootBlocked = true })
	if err := h.EditDevice(id, "pc", "pc2", "boss", h.Children()[0].ID); err != nil || access(h, id) != RootMissing {
		t.Errorf("%v %v", err, access(h, id))
	}
}
