package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/pair"
	"github.com/Woitzi/hearthguard/internal/parent"
)

// A second main PC: handOverDialog on the current one, takeOverDialog on the new one.

func (a *app) mainPCSection(page *qt.QVBoxLayout) {
	s := newSection(page, i18n.T("Main PCs"), i18n.T("A second main PC gets all PCs and settings of this one and can go on right away. Afterwards, please make changes on one of the two only: they are not kept in step."))
	list, open := a.h.MainPCs(), false
	for _, m := range list {
		var names []string
		for _, r := range m.Open {
			names = append(names, r.Name)
		}
		open = open || len(names) > 0
		rest := strings.Join(names, ", ")
		if m.Leaving {
			s.add("computer", m.Name, fmt.Sprintf(i18n.T("Is being shut out. It can still get in here until they answer: %s"), rest))
		} else {
			sub := fmt.Sprintf(i18n.T("%d of %d PCs ready"), m.PCs-len(names), m.PCs)
			if rest != "" {
				sub += "\n" + fmt.Sprintf(i18n.T("Follow as soon as they answer: %s"), rest)
			}
			s.toggle("computer", m.Name, sub, true, func(bool) bool { return a.removeMainPC(m) })
		}
		for _, r := range m.Open {
			if r.Err != nil {
				s.add("dialog-warning", r.Name, r.Text())
			}
		}
	}
	if open {
		s.action("view-refresh", i18n.T("Try the open PCs again"), i18n.T("Otherwise this happens by itself while Hearthguard is running"), a.tellMainPCs)
	}
	if len(list) == 0 {
		s.toggle("computer", i18n.T("Second main PC"), i18n.T("Transfer everything with a code"), false, func(bool) bool { a.handOverDialog(); return false })
	} else {
		s.action("go-next", i18n.T("Transfer again …"), i18n.T("With a new code, to the same or another main PC"), a.handOverDialog)
	}
	sub := i18n.T("Shows a code to enter there")
	for _, o := range a.h.Origins() {
		sub = fmt.Sprintf(i18n.T("Last time from %s, %s"), o.Name, o.At.Local().Format("02.01.2006 15:04"))
		break // the latest one
	}
	s.action("go-previous", i18n.T("Take over from another main PC"), sub, a.takeOverDialog)
}

// tellMainPCs stores or takes back the keys of other main PCs and shows the result of each PC.
func (a *app) tellMainPCs() {
	var pcs []parent.DeviceView
	for _, id := range a.h.MainPCWork() {
		if d, _, ok := a.find(id); ok {
			pcs = append(pcs, d)
		}
	}
	a.reload()
	if len(pcs) > 0 {
		a.runGroup(pcs, groupAction{title: i18n.T("Main PCs"), run: func(ctx context.Context, id string, _ func(string)) (string, error) {
			return a.h.TellMainPC(ctx, id)
		}, then: a.reload})
	}
}

func (a *app) removeMainPC(m parent.MainPCView) bool {
	if !a.confirm(fmt.Sprintf(i18n.T("Shut out %s? Hearthguard takes its key back on all PCs; on those that are off, as soon as they answer.\n\nIt still knows the logins of the backup destinations and the keys of the backups. If that PC is lost or stolen, please also change the passwords of the backup destinations."), m.Name)) ||
		!a.save(a.h.RemoveMainPC(m.Key)) {
		return false
	}
	mainthread.Start(a.tellMainPCs) // not while the switch is still busy
	return true
}

func (a *app) handOverDialog() {
	var notes []string
	a.run(i18n.T("Second main PC"), actionTime, func(ctx context.Context) error {
		notes = a.h.HandOverNotes(ctx)
		return nil
	}, func(error) {
		a.status("", 0)
		a.askHandOver(notes)
	})
}

