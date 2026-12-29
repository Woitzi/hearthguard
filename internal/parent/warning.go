package parent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/protocol"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// Warnings: what an administrator should take care of. They are stored with the PC, so a
// restart of the app does not report everything again, and an ignored one stays ignored
// until it has gone away.

type Warning struct {
	Kind  string    `json:"kind"`
	Name  string    `json:"name,omitempty"` // drive, service or image
	N     int       `json:"n,omitempty"`    // percent used or number of updates
	Since time.Time `json:"since"`
	// Told: the user got a notification
	Told    bool `json:"told,omitempty"`
	Ignored bool `json:"ignored,omitempty"`
}

const (
	WarnDisk     = "disk"
	WarnSecurity = "security"
	WarnLists    = "lists"  // no search for updates for over a week
	WarnSystem   = "system" // newer image, the running one is over two weeks old
	WarnRestart  = "restart"
	WarnService  = "service"
	WarnUnseen   = "unseen"
	WarnBackup   = "backup" // no successful backup for days
	// the same for the whole PC
	WarnWholeBackup = "whole-backup"
	// WarnUnchecked: a PC answers, but the check or a part of it fails again and again
	WarnUnchecked = "unchecked"
)

const (
	healthEvery = time.Hour
	healthRetry = 10 * time.Minute // after an error
	healthTime  = 100 * time.Second

	unseenAfter    = 14 * 24 * time.Hour
	unseenDays     = 5 // on so many days Hearthguard was running and got no answer
	uncheckedAfter = 24 * time.Hour
	restartAfter   = 3 * 24 * time.Hour
	// many PCs install security updates by themselves within a day or two
	securityAfter = 2 * 24 * time.Hour
)

func (w Warning) Key() string { return w.Kind + "/" + w.Name }

// due: some may wait for a while. online: a PC that is switched off gets its restart anyway.
func (w Warning) due(online bool, now time.Time) bool {
	switch w.Kind {
	case WarnRestart:
		return online && now.Sub(w.Since) >= restartAfter
	case WarnUnchecked:
		return now.Sub(w.Since) >= uncheckedAfter
	}
	return true
}

func (w Warning) notify(online bool, now time.Time) bool {
	return !w.Told && !w.Ignored && w.due(online, now) && (w.Kind != WarnSecurity || now.Sub(w.Since) >= securityAfter)
}

// DueWarnings returns what should be shown now.
func (d DeviceView) DueWarnings(now time.Time) (active, ignored []Warning) {
	for _, w := range d.Warnings {
		switch {
		case !w.due(d.Online(), now):
		case w.Ignored:
			ignored = append(ignored, w)
		default:
			active = append(active, w)
		}
	}
	return active, ignored
}

// diskFull: less than a tenth free and less than 50 GB. A warning goes away only with a bit
// more, so that it does not come and go.
func diskFull(d remote.Disk, warned bool) bool {
	share, limit := uint64(10), uint64(50e9)
	if warned {
		share, limit = 12, 60e9
	}
	return d.Total > 0 && d.Free*100 < (d.Used+d.Free)*share && d.Free < limit
}

// findWarning returns the warning there was (true) or a new one.
func findWarning(old []Warning, kind, name string, now time.Time) (Warning, bool) {
	w := Warning{Kind: kind, Name: name, Since: now}
	if i := slices.IndexFunc(old, func(o Warning) bool { return o.Key() == w.Key() }); i >= 0 {
		return old[i], true
	}
	return w, false
}

