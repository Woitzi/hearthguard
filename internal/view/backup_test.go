package view

import (
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
)

func TestBackup(t *testing.T) {
	at := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		s    remote.BackupState
		want string
		ok   bool
	}{
		{remote.BackupState{}, "no longer set up", false},
		{remote.BackupState{ID: "a", Running: true}, "first backup is running", true},
		{remote.BackupState{ID: "a", Tried: at, Error: "no route"}, "No backup yet\nFailed on Dec 29 10:00: no route", false},
		{remote.BackupState{ID: "a", Tried: at, OK: at, Files: 7}, "Last backup: Dec 29 10:00", true},
		{remote.BackupState{ID: "a", Tried: at, OK: at, Unread: 2}, "2 files could not be read", true},
		{remote.BackupState{ID: "a", Tried: at.Add(time.Hour), OK: at, Error: "x"}, "Failed on Dec 29 11:00: x", false},
	} {
		if text, ok := Backup(parent.Backup{BackupState: c.s}, time.UTC); !strings.Contains(text, c.want) || ok != c.ok {
			t.Errorf("%+v: %q %v", c.s, text, ok)
		}
	}
}

func TestBackupProgress(t *testing.T) {
	for _, c := range []struct {
		p       remote.BackupProgress
		percent int
		want    string
	}{
		{remote.BackupProgress{}, 0, "still counting"},
		{remote.BackupProgress{Total: 2 << 30, Done: 1 << 30, Left: 840}, 50, "50 % · 1.0 GB of 2.0 GB · about 14 minutes left"},
		{remote.BackupProgress{Total: 100, Done: 100, Part: "still"}, 100, "paused containers"},
	} {
		if percent, text := BackupProgress(c.p); percent != c.percent || !strings.Contains(text, c.want) {
			t.Errorf("%+v: %d %q", c.p, percent, text)
		}
	}
	if s := BackupChoice(remote.BackupChoice{Extra: []string{"/etc"}, NoFolders: []string{"videos"}}); s != "Also saved: /etc\nNot saved: Videos" {
		t.Error(s)
	}
}
