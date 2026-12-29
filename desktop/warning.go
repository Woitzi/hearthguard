package main

import (
	"fmt"
	"strings"
	"time"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/view"
)

// The page with the warnings of all PCs.

// addAlarms puts the number of warnings beside their entry in the list on the left.
func (a *app) addAlarms(row int) {
	w := qt.NewQWidget2()
	w.SetAttribute(qt.WA_TransparentForMouseEvents)
	a.alarms = plainLabel()
	a.alarms.SetWordWrap(false)
	a.alarms.SetStyleSheet("color: white; background: " + tileRed + "; border-radius: 8px; padding: 1px 6px; font-size: 8.5pt; font-weight: 600;")
	lay := qt.NewQHBoxLayout(w)
	lay.SetContentsMargins(0, 0, 9, 0)
	lay.AddStretch()
	lay.AddWidget3(a.alarms.QWidget, 0, qt.AlignVCenter)
	a.side.SetItemWidget(a.side.Item(row), w)
	a.markWarnings()
}

// markWarnings refreshes the number in the list on the left.
func (a *app) markWarnings() {
	if a.alarms == nil {
		return
	}
	n := 0
	for _, c := range a.prev {
		for _, d := range c.Devices {
			active, _ := d.DueWarnings(time.Now())
			n += len(active)
		}
	}
	a.alarms.SetText(fmt.Sprint(n))
	a.alarms.SetVisible(n > 0)
}

// warningsKey changes with what the page shows.
func (a *app) warningsKey() string {
	var b strings.Builder
	for _, c := range a.prev {
		for _, d := range c.Devices {
			active, ignored := d.DueWarnings(time.Now())
			fmt.Fprint(&b, d.ID, active, ignored)
		}
	}
	return b.String()
}

func (a *app) warningsPage(page *qt.QVBoxLayout) {
	a.pageKey = a.warningsKey
	refresh := button("view-refresh", "", i18n.T("Check all PCs now"), func() {
		a.refresh()
		a.status(i18n.T("Checking all PCs …"), 0)
	})
	refresh.SetFlat(true)
	heading(page, i18n.T("Warnings"), refresh)
	type entry struct {
		d parent.DeviceView
		w parent.Warning
	}
	var ignored []entry
	none := true
	for _, c := range a.prev {
		for _, d := range c.Devices {
			active, hidden := d.DueWarnings(time.Now())
			for _, w := range hidden {
				ignored = append(ignored, entry{d, w})
			}
			if len(active) == 0 {
				continue
			}
			none = false
			s := newSection(page, d.Name+" · "+c.Name, "")
			for _, w := range active {
				a.warningRow(s, d, w, "")
			}
		}
	}
	note := i18n.T("Hearthguard checks every PC once an hour while it is running: storage, security updates, overdue restarts, crashed services, missing backups and PCs that have not answered for two weeks.")
	if none {
		newSection(page, "", note).add("dialog-ok", i18n.T("No warnings"), "")
	} else {
		l := plainLabel()
		l.SetStyleSheet(small)
		l.SetContentsMargins(14, 0, 14, 14)
		l.SetText(note)
		page.AddWidget(l.QWidget)
	}
	if len(ignored) > 0 {
		s := newSection(page, i18n.T("Ignored"), i18n.T("They come back if the problem was solved and appears again."))
		for _, e := range ignored {
			a.warningRow(s, e.d, e.w, e.d.Name+": ")
		}
	}
}

func (a *app) warningRow(s *section, d parent.DeviceView, w parent.Warning, prefix string) {
	icon, section := "dialog-warning", secHome
	switch w.Kind {
	case parent.WarnDisk:
		icon, section = "drive-harddisk", secStorage
	case parent.WarnSecurity, parent.WarnLists, parent.WarnSystem:
		icon, section = "system-software-update", secUpdates
	case parent.WarnBackup, parent.WarnWholeBackup:
		icon, section = "folder-sync", secBackup
	case parent.WarnRestart:
		icon = "system-reboot"
	case parent.WarnUnseen, parent.WarnUnchecked:
		icon, section = "network-disconnect", secSettings
	}
	text, help := view.Warning(w, a.h.Loc)
	id, key, ignore := d.ID, w.Key(), !w.Ignored // for the closures, see groupPage
	r := s.open(icon, prefix+text, help, func() { a.openPC(id, section) })
	label, what := i18n.T("Ignore"), i18n.T("Hide this until the problem is solved")
	if w.Ignored {
		label, what = i18n.T("Show again"), ""
	}
	b := button("", label, what, func() {
		a.save(a.h.IgnoreWarning(id, key, ignore))
		a.reload()
	})
	b.SetFlat(true)
	r.lay.InsertWidget(r.lay.Count()-1, b.QWidget)
}
