package parent

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Woitzi/hearthguard/internal/catalog"
	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// What the page of a single PC needs: exact values, the program catalog, editing.

func (h *Household) Details(ctx context.Context, id string) (d remote.Details, err error) {
	err = h.on(id, func(pc remote.PC, _ string) (err error) {
		if d, err = pc.Details(ctx); err == nil {
			d.Chips = h.chipsOf(ctx, pc, id)
		}
		return err
	})
	return d, err
}

// Sample reads the current values for the graphs and adds them to the history.
func (h *Household) Sample(ctx context.Context, id string) (s remote.Sample, err error) {
	err = h.on(id, func(pc remote.PC, _ string) (err error) {
		s, err = pc.Sample(ctx)
		return err
	})
	if err == nil {
		h.record(id, s)
	}
	return s, err
}

func catalogCache() (catalog.Cache, error) {
	dir, err := os.UserCacheDir()
	return catalog.Cache{Dir: filepath.Join(dir, "hearthguard", "catalog")}, err
}

// Programs returns all programs the PC can install, and the installed ones. Catalogs are
// copied only if they have changed. icons is called if new icons have arrived; they come
// later because they are larger (nil = no icons needed). If a catalog fails, the installed
// programs and those of the other catalogs are returned together with the error. note says
// why there is nothing to browse on this PC ("" = there is a catalog).
func (h *Household) Programs(ctx context.Context, id string, icons func()) (apps []catalog.App, note string, err error) {
	in, err := h.installed(ctx, id)
	if err != nil {
		return nil, "", err
	}
	return h.programsWith(ctx, id, in, icons)
}

// availableTime: dnf may have to load its lists first.
const availableTime = 90 * time.Second

// programsWith is Programs for a PC whose installed programs are already known.
func (h *Household) programsWith(ctx context.Context, id string, in remote.Installed, icons func()) (apps []catalog.App, note string, err error) {
	cache, err := catalogCache()
	if err != nil {
		return nil, "", err
	}
	var files []remote.CatalogFile
	var parts [][]catalog.App
	browse, missing := false, false // there is a catalog; the selection for servers could not be made
	err = h.on(id, func(pc remote.PC, _ string) error {
		var errs []error
		var snaps []catalog.App
		var snapErr error
		var wg sync.WaitGroup
		wg.Go(func() { snaps, snapErr = readSnaps(ctx, pc, cache, iconKey(id, snapSource)) })
		found, err := pc.Catalogs(ctx)
		errs = append(errs, err)
		for _, f := range found {
			part, err := readCatalog(ctx, pc, cache, f)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			files, parts = append(files, f), append(parts, part)
		}
		wg.Wait()
		if len(snaps) > 0 {
			parts = append(parts, snaps)
		}
		browse = len(found) > 0
		if in.Search {
			if !browse {
				// only an extra: without it the installed programs are listed nevertheless
				ctx, cancel := context.WithTimeout(ctx, availableTime)
				have, err := pc.Available(ctx, catalog.ServerPackages())
				cancel()
				missing = err != nil
				parts = append(parts, catalog.ServerApps(have))
			}
			if !slices.ContainsFunc(in.Snaps, func(s remote.Snap) bool { return s.Name == "docker" }) {
				parts = append(parts, []catalog.App{catalog.Docker(in.Packages, browse)})
			}
		}
		if in.NoSnaps && snapErr == nil {
			snapErr = errors.New(i18n.T("The Snap service of this PC does not answer; installed snaps are missing here."))
		}
		if in.NoChosen {
			errs = append(errs, errors.New(i18n.T("dnf does not answer on this PC; installed packages are missing here.")))
		}
		return errors.Join(append(errs, snapErr)...)
	})
	if err == nil && !browse {
		note = i18n.T("This PC has no program catalog. It needs Flatpak with Flathub, or the software center of Debian or Ubuntu.")
		if in.Search { // usually a server
			note = i18n.T("This PC has no program catalog to browse, but the search finds all its packages.")
		}
		if missing {
			note = i18n.T("The selection for servers is missing, as the package sources of this PC do not answer.")
		}
	}
	if icons != nil {
		go h.fetchIcons(id, cache, files, icons)
	}
	return markInstalled(catalog.Merge(parts...), in), note, err
}

// markInstalled marks the installed programs and adds those that no catalog contains.
func markInstalled(apps []catalog.App, in remote.Installed) []catalog.App {
	missing := map[string]catalog.App{} // by Key
	for _, a := range in.Flatpaks {
		missing[a.ID] = catalog.App{ID: a.ID, Name: a.Name, Summary: a.Description, Remote: a.Remote, Age: -1, Installed: true}
	}
	for _, a := range catalog.FromSnaps(in.Snaps) {
		a.Installed = true
		missing[a.Key()] = a
	}
	for _, a := range catalog.FromPackages(in.Chosen) {
		missing[a.Key()] = a
	}
	seen := map[string]bool{}
	for i, a := range apps {
		_, other := missing[a.Key()]
		apps[i].Installed = other || a.Package != "" && in.Packages[a.Package]
		seen[a.Key()] = true
	}
	var rest []catalog.App
	for key, a := range missing {
		if !seen[key] {
			rest = append(rest, a)
		}
	}
	return catalog.Merge(apps, rest)
}

const snapSource = "snap" // instead of a Remote, for the icons of snaps

func readSnaps(ctx context.Context, pc remote.PC, cache catalog.Cache, key string) ([]catalog.App, error) {
	apps, fresh := cache.LoadSnaps(key)
	var err error
	if !fresh {
		var snaps []remote.Snap
		if snaps, err = pc.Snaps(ctx); err == nil {
			if apps = catalog.FromSnaps(snaps); len(apps) > 0 { // otherwise there is no snapd (yet)
				err = cache.StoreSnaps(key, apps)
			}
		} // otherwise the old list is better than none
	}
	return apps, err
}

