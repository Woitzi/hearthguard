package main

import (
	"context"
	"fmt"

	qt "github.com/mappu/miqt/qt6"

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
	a.codeDialog(i18n.T("Let this PC be managed"), i18n.T("Preparing … Please confirm with the admin password."),
		i18n.T("Enter this code on the main PC, under \"Connect PC with a code\":"),
		func(show func(pair.Shown)) (string, error) {
			name, err := pair.Offer(ctx, account, pair.AsRoot(true), show)
			return fmt.Sprintf(i18n.T("Done: this PC is managed by \"%s\" now.\n\nHearthguard is not needed on this PC any more, you can close it."), name), err
		})
}
