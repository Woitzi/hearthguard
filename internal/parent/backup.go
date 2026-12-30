package parent

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// Backups: destinations that the PCs save the home folders to, each PC on its own.

// BackupTarget is a server for backups. All PCs use the same login there; what they save is
// encrypted with a key of their own.
type BackupTarget struct {
	ID       string `json:"id"`
	Kind     string `json:"kind,omitempty"` // remote.Kind…
	Name     string `json:"name"`
	Address  string `json:"address"`
	Path     string `json:"path,omitempty"` // folder there, or the bucket
	User     string `json:"user"`
	Password string `json:"password"`
	// SFTP without a password: the PCs log in with this key, the server has to know it
	SSHKey    string `json:"ssh_key,omitempty"`
	SSHPublic string `json:"ssh_public,omitempty"`
	// for the snapshots of a Hetzner Storage Box. Stays on this PC: with it, the snapshots
	// that protect the backups can be deleted.
	HetznerToken string `json:"hetzner_token,omitempty"`
	// for deleting old backups, see clean.go. Stays on this PC as well.
	CleanAddress  string `json:"clean_address,omitempty"`
	CleanPassword string `json:"clean_password,omitempty"`
	Clean         bool   `json:"clean,omitempty"`       // every week
	CleanError    string `json:"clean_error,omitempty"` // of the last time
	// Unprotected: the PCs can delete backups there, although a rest-server can forbid that
	Unprotected bool `json:"unprotected,omitempty"`
	// PCs by device ID. They stay when a PC is removed: its backups are still there, and
	// nobody can read them without the key.
	PCs map[string]BackupPC `json:"pcs,omitempty"`
}

type BackupPC struct {
	Name   string    `json:"name"`
	Folder string    `json:"folder"` // on the server
	Key    string    `json:"key"`
	On     bool      `json:"on,omitempty"`
	Since  time.Time `json:"since,omitzero"` // switched on

	Choice remote.BackupChoice `json:"choice,omitzero"`  // what is saved
	Unsure bool                `json:"unsure,omitempty"` // whether the PC got it

	Cleaned time.Time `json:"cleaned,omitzero"` // old backups deleted; zero = not finished
	// when this PC looked for backups to delete, and when each of them had arrived
	Looked  time.Time            `json:"looked,omitzero"`
	Arrived map[string]time.Time `json:"arrived,omitempty"`
}

func (t BackupTarget) repo(id string) remote.Repo {
	return remote.Repo{ID: t.ID, Kind: t.Kind, Address: t.Address, Path: t.Path, User: t.User, Password: t.Password, SSHKey: t.SSHKey,
		Folder: t.PCs[id].Folder, Key: t.PCs[id].Key, Choice: t.PCs[id].Choice}
}

// Recovery: everything needed to get at the backups without Hearthguard, with restic.
func (t BackupTarget) Recovery() string {
	var b strings.Builder
	fmt.Fprintf(&b, i18n.T("Server: %s\nUser: %s\nPassword: %s\n"), t.Address, t.User, t.Password)
	if t.Kind == remote.KindNextcloud {
		b.WriteString(i18n.T("restic needs rclone for this, with a WebDAV connection called HG to this Nextcloud.") + "\n")
	}
	if t.SSHKey != "" {
		b.WriteString(i18n.T("SSH key:") + "\n" + t.SSHKey + "\n")
	}
	for _, id := range slices.SortedFunc(maps.Keys(t.PCs), func(a, b string) int { return cmp.Compare(t.PCs[a].Name, t.PCs[b].Name) }) {
		fmt.Fprintf(&b, i18n.T("\n%s\n  Repository: %s\n  Key: %s\n"), t.PCs[id].Name, t.repo(id).Location(), t.PCs[id].Key)
	}
	return b.String()
}

