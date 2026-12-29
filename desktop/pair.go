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
)

// Connecting a PC with a code: pairDialog on the main PC, showCodeDialog on the other one.

// pairDialog adds the PC that shows a code; groupID is the suggested group ("" = the first one).
func (a *app) pairDialog(groupID string) {
	children := a.prev
	if len(children) == 0 {
		qt.QMessageBox_Information(a.win.QWidget, title, i18n.T("Please add a group first."))
		return
	}
	code, address := qt.NewQLineEdit2(), qt.NewQLineEdit2()
	code.SetPlaceholderText("ABCD-EFGH")
	address.SetPlaceholderText(i18n.T("empty = look for it in this network"))
	combo := qt.NewQComboBox2()
	for i, c := range children {
		combo.AddItem(c.Name)
		if c.ID == groupID {
			combo.SetCurrentIndex(i)
		}
	}
	if !a.form(i18n.T("Connect PC with a code"), func(f *qt.QFormLayout) {
		formHint(f, i18n.T("Start Hearthguard on the PC you want to manage, choose \"Let this PC be managed\" there and enter the code it shows. Hearthguard then stores this PC's SSH key there. Nothing is installed."))
		f.AddRow3(i18n.T("Code:"), code.QWidget)
		f.AddRow3(i18n.T("Address:"), address.QWidget)
		f.AddRow3(i18n.T("Belongs to:"), combo.QWidget)
	}) {
		return
	}
	c, ad, group, id := code.Text(), address.Text(), children[max(combo.CurrentIndex(), 0)].ID, ""
	a.start(i18n.T("Connect PC with a code"), "", setupTime, func(ctx context.Context) (err error) {
		id, err = a.h.Pair(ctx, c, ad, group) // also says what is wrong with the code
		return err
	}, func(err error) {
		if err == nil {
			a.offerProfile(id)
		}
	})
}

// showCodeDialog lets this PC be managed. Closing the window ends it.
func (a *app) showCodeDialog() {
	admins := pair.Admins()
	if len(admins) == 0 {
		qt.QMessageBox_Warning(a.win.QWidget, title, i18n.T("No account with admin rights was found on this PC."))
		return
	}
	combo := qt.NewQComboBox2()
	combo.AddItems(admins)
	if !a.form(i18n.T("Let this PC be managed"), func(f *qt.QFormLayout) {
		formHint(f, i18n.T("Another PC with Hearthguard can then look after this one: updates, programs, backups, accounts, shutting down. Only go on if that PC is yours or you trust the person at it, because it gets full control over this PC.\n\nHearthguard switches on SSH here and stores the key of the other PC for this account and for root. That needs your admin password."))
		f.AddRow3(i18n.T("Admin account:"), combo.QWidget)
	}) {
		return
	}
	account := admins[max(combo.CurrentIndex(), 0)]
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	open := true
	a.dialog(i18n.T("Let this PC be managed"), qt.QDialogButtonBox__Close, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
		text, code, address, rest := plainLabel(), plainLabel(), plainLabel(), plainLabel()
		text.SetText(i18n.T("Preparing … Please confirm with the admin password."))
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
		a.running++ // nothing may cut it off while it puts everything back
		go func() {
			name, err := pair.Offer(ctx, account, pair.AsRoot(true), func(s pair.Shown) {
				mainthread.Start(func() {
					if !open {
						return
					}
					text.SetText(i18n.T("Enter this code on the main PC, under \"Connect PC with a code\":"))
					code.SetText(s.Code)
					code.Show()
					address.SetText(i18n.T("Address of this PC: ") + strings.Join(s.Addresses, ", "))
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
					text.SetText(err.Error())
					return
				}
				text.SetText(fmt.Sprintf(i18n.T("Done: this PC is managed by \"%s\" now.\n\nHearthguard is not needed on this PC any more, you can close it."), name))
			})
		}()
	})
	open = false
}
