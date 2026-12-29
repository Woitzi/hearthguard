package main

import (
	"context"
	"fmt"
	"html"
	"slices"
	"strings"
	"time"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/view"
)

// Getting around: the list on the left chooses an area, the right side shows exactly one
// page. Pages below an area have a button that leads back.

type area int

const (
	atPCs      area = iota
	atGroup         // id = group
	atChoose        // id = group whose profile is chosen
	atProfiles      // all program profiles
	atProfile       // id = profile
	atSettings
	atWarnings
)

type place struct {
	area area
	id   string
}

// goTo shows a page.
func (a *app) goTo(p place) {
	turned = time.Now()
	a.closePC()
	a.place = p
	a.reload()
}

// reload builds the page again, after a change that does not come with a sync.
func (a *app) reload() {
	a.stale = true
	a.render()
}

// ── The list on the left ──

func (a *app) sidebar() *qt.QWidget {
	a.side = qt.NewQListWidget2()
	a.side.SetFrameShape(qt.QFrame__NoFrame)
	a.side.SetIconSize(qt.NewQSize2(22, 22))
	a.side.SetHorizontalScrollBarPolicy(qt.ScrollBarAlwaysOff)
	a.side.SetStyleSheet("QListWidget { background: transparent; outline: none; } QListWidget::item { padding: 8px 6px; border-radius: 7px; } " +
		"QListWidget::item:selected { background: palette(highlight); color: palette(highlighted-text); } " +
		"QListWidget::item:disabled { color: gray; padding: 14px 6px 2px 6px; }")
	visit := func() {
		if i := a.side.CurrentRow(); i >= 0 && i < len(a.places) && a.places[i] != nil && (a.page != nil || a.place != *a.places[i]) {
			a.goTo(*a.places[i])
		}
	}
	a.side.OnCurrentRowChanged(func(int) { visit() })
	a.side.OnItemClicked(func(*qt.QListWidgetItem) { visit() }) // the current one: back to its first page

	w := qt.NewQWidget2()
	w.SetFixedWidth(220)
	lay := qt.NewQVBoxLayout(w)
	lay.SetContentsMargins(10, 12, 10, 12)
	lay.AddWidget2(a.side.QWidget, 1)
	add, menu := menuButton("list-add", i18n.T("Add"), i18n.T("Add a PC or a group"))
	menu.AddAction2(qt.QIcon_FromTheme("network-connect"), i18n.T("Connect PC with a code")).OnTriggered(func() { a.pairDialog("") })
	menu.AddAction2(qt.QIcon_FromTheme("network-connect"), i18n.T("Connect PC (SSH)")).OnTriggered(func() { a.connectDialog("") })
	menu.AddAction2(qt.QIcon_FromTheme("list-add-user"), addGroupText()).OnTriggered(func() { a.addGroupDialog(false) })
	if a.h.ScreenTime {
		menu.AddAction2(qt.QIcon_FromTheme("list-add"), i18n.T("Add device")).OnTriggered(a.addDeviceDialog)
		menu.AddAction2(qt.QIcon_FromTheme("preferences-system-time"), i18n.T("Set up PC")).OnTriggered(a.installDialog)
	}
	lay.AddWidget(add.QWidget)
	return w
}

func (a *app) fillSidebar() {
	a.side.BlockSignals(true)
	defer a.side.BlockSignals(false)
	a.side.Clear()
	a.places = nil
	add := func(icon, text string, p place) {
		a.side.AddItemWithItem(qt.NewQListWidgetItem3(qt.QIcon_FromTheme(icon), text))
		a.places = append(a.places, &p)
	}
	caption := func(text string) {
		item := qt.NewQListWidgetItem2(text)
		item.SetFlags(qt.NoItemFlags)
		a.side.AddItemWithItem(item)
		a.places = append(a.places, nil)
	}
	add("computer", i18n.T("All PCs"), place{area: atPCs})
	if len(a.prev) > 0 {
		add("dialog-warning", a.warningsText(), place{area: atWarnings})
		caption(i18n.T("Groups"))
	}
	for _, c := range a.prev {
		add("folder", c.Name, place{atGroup, c.ID})
	}
	caption(i18n.T("Manage"))
	add("view-list-details", i18n.T("Program profiles"), place{area: atProfiles})
	add("configure", i18n.T("Settings"), place{area: atSettings})
}