// checked returns the warnings after a check. restart: an update waits for one; boot: when
// the PC was started.
func checked(old []Warning, h remote.Health, restart bool, boot, now time.Time) []Warning {
	var out []Warning
	find := func(kind, name string) (Warning, bool) { return findWarning(old, kind, name, now) }
	add := func(kind, name string, n int) {
		w, _ := find(kind, name)
		w.N = n
		out = append(out, w)
	}
	keep := func(kind string) {
		for _, w := range old {
			if w.Kind == kind {
				out = append(out, w)
			}
		}
	}
	unknown := func(part string) bool { return slices.Contains(h.Unknown, part) }
	if unknown("disks") {
		keep(WarnDisk)
	}
	for _, d := range h.Disks {
		if _, warned := find(WarnDisk, d.Mount); diskFull(d, warned) {
			add(WarnDisk, d.Mount, int(d.Used*100/max(d.Used+d.Free, 1)))
		}
	}
	if unknown("security") {
		keep(WarnSecurity)
	} else if h.Security > 0 {
		add(WarnSecurity, "", h.Security)
	}
	if h.ListsOld {
		add(WarnLists, "", 0)
	}
	if unknown("system") {
		keep(WarnSystem)
	} else if h.System != "" {
		add(WarnSystem, "", 0)
	}
	if restart {
		w, _ := find(WarnRestart, "")
		if w.Since.Before(boot) { // restarted since then, this is another update
			w = Warning{Kind: WarnRestart, Since: now}
		}
		out = append(out, w)
	}
	if unknown("services") {
		keep(WarnService)
	}
	for _, s := range h.Failed {
		add(WarnService, s, 0)
	}
	if len(h.Unknown) > 0 {
		add(WarnUnchecked, "", 0)
	}
	return out
}

// unchecked: the check failed, so everything else stays as it was.
func unchecked(old []Warning, now time.Time) []Warning {
	if slices.ContainsFunc(old, func(w Warning) bool { return w.Kind == WarnUnchecked }) {
		return old
	}
	return append(slices.Clone(old), Warning{Kind: WarnUnchecked, Since: now})
}

// Missed: the days on which a PC did not answer since the last contact. Days on which this
// PC was off itself, e.g. holidays, say nothing.
type Missed struct {
	Day  string `json:"day"` // the last one
	Days int    `json:"days"`
}

func (m Missed) next(gone bool, day string) Missed {
	switch {
	case !gone:
		return Missed{}
	case m.Day == day:
		return m
	}
	return Missed{day, m.Days + 1}
}

// unseen adds or removes the warning about a PC that has not answered for a long time.
func unseen(old []Warning, gone bool, last, now time.Time) []Warning {
	i := slices.IndexFunc(old, func(w Warning) bool { return w.Kind == WarnUnseen })
	switch gone = gone && !last.IsZero() && now.Sub(last) >= unseenAfter; {
	case gone && i < 0:
		return append(slices.Clone(old), Warning{Kind: WarnUnseen, Since: last})
	case !gone && i >= 0:
		return slices.Delete(slices.Clone(old), i, i+1)
	}
	return old
}

// health of a PC: when to look again.
type nextCheck struct {
	at     time.Time
	uptime int64 // at the last check; less than that = restarted since
}

// CheckSoon: something was changed on that PC ("" = look at all of them again). It also
// tries a login again that failed before.
func (h *Household) CheckSoon(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if id == "" {
		clear(h.checks)
		clear(h.loginPause)
	} else {
		h.forgetChecks(id)
	}
}

// forgetChecks: call with h.mu held.
func (h *Household) forgetChecks(id string) {
	delete(h.checks, id)
	delete(h.loginPause, id)
}

// NewWarning: a warning the user has not been told of yet.
type NewWarning struct {
	Device string // its name
	Warning
}

