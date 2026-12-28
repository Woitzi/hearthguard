package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
	"github.com/Woitzi/hearthguard/internal/view"
)

// The accounts of a PC. load reads them again, it is called whenever the page opens.
func (a *app) accountsTab(p *pcPage) (*qt.QWidget, func()) {
	area := newScroll()
	show := func(fill func(page *qt.QVBoxLayout)) {
		content, page := newPage()
		fill(page)
		page.AddStretch()
		area.SetWidget(content) // deletes the old one
	}
	id := p.id
	idle := whenIdle(area.QObject, func() bool { return !p.closed })
	var reload func()
	read := func() {
		show(func(page *qt.QVBoxLayout) { newSection(page, "", "").add("", i18n.T("Loading …"), "") })
		var accounts []remote.Account
		a.run(i18n.T("User accounts"), actionTime, func(ctx context.Context) (err error) {
			accounts, err = a.h.Accounts(ctx, id)
			return err
		}, func(err error) {
			a.status("", 0)
			idle(func() {
				show(func(page *qt.QVBoxLayout) {
					if err != nil {
						newSection(page, "", "").add("dialog-error", err.Error(), "")
						return
					}
					a.accountRows(page, id, accounts, reload)
				})
			})
		})
	}
	reload = func() { idle(read) }
	return area.QWidget, reload
}

func (a *app) accountRows(page *qt.QVBoxLayout, id string, accounts []remote.Account, reload func()) {
	note := ""
	if len(accounts) > 0 && !accounts[0].Known {
		note = i18n.T("Which accounts are locked can only be seen with root access or the password.")
	}
	s := newSection(page, "", note)
	for _, acc := range accounts {
		name, sub, state := view.Account(acc)
		r := (*row)(nil)
		r = s.clickable("user-identity", name, sub, func() {
			a.popup(r, func(menu *qt.QMenu) { a.accountMenu(menu, id, acc, reload) })
		})
		r.value.SetText(state)
		r.value.SetStyleSheet("color: " + view.Blocked.Color() + ";")
	}
	s = newSection(page, "", "")
	s.action("list-add-user", i18n.T("New account …"), "", func() { a.newAccount(id, reload) })
}

func (a *app) accountMenu(menu *qt.QMenu, id string, acc remote.Account, reload func()) {
	add := func(icon, text string, fn func()) {
		menu.AddAction2(qt.QIcon_FromTheme(icon), text).OnTriggered(fn)
	}
	add("dialog-password", i18n.T("New password …"), func() { a.renewPassword(id, acc, reload) })
	if acc.Login {
		return // the PC would refuse to lock it
	}
	name := acc.Name
	change := func(what string, lock bool) {
		a.start(what, "", actionTime, func(ctx context.Context) error { return a.h.LockAccount(ctx, id, name, lock) }, func(error) { reload() })
	}
	if !acc.Locked {
		add("system-lock-screen", i18n.T("Lock"), func() {
			if a.confirm(fmt.Sprintf(i18n.T("Lock the account \"%s\"? Whoever is logged in with it is logged out right away, unsaved work is lost. The files stay."), name)) {
				change(i18n.T("Lock account"), true)
			}
		})
	}
	if acc.Locked || acc.PasswordLocked || !acc.Known {
		add("object-unlocked", i18n.T("Unlock"), func() { change(i18n.T("Unlock account"), false) })
	}
}

// passwordFields adds a new password, already filled in, and whether it must be changed.
func passwordFields(f *qt.QFormLayout, mayRenew bool) (*qt.QLineEdit, *qt.QCheckBox) {
	pw, renew := qt.NewQLineEdit2(), qt.NewQCheckBox3(i18n.T("has to be changed at the next login"))
	pw.SetText(parent.NewPassword())
	f.AddRow3(i18n.T("Password:"), pw.QWidget)
	if mayRenew {
		renew.SetToolTip(plain(i18n.T("Not every login screen can do that. If the login fails afterwards, set a new password without this.")))
		f.AddRow3("", renew.QWidget)
	}
	return pw, renew
}

func (a *app) newAccount(id string, reload func()) {
	d, _, ok := a.find(id)
	if !ok {
		return
	}
	var name, full, pw *qt.QLineEdit
	var admin, renew *qt.QCheckBox
	if !a.form(fmt.Sprintf(i18n.T("New account on %s"), d.Name), func(f *qt.QFormLayout) {
		full, name = qt.NewQLineEdit2(), qt.NewQLineEdit2()
		name.SetPlaceholderText(i18n.T("small letters, e.g. anna"))
		admin = qt.NewQCheckBox3(i18n.T("Administrator (may change everything on this PC)"))
		f.AddRow3(i18n.T("Full name:"), full.QWidget)
		f.AddRow3(i18n.T("Account name:"), name.QWidget)
		pw, renew = passwordFields(f, true)
		f.AddRow3("", admin.QWidget)
		full.OnTextChanged(func(text string) {
			if !name.IsModified() {
				name.SetText(view.AccountName(text))
			}
		})
	}) {
		return
	}
	acc := remote.Account{Name: strings.TrimSpace(name.Text()), FullName: strings.TrimSpace(full.Text()), Admin: admin.IsChecked()}
	password, change := pw.Text(), renew.IsChecked()
	a.setPassword(i18n.T("Create account"), acc.Name, password, reload, func(ctx context.Context) error {
		return a.h.CreateAccount(ctx, id, acc, password, change)
	})
}

func (a *app) renewPassword(id string, acc remote.Account, reload func()) {
	var pw *qt.QLineEdit
	var renew *qt.QCheckBox
	if !a.form(fmt.Sprintf(i18n.T("New password for %s"), acc.Name), func(f *qt.QFormLayout) {
		pw, renew = passwordFields(f, !acc.Login)
		hint := plainLabel()
		hint.SetStyleSheet(gray)
		hint.SetText(i18n.T("Passwords saved in the keyring there (KWallet, GNOME) stay protected with the old password."))
		f.AddRowWithWidget(hint.QWidget)
	}) {
		return
	}
	password, change := pw.Text(), renew.IsChecked()
	a.setPassword(i18n.T("Set password"), acc.Name, password, reload, func(ctx context.Context) error {
		return a.h.SetAccountPassword(ctx, id, acc.Name, password, change)
	})
}

// setPassword runs fn and then shows the password once more, to pass it on.
func (a *app) setPassword(what, name, password string, reload func(), fn func(ctx context.Context) error) {
	note := ""
	a.start(what, "", actionTime, func(ctx context.Context) error {
		err := fn(ctx)
		if errors.Is(err, remote.ErrNotRenewed) { // the password counts nevertheless
			note, err = "\n\n"+err.Error(), nil
		}
		return err
	}, func(err error) {
		if err == nil {
			a.dialog(what, qt.QDialogButtonBox__Ok, func(_ *qt.QDialog, lay *qt.QVBoxLayout) {
				l := plainLabel()
				l.SetTextInteractionFlags(qt.TextSelectableByMouse)
				l.SetText(fmt.Sprintf(i18n.T("Account: %s\nPassword: %s\n\nPlease pass it on now, Hearthguard does not keep it."), name, password) + note)
				lay.AddWidget(l.QWidget)
			})
		}
		reload()
	})
}
