package parent

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/remote"
)

func TestThisPC(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root needs no password")
	}
	// neither ssh nor the real sudo may be used
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\necho ssh was used >&2; exit 255\n"), 0o755)
	os.WriteFile(filepath.Join(bin, "sudo"), []byte("#!/bin/sh\nexit 1\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, noAgent{t})
	h.change(func() error {
		h.d.Children, h.d.Devices = []*Child{group("g", "Home", "")}, []*Device{sshPC("a", "g")}
		return nil
	})
	id, err := h.AddThisPC(t.Context(), "g")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := h.AddThisPC(t.Context(), "g"); err != nil || again != id || len(h.d.Devices) != 2 {
		t.Error("added twice", again, err)
	}
	d := *h.device(id)
	if !d.Local || !d.SSH || d.Root || d.Name == "" {
		t.Errorf("%+v", d)
	}

	// without a password nothing happens, and the question does not promise a key for root
	var need *PasswordError
	if err := h.checkRoot(t.Context(), id); !errors.As(err, &need) || need.Notice() != LocalNotice {
		t.Error(err)
	}
	h.SetPassword(id, "secret")
	if err := h.checkRoot(t.Context(), id); !errors.As(err, &need) || !need.Wrong || h.device(id).Root {
		t.Error(err)
	}

	if argv, err := h.ConsoleCommand(id); err != nil || slices.Contains(argv, "ssh") {
		t.Error(argv, err)
	}
	if err := h.EditDevice(id, "My PC", "elsewhere", "root", "g"); err != nil || h.device(id).Host != d.Host || h.device(id).Admin != d.Admin || h.device(id).Name != "My PC" {
		t.Errorf("%+v %v", h.device(id), err)
	}
	for what, err := range map[string]error{
		"server": h.SetUpVPN(t.Context(), id, "home.example", 51830),
		"key":    func() error { _, err := h.ShareKey(t.Context(), id); return err }(),
	} {
		if !errors.Is(err, remote.ErrLocal) {
			t.Error(what, err)
		}
	}

	// another main PC neither gets the entry nor a key for this PC
	out, left := h.d.handedOver()
	if len(out.Devices) != 1 || out.Devices[0].ID != "a" || !slices.Contains(left, id) {
		t.Error(out.Devices, left)
	}
	if ids := h.keyHolders(&MainPC{}); !slices.Equal(ids, []string{"a"}) {
		t.Error(ids)
	}
	if notes := h.HandOverNotes(t.Context()); !strings.Contains(strings.Join(notes, "\n"), "My PC") {
		t.Error(notes)
	}
}

// "this PC" of the other main PC must never become this one.
func TestLocalIsNotTakenOver(t *testing.T) {
	x := sshPC("b", "g")
	in := data{Children: []*Child{group("g", "Home", "")}, Devices: []*Device{x}}
	d := data{}
	out, left := in.handedOver()
	out.Devices[0].Local = true // an old or a strange version
	if _, _, err := d.merge(out, left, sender, "me", time.Now()); err != nil || len(d.Devices) != 1 || d.Devices[0].Local {
		t.Error(d.Devices, err)
	}
}
