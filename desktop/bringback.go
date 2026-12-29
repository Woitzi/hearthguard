package main

import (
	"context"
	"os"
	"slices"
	"strings"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
	"github.com/Woitzi/hearthguard/internal/view"
)

// Bringing back a whole PC, which was started from a USB stick for that.

// liveCommands: what makes a live system of Ubuntu reachable, and shows its address.
const liveCommands = "sudo apt update; sudo apt install -y openssh-server; sudo passwd $USER; hostname -I"

func (a *app) bringBack() {
	type source struct{ target, id, name, text string }
	var list []source
	for _, t := range a.h.BackupTargets() {
		for id, pc := range t.PCs {
			list = append(list, source{t.ID, id, pc.Name, pc.Name + " · " + t.Name})
		}
	}
	if len(list) == 0 {
		a.info(i18n.T("There is no backup yet."))
		return
	}
	slices.SortFunc(list, func(a, b source) int { return strings.Compare(a.text, b.text) })
	var which *qt.QComboBox
	var host, user, pw *qt.QLineEdit
	if !a.form(i18n.T("Bring back a whole PC"), func(f *qt.QFormLayout) {
		formHint(f, i18n.T("Start the PC from a USB stick with Ubuntu (\"Try Ubuntu\") and connect it to the network. Then enter this in a terminal there; it asks for a new password for this session and shows the address:"))
		e := qt.NewQLineEdit2()
		e.SetText(liveCommands)
		e.SetReadOnly(true)
		e.SetCursorPosition(0)
		f.AddRowWithWidget(e.QWidget)
		which, host, user, pw = qt.NewQComboBox2(), qt.NewQLineEdit2(), qt.NewQLineEdit2(), qt.NewQLineEdit2()
		for _, x := range list {
			which.AddItem(x.text)
		}
		host.SetPlaceholderText("192.168.1.50")
		user.SetText("ubuntu")
		pw.SetEchoMode(qt.QLineEdit__Password)
		f.AddRow3(i18n.T("Which PC:"), which.QWidget)
		f.AddRow3(i18n.T("Address:"), host.QWidget)
		f.AddRow3(i18n.T("User:"), user.QWidget)
		f.AddRow3(i18n.T("Password:"), pw.QWidget)
	}) {
		return
	}
	src, ho, us, pass := list[max(which.CurrentIndex(), 0)], host.Text(), user.Text(), pw.Text()
	askpass, _ := os.Executable()
	var live *parent.LiveSystem
	var disks []remote.LiveDisk
	var states []remote.Snapshot
	a.start(i18n.T("Look for backups"), "", parent.LongAction, func(ctx context.Context) (err error) {
		if live, err = parent.ConnectLive(ctx, ho, us, pass, askpass); err != nil {
			return err
		}
		if disks, err = live.Disks(ctx); err == nil {
			states, err = a.h.LiveSnapshots(ctx, live, src.target, src.id)
		}
		return err
	}, func(err error) {
		if err == nil && len(disks) == 0 {
			a.info(i18n.T("There is no disk in this PC that could be used."))
		}
		if err != nil || len(disks) == 0 || !a.eraseDisk(live, src.target, src.id, src.name, states, disks) {
			if live != nil {
				live.Close()
			}
		}
	})
}

// mayQuit: while a PC is being brought back, only if somebody insists.
func (a *app) mayQuit() bool {
	return a.restoring == 0 || a.confirm(i18n.T("A PC is being brought back right now. If Hearthguard is quit, it is left with an incomplete disk that does not start. Quit anyway?"))
}

// eraseDisk lets somebody choose and confirm, and starts; false = cancelled.
func (a *app) eraseDisk(live *parent.LiveSystem, target, id, name string, states []remote.Snapshot, disks []remote.LiveDisk) bool {
	when, disk, typed := qt.NewQComboBox2(), qt.NewQComboBox2(), qt.NewQLineEdit2()
	for _, s := range states {
		when.AddItem(view.Snapshot(s, a.h.Loc))
	}
	for _, d := range disks {
		disk.AddItem(view.LiveDisk(d))
	}
	if !a.form(i18n.T("Bring back a whole PC"), func(f *qt.QFormLayout) {
		f.AddRow3(i18n.T("Backup from:"), when.QWidget)
		f.AddRow3(i18n.T("Onto this disk:"), disk.QWidget)
		formHint(f, i18n.T("Everything on this disk is ERASED. To confirm, enter the name of the PC:")+" "+name)
		f.AddRow3(i18n.T("Name:"), typed.QWidget)
	}) {
		return false
	}
	if strings.TrimSpace(typed.Text()) != name {
		a.info(i18n.T("That is not the name. Nothing was changed."))
		return false
	}
	state, onto := states[max(when.CurrentIndex(), 0)], disks[max(disk.CurrentIndex(), 0)]
	if !a.confirm(view.BringBack(name, state, onto, a.h.Loc)) {
		return false
	}
	bar := qt.NewQProgressDialog3(i18n.T("The PC is being brought back. Please leave both PCs switched on."), "", 0, 100)
	bar.SetWindowTitle(name)
	bar.SetCancelButton(nil) // half a system would be left
	bar.SetAutoClose(false)
	bar.SetAutoReset(false)
	bar.SetMinimumDuration(0)
	bar.SetValue(0)
	p := remote.NewProgress(0)
	a.restoring++
	a.start(i18n.T("Bring back a whole PC"), "", parent.RestoreTime, func(ctx context.Context) error {
		return a.h.RestoreSystem(ctx, live, target, id, state.ID, onto, func(l string) {
			mainthread.Start(func() {
				if p.Line(l); p.Percent > bar.Value() {
					bar.SetValue(p.Percent)
				}
			})
		})
	}, func(err error) {
		a.restoring--
		bar.Close()
		bar.DeleteLater()
		live.Close()
		if err == nil {
			a.info(view.BroughtBack())
		}
	})
	return true
}
