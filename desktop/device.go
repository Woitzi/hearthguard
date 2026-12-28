package main

import (
	"context"
	"fmt"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/view"
)

// Small parts and actions for a managed PC.

// meter: one value of the load display – name, value and a thin bar.
type meter struct {
	box         *qt.QWidget
	label, text *qt.QLabel
	bar         *qt.QProgressBar
	full        bool
}

// cardFrame: frame that may be clicked (fn nil = not).
func cardFrame(name string, fn func()) *qt.QFrame {
	frame := qt.NewQFrame2()
	frame.SetStyleSheet(cardStyle)
	if fn != nil {
		onClick(frame, name, fn)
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

// powerMenu adds the times for "Shut down" or "Restart".
func (a *app) powerMenu(menu *qt.QMenu, id, name string, restart bool) {
	what := i18n.T("Schedule shutdown")
	ask, askNow, fn := i18n.T("Shut down %s in %d minutes?"), i18n.T(": shut down now? Unsaved game progress will be lost."), a.h.Shutdown
	if restart {
		what = i18n.T("Schedule restart")
		ask, askNow, fn = i18n.T("Restart %s in %d minutes?"), i18n.T(": restart now? Unsaved game progress will be lost."), a.h.Restart
	}
	for _, t := range []struct {
		text string
		min  int
	}{{i18n.T("now"), 0}, {i18n.T("in 5 min"), 5}, {i18n.T("in 15 min"), 15}, {i18n.T("in 30 min"), 30}, {i18n.T("in 60 min"), 60}} {
		menu.AddActionWithText(t.text).OnTriggered(func() {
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