// markSidebar selects the area of the current page.
func (a *app) markSidebar() {
	p := a.place
	switch p.area {
	case atChoose:
		p.area = atGroup
	case atProfile:
		p = place{area: atProfiles}
	}
	a.side.BlockSignals(true)
	a.side.SetCurrentRow(slices.IndexFunc(a.places, func(x *place) bool { return x != nil && *x == p }))
	a.side.BlockSignals(false)
}

// ── Pages ──

// rebuild builds the current page. What changes with every sync is refreshed by a.fresh.
func (a *app) rebuild() {
	if a.place.area == atGroup || a.place.area == atChoose {
		if _, ok := a.child(a.place.id); !ok { // removed
			a.place = place{}
		}
	}
	a.fresh, a.pageKey = nil, nil
	w, page := newPage()
	switch a.place.area {
	case atGroup:
		a.groupPage(page, a.place.id)
	case atChoose:
		a.choosePage(page, a.place.id)
	case atProfiles:
		a.profilesPage(page)
	case atProfile:
		a.profilePage(page, a.place.id)
	case atSettings:
		a.settingsPage(page)
	case atWarnings:
		a.warningsPage(page)
	default:
		a.pcsPage(page)
	}
	page.AddStretch()
	bar := a.scroll.VerticalScrollBar()
	at := 0
	if a.shown == a.place { // the same page with news
		at = bar.Value()
	}
	a.shown = a.place
	if old := a.scroll.TakeWidget(); old != nil {
		old.DeleteLater() // delete only once the current event handling has finished
	}
	a.scroll.SetWidget(w)
	if at > 0 { // the new page gets its height only now
		w.AdjustSize()
		bar.SetValue(at)
	}
	a.markSidebar()
	if a.pageKey != nil {
		a.pageWas = a.pageKey()
	}
}

func (a *app) pcsPage(page *qt.QVBoxLayout) {
	refresh := button("view-refresh", "", i18n.T("Refresh"), a.refresh)
	refresh.SetFlat(true)
	heading(page, i18n.T("All PCs"), refresh)
	if len(a.prev) == 0 {
		a.welcome(page)
	}
	for _, c := range a.prev {
		s := newSection(page, c.Name, "")
		for _, d := range c.Devices {
			a.pcRow(s, d)
		}
		if len(c.Devices) == 0 {
			s.open("folder", i18n.T("No PC here yet"), i18n.T("Open the group to connect one"), func() { a.goTo(place{atGroup, c.ID}) })
		}
	}
	if parent.HasService(a.prev) {
		s := newSection(page, i18n.T("Hearthguard service"), "")
		s.danger("process-stop", i18n.T("EMERGENCY OFF (all)"), "", a.emergencyOffAll)
		s.danger("edit-delete", i18n.T("Uninstall all"), "", a.uninstallAll)
	}
}

func (a *app) welcome(page *qt.QVBoxLayout) {
	s := newSection(page, i18n.T("Welcome to Hearthguard"), i18n.T("Then connect a PC in the group: overview, updates, programs and shutting down, without installing anything there."))
	if a.h.ScreenTime {
		s.action("go-home", i18n.T("At home – screen time for children"), "", func() { a.addGroupDialog(false) })
		s.action("applications-office", i18n.T("In the office – no time limits"), "", func() { a.addGroupDialog(true) })
		return
	}
	s.action("list-add", addGroupText(), i18n.T("e.g. family or office"), func() { a.addGroupDialog(true) })
	newSection(page, i18n.T("Or is this the PC to be managed?"), "").action("network-connect", i18n.T("Let this PC be managed"), i18n.T("Shows a code to enter on the main PC"), a.showCodeDialog)
}

