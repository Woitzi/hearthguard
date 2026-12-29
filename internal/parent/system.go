package parent

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// SystemBackup: the daily backup of a PC to that destination also saves the whole system.
func (h *Household) SystemBackup(ctx context.Context, id, target string, on bool) error {
	return h.on(id, func(pc remote.PC, pw string) error { return pc.SystemBackup(ctx, pw, target, on) })
}

// LiveSystem is a PC that was started from a USB stick, to get its system back.
type LiveSystem struct {
	pc       remote.PC
	password string
	dir      string
}

// ConnectLive logs in to a live system. Its SSH key is new each time, so it is only
// remembered until Hearthguard is closed. At the first contact it returns a HostKeyError.
func ConnectLive(ctx context.Context, host, admin, password, askPass string) (*LiveSystem, error) {
	dir, err := os.MkdirTemp("", "hearthguard-live-")
	if err != nil {
		return nil, err
	}
	known := filepath.Join(dir, "known_hosts")
	if strings.Contains(known, " ") { // ssh would take it for two files
		os.RemoveAll(dir)
		return nil, errors.New("invalid temporary folder")
	}
	l := &LiveSystem{pc: remote.PC{Host: strings.TrimSpace(host), Admin: strings.TrimSpace(admin), KnownHosts: known}, password: password, dir: dir}
	line, confirmed := liveKeys.Load(l.pc.Host)
	if confirmed {
		if err := os.WriteFile(known, []byte(line.(string)), 0o600); err != nil {
			l.Close()
			return nil, err
		}
	}
	save := func(_ context.Context, _, name, key string) error {
		liveKeys.Store(l.pc.Host, name+" "+key+"\n")
		return nil
	}
	if err := ensureAccess(ctx, host, admin, password, askPass, save, remote.KnownHostsOptions(known)...); err != nil {
		l.Close()
		if confirmed && isChangedHost(err.Error()) { // started again: it has to be confirmed again
			liveKeys.Delete(l.pc.Host)
			return ConnectLive(ctx, host, admin, password, askPass)
		}
		return nil, err
	}
	return l, nil
}

func (l *LiveSystem) Close() { os.RemoveAll(l.dir) }

func (l *LiveSystem) Disks(ctx context.Context) ([]remote.LiveDisk, error) {
	return l.pc.LiveDisks(ctx, l.password)
}

// LiveSnapshots lists the backups of the whole PC source.
func (h *Household) LiveSnapshots(ctx context.Context, l *LiveSystem, target, source string) (out []remote.Snapshot, err error) {
	repo, err := h.findRepo(target, source)
	if err != nil {
		return nil, err
	}
	list, err := l.pc.Snapshots(ctx, l.password, repo)
	for _, s := range list {
		if s.System() {
			out = append(out, s)
		}
	}
	if err == nil && len(out) == 0 {
		err = errors.New(i18n.T("There is no backup of the whole PC there."))
	}
	return out, err
}

// RestoreSystem erases the disk and brings the PC back. live hears how it goes. The SSH host
// keys of the PC come along and are recorded here.
func (h *Household) RestoreSystem(ctx context.Context, l *LiveSystem, target, source, snapshot string, disk remote.LiveDisk, live func(line string)) error {
	repo, err := h.findRepo(target, source)
	if err != nil {
		return err
	}
	f, err := h.holdBackups(syscall.LOCK_SH)
	if err != nil {
		return err
	}
	defer f.Close()
	pc := l.pc
	pc.Live = live
	keys, err := pc.RestoreSystem(ctx, l.password, repo, snapshot, disk)
	if err == nil {
		err = h.vpnRestored(source)
	}
	h.mu.Lock()
	host := ""
	if d := h.device(source); d != nil {
		host = d.Host
	}
	h.mu.Unlock()
	if host == "" || len(keys) == 0 {
		return err
	}
	// Something else may have answered at its address in the meantime, e.g. the live system.
	if e := pinHostKeys(context.WithoutCancel(ctx), host, keys); e != nil {
		err = errors.Join(err, fmt.Errorf(i18n.T("The PC is back, only its SSH key could not be recorded on this PC: %w"), e))
	}
	return err
}

// FindBackupSource finds a PC that has backups there, by name or ID. It need not be in
// Hearthguard any more.
func (h *Household) FindBackupSource(target, s string) (id, name string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	t := h.backupTarget(target)
	if t == nil {
		return "", "", ErrNotFound
	}
	id, err = find(s, slices.Sorted(maps.Keys(t.PCs)), func(dev string) (string, bool) {
		return dev, dev == s || strings.EqualFold(t.PCs[dev].Name, s)
	})
	return id, t.PCs[id].Name, err
}
