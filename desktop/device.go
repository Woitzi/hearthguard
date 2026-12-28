package main

import (
	"context"
	"fmt"
	"html"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/view"
)

// The card of a managed PC: name and state, a row of small meters, three buttons. What is
// needed rarely is in the menu "⋯".

type deviceRow struct {
	line, warn, info, specs, off *qt.QLabel
	emergency                    *qt.QAction
	isOff                        bool // emergency off is active
	power, cancel                *qt.QPushButton
	actions                      *qt.QWidget
	online                       []*qt.QPushButton // need the PC to answer
	loadPanel                    *qt.QWidget
	loads                        []meter
}

// meter: one value of the load display – name, value and a thin bar.
type meter struct {
	box         *qt.QWidget
	label, text *qt.QLabel
	bar         *qt.QProgressBar
	full        bool
}

// Colors come from the palette, so that every light or dark theme fits. ".QFrame" means
// exactly this class: labels are frames, too, and must not get a border.
const cardStyle = `.QFrame { background: palette(base); border: 1px solid palette(midlight); border-radius: 10px; }`

// cardFrame: frame that may be clicked (onClick nil = not).
func cardFrame(onClick func()) *qt.QFrame {
	frame := qt.NewQFrame2()
	frame.SetStyleSheet(cardStyle)
	if onClick != nil {
		frame.SetCursor(qt.NewQCursor2(qt.PointingHandCursor))
		frame.OnMouseReleaseEvent(func(super func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
			super(ev)
			if ev.Button() == qt.LeftButton {
				onClick()
			}
		})
	}
	return frame
}

func meterStyle(color string) string {
	return `QProgressBar { border: none; border-radius: 3px; background: palette(midlight); }
QProgressBar::chunk { border-radius: 3px; background: ` + color + `; }`
}

func newMeter() meter {
	m := meter{box: qt.NewQWidget2(), label: qt.NewQLabel3(""), text: qt.NewQLabel3(""), bar: qt.NewQProgressBar2()}
	lay := qt.NewQVBoxLayout(m.box)
	lay.SetContentsMargins(0, 0, 0, 0)
	lay.SetSpacing(4)
	m.label.SetStyleSheet("color: gray; font-size: 8pt;")
	m.bar.SetRange(0, 100)
	m.bar.SetTextVisible(false)
	m.bar.SetFixedHeight(6)
	m.bar.SetStyleSheet(meterStyle("palette(highlight)"))
	for _, w := range []*qt.QWidget{m.label.QWidget, m.text.QWidget, m.bar.QWidget} {
		lay.AddWidget(w)
	}
	return m
}

func (m *meter) show(b view.LoadBar) {
	m.label.SetText(b.Label)
	m.text.SetText(b.Text)
	m.bar.SetValue(b.Percent)
	if full := b.Percent >= 90; full != m.full {
		m.full = full
		m.bar.SetStyleSheet(meterStyle(map[bool]string{true: view.Low.Color(), false: "palette(highlight)"}[full]))
	}
}

// menuButton: button that opens a menu.
func menuButton(icon, text, tip string) (*qt.QPushButton, *qt.QMenu) {
	b := qt.NewQPushButton4(qt.QIcon_FromTheme(icon), text)
	b.SetToolTip(tip)
	menu := qt.NewQMenu(b.QWidget)
	b.SetMenu(menu)
	return b, menu
}

// moreButton: the plain "⋯" for what is needed rarely.
func moreButton() (*qt.QToolButton, *qt.QMenu) {
	b := qt.NewQToolButton2()
	b.SetText("⋯")
	b.SetToolTip(i18n.T("More"))
	b.SetAutoRaise(true)
	b.SetPopupMode(qt.QToolButton__InstantPopup)
	b.SetStyleSheet("QToolButton { font-size: 14pt; padding: 0 6px; } QToolButton::menu-indicator { image: none; }")
	menu := qt.NewQMenu(b.QWidget)
	b.SetMenu(menu)
	return b, menu
}

