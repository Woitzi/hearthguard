package view

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/hetzner"
	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// Snapshot names a state of the backup.
func Snapshot(s remote.Snapshot, loc *time.Location) string {
	text := s.Time.In(loc).Format(i18n.T("Jan 2 2006 15:04"))
	if s.System() {
		text += " · " + i18n.T("whole PC")
	}
	if name := s.Name(); name != "" {
		text += " · " + name
	}
	return text
}

// BoxSnapshot names a snapshot of a Storage Box.
func BoxSnapshot(s hetzner.Snapshot, loc *time.Location) string {
	parts := []string{s.Created.In(loc).Format(i18n.T("Jan 2 15:04")), cmp.Or(s.Description, s.Name)}
	if s.Automatic {
		parts = append(parts, i18n.T("automatic"))
	}
	return strings.Join(append(parts, Size(float64(s.Stats.Size))), " · ")
}

// BoxPlan says whether snapshots are made automatically.
func BoxPlan(b parent.StorageBox) string {
	if b.Plan == nil {
		return i18n.T("Hetzner makes no snapshots by itself.")
	}
	return fmt.Sprintf(i18n.T("Hetzner makes snapshots by itself and keeps the last %d."), b.Plan.Max)
}

// SystemSnapshot returns the time and what the snapshot is.
func SystemSnapshot(s remote.SystemSnapshot, loc *time.Location) (text, sub string) {
	return s.Time.In(loc).Format(i18n.T("Jan 2 15:04")), cmp.Or(s.Name, i18n.T("made by hand"))
}

// Backup returns how the backup to a destination is going, and whether that is fine.
func Backup(b parent.Backup, loc *time.Location) (text string, ok bool) {
	ok = true
	for _, p := range b.Parts() {
		line, fine := backup(p, loc)
		if p.Whole {
			text += "\n" + i18n.T("Whole PC:") + " "
		}
		text, ok = text+line, ok && fine
	}
	return text, ok
}

func backup(b parent.Backup, loc *time.Location) (text string, ok bool) {
	when := func(t time.Time) string { return t.In(loc).Format(i18n.T("Jan 2 15:04")) }
	var parts []string
	switch {
	case b.ID == "":
		return i18n.T("The backup is no longer set up on this PC. Please switch it on again."), false
	case !b.OK.IsZero():
		parts = append(parts, fmt.Sprintf(i18n.T("Last backup: %s"), when(b.OK)), fmt.Sprintf(i18n.T("%s in %d files"), Size(float64(b.Size)), b.Files))
		if b.Added > 0 {
			parts = append(parts, fmt.Sprintf(i18n.T("%s of it new"), Size(float64(b.Added))))
		}
	case b.Running:
		return i18n.T("The first backup is running …") + progressLine(b.Progress), true
	default:
		parts = append(parts, i18n.T("No backup yet"))
	}
	if b.Running {
		parts = append(parts, i18n.T("running right now"))
	}
	text = strings.Join(parts, " · ") + progressLine(b.Progress)
	if b.Missing > 0 {
		text += "\n" + fmt.Sprintf(i18n.T("Chosen folders or disks that are not there: %d. Maybe a disk is not plugged in."), b.Missing)
	}
	if b.Unsure && !b.Whole {
		text += "\n" + i18n.T("It is not certain that the PC got the last change of what is saved. Please choose it again.")
	}
	if b.Loose {
		text += "\n" + i18n.T("Not all containers could be paused. Their files are saved, but the databases in there may be incomplete.")
	}
	if len(b.Without) > 0 {
		text += "\n" + fmt.Sprintf(i18n.T("Not included, because it is on another disk: %s"), strings.Join(b.Without, ", "))
	}
	switch {
	case b.Unread > 0:
		text += "\n" + fmt.Sprintf(i18n.T("%d files could not be read. Which ones, in the console of the PC: journalctl -u hearthguard-backup@%s"), b.Unread, b.ID)
	case b.Error != "":
		return text + "\n" + fmt.Sprintf(i18n.T("Failed on %s:"), when(b.Tried)) + " " + b.Error, false
	}
	return text, !b.OK.IsZero()
}

