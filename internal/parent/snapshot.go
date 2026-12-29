package parent

import (
	"context"
	"errors"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// Snapshots of the system of a PC, see remote/snapshot.go.

// SystemSnapshots: why = the reason if this PC cannot have any.
func (h *Household) SystemSnapshots(ctx context.Context, id string) (list []remote.SystemSnapshot, why string, err error) {
	err = h.on(id, func(pc remote.PC, pw string) error {
		if err := pc.CheckSystemSnapshots(ctx); err != nil {
			var no remote.NoSnapshots
			if errors.As(err, &no) {
				why = string(no)
				return nil
			}
			return err
		}
		list, err = pc.SystemSnapshots(ctx, pw)
		return err
	})
	return list, why, err
}

func (h *Household) CreateSystemSnapshot(ctx context.Context, id, name string) error {
	return h.on(id, func(pc remote.PC, pw string) error { return pc.CreateSystemSnapshot(ctx, pw, "", name) })
}

func (h *Household) DeleteSystemSnapshot(ctx context.Context, id, snapshot string) error {
	return h.on(id, func(pc remote.PC, pw string) error { return pc.DeleteSystemSnapshot(ctx, pw, snapshot) })
}

// RollBack makes a PC go back to a snapshot and restarts it.
func (h *Household) RollBack(ctx context.Context, id, snapshot string) error {
	err := h.on(id, func(pc remote.PC, pw string) error {
		return pc.RollBack(ctx, pw, snapshot, i18n.T("before going back"))
	})
	if err != nil {
		return err
	}
	return h.vpnRestored(id)
}

// SetSnapBefore: whether Hearthguard makes a snapshot before every update of this PC.
func (h *Household) SetSnapBefore(id string, on bool) error {
	return h.change(func() error {
		d := h.device(id)
		if d == nil {
			return ErrNotFound
		}
		d.SnapBefore = on
		return nil
	})
}