// deviceCard builds the card of a PC; a click opens its page.
func (a *app) deviceCard(d parent.DeviceView) (*deviceRow, *qt.QFrame) {
	id, name := d.ID, d.Name
	frame := cardFrame(func() { a.openPC(id, secOverview) })
	lay := qt.NewQVBoxLayout(frame.QWidget)
	lay.SetContentsMargins(18, 14, 18, 14)
	lay.SetSpacing(6)
	r := &deviceRow{line: qt.NewQLabel3(""), warn: plainLabel(), info: plainLabel(), specs: plainLabel(), off: qt.NewQLabel3(""), loadPanel: qt.NewQWidget2()}
	frame.SetToolTip(i18n.T("Click for details and settings"))
	r.line.SetWordWrap(true)
	r.warn.SetStyleSheet("color: " + view.Blocked.Color() + ";")
	r.info.SetStyleSheet("color: gray;")
	r.specs.SetStyleSheet("color: gray;")

	meters := qt.NewQHBoxLayout(r.loadPanel)
	meters.SetContentsMargins(0, 8, 0, 8)
	meters.SetSpacing(20)
	for range 5 { // CPU, graphics card, memory, video memory, storage
		m := newMeter()
		meters.AddWidget2(m.box, 1)
		r.loads = append(r.loads, m)
	}

	programs := button("system-software-install", i18n.T("Programs"), i18n.T("Search, install and remove programs on this PC"),
		func() { a.openPC(id, secPrograms) })
	updates := button("system-software-update", i18n.T("Updates"), i18n.T("Check for updates and install them"),
		func() { a.openPC(id, secUpdates) })
	if d.Admin == "" { // no login known
		programs.Hide()
		updates.Hide()
	} else {
		r.online = append(r.online, programs, updates)
	}

	var powerMenu *qt.QMenu
	r.power, powerMenu = menuButton("system-shutdown", i18n.T("Power"), i18n.T("Shut down or restart, now or later"))
	a.powerMenu(powerMenu, id, name, false)
	a.powerMenu(powerMenu, id, name, true)
	r.cancel = button("", i18n.T("Cancel"), "", func() { a.cancelShutdown(id) })

	moreBtn, more := moreButton()
	entry := func(icon, text string, fn func()) *qt.QAction {
		act := more.AddAction2(qt.QIcon_FromTheme(icon), text)
		act.OnTriggered(fn)
		return act
	}
	entry("utilities-terminal", i18n.T("Open console"), func() { a.openConsole(id, name) })
	if !d.SSH { // these belong to the service
		r.emergency = entry("process-stop", i18n.T("Emergency off"), func() { a.emergencyOff(id, name, !r.isOff) })
	}
	more.AddSeparator()
	entry("list-remove", i18n.T("Remove from the list"), func() { a.removeDevice(id, name) })
	if !d.SSH {
		entry("edit-delete", i18n.T("Uninstall"), func() { a.uninstallDevice(id, name) })
	}

	head := qt.NewQHBoxLayout2()
	head.AddWidget2(r.line.QWidget, 1)
	head.AddWidget(moreBtn.QWidget)
	r.actions = qt.NewQWidget2()
	actions := qt.NewQHBoxLayout(r.actions)
	actions.SetContentsMargins(0, 0, 0, 0)
	for _, w := range []*qt.QWidget{programs.QWidget, updates.QWidget, r.power.QWidget, r.off.QWidget, r.cancel.QWidget} {
		actions.AddWidget(w)
	}
	actions.AddStretch()
	lay.AddLayout(head.QLayout)
	lay.AddWidget(r.specs.QWidget)
	lay.AddWidget(r.info.QWidget)
	lay.AddWidget(r.warn.QWidget)
	lay.AddWidget(r.loadPanel)
	lay.AddWidget(r.actions)
	return r, frame
}

func (a *app) cancelShutdown(id string) {
	a.doPower(a.hasService(id), i18n.T("Cancel shutdown"), func(ctx context.Context) error { return a.h.CancelShutdown(ctx, id) })
}

func (a *app) hasService(id string) bool {
	d, _, ok := a.find(id)
	return ok && !d.SSH
}

// doPower: only PCs with the service get a missed command later.
func (a *app) doPower(service bool, what string, fn func(ctx context.Context) error) {
	if service {
		a.do(what, fn, nil)
	} else {
		a.doHint(what, "", fn, nil)
	}
}