// pcRow: name and state of a PC with its most important meters; opens its page.
func (a *app) pcRow(s *section, d parent.DeviceView) {
	id := d.ID
	r := s.open("computer", d.Name, "", func() { a.openPC(id, secHome) })
	r.text.SetTextFormat(qt.RichText)
	warn := plainLabel()
	warn.SetStyleSheet("color: " + view.Blocked.Color() + ";")
	r.texts.AddWidget(warn.QWidget)
	loads := qt.NewQWidget2()
	lay := qt.NewQHBoxLayout(loads)
	lay.SetContentsMargins(0, 0, 0, 0)
	lay.SetSpacing(16)
	meters := make([]meter, 3) // CPU, memory, storage; the page of the PC has all of them
	for i := range meters {
		meters[i] = newMeter()
		meters[i].box.SetFixedWidth(100)
		lay.AddWidget(meters[i].box)
	}
	r.lay.InsertWidget(r.lay.Count()-1, loads)
	a.fresh = append(a.fresh, func() {
		d, _, ok := a.find(id)
		if !ok {
			return
		}
		ds := view.Device(d, a.h.Loc)
		r.text.SetText(fmt.Sprintf(`<b>%s</b>&nbsp; <span style="color:%s">●</span>`, html.EscapeString(d.Name), ds.Dot()))
		r.setSub(ds.Line)
		r.frame.SetToolTip(plain(strings.TrimSpace(d.Host + "\n" + ds.Error)))
		var notes []string
		if ds.Shutdown != "" {
			notes = append(notes, "⏻ "+ds.Shutdown)
		}
		active, _ := d.DueWarnings(time.Now())
		overdue := slices.ContainsFunc(active, func(w parent.Warning) bool { return w.Kind == parent.WarnRestart })
		if ds.Online && d.Status.Info != nil && d.Status.Info.RebootNeeded && !overdue {
			notes = append(notes, i18n.T("⟳ restart needed (update installed)"))
		}
		if ds.Warning != "" {
			notes = append(notes, "⚠ "+ds.Warning)
		}
		if texts := view.Warnings(d, a.h.Loc, time.Now()); len(texts) > 2 {
			notes = append(notes, fmt.Sprintf(i18n.T("⚠ %d warnings"), len(texts)))
		} else {
			for _, t := range texts {
				notes = append(notes, "⚠ "+t)
			}
		}
		warn.SetText(strings.Join(notes, "\n"))
		warn.SetVisible(len(notes) > 0)
		var bars []view.LoadBar
		if d.Status != nil && ds.Online {
			bars = view.Summary(d.Status)
		}
		for i := range meters {
			meters[i].box.SetVisible(i < len(bars))
			if i < len(bars) {
				bars[i].Text = percent(float64(bars[i].Percent))
				meters[i].show(bars[i])
			}
		}
	})
}

func (a *app) groupPage(page *qt.QVBoxLayout, id string) {
	c, _ := a.child(id)
	name := c.Name // for the closures: Qt keeps them for good, so they should not hold everything
	heading(page, name)
	if !c.NoScreenTime && !c.Rules.Office {
		a.timeSection(page, id)
	}
	s := newSection(page, i18n.T("PCs"), "")
	for _, d := range c.Devices {
		a.pcRow(s, d)
	}
	s.action("network-connect", i18n.T("Connect PC with a code"), i18n.T("The other PC shows it, no password needed here"), func() { a.pairDialog(id) })
	s.action("network-connect", i18n.T("Connect PC (SSH)"), "", func() { a.connectDialog(id) })

	p, chosen := a.h.GroupProfile(id)
	s = newSection(page, i18n.T("Programs"), "")
	current := i18n.T("none")
	if chosen {
		current = p.Name
	}
	s.open("view-list-details", i18n.T("Program profile"), i18n.T("The programs that all PCs of this group should have"),
		func() { a.goTo(place{atChoose, id}) }).value.SetText(current)
	if chosen && len(c.Devices) > 0 {
		s.action("view-refresh", i18n.T("Check what is missing"), "", func() { a.runProfile(id, false) })
		s.action("download", i18n.T("Install what is missing"), "", func() { a.runProfile(id, true) })
	}
	if len(c.Devices) > 0 {
		a.groupActions(newSection(page, i18n.T("All PCs of this group"), ""), id)
	}

	s = newSection(page, i18n.T("Group"), "")
	s.action("edit-rename", i18n.T("Rename group"), "", func() {
		if n, ok := askName(i18n.T("New name:"), name); ok {
			a.doHint(i18n.T("Rename group"), "", func(context.Context) error { return a.h.RenameChild(id, n) }, nil)
		}
	})
	if len(c.Devices) > 0 {
		s.add("list-remove", i18n.T("Remove group"), i18n.T("Possible once it has no PCs any more. Each PC can be moved to another group in its settings.")).frame.SetEnabled(false)
		return
	}
	s.danger("list-remove", i18n.T("Remove group"), "", func() {
		if a.confirm(i18n.T("Remove \"") + name + i18n.T("\"?")) {
			a.do(i18n.T("Remove entry"), func(context.Context) error { return a.h.RemoveChild(id) }, nil)
		}
	})
}