// BackupProgress returns how far a running backup is.
func BackupProgress(p remote.BackupProgress) (percent int, text string) {
	if p.Total > 0 {
		percent = int(min(100*float64(p.Done)/float64(p.Total), 100))
	}
	text = fmt.Sprintf(i18n.T("%d %% · %s of %s"), percent, Size(float64(p.Done)), Size(float64(p.Total)))
	switch {
	case p.Left >= 90*60:
		text += " · " + fmt.Sprintf(i18n.T("about %d hours left"), (p.Left+30*60)/3600)
	case p.Left >= 90:
		text += " · " + fmt.Sprintf(i18n.T("about %d minutes left"), (p.Left+30)/60)
	case p.Left > 0:
		text += " · " + i18n.T("about a minute left")
	case percent < 95:
		text += " · " + i18n.T("still counting the files")
	}
	if p.Part == "still" {
		text += "\n" + i18n.T("Once more, with paused containers")
	}
	return percent, text
}

func progressLine(p *remote.BackupProgress) string {
	if p == nil {
		return ""
	}
	_, text := BackupProgress(*p)
	return "\n" + text
}

// BackupChoice says in short what is different from the usual, "" = nothing.
func BackupChoice(c remote.BackupChoice) string {
	var more, less []string
	if c.Games {
		more = append(more, i18n.T("Steam games"))
	}
	if c.Volumes {
		more = append(more, i18n.T("Docker volumes"))
	}
	more = append(more, c.Extra...)
	less = append(less, c.NoAccounts...)
	for _, f := range c.NoFolders {
		less = append(less, BackupFolder(f))
	}
	if c.NoSettings {
		less = append(less, i18n.T("Settings and saved games"))
	}
	less = append(less, c.Without...)
	var lines []string
	if len(more) > 0 {
		lines = append(lines, fmt.Sprintf(i18n.T("Also saved: %s"), strings.Join(more, ", ")))
	}
	if len(less) > 0 {
		lines = append(lines, fmt.Sprintf(i18n.T("Not saved: %s"), strings.Join(less, ", ")))
	}
	return strings.Join(lines, "\n")
}

// BackupFolder names one of remote.BackupFolders.
func BackupFolder(key string) string {
	switch key {
	case "documents":
		return i18n.T("Documents")
	case "pictures":
		return i18n.T("Pictures")
	case "videos":
		return i18n.T("Videos")
	case "music":
		return i18n.T("Music")
	case "downloads":
		return i18n.T("Downloads")
	case "desktop":
		return i18n.T("Desktop")
	}
	return key
}

// LiveDisk names a disk that a PC can be brought back to.
func LiveDisk(d remote.LiveDisk) string {
	return strings.TrimSpace(fmt.Sprintf("%s · %s %s", d.Path, Size(float64(d.Size)), d.Model))
}

// BringBack says what is about to happen.
func BringBack(name string, s remote.Snapshot, d remote.LiveDisk, loc *time.Location) string {
	return fmt.Sprintf(i18n.T("Everything on the disk %s is ERASED. After that, it has \"%s\" as of %s."), LiveDisk(d), name, s.Time.In(loc).Format(i18n.T("Jan 2 2006 15:04")))
}

func BroughtBack() string {
	return i18n.T("The PC is back. Please shut down the live system, remove the stick and start the PC.")
}

// CleanRules says which backups stay.
func CleanRules() string {
	return fmt.Sprintf(i18n.T("These stay: everything of the last %d days, then the last backup of each week for %d weeks and of each month for %d months, and all backups with a name. The backups of the whole PC count separately."),
		parent.KeepDays, parent.KeepWeeks, parent.KeepMonths)
}

// CleanPlan lists what would be deleted, for each PC.
func CleanPlan(list []parent.CleanPC, loc *time.Location) (out []string) {
	for _, p := range list {
		out = append(out, fmt.Sprintf(i18n.T("%s: %d of %d backups are deleted"), p.Name, len(p.Drop), p.All))
		for _, s := range p.Drop {
			out = append(out, "    "+Snapshot(s, loc))
		}
	}
	return out
}

// Unprotected: warning for a destination where the PCs can delete backups ("" = none).
func Unprotected(t parent.BackupTarget) string {
	if !t.Unprotected {
		return ""
	}
	return "⚠ " + i18n.T("The PCs can delete backups on this server, and so could malicious software there. Please start the rest-server with --append-only, the README shows how.")
}

// CleanState says whether old backups are deleted there, "" = nobody has set it up.
func CleanState(t parent.BackupTarget) string {
	switch {
	case t.CleanError != "":
		return i18n.T("Old backups could not be deleted:") + " " + t.CleanError
	case t.Clean:
		return i18n.T("Old backups are deleted every week.")
	}
	return ""
}
