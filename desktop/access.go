package main

import (
	"context"
	"fmt"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
)

// Which PCs still ask for a password, and how to end that.

func (a *app) accessSection(page *qt.QVBoxLayout) {
	pcs := a.sshPCs()
	if parent.OwnKey() == "" || len(pcs) == 0 {
		return
	}
	s := newSection(page, i18n.T("Access without a password"), i18n.T("Once root on a PC accepts the key of Hearthguard, nothing there needs a password any more."))
	for _, d := range pcs {
		switch d.RootAccess() {
		case parent.RootOpen:
			s.add("object-locked", d.Name, i18n.T("The key is stored for root")).value.SetText("✓")
		case parent.RootAwaited:
			s.add("dialog-information", d.Name, i18n.T("Waits for the other main PC to store the key there"))
		case parent.RootBlocked:
			s.open("dialog-warning", d.Name, i18n.T("SSH there does not let root log in"), func() { a.rootDialog(d.ID, d.Name) })
		default:
			s.open("dialog-warning", d.Name, i18n.T("Root does not know the key yet: store it …"), func() { a.rootDialog(d.ID, d.Name) })
		}
	}
}

func rootBlocked() string {
	return i18n.T("The SSH server of this PC does not let root log in, not even with a key. Hearthguard does not change that by itself. Updates and programs still work without a password if Hearthguard was able to set that up; everything else asks for it once after every start.\n\nTo allow it, set \"PermitRootLogin prohibit-password\" in the settings of the SSH server there: root then gets in with a key, but never with a password.")
}

// rootDialog offers the ways to store the key for root on a PC.
func (a *app) rootDialog(id, name string) {
	command, err := parent.RootCommand(context.Background())
	if err != nil {
		qt.QMessageBox_Warning(a.win.QWidget, title, plain(err.Error()))
		return
	}
	check, password := false, false
	a.dialog(fmt.Sprintf(i18n.T("Store the key for root on %s"), name), qt.QDialogButtonBox__Close, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
		dlg.Resize(600, 420)
		text := func(s string) {
			l := plainLabel()
			l.SetText(s)
			lay.AddWidget(l.QWidget)
		}
		if a.h.RootAccess(id) == parent.RootBlocked {
			text(rootBlocked())
		}
		text(i18n.T("Enter this command once on that PC, in a terminal or in its console in Hearthguard. Only sudo there may ask for your password, Hearthguard does not get it. Then press \"Check\"."))
		field := qt.NewQPlainTextEdit2()
		field.SetReadOnly(true)
		field.SetFont(qt.QFontDatabase_SystemFont(qt.QFontDatabase__FixedFont))
		field.SetPlainText(command)
		lay.AddWidget2(field.QWidget, 1)
		row := qt.NewQHBoxLayout2()
		row.AddWidget(mainButton("edit-copy", i18n.T("Copy command"), "", func() {
			qt.QGuiApplication_Clipboard().SetText(command)
			a.status(i18n.T("Copied ✓"), 5000)
		}).QWidget)
		row.AddWidget(button("view-refresh", i18n.T("Check"), "", func() {
			check = true
			dlg.Accept()
		}).QWidget)
		row.AddStretch()
		row.AddWidget(button("dialog-password", i18n.T("Enter the password once instead"), "", func() {
			password = true
			dlg.Accept()
		}).QWidget)
		lay.AddLayout(row.QLayout)
	})
	switch {
	case check:
		a.checkRoot(id, name)
	case password:
		a.start(fmt.Sprintf(i18n.T("Store the key for root on %s"), name), "", actionTime, func(ctx context.Context) error {
			_, err := a.h.ShareKey(ctx, id)
			return err
		}, func(error) { a.reload() })
	}
}

func (a *app) checkRoot(id, name string) {
	var state parent.RootAccess
	a.start(i18n.T("Check"), "", actionTime, func(ctx context.Context) (err error) {
		state, err = a.h.CheckRootAccess(ctx, id)
		return err
	}, func(err error) {
		a.reload()
		if err != nil {
			return
		}
		if state == parent.RootOpen {
			qt.QMessageBox_Information(a.win.QWidget, title, plain(fmt.Sprintf(i18n.T("Root on %s accepts the key. Nothing there needs a password any more."), name)))
			return
		}
		qt.QMessageBox_Warning(a.win.QWidget, title, plain(fmt.Sprintf(i18n.T("Root on %s does not accept the key. Either the command was not entered there yet, or the SSH server there does not let root log in."), name)))
		a.rootDialog(id, name)
	})
}
