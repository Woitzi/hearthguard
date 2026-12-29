package main

import (
	"context"
	"errors"
	"fmt"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/view"
)

// cleanTarget shows which old backups can go and deletes them after a question.
func (a *app) cleanTarget(t parent.BackupTarget) {
	var list []parent.CleanPC
	a.run(i18n.T("Look for old backups"), setupTime, func(ctx context.Context) (err error) {
		list, err = a.h.CleanPlan(ctx, t.ID)
		return err
	}, func(err error) {
		a.status("", 0)
		if errors.Is(err, parent.ErrNoCleanLogin) {
			a.cleanLogin(t)
			return
		}
		a.cleanDialog(t, list, err)
	})
}

func (a *app) cleanLogin(t parent.BackupTarget) {
	var address, pw *qt.QLineEdit
	if !a.form(i18n.T("Login for deleting"), func(f *qt.QFormLayout) {
		formHint(f, fmt.Sprintf(i18n.T("The PCs cannot delete backups, and it stays that way. Deleting needs a second rest-server for the same folder, without --append-only and with a password of its own for the user \"%s\". The guide in the README shows how to set it up. The password stays on this PC, the managed PCs never get it."), t.User))
		address, pw = qt.NewQLineEdit2(), qt.NewQLineEdit2()
		address.SetText(t.CleanAddress)
		address.SetPlaceholderText("http://192.168.1.10:8001")
		pw.SetEchoMode(qt.QLineEdit__Password)
		f.AddRow3(i18n.T("Address:"), address.QWidget)
		f.AddRow3(i18n.T("Password:"), pw.QWidget)
	}) {
		return
	}
	t.CleanAddress = address.Text() // it is there again after an error
	password := pw.Text()
	a.start(i18n.T("Check the login"), "", actionTime, func(ctx context.Context) error { return a.h.SetCleanLogin(ctx, t.ID, t.CleanAddress, password) }, func(err error) {
		if err != nil {
			a.cleanLogin(t)
			return
		}
		a.cleanTarget(t)
	})
}

func (a *app) cleanDialog(t parent.BackupTarget, list []parent.CleanPC, problem error) {
	then := func() {} // only after the dialog is closed
	a.dialog(fmt.Sprintf(i18n.T("Old backups on \"%s\""), t.Name), qt.QDialogButtonBox__Close, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
		text := func(s string) {
			l := plainLabel()
			l.SetText(s)
			l.SetMinimumSize2(520, l.HeightForWidth(520))
			lay.AddWidget(l.QWidget)
		}
		text(view.CleanRules())
		if t.Clean {
			text(i18n.T("Old backups are deleted every week."))
		}
		if problem != nil {
			text(problem.Error())
		} else if len(list) == 0 {
			text(i18n.T("There are no backups yet."))
		}
		show := qt.NewQListWidget2()
		for _, l := range view.CleanPlan(list, a.h.Loc) {
			show.AddItem(l)
		}
		lay.AddWidget(show.QWidget)
		row := qt.NewQHBoxLayout2()
		add := func(icon, caption string, fn func()) *qt.QPushButton {
			b := button(icon, caption, "", func() { then = fn; dlg.Accept() })
			b.SetAutoDefault(false)
			row.AddWidget(b.QWidget)
			return b
		}
		caption := i18n.T("Delete now and every week")
		if t.Clean {
			caption = i18n.T("Delete now")
		}
		add("edit-delete", caption, func() {
			if !a.confirm(fmt.Sprintf(i18n.T("Delete the old backups on \"%s\" now, and from now on every week while Hearthguard is running? Nobody can bring them back."), t.Name)) {
				return
			}
			a.start(i18n.T("Delete old backups"), "", parent.CleanTime, func(ctx context.Context) error {
				if err := a.h.SetClean(t.ID, true); err != nil {
					return err
				}
				return a.h.Clean(ctx, t.ID)
			}, func(error) { a.reload() })
		}).SetEnabled(len(list) > 0)
		if t.Clean {
			add("process-stop", i18n.T("No longer every week"), func() {
				a.save(a.h.SetClean(t.ID, false))
				a.reload()
			})
		}
		add("configure", i18n.T("Change login …"), func() { a.cleanLogin(t) })
		lay.AddLayout(row.QLayout)
	})
	then()
}
