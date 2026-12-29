package parent

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// Deleting old backups on a rest-server. The PCs cannot delete anything there, and that has
// to stay so: a second rest-server for the same folder, with a password of its own that only
// this PC knows, may.

const (
	cleanEvery = 7 * 24 * time.Hour
	cleanRetry = time.Hour
	cleanAll   = 7 * 24 * time.Hour // everything that is newer stays

	KeepDays, KeepWeeks, KeepMonths = 7, 4, 6

	CleanTime = 6 * time.Hour // the first time there may be a lot
)

var (
	errSamePassword = errors.New(i18n.T("The PCs know this password, so malicious software there could delete the backups. Please choose a different one for deleting."))
	errBackupsBusy  = errors.New(i18n.T("Backups are being brought back or deleted right now. Please try again later."))
	// ErrNoCleanLogin: the login for deleting has not been entered yet.
	ErrNoCleanLogin = errors.New(i18n.T("The login for deleting is missing."))
)

// CanClean: old backups can be deleted there with a separate login.
func (t BackupTarget) CanClean() bool { return t.Kind == remote.KindREST }

func (t BackupTarget) cleanRepo(id string) remote.Repo {
	r := t.repo(id)
	r.Address, r.Password = t.CleanAddress, t.CleanPassword
	return r
}

// expired returns what may go. It keeps everything of the last days, the newest of each of
// the last days, weeks and months that have a backup, and all with a name. Days without
// backups do not count, so nothing disappears just because a PC was off for long.
func expired(list []remote.Snapshot, at func(s remote.Snapshot) time.Time, now time.Time, loc *time.Location) (out []remote.Snapshot) {
	list = slices.SortedStableFunc(slices.Values(list), func(a, b remote.Snapshot) int { return at(b).Compare(at(a)) })
	rules := []struct {
		n   int
		key func(t time.Time) string
	}{
		{KeepDays, func(t time.Time) string { return t.Format(time.DateOnly) }},
		{KeepWeeks, func(t time.Time) string { y, w := t.ISOWeek(); return fmt.Sprint(y, "/", w) }},
		{KeepMonths, func(t time.Time) string { return t.Format("2006-01") }},
	}
	for _, whole := range []bool{false, true} {
		had := make([]map[string]bool, len(rules))
		for i := range had {
			had[i] = map[string]bool{}
		}
		for _, s := range list {
			if s.System() != whole || s.Name() != "" {
				continue
			}
			t := at(s).In(loc)
			keep := now.Sub(t) < cleanAll
			for i, r := range rules {
				if k := r.key(t); !had[i][k] && len(had[i]) < r.n {
					had[i][k], keep = true, true
				}
			}
			if !keep {
				out = append(out, s)
			}
		}
	}
	return out
}

// arrivals: when each backup came to the server. Its own time is what the PC says. Malicious
// software there could add backups with an old date, which would then be kept instead of
// the real ones. One that was not there the last time is not older than that.
func (pc BackupPC) arrivals(list []remote.Snapshot, now time.Time) map[string]time.Time {
	out := map[string]time.Time{}
	for _, s := range list {
		t, known := pc.Arrived[s.ID]
		if !known {
			t = s.Time
			if t.Before(pc.Looked) {
				t = pc.Looked
			}
			if t.After(now) {
				t = now
			}
		}
		out[s.ID] = t.Round(0)
	}
	return out
}

// CleanPC: what deleting old backups means for one PC.
type CleanPC struct {
	ID, Name string
	All      int
	Drop     []remote.Snapshot // the newest first
}

func localRestic(hold *os.File) (remote.Restic, error) {
	dir, err := os.UserCacheDir()
	return remote.Restic{Dir: filepath.Join(dir, "hearthguard", "restic"), Hold: hold}, err
}

// holdBackups keeps a backup from being deleted while it is brought back, also by another
// Hearthguard on this PC. Many can bring something back at once (syscall.LOCK_SH), but only
// one deletes (LOCK_EX). Close the file to end it.
func (h *Household) holdBackups(how int) (*os.File, error) {
	f, err := os.OpenFile(h.Path+".backups", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errBackupsBusy
	}
	return f, nil
}

// checkCleanLogin also notices at once when the server is not there.
func (t BackupTarget) checkCleanLogin(ctx context.Context) error {
	if t.CleanPassword == "" {
		return ErrNoCleanLogin
	}
	status, err := mayDelete(ctx, t.CleanAddress, t.User, t.CleanPassword)
	if err == nil && status != http.StatusNotFound && status != http.StatusOK {
		err = cleanRefused(status)
	}
	return err
}