// timeSection: the screen time of a child.
func (a *app) timeSection(page *qt.QVBoxLayout, id string) {
	s := newSection(page, i18n.T("Screen time"), "")
	r := s.add("", "", "")
	r.text.SetTextFormat(qt.RichText)
	bar := qt.NewQProgressBar2()
	r.texts.AddWidget(bar.QWidget)
	games := plainLabel()
	r.texts.AddWidget(games.QWidget)
	times := qt.NewQHBoxLayout2()
	for _, m := range []int{15, 30, 60, -15} {
		text, what := fmt.Sprintf(i18n.T("+%d min"), m), fmt.Sprintf(i18n.T("Give %d minutes"), m)
		if m < 0 {
			text, what = fmt.Sprintf(i18n.T("−%d min"), -m), fmt.Sprintf(i18n.T("Take away %d minutes"), -m)
		}
		times.AddWidget(button("", text, i18n.T("for today"), func() {
			a.do(what, func(ctx context.Context) error { return a.h.AddTime(ctx, id, m) }, nil)
		}).QWidget)
	}
	times.AddStretch()
	r.texts.AddLayout(times.QLayout)
	block := s.action("object-locked", i18n.T("Lock now"), "", func() { a.toggleBlock(id) })
	s.open("configure", i18n.T("Rules"), i18n.T("Daily limit and allowed hours"), func() { a.rulesDialog(id) })
	a.fresh = append(a.fresh, func() {
		c, ok := a.child(id)
		if !ok {
			return
		}
		x := view.Child(c)
		r.text.SetText(fmt.Sprintf(`<span style="font-size:15pt; font-weight:bold; color:%s">%s</span>`, x.Kind.Color(), html.EscapeString(x.Headline)))
		r.setSub(x.Detail)
		limit := max(x.LimitMin, 1)
		bar.SetRange(0, limit)
		bar.SetValue(min(x.UsedMin, limit))
		bar.SetFormat(fmt.Sprintf(i18n.T("%d of %d min"), x.UsedMin, x.LimitMin))
		games.SetText(x.Games)
		games.SetVisible(x.Games != "")
		block.text.SetText(map[bool]string{true: i18n.T("Unlock again"), false: i18n.T("Lock now")}[c.Blocked])
	})
}

func (a *app) settingsPage(page *qt.QVBoxLayout) {
	heading(page, i18n.T("Settings"))
	newSection(page, i18n.T("General"), "").toggle("system-run", i18n.T("Start at login"), i18n.T("Hearthguard then waits in the system tray"), parent.Autostart(), a.setAutostart)
	a.targetSection(page)
	a.vpnSection(page)
	newSection(page, i18n.T("This PC"), "").action("network-connect", i18n.T("Let this PC be managed"), i18n.T("Shows a code to enter on the main PC"), a.showCodeDialog)
	s := newSection(page, "Language / Sprache", "")
	for _, l := range i18n.Languages {
		s.choice(languageName(l), "", l == i18n.Setting(), func() {
			a.setLanguage(l)
			a.reload()
		})
	}
}
