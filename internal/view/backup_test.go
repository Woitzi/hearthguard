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