func cleanRefused(status int) error {
	switch status {
	case http.StatusUnauthorized:
		return errors.New(i18n.T("The backup server refused the user or the password."))
	case http.StatusForbidden:
		return errors.New(i18n.T("Nothing can be deleted at this address either: that server runs with --append-only. Deleting needs the second one without it."))
	}
	return fmt.Errorf(i18n.T("This does not seem to be a rest-server (answer %d)."), status)
}

func (h *Household) target(id string) (BackupTarget, error) {
	for _, t := range h.BackupTargets() {
		if t.ID == id {
			return t, nil
		}
	}
	return BackupTarget{}, ErrNotFound
}

// look finds the old backups of a PC. unfinished: they are about to be deleted.
func (h *Household) look(ctx context.Context, rs remote.Restic, t BackupTarget, id string, unfinished bool) (CleanPC, error) {
	p := CleanPC{ID: id, Name: t.PCs[id].Name}
	list, err := t.cleanRepo(id).LocalSnapshots(ctx, rs)
	if err != nil {
		return p, err
	}
	now := h.Now().Round(0)
	err = h.change(func() error {
		x := h.backupTarget(t.ID)
		if x == nil {
			return ErrNotFound
		}
		pc, ok := x.PCs[id]
		if !ok {
			return ErrNotFound
		}
		at := pc.arrivals(list, now)
		p.All = len(list)
		p.Drop = expired(list, func(s remote.Snapshot) time.Time { return at[s.ID] }, now, h.Loc)
		pc.Arrived, pc.Looked = at, now
		if unfinished {
			pc.Cleaned = time.Time{}
		}
		x.PCs[id] = pc
		return nil
	})
	return p, err
}

// eachPC calls fn for the PCs that have backups there, by name. One that fails does not hold
// up the others.
func (t BackupTarget) eachPC(fn func(id string) error) error {
	var errs []error
	for _, id := range slices.SortedFunc(maps.Keys(t.PCs), func(a, b string) int { return cmp.Compare(t.PCs[a].Name, t.PCs[b].Name) }) {
		if t.PCs[id].Key == "" {
			continue
		}
		if err := fn(id); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", t.PCs[id].Name, err))
		}
	}
	return errors.Join(errs...)
}

// CleanPlan shows what would be deleted now, and deletes nothing.
func (h *Household) CleanPlan(ctx context.Context, target string) (out []CleanPC, err error) {
	t, err := h.target(target)
	if err != nil {
		return nil, err
	}
	if err := t.checkCleanLogin(ctx); err != nil {
		return nil, err
	}
	rs, err := localRestic(nil)
	if err != nil {
		return nil, err
	}
	err = t.eachPC(func(id string) error {
		p, err := h.look(ctx, rs, t, id, false)
		if errors.Is(err, remote.ErrNoBackups) {
			return nil
		}
		if err == nil {
			out = append(out, p)
		}
		return err
	})
	return out, err
}

// mayDelete asks a rest-server whether this login may delete, with a file that does not exist.
func mayDelete(ctx context.Context, address, user, password string) (status int, err error) {
	u, err := url.Parse(address)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u.JoinPath(user, "hearthguard-check", "data", strings.Repeat("0", 64)).String(), nil)
	if err != nil {
		return 0, err
	}
	req.SetBasicAuth(user, password)
	c := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		return 0, errors.New(i18n.T("The backup server does not answer at this address."))
	}
	res.Body.Close()
	return res.StatusCode, nil
}

// CheckBackupGuard finds out whether the PCs can delete backups on a rest-server
// (--append-only is missing). target "" = all. The error names servers that gave no answer to
// that; what is known about them stays.
func (h *Household) CheckBackupGuard(ctx context.Context, target string) error {
	var errs []error
	for _, t := range h.BackupTargets() {
		if t.Kind != remote.KindREST || target != "" && t.ID != target {
			continue
		}
		status, err := mayDelete(ctx, t.Address, t.User, t.Password)
		open := status == http.StatusOK || status == http.StatusNotFound
		if err == nil && !open && status != http.StatusForbidden {
			err = cleanRefused(status)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf(i18n.T("%s: could not check whether the PCs can delete backups there: %w"), t.Name, err))
			continue
		}
		if open == t.Unprotected {
			continue
		}
		errs = append(errs, h.change(func() error {
			if x := h.backupTarget(t.ID); x != nil && x.Address == t.Address && x.User == t.User && x.Password == t.Password {
				x.Unprotected = open
			}
			return nil
		}))
	}
	return errors.Join(errs...)
}

