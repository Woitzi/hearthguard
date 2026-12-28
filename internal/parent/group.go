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

// FindProgram looks for a program by its Key, first in the catalog of the PC, then in
// everything else it can install. If several sources have it, the one called source is
// preferred ("" = any).
func (h *Household) FindProgram(ctx context.Context, id, key, source string) (catalog.App, error) {
	wanted := func(p catalog.App) bool { return p.Key() == key }
	apps, _, err := h.Programs(ctx, id, nil)
	if i := slices.IndexFunc(apps, func(p catalog.App) bool { return wanted(p) && p.Remote == source }); i >= 0 {
		return apps[i], nil
	}
	if i := slices.IndexFunc(apps, wanted); i >= 0 {
		return apps[i], nil
	}
	more, moreErr := h.SearchMore(ctx, id, strings.TrimPrefix(key, "snap:"))
	if i := slices.IndexFunc(more, wanted); i >= 0 {
		return more[i], nil
	}
	if err = errors.Join(err, moreErr); err == nil {
		err = fmt.Errorf(i18n.T("%q not found"), key)
	}
	return catalog.App{}, err
}

// EnsureProgram installs a program unless the PC has it already; made for ForEach.
func (h *Household) EnsureProgram(ctx context.Context, id, key, source string) (string, error) {
	a, err := h.FindProgram(ctx, id, key, source)
	switch {
	case err != nil:
		return "", err
	case a.Installed:
		return i18n.T("was already installed"), nil
	case a.Classic: // needs a decision by a person
		return "", errors.New(i18n.T("This snap runs without confinement. Please install it on the page of that PC."))
	}
	if err := h.InstallApp(ctx, id, a); err != nil {
		return "", err
	}
	return i18n.T("installed"), nil
}