func (a *app) askHandOver(notes []string) {
	code, address := qt.NewQLineEdit2(), qt.NewQLineEdit2()
	code.SetPlaceholderText("ABCD-EFGH")
	address.SetPlaceholderText(i18n.T("empty = look for it in this network"))
	if !a.form(i18n.T("Second main PC"), func(f *qt.QFormLayout) {
		formHint(f, i18n.T("Start Hearthguard on the new main PC, choose \"Take over from another main PC\" there and enter the code it shows."))
		formHint(f, i18n.T("It gets: groups, PCs, program profiles, VPN and the backup destinations with their logins and keys. With that, it can do everything this PC can. Only go on if you trust that PC.\n\nWhat was changed there on transferred PCs, groups and profiles is replaced by the state of this PC."))
		for _, n := range notes {
			formHint(f, "• "+n)
		}
		f.AddRow3(i18n.T("Code:"), code.QWidget)
		f.AddRow3(i18n.T("Address:"), address.QWidget)
	}) {
		return
	}
	c, ad := code.Text(), address.Text()
	a.start(i18n.T("Transfer to the new main PC"), "", setupTime, func(ctx context.Context) error {
		_, err := a.h.HandOver(ctx, c, ad)
		return err
	}, func(err error) {
		if err == nil {
			a.tellMainPCs()
		}
	})
}

// takeOverDialog shows the code on the new main PC. Closing the window ends it.
func (a *app) takeOverDialog() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.codeDialog(i18n.T("Take over from another main PC"), i18n.T("Preparing …"),
		i18n.T("Enter this code on the current main PC, in the settings under \"This PC and main PCs\":"),
		func(show func(pair.Shown)) (string, error) {
			t, err := a.h.TakeOver(ctx, show)
			if errors.Is(err, context.Canceled) {
				return "", err
			}
			mainthread.Start(a.refreshAll)
			if err != nil {
				return "", err
			}
			text := fmt.Sprintf(i18n.T("Done: %d PCs taken over from %s.\n\nThat PC now stores the key of this one on all PCs. Until then, they are shown as waiting."), t.PCs, t.From)
			for _, n := range t.Notes {
				text += "\n\n" + n
			}
			return text, nil
		})
}

// refreshAll shows other data than before.
func (a *app) refreshAll() {
	a.reload()
	a.syncNow()
}

// codeDialog shows a code until offer returns, then its result. Closing the window has to end
// offer.
func (a *app) codeDialog(caption, preparing, enter string, offer func(show func(pair.Shown)) (done string, err error)) {
	open := true
	a.dialog(caption, qt.QDialogButtonBox__Close, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
		text, code, address, rest := plainLabel(), plainLabel(), plainLabel(), plainLabel()
		text.SetText(preparing)
		code.SetStyleSheet("font-size: 34pt; font-weight: bold;")
		code.SetTextInteractionFlags(qt.TextSelectableByMouse)
		rest.SetStyleSheet(gray)
		for _, l := range []*qt.QLabel{text, code, address, rest} {
			l.SetAlignment(qt.AlignCenter)
			lay.AddWidget(l.QWidget)
		}
		code.Hide()
		dlg.SetMinimumSize2(480, 240)
		var until time.Time
		timer := qt.NewQTimer2(dlg.QObject)
		tick := func() {
			left := max(time.Until(until), 0).Round(time.Second)
			rest.SetText(fmt.Sprintf(i18n.T("Valid for %d:%02d more minutes, for one connection. Closing this window ends it."), int(left.Minutes()), int(left.Seconds())%60))
		}
		timer.OnTimeout(tick)
		a.running++ // nothing may cut it off while it changes something
		go func() {
			done, err := offer(func(s pair.Shown) {
				mainthread.Start(func() {
					if !open {
						return
					}
					text.SetText(enter)
					code.SetText(s.Code)
					code.Show()
					address.SetText(i18n.T("Address of this PC: ") + strings.Join(s.Addresses, ", "))
					if s.Hint != "" {
						address.SetText(address.Text() + "\n\n" + s.Hint)
					}
					until = s.Until
					tick()
					timer.Start(1000)
				})
			})
			mainthread.Start(func() {
				a.running--
				if !open || errors.Is(err, context.Canceled) {
					return
				}
				timer.Stop()
				code.Hide()
				address.SetText("")
				rest.SetText("")
				if err != nil {
					done = err.Error()
				}
				text.SetText(done)
			})
		}()
	})
	open = false
}
