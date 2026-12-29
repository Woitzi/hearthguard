package parent

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/remote"
)

func TestBackupTargets(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "h.json")
	h, _ := Open(path, time.Local, noAgent{t})
	fail := true
	h.pc = func(Device) remote.PC {
		return remote.PC{Shell: func(context.Context, string) (string, string, error) {
			if fail {
				return "", "no route", errors.New("exit")
			}
			return "@@backups\n@@end\n", "", nil
		}}
	}
	if err := h.change(func() error {
		h.d.Devices = append(h.d.Devices, &Device{ID: "pc1", Name: "one", Host: "pc1", Admin: "boss", SSH: true})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	nas := BackupTarget{Name: "NAS", Address: "http://nas:8000/", User: "me", Password: "pw"}
	id, err := h.SaveBackupTarget(nas)
	if err != nil || id == "" {
		t.Fatal(id, err)
	}
	if _, err := h.SaveBackupTarget(nas); err == nil {
		t.Error("same name twice")
	}
	if h.StartBackup(ctx, "pc1", id) == nil {
		t.Fatal("no error")
	}
	x := h.BackupTargets()[0]
	key := x.PCs["pc1"].Key
	if key == "" || !x.PCs["pc1"].On { // the PC does not answer: it may be doing backups
		t.Fatalf("%+v", x)
	}
	fail = false
	if err := h.StartBackup(ctx, "pc1", id); err != nil {
		t.Fatal(err)
	}
	if list, err := h.Backups(ctx, "pc1"); err != nil || len(list) != 1 || list[0].Name != "NAS" || list[0].ID != "" {
		t.Errorf("%+v %v", list, err) // missing on the PC
	}
	if h.RemoveBackupTarget(id) == nil {
		t.Error("removed although it is used")
	}
	nas.ID, nas.Password = id, "new"
	if _, err := h.SaveBackupTarget(nas); err != nil {
		t.Error(err)
	}
	h, _ = Open(path, time.Local, noAgent{t})
	x = h.BackupTargets()[0]
	if !x.PCs["pc1"].On || x.PCs["pc1"].Key != key || x.Password != "new" || !strings.Contains(x.Recovery(), key) {
		t.Errorf("%+v", x)
	}
	if err := h.RemoveDevice(ctx, "pc1", true); err != nil {
		t.Error(err)
	}
	if h.BackupTargets()[0].PCs["pc1"].Key != key {
		t.Error("key lost with the PC")
	}
	if err := h.RemoveBackupTarget(id); err != nil || len(h.BackupTargets()) != 0 {
		t.Error(err)
	}
}

func TestBackupWarnings(t *testing.T) {
	now := time.Now()
	day := 24 * time.Hour
	b := func(since, ok time.Duration) []Backup {
		x := Backup{Name: "NAS", Since: now.Add(-since)}
		if ok > 0 {
			x.OK = now.Add(-ok)
		}
		return []Backup{x}
	}
	for i, c := range []struct {
		b    []Backup
		boot time.Duration
		n    int
	}{{b(9*day, day), 9 * day, 0}, {b(9*day, 4*day), 9 * day, 4}, {b(9*day, 4*day), time.Hour, 0}, {b(30*day, 20*day), time.Hour, 20}, {b(2*day, 0), 9 * day, 0}, {b(5*day, 0), 9 * day, 5}, {b(day, 9*day), 9 * day, 0}} {
		w := backupWarnings(nil, c.b, now.Add(-c.boot), now)
		if len(w) == 0 && c.n > 0 || len(w) > 0 && (w[0].N != c.n || w[0].Key() != "backup/NAS") {
			t.Error(i, w)
		}
	}
	old := []Warning{{Kind: WarnBackup, Name: "NAS", Ignored: true, Since: now.Add(-day)}}
	if w := backupWarnings(old, b(9*day, 5*day), now, now); len(w) != 1 || !w[0].Ignored || w[0].N != 5 {
		t.Error("not remembered", w)
	}
}

func TestSystemBackupWarnings(t *testing.T) {
	now := time.Now()
	day := 24 * time.Hour
	b := Backup{Name: "NAS", Since: now.Add(-90 * day)}
	b.OK = now
	b.System = &remote.BackupState{Since: now.Add(-day), Tried: now, Error: "x"}
	if w := backupWarnings(nil, []Backup{b}, now.Add(-9*day), now); len(w) != 0 {
		t.Error("just switched on", w)
	}
	b.System = &remote.BackupState{Since: now.Add(-5 * day)} // never got to the end
	if w := backupWarnings(nil, []Backup{b}, now.Add(-9*day), now); len(w) != 1 || w[0].N != 5 || w[0].Kind != WarnWholeBackup {
		t.Error("never finished", w)
	}
}

func TestBackupTargetSSHKey(t *testing.T) {
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, noAgent{t})
	id, err := h.SaveBackupTarget(BackupTarget{Kind: remote.KindSFTP, Name: "Box", Address: "u1.your-storagebox.de", Path: "hg", User: "u1"})
	if err != nil {
		t.Fatal(err)
	}
	x := h.BackupTargets()[0]
	if !strings.Contains(x.SSHKey, "PRIVATE KEY") || !strings.HasPrefix(x.SSHPublic, "ssh-ed25519 ") || !strings.Contains(x.Recovery(), x.SSHKey) {
		t.Errorf("%+v", x)
	}
	key := x.SSHKey
	x.Name = "Box 2"
	if _, err := h.SaveBackupTarget(x); err != nil || h.BackupTargets()[0].SSHKey != key {
		t.Error("the key changed", err)
	}
	x.Password = "pw"
	if _, err := h.SaveBackupTarget(x); err != nil || h.BackupTargets()[0].SSHKey != "" {
		t.Error("the key is still there", err)
	}
	x.Kind = remote.KindS3
	if _, err := h.SaveBackupTarget(x); err == nil || h.BackupTargets()[0].ID != id {
		t.Error("another kind")
	}
}
