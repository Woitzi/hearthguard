package view

import (
	"fmt"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// Snapshot names a state of the backup.
func Snapshot(s remote.Snapshot, loc *time.Location) string {
	text := s.Time.In(loc).Format(i18n.T("Jan 2 15:04"))
	if name := s.Name(); name != "" {
		text += " · " + name
	}
	return text
}

// Backup returns how the backup to a destination is going, and whether that is fine.
func Backup(b parent.Backup, loc *time.Location) (text string, ok bool) {
	when := func(t time.Time) string { return t.In(loc).Format(i18n.T("Jan 2 15:04")) }
	var parts []string
	switch {
	case b.ID == "":
		return i18n.T("The backup is no longer set up on this PC. Please switch it on again."), false
	case !b.OK.IsZero():
		parts = append(parts, fmt.Sprintf(i18n.T("Last backup: %s"), when(b.OK)), fmt.Sprintf(i18n.T("%s in %d files"), Size(float64(b.Size)), b.Files))
	case b.Running:
		return i18n.T("The first backup is running …"), true
	default:
		parts = append(parts, i18n.T("No backup yet"))
	}
	if b.Running {
		parts = append(parts, i18n.T("running right now"))
	}
	text = strings.Join(parts, " · ")
	switch {
	case b.Unread > 0:
		text += "\n" + fmt.Sprintf(i18n.T("%d files could not be read. Which ones, in the console of the PC: journalctl -u hearthguard-backup@%s"), b.Unread, b.ID)
	case b.Error != "":
		return text + "\n" + fmt.Sprintf(i18n.T("Failed on %s:"), when(b.Tried)) + " " + b.Error, false
	}
	return text, !b.OK.IsZero()
}