// CheckBackupGuardDue does that once a day, and every hour as long as something is wrong.
func (h *Household) CheckBackupGuardDue(ctx context.Context) {
	h.mu.Lock()
	now := h.Now()
	due := !now.Before(h.guardNext)
	if due {
		h.guardNext = now.Add(time.Hour)
	}
	h.mu.Unlock()
	if !due || h.CheckBackupGuard(ctx, "") != nil || slices.ContainsFunc(h.BackupTargets(), func(t BackupTarget) bool { return t.Unprotected }) {
		return
	}
	h.mu.Lock()
	h.guardNext = now.Add(24 * time.Hour)
	h.mu.Unlock()
}

// SetCleanLogin stores the login for deleting if it works and the PCs cannot use it.
func (h *Household) SetCleanLogin(ctx context.Context, target, address, password string) error {
	t, err := h.target(target)
	if err != nil {
		return err
	}
	if !t.CanClean() {
		return errors.New(i18n.T("Old backups can only be deleted on a rest-server so far."))
	}
	if address, err = remote.CheckBackupServer(t.Kind, address); err != nil {
		return err
	}
	if password == "" {
		return ErrNoCleanLogin
	}
	with := t
	with.CleanAddress, with.CleanPassword = address, password
	if err := with.checkCleanLogin(ctx); err != nil {
		return err
	}
	if address != t.Address { // otherwise the PCs can delete there anyway
		if password == t.Password {
			return errSamePassword
		}
		status, err := mayDelete(ctx, address, t.User, t.Password)
		if err != nil {
			return err
		}
		if status != http.StatusUnauthorized {
			return errors.New(i18n.T("The password of the PCs works at this address, too, so malicious software there could delete the backups. The second server needs a password file of its own."))
		}
	}
	return h.change(func() error {
		t := h.backupTarget(target)
		if t == nil {
			return ErrNotFound
		}
		t.CleanAddress, t.CleanPassword, t.CleanError = address, password, ""
		return nil
	})
}

// SetClean switches the weekly deleting on or off.
func (h *Household) SetClean(target string, on bool) error {
	return h.change(func() error {
		t := h.backupTarget(target)
		if t == nil {
			return ErrNotFound
		}
		if on && t.CleanPassword == "" {
			return ErrNoCleanLogin
		}
		t.Clean, t.CleanError = on, ""
		return nil
	})
}

// Clean deletes the old backups there now.
func (h *Household) Clean(ctx context.Context, target string) error {
	if !h.cleaning.TryLock() {
		return errBackupsBusy
	}
	defer h.cleaning.Unlock()
	f, err := h.holdBackups(syscall.LOCK_EX)
	if err != nil {
		return err
	}
	defer f.Close()
	return h.clean(ctx, f, target, func(BackupPC) bool { return true })
}

// CleanDue deletes the old backups everywhere it is switched on and a week has passed.
// Errors are kept with the destination.
func (h *Household) CleanDue(ctx context.Context) {
	if !h.cleaning.TryLock() {
		return
	}
	defer h.cleaning.Unlock()
	now := h.Now()
	if now.Before(h.cleanPause) {
		return
	}
	due := func(pc BackupPC) bool { return now.Sub(pc.Cleaned) >= cleanEvery }
	for _, t := range h.BackupTargets() {
		if t.Clean && slices.ContainsFunc(slices.Collect(maps.Values(t.PCs)), func(pc BackupPC) bool { return pc.Key != "" && due(pc) }) {
			f, err := h.holdBackups(syscall.LOCK_EX)
			if err != nil {
				return
			}
			if h.clean(ctx, f, t.ID, due) != nil {
				h.cleanPause = now.Add(cleanRetry)
			}
			f.Close()
		}
	}
}

// call with h.cleaning and hold (see holdBackups) held
func (h *Household) clean(ctx context.Context, hold *os.File, target string, due func(pc BackupPC) bool) error {
	t, err := h.target(target)
	if err != nil {
		return err
	}
	rs, err := localRestic(hold)
	if err != nil {
		return err
	}
	if err = t.checkCleanLogin(ctx); err == nil {
		err = t.eachPC(func(id string) error {
			if !due(t.PCs[id]) {
				return nil
			}
			p, err := h.look(ctx, rs, t, id, true)
			if err == nil {
				err = t.cleanRepo(id).Forget(ctx, rs, p.Drop)
			}
			if err != nil && !errors.Is(err, remote.ErrNoBackups) {
				return err
			}
			return h.change(func() error {
				if x := h.backupTarget(target); x != nil {
					if pc, ok := x.PCs[id]; ok {
						pc.Cleaned = h.Now().Round(0)
						x.PCs[id] = pc
					}
				}
				return nil
			})
		})
	}
	text := ""
	if err != nil {
		text = err.Error()
	}
	if text == t.CleanError {
		return err
	}
	return errors.Join(err, h.change(func() error {
		if x := h.backupTarget(target); x != nil {
			x.CleanError = text
		}
		return nil
	}))
}
