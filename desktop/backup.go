package main

import (
	"context"
	"fmt"
	"maps"
	"slices"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
	"github.com/Woitzi/hearthguard/internal/view"
)

// The backups of a PC, and the destinations they go to.

func (a *app) backupTab(p *pcPage) (*qt.QWidget, func()) {
	id := p.id
	return a.loadedTab(p, i18n.T("Backup"), func(ctx context.Context) (func(*qt.QVBoxLayout, func()), error) {
		list, err := a.h.Backups(ctx, id)
		return func(page *qt.QVBoxLayout, reload func()) { a.backupRows(page, id, list, reload) }, err
	})
}

func (a *app) backupRows(page *qt.QVBoxLayout, id string, list []parent.Backup, reload func()) {
	s := newSection(page, "", i18n.T("The PC saves all home folders by itself every day; if it was off, it catches up on that. Left out are caches, the trash, installed Steam games, images of containers and other drives. Everything is encrypted before it leaves the PC."))
	used := map[string]bool{}
	for _, b := range list {
		used[b.Target] = b.ID != "" // missing there: can be switched on again
		text, ok := view.Backup(b, a.h.Loc)
		icon := "dialog-ok"
		if !ok {
			icon = "dialog-warning"
		}
		target, name := b.Target, b.Name
		r := (*row)(nil)
		r = s.clickable(icon, name, text, func() {
			a.popup(r, func(menu *qt.QMenu) { a.backupMenu(menu, id, target, name, reload) })
		})
	}
	r := (*row)(nil)
	r = s.action("list-add", i18n.T("Back up to …"), "", func() {
		a.popup(r, func(menu *qt.QMenu) {
			a.targetMenu(menu, func(t string) bool { return !used[t] }, func(target, _ string) { a.startBackup(id, target, reload) })
		})
	})
	if len(list) > 0 {
		s.action("view-refresh", i18n.T("Refresh"), "", reload)
	}
	// also without a backup of its own: a new PC may take over the files of an old one
	if slices.ContainsFunc(a.h.BackupTargets(), func(t parent.BackupTarget) bool { return len(t.PCs) > 0 }) {
		s = newSection(page, i18n.T("Restore"), i18n.T("The files come into a new folder in the home folder. Nothing is overwritten."))
		r := (*row)(nil)
		r = s.action("edit-undo", i18n.T("Restore files …"), "", func() {
			a.popup(r, func(menu *qt.QMenu) { a.sourceMenu(menu, id) })
		})
	}
}

func (a *app) startBackup(id, target string, reload func()) {
	a.start(i18n.T("Switch on the backup"), "", setupTime, func(ctx context.Context) error { return a.h.StartBackup(ctx, id, target) }, func(error) { reload() })
}

func (a *app) backupMenu(menu *qt.QMenu, id, target, name string, reload func()) {
	menuItem(menu, "media-playback-start", i18n.T("Back up now"), func() {
		a.start(i18n.T("Start backup"), "", actionTime, func(ctx context.Context) error { return a.h.BackupNow(ctx, id, target) }, func(error) { reload() })
	})
	menuItem(menu, "view-refresh", i18n.T("Set up again"), func() { // e.g. with a new password of the server
		a.startBackup(id, target, reload)
	})
	menuItem(menu, "process-stop", i18n.T("Switch off"), func() {
		if a.confirm(fmt.Sprintf(i18n.T("Stop backing up to \"%s\"? The backups that are there stay."), name)) {
			a.start(i18n.T("Switch off the backup"), "", actionTime, func(ctx context.Context) error { return a.h.StopBackup(ctx, id, target) }, func(error) { reload() })
		}
	})
}

// targetMenu offers the destinations that fit, and a new one.
func (a *app) targetMenu(menu *qt.QMenu, fits func(id string) bool, chosen func(id, name string)) {
	for _, t := range a.h.BackupTargets() {
		if fits(t.ID) {
			id, name := t.ID, t.Name // only these: Qt keeps the closure for good
			menuItem(menu, "network-server", name, func() { chosen(id, name) })
		}
	}
	menuItem(menu, "list-add", i18n.T("New destination …"), func() {
		if t, ok := a.targetDialog(parent.BackupTarget{}); ok {
			chosen(t.ID, t.Name)
		}
	})
}

// targetDialog adds or changes a destination.
func (a *app) targetDialog(t parent.BackupTarget) (parent.BackupTarget, bool) {
	caption := i18n.T("New backup destination")
	if t.ID != "" {
		caption = i18n.T("Change backup destination")
	}
	for {
		var name, address, user, pw *qt.QLineEdit
		if !a.form(caption, func(f *qt.QFormLayout) {
			formHint(f, i18n.T("A server or NAS with \"rest-server\", the server of the backup program restic. How to set it up is in the README."))
			name, address, user, pw = qt.NewQLineEdit2(), qt.NewQLineEdit2(), qt.NewQLineEdit2(), qt.NewQLineEdit2()
			name.SetText(t.Name)
			name.SetPlaceholderText(i18n.T("e.g. NAS"))
			address.SetText(t.Address)
			address.SetPlaceholderText("http://192.168.1.10:8000")
			user.SetText(t.User)
			pw.SetText(t.Password)
			pw.SetEchoMode(qt.QLineEdit__Password)
			f.AddRow3(i18n.T("Name:"), name.QWidget)
			f.AddRow3(i18n.T("Address:"), address.QWidget)
			f.AddRow3(i18n.T("User:"), user.QWidget)
			f.AddRow3(i18n.T("Password:"), pw.QWidget)
		}) {
			return t, false
		}
		t.Name, t.Address, t.User, t.Password = name.Text(), address.Text(), user.Text(), pw.Text()
		id, err := a.h.SaveBackupTarget(t)
		if err == nil {
			t.ID = id
			return t, true
		}
		qt.QMessageBox_Warning(a.win.QWidget, title, plain(err.Error()))
	}
}

