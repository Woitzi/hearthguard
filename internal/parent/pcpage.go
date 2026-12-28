package parent

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Woitzi/hearthguard/internal/catalog"
	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// What the page of a single PC needs: exact values, the program catalog, editing.

func (h *Household) Details(ctx context.Context, id string) (d remote.Details, err error) {
	err = h.on(id, func(pc remote.PC, _ string) (err error) {
		d, err = pc.Details(ctx)
		return err
	})
	return d, err
}

// ErrNoCatalog: Flatpak on the PC has not loaded a catalog yet.
var ErrNoCatalog = errors.New(i18n.T("This PC has no program catalog yet. Open the software center there once."))

func catalogCache() (catalog.Cache, error) {
	dir, err := os.UserCacheDir()
	return catalog.Cache{Dir: filepath.Join(dir, "hearthguard", "catalog")}, err
}

// Catalog returns all programs the PC can install. It is copied only if it has changed.
// icons is called if new icons have arrived; they come later because they are larger.
// IconFile gives the path of an icon.
func (h *Household) Catalog(ctx context.Context, id string, icons func()) ([]catalog.App, error) {
	cache, err := catalogCache()
	if err != nil {
		return nil, err
	}
	var apps []catalog.App
	var files []remote.CatalogFile
	err = h.on(id, func(pc remote.PC, _ string) (err error) {
		if files, err = pc.Catalogs(ctx); err != nil {
			return err
		}
		for _, f := range files {
			part, ok := cache.Load(f.Sum, i18n.Lang())
			if !ok {
				gz, err := pc.Catalog(ctx, f.Remote)
				if err != nil {
					return err
				}
				// PCs share the cache: none may slip the others a different catalog
				if sum := sha256.Sum256([]byte(gz)); hex.EncodeToString(sum[:]) != f.Sum {
					return errors.New(i18n.T("The program catalog arrived damaged. Please try again."))
				}
				if part, err = cache.Store(strings.NewReader(gz), f.Sum, i18n.Lang()); err != nil {
					return err
				}
			}
			for i := range part { // every PC may call the source differently
				part[i].Remote = f.Remote
			}
			apps = append(apps, part...)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(apps) == 0 {
		return nil, ErrNoCatalog
	}
	go h.on(id, func(pc remote.PC, _ string) error {
		fetched := false
		for _, f := range files {
			if cache.HasIcons(iconKey(id, f.Remote), f.Sum) {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), LongAction)
			tar, err := pc.Icons(ctx, f.Remote)
			cancel()
			if err != nil {
				continue // without icons the store still works
			}
			if cache.StoreIcons(strings.NewReader(tar), iconKey(id, f.Remote), f.Sum) == nil {
				fetched = true
			}
		}
		if fetched {
			icons()
		}
		return nil
	})
	return apps, nil
}

// iconKey: icons have no checksum, so every PC only gets to see its own.
func iconKey(id, remote string) string {
	sum := sha256.Sum256([]byte(id + "\n" + remote))
	return hex.EncodeToString(sum[:12])
}

// IconFile: path of a program's icon for a PC ("" = none).
func IconFile(id string, a catalog.App) string {
	cache, err := catalogCache()
	if err != nil || a.Icon == "" {
		return ""
	}
	return filepath.Join(cache.IconDir(iconKey(id, a.Remote)), a.Icon)
}

// EditDevice changes the name, address, admin account and group of a PC.
func (h *Household) EditDevice(id, name, host, admin, childID string) error {
	name, host, admin = cleanName(name), strings.TrimSpace(host), strings.TrimSpace(admin)
	if admin != "" || h.isSSH(id) {
		if err := checkTarget(host, admin); err != nil {
			return err
		}
	}
	return h.change(func() error {
		d := h.device(id)
		if d == nil || h.child(childID) == nil {
			return ErrNotFound
		}
		if !d.SSH && (host != d.Host || childID != d.ChildID) {
			// the service has to learn that, too
			return errors.New(i18n.T("address and group of a PC with the service are changed with \"Add device\""))
		}
		if d.Host != host || d.Admin != admin {
			delete(h.passwords, id)
		}
		d.Name, d.Host, d.Admin, d.ChildID = cmp.Or(name, d.Name), host, admin, childID
		return nil
	})
}

func (h *Household) RenameChild(id, name string) error {
	if name = cleanName(name); name == "" {
		return errors.New(i18n.T("name missing"))
	}
	return h.change(func() error {
		c := h.child(id)
		if c == nil {
			return ErrNotFound
		}
		c.Name = name
		return nil
	})
}
