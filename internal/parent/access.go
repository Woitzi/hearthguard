package parent

import (
	"context"
	"errors"
	"time"

	"github.com/Woitzi/hearthguard/internal/remote"
)

// Whether a PC ever asks for a password: that is over once root there accepts this PC's key.

// RootAccess of a PC, as far as it is known
type RootAccess int

const (
	RootMissing RootAccess = iota // root does not accept the key, or nobody knows
	RootOpen                      // nothing needs a password
	RootBlocked                   // the SSH server there does not let root in
	RootAwaited                   // another main PC still has to store the key there
)

func (d Device) RootAccess() RootAccess {
	switch {
	case d.AwaitKey:
		return RootAwaited
	case d.Root || d.Admin == "root":
		return RootOpen
	case d.RootBlocked:
		return RootBlocked
	}
	return RootMissing
}

// rootPause: refused logins one after the other look like an attack there.
const rootPause = 3 * time.Minute

// rootDue: may root's login be tried once more before somebody is asked for a password?
func (h *Household) rootDue(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.Now()
	if last, ok := h.rootAsked[id]; ok && now.Sub(last) < rootPause {
		return false
	}
	if h.rootAsked == nil {
		h.rootAsked = map[string]time.Time{}
	}
	h.rootAsked[id] = now
	return true
}

// noticeRoot finds out whether root accepts the key by now, and remembers it if so.
func (h *Household) noticeRoot(pc *remote.PC) (bool, error) {
	if pc.Root || pc.Admin == "root" {
		return true, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	open, err := pc.RootLogin(ctx)
	if !open {
		return false, err
	}
	pc.Root = true
	return true, h.setRoot(pc.ID, true)
}

// storeRoot stores the key for root with the password and remembers what came of it.
func (h *Household) storeRoot(pc *remote.PC, id, password, key string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute) // several logins
	defer cancel()
	err := pc.AllowRoot(ctx, password, key)
	if err == nil {
		pc.Root = true
		return h.setRoot(id, true)
	}
	if errors.Is(err, remote.ErrNoRootLogin) {
		h.changeRoot(id, func(d *Device) { d.RootBlocked = true })
	}
	return err
}

func (h *Household) setRoot(id string, on bool) error {
	return h.changeRoot(id, func(d *Device) {
		d.Root = on
		d.RootBlocked = d.RootBlocked && !on
	})
}

func (h *Household) changeRoot(id string, fn func(d *Device)) error {
	return h.change(func() error {
		if d := h.device(id); d != nil {
			fn(d)
		}
		return nil
	})
}

// CheckRootAccess asks the PC. With an error, what was known before still counts.
func (h *Household) CheckRootAccess(ctx context.Context, id string) (RootAccess, error) {
	err := h.on(id, func(pc remote.PC, _ string) error {
		open, err := pc.RootLogin(ctx)
		if err != nil {
			return err
		}
		return h.setRoot(id, open)
	})
	return h.RootAccess(id), err
}

func (h *Household) RootAccess(id string) RootAccess {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	if d := h.device(id); d != nil {
		return d.RootAccess()
	}
	return RootMissing
}

// RootCommand is what to enter on a PC so that root there accepts the key of Hearthguard.
func RootCommand(ctx context.Context) (string, error) {
	key, err := CreateKey(ctx)
	if err != nil {
		return "", err
	}
	return remote.RootCommand(key)
}