// maxFound: nobody reads more hits, and short words are part of thousands of packages.
const maxFound = 1500

const snapTime = 6 * time.Second

// SearchMore searches what Programs does not list: all packages of Debian, Ubuntu or Fedora and the
// whole Snap Store. If one of them fails, the hits of the other come with the error.
func (h *Household) SearchMore(ctx context.Context, id, term string) (apps []catalog.App, err error) {
	if term = strings.TrimSpace(term); len(term) < 2 {
		return nil, nil
	}
	err = h.on(id, func(pc remote.PC, _ string) error {
		var snaps []remote.Snap
		var snapErr error
		var wg sync.WaitGroup
		wg.Go(func() { // asks the internet; the local hits must not wait long for that
			snaps, snapErr = searchSnaps(ctx, pc, term)
		})
		packages, err := pc.SearchPackages(ctx, term)
		wg.Wait()
		// apt also searches the long descriptions; Search drops those hits
		found := catalog.Search(catalog.FromPackages(packages), term)
		apps = append(slices.Clone(found[:min(len(found), maxFound)]), catalog.FromSnaps(snaps)...)
		return errors.Join(err, snapErr)
	})
	return apps, err
}

func searchSnaps(ctx context.Context, pc remote.PC, term string) ([]remote.Snap, error) {
	ctx, cancel := context.WithTimeout(ctx, snapTime)
	defer cancel()
	snaps, err := pc.SearchSnaps(ctx, term)
	if err != nil && ctx.Err() != nil {
		err = errors.New(i18n.T("The Snap Store does not answer."))
	}
	return snaps, err
}

// PackageDetails returns the version and description of a package that no catalog describes.
func (h *Household) PackageDetails(ctx context.Context, id, name string) (version, description string, err error) {
	err = h.on(id, func(pc remote.PC, _ string) (err error) {
		version, description, err = pc.PackageDetails(ctx, name)
		return err
	})
	return version, description, err
}

// StoreIcon keeps an icon that was loaded from the internet.
func StoreIcon(id string, a catalog.App, b []byte) error {
	cache, err := catalogCache()
	if err != nil {
		return err
	}
	return cache.StoreIcon(iconFolder(id, a), a.Icon, b)
}

func readCatalog(ctx context.Context, pc remote.PC, cache catalog.Cache, f remote.CatalogFile) ([]catalog.App, error) {
	apps, ok := cache.Load(f.Sum, i18n.Lang(), f.Apt)
	if !ok {
		gz, err := pc.Catalog(ctx, f)
		if err != nil {
			return nil, err
		}
		// PCs share the cache: none may slip the others a different catalog
		if sum := sha256.Sum256([]byte(gz)); hex.EncodeToString(sum[:]) != f.Sum {
			return nil, errors.New(i18n.T("The program catalog arrived damaged. Please try again."))
		}
		if apps, err = cache.Store(strings.NewReader(gz), f.Sum, i18n.Lang(), f.Apt); err != nil {
			return nil, err
		}
	}
	for i := range apps { // every PC may call the source differently
		apps[i].Remote = f.Remote
	}
	return apps, nil
}

func (h *Household) fetchIcons(id string, cache catalog.Cache, files []remote.CatalogFile, done func()) {
	missing := func() bool {
		return slices.ContainsFunc(files, func(f remote.CatalogFile) bool { return !cache.HasIcons(iconKey(id, f.Remote), f.Sum) })
	}
	if !missing() {
		return
	}
	// one after the other: two would write the same files. The second one only waits then.
	lock, _ := h.iconLocks.LoadOrStore(id, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()
	h.on(id, func(pc remote.PC, _ string) error {
		for _, f := range files {
			key := iconKey(id, f.Remote)
			if cache.HasIcons(key, f.Sum) {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), LongAction)
			tar, err := pc.Icons(ctx, f)
			cancel()
			// without icons the store still works
			if err == nil {
				cache.StoreIcons(strings.NewReader(tar), key, f.Sum)
			}
		}
		return nil
	})
	done()
}

// iconKey: icons have no checksum, so every PC only gets to see its own.
func iconKey(id, remote string) string {
	sum := sha256.Sum256([]byte(id + "\n" + remote))
	return hex.EncodeToString(sum[:12])
}

func iconFolder(id string, a catalog.App) string {
	if a.Snap != "" {
		return iconKey(id, snapSource)
	}
	return iconKey(id, a.Remote)
}

// IconFile: path of a program's icon for a PC ("" = none).
func IconFile(id string, a catalog.App) string {
	cache, err := catalogCache()
	if err != nil || a.Icon == "" {
		return ""
	}
	return filepath.Join(cache.IconDir(iconFolder(id, a)), a.Icon)
}

// EditDevice changes the name, address, admin account and group of a PC.
func (h *Household) EditDevice(id, name, host, admin, childID string) error {
	name, host, admin = cleanName(name), strings.TrimSpace(host), strings.TrimSpace(admin)
	if (admin != "" || h.isSSH(id)) && !h.isLocal(id) {
		if err := checkTarget(host, admin); err != nil {
			return err
		}
	}
	return h.change(func() error {
		d := h.device(id)
		if d == nil || h.child(childID) == nil {
			return ErrNotFound
		}
		if d.Local { // nothing else would be this PC
			host, admin = d.Host, d.Admin
		}
		if !d.SSH && (host != d.Host || childID != d.ChildID) {
			// the service has to learn that, too
			return errors.New(i18n.T("address and group of a PC with the service are changed with \"Add device\""))
		}
		if d.Host != host || d.Admin != admin {
			delete(h.passwords, id)
			h.forgetChecks(id)
			d.RootBlocked = false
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
