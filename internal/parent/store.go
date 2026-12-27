package parent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Woitzi/hearthguard/internal/fsutil"
	"github.com/Woitzi/hearthguard/internal/i18n"
)

// Several parent programs at the same time (Qt app in the background, a command in the
// terminal) share household.json. Every change therefore works like this: lock the file
// (flock), read it afresh, change, save, unlock – so no one overwrites another's
// changes. Reading works without a lock: the file is always replaced as a whole (rename).

// change modifies under the lock and saves. fn checks first and only changes something
// once everything is valid (so it returns an error only before any change).
func (h *Household) change(fn func() error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	unlock, err := lockFile(h.Path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	if err := h.load(); err != nil {
		return err
	}
	if err := fn(); err != nil {
		return err
	}
	if err := fsutil.WriteJSON(h.Path, &h.d); err != nil {
		return err
	}
	h.loadedMod = modTime(h.Path)
	return nil
}

// refresh re-reads the file if another program has changed it. Call with h.mu held.
func (h *Household) refresh() {
	if !modTime(h.Path).Equal(h.loadedMod) {
		if err := h.load(); err != nil {
			fmt.Fprintln(os.Stderr, i18n.T("Re-reading household:"), err)
		}
	}
}

// load reads household.json (missing file: empty household).
func (h *Household) load() error {
	var d data
	mod := modTime(h.Path)
	if err := fsutil.ReadJSON(h.Path, &d); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if d.GameNames == nil {
		d.GameNames = map[string]string{}
	}
	for _, c := range d.Children {
		if c.Bonus == nil {
			c.Bonus = map[string]int{}
		}
	}
	for _, dev := range d.Devices {
		if dev.Totals == nil {
			dev.Totals = map[string]int{}
		}
		if dev.Games == nil {
			dev.Games = map[string]map[string]int{}
		}
	}
	h.d, h.loadedMod = d, mod
	return nil
}

func modTime(path string) time.Time {
	fi, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

// lockFile takes an exclusive lock (waits until another program is done).
func lockFile(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) { // the folder is missing the very first time
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return nil, err
			}
			f, err = os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil // closing releases the lock
}

// nextSeq: consecutive command number (always increases; after losing the file it
// continues from the time in milliseconds, i.e. higher than before).
func (h *Household) nextSeq(now time.Time) int64 {
	h.d.Seq = max(h.d.Seq+1, now.UnixMilli())
	return h.d.Seq
}