// powerMenu adds the submenu "Shut down" or "Restart" with the times to choose from.
func (a *app) powerMenu(menu *qt.QMenu, id, name string, restart bool) {
	icon, text, what := "system-shutdown", i18n.T("Shut down"), i18n.T("Schedule shutdown")
	ask, askNow, fn := i18n.T("Shut down %s in %d minutes?"), i18n.T(": shut down now? Unsaved game progress will be lost."), a.h.Shutdown
	if restart {
		icon, text, what = "system-reboot", i18n.T("Restart"), i18n.T("Schedule restart")
		ask, askNow, fn = i18n.T("Restart %s in %d minutes?"), i18n.T(": restart now? Unsaved game progress will be lost."), a.h.Restart
	}
	sub := menu.AddMenu2(qt.QIcon_FromTheme(icon), text)
	for _, t := range []struct {
		text string
		min  int
	}{{i18n.T("now"), 0}, {i18n.T("in 5 min"), 5}, {i18n.T("in 15 min"), 15}, {i18n.T("in 30 min"), 30}, {i18n.T("in 60 min"), 60}} {
		sub.AddActionWithText(t.text).OnTriggered(func() {
			q := name + askNow
			if t.min > 0 {
				q = fmt.Sprintf(ask, name, t.min)
			}
			if a.confirm(q + a.loggedIn(id)) {
				a.doPower(a.hasService(id), what, func(ctx context.Context) error { return fn(ctx, id, t.min) })
			}
		})
	}
}

func (a *app) emergencyOff(id, name string, on bool) {
	q := fmt.Sprintf(i18n.T("EMERGENCY OFF for %s? All restrictions there are lifted until you switch it on again."), name)
	what := i18n.T("Emergency off")
	if !on {
		q, what = fmt.Sprintf(i18n.T("Switch the rules on %s on again?"), name), i18n.T("Switch on again")
	}
	if a.confirm(q) {
		a.doHint(what, "", func(ctx context.Context) error { return a.h.EmergencyOff(ctx, id, on) }, nil)
	}
}

func (a *app) updateDevice(r *deviceRow, d parent.DeviceView) {
	var bars []view.LoadBar
	if d.Status != nil && d.Err == "" {
		bars = append(view.Loads(d.Status.Load), view.Storage(d.Status.Info)...)
		if d.Status.Info != nil { // the storage has its own meter, so not in the text as well
			st, info := *d.Status, *d.Status.Info
			info.DiskTotal = 0
			st.Info, d.Status = &info, &st
		}
	}
	ds := view.Device(d, a.h.Loc)
	dot := "#9e9e9e"
	if ds.Online {
		dot = view.OK.Color()
	}
	r.line.SetText(fmt.Sprintf(`<span style="color:%s">●</span>&nbsp; <span style="font-size:12pt; font-weight:600">%s</span> <span style="color:gray">&nbsp;%s</span>`,
		dot, html.EscapeString(d.Name), html.EscapeString(ds.Line)))
	r.line.SetToolTip(plain(d.Host + "\n" + ds.Error)) // details on hover
	r.warn.SetText("⚠ " + ds.Warning)
	r.warn.SetVisible(ds.Warning != "")
	r.specs.SetText(ds.Specs)
	r.specs.SetVisible(ds.Specs != "" && ds.Online)
	r.info.SetText(ds.Info)
	r.info.SetVisible(ds.Info != "" && ds.Online)
	r.isOff = d.Status != nil && d.Status.EmergencyOff
	if r.emergency != nil {
		r.emergency.SetText(map[bool]string{true: i18n.T("Switch on again"), false: i18n.T("Emergency off")}[r.isOff])
	}
	planned := ds.Shutdown != ""
	r.off.SetText("⏻ " + ds.Shutdown)
	r.off.SetVisible(planned)
	r.cancel.SetVisible(planned)
	r.power.SetVisible(!planned && ds.Online)
	for _, b := range r.online {
		b.SetVisible(ds.Online)
	}
	r.actions.SetVisible(ds.Online || planned) // a plan can be cancelled at any time
	r.loadPanel.SetVisible(len(bars) > 0)
	for i := range r.loads {
		r.loads[i].box.SetVisible(i < len(bars))
		if i < len(bars) {
			r.loads[i].show(bars[i])
		}
	}
}
