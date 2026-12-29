package parent

import (
	"context"
	"errors"
	"strings"

	"github.com/Woitzi/hearthguard/internal/hetzner"
	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// Snapshots of a Hetzner Storage Box that is a destination for backups. Only this PC can
// make and delete them, the PCs that save their backups there cannot.

// StorageBox is a box with its snapshots, the newest first.
type StorageBox struct {
	hetzner.Box
	Snapshots []hetzner.Snapshot
}

func (t BackupTarget) boxHost() string {
	host, _, _ := strings.Cut(strings.TrimPrefix(t.Address, "sftp://"), ":")
	if t.Kind != remote.KindSFTP || !hetzner.IsBox(host) {
		return ""
	}
	return host
}

// IsStorageBox: the destination is a box of Hetzner.
func (t BackupTarget) IsStorageBox() bool { return t.boxHost() != "" }

// ErrNoToken: the API token of Hetzner has not been entered yet.
var ErrNoToken = errors.New(i18n.T("The API token of Hetzner is missing."))

// box returns the access to the box of a destination; token "" = the stored one.
func (h *Household) box(ctx context.Context, target, token string) (c hetzner.Client, box hetzner.Box, err error) {
	h.mu.Lock()
	h.refresh()
	host := ""
	if t := h.backupTarget(target); t != nil {
		host = t.boxHost()
		if token == "" {
			token = t.HetznerToken
		}
	}
	h.mu.Unlock()
	switch {
	case host == "":
		return c, box, errors.New(i18n.T("This destination is not a Hetzner Storage Box."))
	case token == "":
		return c, box, ErrNoToken
	}
	c = hetzner.Client{Token: token, URL: h.hetznerURL}
	box, err = c.FindBox(ctx, host)
	return c, box, err
}

// SetHetznerToken stores the token if it belongs to the box.
func (h *Household) SetHetznerToken(ctx context.Context, target, token string) error {
	if token = strings.TrimSpace(token); token == "" {
		return ErrNoToken
	}
	if _, _, err := h.box(ctx, target, token); err != nil {
		return err
	}
	return h.change(func() error {
		t := h.backupTarget(target)
		if t == nil {
			return ErrNotFound
		}
		t.HetznerToken = token
		return nil
	})
}

func (h *Household) StorageBox(ctx context.Context, target string) (StorageBox, error) {
	c, box, err := h.box(ctx, target, "")
	if err != nil {
		return StorageBox{}, err
	}
	list, err := c.Snapshots(ctx, box.ID)
	return StorageBox{box, list}, err
}

var umlauts = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "Ä", "Ae", "Ö", "Oe", "Ü", "Ue", "ß", "ss")

// boxName replaces what Hetzner does not allow in the name of a snapshot.
func boxName(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_,:<>+#!()[]{} ", r) {
			return r
		}
		return '-'
	}, umlauts.Replace(name))
}

func (h *Household) CreateBoxSnapshot(ctx context.Context, target, name string) error {
	name, err := remote.CheckBackupName(name)
	if err != nil {
		return err
	}
	c, box, err := h.box(ctx, target, "")
	if err != nil {
		return err
	}
	return c.Create(ctx, box.ID, boxName(name))
}

func (h *Household) DeleteBoxSnapshot(ctx context.Context, target string, snapshot int64) error {
	c, box, err := h.box(ctx, target, "")
	if err != nil {
		return err
	}
	return c.Delete(ctx, box.ID, snapshot)
}

// PlanBoxSnapshots makes Hetzner take a snapshot every day and keep the last ones, or stops that.
func (h *Household) PlanBoxSnapshots(ctx context.Context, target string, on bool) error {
	c, box, err := h.box(ctx, target, "")
	if err != nil {
		return err
	}
	if !on {
		return c.SetPlan(ctx, box.ID, nil)
	}
	keep := 10
	if n := box.Type.Automatic; n != nil {
		keep = min(keep, *n)
	}
	if keep < 1 {
		return errors.New(i18n.T("This Storage Box allows no automatic snapshots."))
	}
	return c.SetPlan(ctx, box.ID, &hetzner.Plan{Max: keep, Hour: 3, Minute: 17}) // after the backups of the night
}
