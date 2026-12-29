package main

import (
	"context"
	"errors"
	"fmt"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/hetzner"
	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/view"
)

// boxSnapshots shows the snapshots of a Hetzner Storage Box and what can be done with them.
func (a *app) boxSnapshots(target string) {
	var box parent.StorageBox
	a.run(i18n.T("Look for snapshots"), actionTime, func(ctx context.Context) (err error) {
		box, err = a.h.StorageBox(ctx, target)
		return err
	}, func(err error) {
		a.status("", 0)
		switch {
		case errors.Is(err, parent.ErrNoToken):
			a.hetznerToken(target)
		case errors.Is(err, hetzner.ErrToken):
			qt.QMessageBox_Warning(a.win.QWidget, title, plain(err.Error()))
			a.hetznerToken(target)
		case err != nil:
			qt.QMessageBox_Warning(a.win.QWidget, title, plain(err.Error()))
		default:
			a.boxDialog(target, box)
		}
	})
}

func (a *app) hetznerToken(target string) {
	var e *qt.QLineEdit
	if !a.form(i18n.T("API token of Hetzner"), func(f *qt.QFormLayout) {
		formHint(f, i18n.T("In the Hetzner console: open the project with the Storage Box → Security → API tokens → Generate, with \"Read & Write\". The token stays on this PC, the managed PCs never get it. It gives access to everything in that project, so the Storage Box should best have a project of its own."))
		e = qt.NewQLineEdit2()
		e.SetEchoMode(qt.QLineEdit__Password)
		f.AddRow3(i18n.T("API token:"), e.QWidget)
	}) {
		return
	}
	token := e.Text()
	a.start(i18n.T("Check the API token"), "", actionTime, func(ctx context.Context) error { return a.h.SetHetznerToken(ctx, target, token) }, func(err error) {
		if err == nil {
			a.boxSnapshots(target)
		}
	})
}

func (a *app) boxDialog(target string, box parent.StorageBox) {
	do := func(what string, fn func(ctx context.Context) error) {
		a.start(what, "", setupTime, fn, func(error) { a.boxSnapshots(target) })
	}
	then := func() {} // only after the dialog is closed
	a.dialog(fmt.Sprintf(i18n.T("Snapshots of %s"), box.Name), qt.QDialogButtonBox__Close, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
		text := func(s string) {
			l := plainLabel()
			l.SetText(s)
			l.SetMinimumSize2(520, l.HeightForWidth(520))
			lay.AddWidget(l.QWidget)
		}
		text(i18n.T("A snapshot keeps the whole Storage Box as it is now. The PCs cannot delete it, so it protects the backups from malicious software. To go back to one, use the Hetzner console."))
		text(view.BoxPlan(box))
		list := qt.NewQListWidget2()
		for _, s := range box.Snapshots {
			list.AddItem(view.BoxSnapshot(s, a.h.Loc))
		}
		lay.AddWidget(list.QWidget)
		row := qt.NewQHBoxLayout2()
		add := func(icon, caption string, fn func()) *qt.QPushButton {
			b := button(icon, caption, "", func() { then = fn; dlg.Accept() })
			b.SetAutoDefault(false)
			row.AddWidget(b.QWidget)
			return b
		}
		add("list-add", i18n.T("New snapshot …"), func() {
			if name, ok := askName(i18n.T("Name of the snapshot (may be empty):"), ""); ok {
				do(i18n.T("Make a snapshot"), func(ctx context.Context) error { return a.h.CreateBoxSnapshot(ctx, target, name) })
			}
		})
		if box.Plan == nil {
			add("view-calendar", i18n.T("One every day"), func() {
				do(i18n.T("Switch on daily snapshots"), func(ctx context.Context) error { return a.h.PlanBoxSnapshots(ctx, target, true) })
			})
		} else {
			add("process-stop", i18n.T("No longer automatically"), func() {
				if a.confirm(i18n.T("Make no more snapshots automatically? Those that are there stay.")) {
					do(i18n.T("Switch off automatic snapshots"), func(ctx context.Context) error { return a.h.PlanBoxSnapshots(ctx, target, false) })
				}
			})
		}
		at := -1
		remove := add("edit-delete", i18n.T("Delete"), func() {
			if at < 0 || at >= len(box.Snapshots) {
				return
			}
			s := box.Snapshots[at]
			if a.confirm(fmt.Sprintf(i18n.T("Delete the snapshot \"%s\"? The backups themselves stay."), view.BoxSnapshot(s, a.h.Loc))) {
				do(i18n.T("Delete snapshot"), func(ctx context.Context) error { return a.h.DeleteBoxSnapshot(ctx, target, s.ID) })
			}
		})
		remove.SetEnabled(false)
		list.OnCurrentRowChanged(func(n int) {
			at = n
			remove.SetEnabled(n >= 0)
		})
		lay.AddLayout(row.QLayout)
	})
	then()
}