// targetSection: the destinations on the page with the settings.
func (a *app) targetSection(page *qt.QVBoxLayout) {
	s := newSection(page, i18n.T("Backup destinations"), i18n.T("Keep the recovery data somewhere else as well, e.g. in a password manager: if this PC breaks, nobody can read the backups without it."))
	for _, t := range a.h.BackupTargets() {
		n := 0
		for id, pc := range t.PCs {
			if _, _, ok := a.find(id); ok && pc.On {
				n++
			}
		}
		id, name := t.ID, t.Name
		r := (*row)(nil)
		r = s.clickable("network-server", name, t.Address, func() {
			a.popup(r, func(menu *qt.QMenu) { a.targetActions(menu, id, name) })
		})
		if n == 1 {
			r.value.SetText("1 PC")
		} else {
			r.value.SetText(fmt.Sprintf(i18n.T("%d PCs"), n))
		}
	}
	s.action("list-add", i18n.T("New destination …"), "", func() {
		if _, ok := a.targetDialog(parent.BackupTarget{}); ok {
			a.reload()
		}
	})
}

func (a *app) targetActions(menu *qt.QMenu, id, name string) {
	with := func(fn func(t parent.BackupTarget)) func() { // looked up only then, see targetMenu
		return func() {
			for _, t := range a.h.BackupTargets() {
				if t.ID == id {
					fn(t)
				}
			}
		}
	}
	menuItem(menu, "dialog-password", i18n.T("Show recovery data"), with(func(t parent.BackupTarget) {
		a.dialog(t.Name, qt.QDialogButtonBox__Ok, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
			text := qt.NewQPlainTextEdit2()
			text.SetReadOnly(true)
			text.SetPlainText(t.Recovery())
			lay.AddWidget(text.QWidget)
			dlg.Resize(560, 360)
		})
	}))
	menuItem(menu, "configure", i18n.T("Change …"), with(func(t parent.BackupTarget) {
		if _, ok := a.targetDialog(t); ok {
			a.reload()
			if slices.ContainsFunc(slices.Collect(maps.Values(t.PCs)), func(pc parent.BackupPC) bool { return pc.On }) {
				a.info(i18n.T("PCs that already save their backups there keep the old data. Please choose \"Back up all\" on the page of their group once."))
			}
		}
	}))
	menuItem(menu, "list-remove", i18n.T("Remove"), func() {
		if a.confirm(fmt.Sprintf(i18n.T("Remove \"%s\" together with its keys? The backups stay on the server, but without the recovery data nobody can read them any more."), name)) {
			a.save(a.h.RemoveBackupTarget(id))
			a.reload()
		}
	})
}

// sourceMenu: whose backup, and from where.
func (a *app) sourceMenu(menu *qt.QMenu, id string) {
	for _, t := range a.h.BackupTargets() {
		for source, pc := range t.PCs {
			target := t.ID
			menuItem(menu, "computer", fmt.Sprintf(i18n.T("%s from \"%s\""), pc.Name, t.Name), func() { a.restore(id, target, source) })
		}
	}
}

func (a *app) restore(id, target, source string) {
	var list []remote.Snapshot
	var accounts []remote.Account
	a.start(i18n.T("Look for backups"), "", setupTime, func(ctx context.Context) (err error) {
		if list, err = a.h.Snapshots(ctx, id, target, source); err == nil {
			accounts, err = a.h.Accounts(ctx, id)
		}
		return err
	}, func(err error) {
		if err != nil {
			return
		}
		if len(list) == 0 || len(accounts) == 0 {
			a.info(i18n.T("There is no backup yet."))
			return
		}
		when, who, file := qt.NewQComboBox2(), qt.NewQComboBox2(), qt.NewQLineEdit2()
		for _, s := range list {
			when.AddItem(s.Time.In(a.h.Loc).Format(i18n.T("Jan 2 15:04")))
		}
		for _, x := range accounts {
			who.AddItem(x.Name)
		}
		file.SetPlaceholderText(i18n.T("empty = everything"))
		if !a.form(i18n.T("Restore files"), func(f *qt.QFormLayout) {
			f.AddRow3(i18n.T("Backup from:"), when.QWidget)
			f.AddRow3(i18n.T("Account:"), who.QWidget)
			f.AddRow3(i18n.T("File or folder:"), file.QWidget)
			formHint(f, i18n.T("As seen from the home folder, e.g. Documents/Letter.odt"))
		}) {
			return
		}
		snapshot, account, path := list[max(when.CurrentIndex(), 0)].ID, accounts[max(who.CurrentIndex(), 0)].Name, file.Text()
		folder := ""
		a.start(i18n.T("Restore files"), "", parent.RestoreTime, func(ctx context.Context) (err error) {
			folder, err = a.h.Restore(ctx, id, target, source, snapshot, account, path)
			return err
		}, func(err error) {
			if err == nil {
				a.info(i18n.T("The files are here:") + "\n" + folder)
			}
		})
	})
}

func (a *app) info(text string) { qt.QMessageBox_Information(a.win.QWidget, title, plain(text)) }
