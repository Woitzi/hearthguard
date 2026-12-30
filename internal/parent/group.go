package parent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/Woitzi/hearthguard/internal/catalog"
	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// Actions for several PCs at once, with a result for each.

// Result of an action on one PC. If Err is a PasswordError, the action can be repeated for
// this PC once the password is known.
type Result struct {
	DeviceID, Name string
	Note           string // what happened, if there is something to say
	Err            error
}

// Text of the result, without the name of the PC, which errors usually start with.
func (r Result) Text() string {
	if r.Err != nil {
		return strings.TrimPrefix(r.Err.Error(), r.Name+": ")
	}
	return r.Note
}

// maxParallel: updates of many PCs share one internet connection.
const maxParallel = 4

// ForEach runs an action on the PCs and returns the results in the same order. done hears
// of each one as soon as it is there (may be nil; never called twice at the same time).
func (h *Household) ForEach(ctx context.Context, ids []string, action func(ctx context.Context, id string) (note string, err error), done func(Result)) []Result {
	results := make([]Result, len(ids))
	slots := make(chan struct{}, maxParallel)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i, id := range ids {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			r := Result{DeviceID: id, Name: h.deviceName(id)}
			// each PC has its own time, waiting for a free slot does not count
			ctx, cancel := context.WithTimeout(ctx, LongAction)
			defer cancel()
			if r.Err = ctx.Err(); r.Err == nil {
				r.Note, r.Err = action(ctx, id)
			}
			results[i] = r
			if done != nil {
				mu.Lock()
				defer mu.Unlock()
				done(r)
			}
		})
	}
	wg.Wait()
	return results
}

func (h *Household) deviceName(id string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if d := h.device(id); d != nil {
		return d.Name
	}
	return id
}

// FindProgram looks for a program by its Key. If several sources have it, the one called
// source is preferred ("" = any).
func (h *Household) FindProgram(ctx context.Context, id, key, source string) (catalog.App, error) {
	in, err := h.installed(ctx, id)
	if err != nil {
		return catalog.App{}, err
	}
	apps, _, err := h.programsWith(ctx, id, in, nil)
	a, findErr := h.findAny(ctx, id, apps, in.Flathub, []string{key}, source)
	if findErr != nil {
		return a, errors.Join(err, findErr)
	}
	return a, nil
}

func (h *Household) installed(ctx context.Context, id string) (in remote.Installed, err error) {
	err = h.on(id, func(pc remote.PC, _ string) (err error) {
		in, err = pc.Installed(ctx)
		return err
	})
	return in, err
}

// findAny looks for the first of the keys that the PC can install: in its catalog (apps),
// then in everything else.
func (h *Household) findAny(ctx context.Context, id string, apps []catalog.App, flathub bool, keys []string, source string) (catalog.App, error) {
	// a new PC has the source, but no catalog yet; the installed programs are always listed
	guess := flathub && !slices.ContainsFunc(apps, func(a catalog.App) bool { return a.Remote == "flathub" && !a.Installed })
	for _, k := range keys {
		if a, ok := pickApp(apps, k, source); ok {
			return a, nil
		}
		if guess && kindOf(k) == "flatpak" {
			return catalog.App{ID: k, Name: k, Remote: "flathub"}, nil
		}
	}
	var errs []error
	for _, k := range keys {
		if kindOf(k) == "flatpak" {
			continue
		}
		a, err := h.findMore(ctx, id, k)
		if err == nil {
			return a, nil
		}
		errs = append(errs, err)
	}
	if len(errs) == 0 {
		return catalog.App{}, errors.New(i18n.T("this PC has no source for it"))
	}
	return catalog.App{}, errors.Join(errs...)
}

func pickApp(apps []catalog.App, key, source string) (catalog.App, bool) {
	best := -1
	for i, a := range apps {
		if (a.Key() == key || a.ID == catalog.DockerID && key == a.ID) && (best < 0 || a.Remote == source && apps[best].Remote != source) {
			best = i
		}
	}
	if best < 0 {
		return catalog.App{}, false
	}
	return apps[best], true
}

// findMore looks for exactly this package or snap beyond the catalog.
func (h *Household) findMore(ctx context.Context, id, key string) (found catalog.App, err error) {
	err = h.on(id, func(pc remote.PC, _ string) error {
		var more []catalog.App
		if name, snap := strings.CutPrefix(key, "snap:"); snap {
			snaps, err := searchSnaps(ctx, pc, name)
			if err != nil {
				return err
			}
			more = catalog.FromSnaps(snaps)
		} else {
			packages, err := pc.SearchPackages(ctx, name)
			if err != nil {
				return err
			}
			more = catalog.FromPackages(packages)
		}
		var ok bool
		if found, ok = pickApp(more, key, ""); !ok {
			return fmt.Errorf(i18n.T("%q not found"), key)
		}
		return nil
	})
	return found, err
}

// EnsureProgram installs a program unless the PC has it already; made for ForEach.
func (h *Household) EnsureProgram(ctx context.Context, id, key, source string) (string, error) {
	a, err := h.FindProgram(ctx, id, key, source)
	if err != nil {
		return "", err
	}
	if a.Installed {
		return i18n.T("was already installed"), nil
	}
	return i18n.T("installed"), h.installPlain(ctx, id, a)
}

// installPlain installs a program for which nobody has to be asked anything.
func (h *Household) installPlain(ctx context.Context, id string, a catalog.App) error {
	if a.Classic {
		return errors.New(i18n.T("This snap runs without confinement. Please install it on the page of that PC."))
	}
	return h.InstallApp(ctx, id, a)
}
