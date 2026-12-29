package parent

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// The remote screen: see and control the screen of a PC. Whoever sits there has to agree
// every time. Only for PCs managed over SSH.

// SetScreenUnattended: may the screen be opened without asking as long as nobody is logged in?
func (h *Household) SetScreenUnattended(id string, on bool) error {
	return h.change(func() error {
		d := h.device(id)
		if d == nil {
			return ErrNotFound
		}
		d.ScreenUnattended = on
		return nil
	})
}

// ScreenProgram finds a program of the remote screen next to the running one.
func ScreenProgram(name string) (string, error) {
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), name)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	return "", errors.New(i18n.T("The programs for the remote screen are missing – they must be next to the main app:") + " " + name)
}

// ScreenLink is an open connection to hearthguard-screen on a PC.
type ScreenLink struct {
	In    io.WriteCloser
	Out   io.Reader
	Wait  func() error // after Out has ended
	Video string       // path of hearthguard-video on this PC
}

// OpenScreen connects to the screen of a PC. The connection lasts until ctx ends.
func (h *Household) OpenScreen(ctx context.Context, id string) (l ScreenLink, err error) {
	if !h.isSSH(id) {
		return l, ErrAgentless
	}
	helper, err := ScreenProgram("hearthguard-screen")
	if err != nil {
		return l, err
	}
	if l.Video, err = ScreenProgram("hearthguard-video"); err != nil {
		return l, err
	}
	h.mu.Lock()
	unattended := false
	if d := h.device(id); d != nil {
		unattended = d.ScreenUnattended
	}
	h.mu.Unlock()
	from, _ := os.Hostname()
	err = h.on(id, func(pc remote.PC, password string) (err error) {
		o := remote.ScreenOptions{From: from, Unattended: unattended, Width: 3840, Rate: 25000}
		if len(pc.Options) > 0 { // through the VPN, so over the internet
			o.Width, o.Rate = 1920, 8000
		}
		l.In, l.Out, l.Wait, err = pc.Screen(ctx, password, helper, l.Video, o)
		return err
	})
	return l, err
}
