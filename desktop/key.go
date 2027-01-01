package main

import (
	"context"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
)

// The SSH key of Hearthguard: create it, copy its public part, give it to PCs that were
// connected with another one.

func (a *app) keySection(page *qt.QVBoxLayout) {
	key := parent.OwnKey()
	if key == "" {
		newSection(page, i18n.T("SSH key"), i18n.T("With it, this PC logs in to the managed ones without a password. It belongs to Hearthguard alone; other keys of yours stay as they are.")).
			action("object-locked", i18n.T("Create key"), "", a.createKey)
		return
	}
	s := newSection(page, i18n.T("SSH key"), i18n.T("Only the public part is copied and handed out. The private one stays on this PC: whoever has it can log in to all managed PCs."))
	s.add("object-locked", i18n.T("Key of Hearthguard"), parent.KeyFingerprint(key))
	s.action("edit-copy", i18n.T("Copy public key"), i18n.T("To enter it by hand, e.g. in the web interface of a server"), a.copyKey)
	if len(a.sshPCs()) > 0 {
		s.action("network-connect", i18n.T("Give the key to PCs …"), i18n.T("For PCs that know another key, or where root does not accept it yet"), a.shareKeyDialog)
	}
}

func (a *app) copyKey() {
	qt.QGuiApplication_Clipboard().SetText(parent.OwnKey())
	a.status(i18n.T("Copied ✓"), 5000)
}

// offerKey asks at the first start whether to create the key.
func (a *app) offerKey() {
	if a.shot == "" && parent.AskForKey() && a.choose(i18n.T("Create an SSH key now?"),
		i18n.T("With it, this PC logs in to the managed ones without a password. Two files are created in ~/.ssh:\n\n• hearthguard_ed25519: the private key. It never leaves this PC.\n• hearthguard_ed25519.pub: the public part, like the lock that fits the key. It goes to the PCs you want to manage; Hearthguard does that when you connect one.\n\nIf another PC is to manage this one, you do not need a key here."),
		i18n.T("Create key"), i18n.T("Later")) {
		a.createKey()
	}
}

// choose asks a question with an explanation; true = yes.
func (a *app) choose(question, text, yes, no string) bool {
	box := qt.NewQMessageBox(a.win.QWidget)
	box.SetWindowTitle(title)
	box.SetIcon(qt.QMessageBox__Question)
	box.SetText(question)
	box.SetInformativeText(plain(text))
	ok := box.AddButton2(yes, qt.QMessageBox__AcceptRole)
	box.AddButton2(no, qt.QMessageBox__RejectRole)
	box.SetDefaultButton(ok)
	box.Exec()
	defer box.DeleteLater()
	return box.ButtonRole(box.ClickedButton()) == qt.QMessageBox__AcceptRole
}

// sshPCs: the ones that are managed over SSH, without the service.
func (a *app) sshPCs() (list []parent.DeviceView) {
	for _, c := range a.prev {
		for _, d := range c.Devices {
			if d.SSH && !d.Local {
				list = append(list, d)
			}
		}
	}
	return list
}

func (a *app) createKey() {
	a.start(i18n.T("Create key"), "", actionTime, func(ctx context.Context) error {
		_, err := parent.CreateKey(ctx)
		return err
	}, func(err error) {
		if err != nil {
			return
		}
		a.reload()
		if len(a.sshPCs()) > 0 {
			a.shareKeyDialog()
		} else if a.choose(i18n.T("The key is ready."),
			i18n.T("Next, open a group and connect a PC: with its password, or with a code that it shows. Hearthguard stores the key there.\n\nOnly for servers where you enter the key by hand, e.g. Unraid, copy the public part. You also find it in the settings."),
			i18n.T("Copy public key"), i18n.T("Close")) {
			a.copyKey()
		}
	})
}

func (a *app) shareKeyDialog() {
	pcs := a.sshPCs()
	list := qt.NewQListWidget2()
	for _, d := range pcs {
		item := qt.NewQListWidgetItem2(d.Name)
		item.SetFlags(qt.ItemIsEnabled | qt.ItemIsUserCheckable)
		item.SetCheckState(qt.Checked)
		list.AddItemWithItem(item)
	}
	var chosen []parent.DeviceView
	if !a.dialog(i18n.T("Give the key to PCs"), qt.QDialogButtonBox__Ok|qt.QDialogButtonBox__Cancel, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
		dlg.Resize(480, 360)
		text := plainLabel()
		text.SetText(i18n.T("These PCs then accept the key of Hearthguard, also for root, so that nothing there needs a password any more. Other keys stay valid there. Where root does not know the key yet, the password of the admin account is needed once."))
		lay.AddWidget(text.QWidget)
		lay.AddWidget(list.QWidget)
		dlg.OnAccepted(func() { // the list is gone together with the dialog
			for i, d := range pcs {
				if list.Item(i).CheckState() == qt.Checked {
					chosen = append(chosen, d)
				}
			}
		})
	}) || len(chosen) == 0 {
		return
	}
	a.runGroup(chosen, groupAction{title: i18n.T("Give the key to PCs"), run: func(ctx context.Context, id string, _ func(string)) (string, error) {
		return a.h.ShareKey(ctx, id)
	}})
}