// CheckWarnings looks at every PC whose turn it is and returns what is new; the error names
// the PCs that could not be checked. The PCs must have been synced before.
func (h *Household) CheckWarnings(ctx context.Context) ([]NewWarning, error) {
	if !h.checking.TryLock() {
		return nil, nil
	}
	defer h.checking.Unlock()
	type result struct {
		remote.Health
		status live
		err    error
	}
	wall := func() time.Time { return h.Now().Round(0) } // see add in history.go
	h.mu.Lock()
	h.refresh()
	var ids []string
	for _, d := range h.d.Devices {
		l, c := h.live[d.ID], h.checks[d.ID]
		if !l.online() || h.Now().Before(h.loginPause[d.ID]) {
			continue
		}
		if up := uptimeOf(l); up < c.uptime || !wall().Before(c.at) {
			ids = append(ids, d.ID)
		}
	}
	h.mu.Unlock()

	var wg sync.WaitGroup
	results := make([]*result, len(ids))
	for i, id := range ids {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, healthTime)
			defer cancel()
			h.mu.Lock()
			r := &result{status: h.live[id]}
			h.checks[id] = nextCheck{wall().Add(healthEvery), uptimeOf(r.status)} // CheckSoon may cancel it meanwhile
			h.mu.Unlock()
			r.err = h.on(id, func(pc remote.PC, _ string) (err error) {
				r.Health, err = pc.Health(ctx)
				return err
			})
			if r.err != nil {
				h.pauseLogin(id, r.err)
				h.mu.Lock()
				h.checks[id] = nextCheck{wall().Add(healthRetry), uptimeOf(r.status)}
				h.mu.Unlock()
			}
			results[i] = r
		})
	}
	wg.Wait()

	now := wall()
	day := protocol.Day(now.In(h.Loc))
	var news []NewWarning
	var errs []error
	for i, r := range results {
		if r.err != nil {
			errs = append(errs, r.err)
		} else if len(r.Unknown) > 0 {
			errs = append(errs, fmt.Errorf(i18n.T("%s: could not be checked: %s"), h.deviceName(ids[i]), strings.Join(r.Unknown, ", ")))
		}
	}
	// next: the warnings of a PC as they are now; told are those to report
	next := func(d *Device) (w []Warning, missed Missed, told []Warning) {
		l := h.live[d.ID]
		w, missed = d.Warnings, d.Missed.next(l.err != "", day)
		if i := slices.Index(ids, d.ID); i >= 0 && results[i].err != nil {
			w = unchecked(w, now)
		} else if i >= 0 {
			restart, boot := false, time.Time{}
			if st := results[i].status.status; st.Info != nil {
				restart, boot = st.Info.RebootNeeded, now.Add(-time.Duration(st.Info.UptimeSeconds)*time.Second)
			}
			w = append(checked(w, results[i].Health, restart, boot, now), backupWarnings(w, h.backupsOf(d.ID, results[i].Backups), boot, now)...)
		}
		w = unseen(w, missed.Days >= unseenDays, d.LastSeen, now)
		w = slices.Clone(w)
		for i := range w {
			if w[i].notify(l.online(), now) {
				w[i].Told = true
				told = append(told, w[i])
			}
		}
		return w, missed, told
	}
	h.mu.Lock()
	changed := slices.ContainsFunc(h.d.Devices, func(d *Device) bool {
		w, missed, _ := next(d)
		return missed != d.Missed || !slices.EqualFunc(d.Warnings, w, sameWarning)
	})
	h.mu.Unlock()
	if !changed { // most of the time; the file stays untouched
		return nil, errors.Join(errs...)
	}
	if err := h.change(func() error {
		for _, d := range h.d.Devices {
			w, missed, told := next(d)
			for _, x := range told {
				news = append(news, NewWarning{d.Name, x})
			}
			d.Warnings, d.Missed = w, missed
		}
		return nil
	}); err != nil {
		return nil, errors.Join(append(errs, err)...)
	}
	return news, errors.Join(errs...)
}

func sameWarning(a, b Warning) bool {
	since := a.Since.Equal(b.Since)
	a.Since, b.Since = time.Time{}, time.Time{}
	return since && a == b
}

func uptimeOf(l live) int64 {
	if l.status == nil || l.status.Info == nil {
		return 0
	}
	return l.status.Info.UptimeSeconds
}

// IgnoreWarning hides a warning until it has gone away, or shows it again.
func (h *Household) IgnoreWarning(id, key string, ignored bool) error {
	return h.change(func() error {
		d := h.device(id)
		if d == nil {
			return ErrNotFound
		}
		d.Warnings = slices.Clone(d.Warnings) // shown elsewhere
		for i := range d.Warnings {
			if d.Warnings[i].Key() == key {
				d.Warnings[i].Ignored = ignored
			}
		}
		return nil
	})
}