// call with h.mu held
func (h *Household) backupTarget(id string) *BackupTarget {
	for _, t := range h.d.Backups {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// FindBackupTarget finds a destination by ID or name.
func (h *Household) FindBackupTarget(s string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	return find(s, h.d.Backups, func(t *BackupTarget) (string, bool) { return t.ID, t.ID == s || strings.EqualFold(t.Name, s) })
}

// BackupTargets returns copies.
func (h *Household) BackupTargets() []BackupTarget {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	var out []BackupTarget
	for _, t := range h.d.Backups {
		c := *t
		c.PCs = maps.Clone(t.PCs)
		out = append(out, c)
	}
	return out
}

// SaveBackupTarget adds a destination (ID "") or changes one. PCs that use it already keep
// the old data until the backup is switched on there again.
func (h *Household) SaveBackupTarget(t BackupTarget) (string, error) {
	var err error
	if !slices.Contains(remote.Kinds, t.Kind) {
		return "", errors.New("unknown kind of backup destination")
	}
	if t.Address, err = remote.CheckBackupServer(t.Kind, t.Address); err != nil {
		return "", err
	}
	if t.Path, err = remote.CheckBackupPath(t.Kind, t.Path); err != nil {
		return "", err
	}
	t.Name, t.User = cleanName(t.Name), strings.TrimSpace(t.User)
	if err := remote.CheckBackupUser(t.Kind, t.User); err != nil {
		return "", err
	}
	switch {
	case t.Name == "", t.Password == "" && t.Kind != remote.KindSFTP:
		return "", errors.New(i18n.T("Name, user and password are needed."))
	case t.Password != "":
		t.SSHKey, t.SSHPublic = "", ""
	case t.SSHKey == "":
		if t.SSHKey, t.SSHPublic, err = newSSHKey(); err != nil {
			return "", err
		}
	}
	err = h.change(func() error {
		for _, o := range h.d.Backups {
			if o.ID != t.ID && strings.EqualFold(o.Name, t.Name) {
				return fmt.Errorf(i18n.T("There is already a destination called \"%s\"."), t.Name)
			}
		}
		if t.ID == "" {
			t.ID, t.PCs = strings.ToLower(rand.Text()[:10]), nil
			h.d.Backups = append(h.d.Backups, &t)
			return nil
		}
		o := h.backupTarget(t.ID)
		if o == nil {
			return ErrNotFound
		}
		if o.Kind != t.Kind {
			return errors.New("the kind of a destination cannot be changed")
		}
		// the PCs get the new one; without --append-only it was the same all along
		if o.CleanPassword != "" && t.Password == o.CleanPassword && o.CleanAddress != o.Address {
			return errSamePassword
		}
		t.PCs = o.PCs
		t.Unprotected = o.Unprotected && t.Address == o.Address && t.User == o.User && t.Password == o.Password // otherwise see CheckBackupGuard
		*o = t
		return nil
	})
	return t.ID, err
}

// newSSHKey returns a private key and the line for authorized_keys.
func newSSHKey() (private, public string, err error) {
	dir, err := os.MkdirTemp("", "hearthguard-key-")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "hearthguard-backup", "-f", file).CombinedOutput(); err != nil {
		return "", "", fmt.Errorf("ssh-keygen: %s", cmp.Or(strings.TrimSpace(string(out)), err.Error()))
	}
	a, err := os.ReadFile(file)
	if err != nil {
		return "", "", err
	}
	b, err := os.ReadFile(file + ".pub")
	return strings.TrimSpace(string(a)), strings.TrimSpace(string(b)), err
}

// RemoveBackupTarget forgets a destination that no PC uses any more, together with the keys.
func (h *Household) RemoveBackupTarget(id string) error {
	return h.change(func() error {
		t := h.backupTarget(id)
		if t == nil {
			return ErrNotFound
		}
		for dev, pc := range t.PCs {
			if pc.On && h.device(dev) != nil {
				return fmt.Errorf(i18n.T("%s still saves its backups there. Please switch that off first."), pc.Name)
			}
		}
		h.d.Backups = slices.DeleteFunc(h.d.Backups, func(t *BackupTarget) bool { return t.ID == id })
		return nil
	})
}

// StartBackup makes a PC save its home folders there every day and starts the first backup.
func (h *Household) StartBackup(ctx context.Context, id, target string) error {
	set := func(edit func(pc *BackupPC)) (repo remote.Repo, err error) {
		err = h.change(func() error {
			d, x := h.device(id), h.backupTarget(target)
			if d == nil || x == nil {
				return ErrNotFound
			}
			pc := x.PCs[id]
			pc.Name = d.Name
			edit(&pc)
			if x.PCs == nil {
				x.PCs = map[string]BackupPC{}
			}
			x.PCs[id] = pc
			repo = x.repo(id)
			return nil
		})
		return repo, err
	}
	// Stored before anything happens there: the key must not get lost, and if the connection
	// breaks, the PC may be doing backups although there was an error.
	was := false
	repo, err := set(func(pc *BackupPC) {
		if pc.Key == "" {
			pc.Folder, pc.Key = id, rand.Text()
		}
		if was = pc.On; !was {
			pc.On, pc.Since = true, h.Now().Round(0)
		}
	})
	if err != nil {
		return err
	}
	err = h.on(id, func(pc remote.PC, pw string) error {
		err := pc.StartBackup(ctx, pw, repo)
		if err == nil {
			_, err = set(func(pc *BackupPC) { pc.Unsure = false })
			return err
		}
		if was {
			return err
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
		defer cancel()
		states, stateErr := pc.Backups(ctx)
		if stateErr == nil && !slices.ContainsFunc(states, func(s remote.BackupState) bool { return s.ID == target }) {
			_, offErr := set(func(pc *BackupPC) { pc.On = false })
			return cmp.Or(offErr, err)
		}
		return err
	})
	return err
}

// stopBackups: the PC leaves Hearthguard, so nobody could end its backups later.
func (h *Household) stopBackups(ctx context.Context, id string) error {
	h.mu.Lock()
	h.refresh()
	list := h.backupsOf(id, nil)
	h.mu.Unlock()
	for _, b := range list {
		if err := h.StopBackup(ctx, id, b.Target); err != nil {
			return err
		}
	}
	return nil
}

// moveBackups: a PC got a new ID. Call within change.
func (h *Household) moveBackups(from, to string) {
	for _, t := range h.d.Backups {
		if pc, ok := t.PCs[from]; ok {
			if t.PCs[to].Key == "" { // otherwise it has backups under both, no key may get lost
				t.PCs[to] = pc
				delete(t.PCs, from)
			}
		}
	}
}

// StopBackup ends the daily backup; what is on the server stays there.
func (h *Household) StopBackup(ctx context.Context, id, target string) error {
	defer h.CheckSoon(id)
	if err := h.on(id, func(pc remote.PC, pw string) error { return pc.StopBackup(ctx, pw, target) }); err != nil {
		return err
	}
	return h.change(func() error {
		if t := h.backupTarget(target); t != nil {
			if pc, ok := t.PCs[id]; ok {
				pc.On = false
				t.PCs[id] = pc
			}
		}
		return nil
	})
}

// BackupNow starts a backup; name (may be "") helps to find it again.
func (h *Household) BackupNow(ctx context.Context, id, target, name string) error {
	return h.on(id, func(pc remote.PC, pw string) error { return pc.BackupNow(ctx, pw, target, name) })
}

// BackupSources looks what a PC has to save.
func (h *Household) BackupSources(ctx context.Context, id string) (s remote.BackupSources, err error) {
	err = h.on(id, func(pc remote.PC, pw string) (err error) {
		s, err = pc.BackupSources(ctx, pw)
		return err
	})
	return s, err
}

// SetBackupChoice changes what the next backups of a PC contain. It returns the folders that
// are not there.
func (h *Household) SetBackupChoice(ctx context.Context, id, target string, c remote.BackupChoice) (missing []string, err error) {
	repo, err := h.findRepo(target, id)
	if err != nil {
		return nil, err
	}
	repo.Choice = c
	err = h.on(id, func(pc remote.PC, pw string) (err error) {
		missing, err = pc.SetBackupChoice(ctx, pw, repo)
		return err
	})
	var password *PasswordError
	var key *HostKeyError
	if errors.As(err, &password) || errors.As(err, &key) {
		return nil, err // nothing happened yet
	}
	saveErr := h.change(func() error {
		t := h.backupTarget(target)
		if t == nil {
			return ErrNotFound
		}
		pc, ok := t.PCs[id]
		if !ok {
			return ErrNotFound
		}
		if pc.Unsure = err != nil; !pc.Unsure {
			pc.Choice = c
		}
		t.PCs[id] = pc
		return nil
	})
	return missing, cmp.Or(err, saveErr)
}

// Backup: a destination of a PC and how it is going there.
type Backup struct {
	Target string // ID
	Name   string
	Since  time.Time
	remote.BackupState
	Whole  bool // of the whole PC, see Parts
	Choice remote.BackupChoice
	Unsure bool // whether the PC got the last change of it
}

// Parts returns the backup of the home folders, and that of the whole PC if there is one.
func (b Backup) Parts() []Backup {
	if b.System == nil {
		return []Backup{b}
	}
	w := b
	w.BackupState, w.Whole, w.Since = *b.System, true, b.System.Since
	w.Running = b.Running
	if p := b.Progress; p != nil && p.Part == "system" {
		b.Progress, w.Progress = nil, p
	}
	b.System = nil
	return []Backup{b, w}
}

// Backups asks a PC about its backups. One that is missing there has an empty state.
func (h *Household) Backups(ctx context.Context, id string) (out []Backup, err error) {
	var states []remote.BackupState
	err = h.on(id, func(pc remote.PC, _ string) (err error) {
		states, err = pc.Backups(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.backupsOf(id, states), nil
}

// call with h.mu held
func (h *Household) backupsOf(id string, states []remote.BackupState) (out []Backup) {
	for _, t := range h.d.Backups {
		if pc := t.PCs[id]; pc.On {
			b := Backup{Target: t.ID, Name: t.Name, Since: pc.Since, Choice: pc.Choice, Unsure: pc.Unsure}
			if i := slices.IndexFunc(states, func(s remote.BackupState) bool { return s.ID == t.ID }); i >= 0 {
				b.BackupState = states[i]
			}
			out = append(out, b)
		}
	}
	return out
}

func (h *Household) findRepo(target, source string) (remote.Repo, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	t := h.backupTarget(target)
	if t == nil || t.PCs[source].Key == "" {
		return remote.Repo{}, ErrNotFound
	}
	return t.repo(source), nil
}

// Snapshots lists what the PC source has saved; the PC id fetches it. They differ if a new
// PC takes over the files of an old one.
func (h *Household) Snapshots(ctx context.Context, id, target, source string) (list []remote.Snapshot, err error) {
	repo, err := h.findRepo(target, source)
	if err != nil {
		return nil, err
	}
	err = h.on(id, func(pc remote.PC, pw string) (err error) {
		list, err = pc.Snapshots(ctx, pw, repo)
		return err
	})
	return list, err
}

// Restore puts files of an account into a new folder in its home on the PC id and returns
// that folder. Without an account, file is a whole path, and the folder is in the home of root.
func (h *Household) Restore(ctx context.Context, id, target, source, snapshot, account, file string) (folder string, err error) {
	repo, err := h.findRepo(target, source)
	if err != nil {
		return "", err
	}
	f, err := h.holdBackups(syscall.LOCK_SH)
	if err != nil {
		return "", err
	}
	defer f.Close()
	err = h.on(id, func(pc remote.PC, pw string) (err error) {
		if account == "" {
			folder, err = pc.RestoreFolder(ctx, pw, repo, snapshot, file)
			return err
		}
		folder, err = pc.Restore(ctx, pw, repo, snapshot, account, file)
		return err
	})
	return folder, err
}

const (
	backupOld = 3 * 24 * time.Hour
	// after a longer time off, the PC first gets the chance to catch up on it
	backupGrace = 3 * time.Hour
	// but not forever, some are never on for that long
	backupVeryOld = 14 * 24 * time.Hour
)

// backupWarnings: destinations without a successful backup for too long.
func backupWarnings(old []Warning, backups []Backup, boot, now time.Time) (out []Warning) {
	var all []Backup
	for _, b := range backups {
		all = append(all, b.Parts()...)
	}
	for _, b := range all {
		last := b.Since
		if b.OK.After(last) {
			last = b.OK
		}
		age := now.Sub(last)
		if age < backupOld {
			continue
		}
		kind := WarnBackup
		if b.Whole {
			kind = WarnWholeBackup
		}
		w, known := findWarning(old, kind, b.Name, now)
		if !known && now.Sub(boot) < backupGrace && age < backupVeryOld && !b.Tried.After(boot) {
			continue
		}
		w.N = int(age / (24 * time.Hour))
		out = append(out, w)
	}
	return out
}
