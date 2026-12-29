package main

import (
	"context"
	"fmt"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
	"github.com/Woitzi/hearthguard/internal/view"
)

// The snapshots of the system of a PC.
func (a *app) snapshotTab(p *pcPage) (*qt.QWidget, func()) {
	id := p.id
	return a.loadedTab(p, i18n.T("System snapshots"), func(ctx context.Context) (func(*qt.QVBoxLayout, func()), error) {
		list, why, err := a.h.SystemSnapshots(ctx, id)
		return func(page *qt.QVBoxLayout, reload func()) { a.snapshotRows(page, id, list, why, reload) }, err
	})
}

func (a *app) snapshotRows(page *qt.QVBoxLayout, id string, list []remote.SystemSnapshot, why string, reload func()) {
	d, _, ok := a.find(id)
	if !ok {
		return
	}
	on := d.SnapBefore
	before := func(s *section) {
		s.toggle("system-software-update", i18n.T("Before every update"), i18n.T("If Hearthguard installs it. The last 5 of these are kept."), on, func(on bool) bool {
			return a.save(a.h.SetSnapBefore(id, on))
		})
	}
	if why != "" {
		s := newSection(page, "", "")
		s.add("dialog-information", i18n.T("Not possible on this PC"), why)
		if on { // it stops every update here and has to be switched off
			before(s)
		}
		return
	}
	s := newSection(page, "", i18n.T("A snapshot keeps the system as it is now: programs, their settings and data outside the home folders, e.g. databases. If an update goes wrong, the PC can go back to it. It is on the same disk, so it does not replace a backup."))
	s.action("list-add", i18n.T("New snapshot …"), "", func() {
		if name, ok := askName(i18n.T("Name of the snapshot (may be empty):"), ""); ok {
			a.start(i18n.T("Make a snapshot"), "", actionTime, func(ctx context.Context) error { return a.h.CreateSystemSnapshot(ctx, id, name) }, func(error) { reload() })
		}
	})
	before(s)
	if len(list) == 0 {
		return
	}
	s = newSection(page, i18n.T("Snapshots"), "")
	for _, x := range list {
		snapshot := x.ID
		when, sub := view.SystemSnapshot(x, a.h.Loc)
		r := (*row)(nil)
		r = s.clickable("camera-photo", when, sub, func() {
			a.popup(r, func(menu *qt.QMenu) { a.snapshotMenu(menu, id, snapshot, when, reload) })
		})
	}
}

func (a *app) snapshotMenu(menu *qt.QMenu, id, snapshot, when string, reload func()) {
	menuItem(menu, "edit-undo", i18n.T("Go back to it …"), func() {
		if a.working(id) {
			a.info(i18n.T("Updates or programs are being installed on this PC. Please wait until that is finished."))
			return
		}
		if a.confirm(fmt.Sprintf(i18n.T("Put the system back to the state of %s? The PC restarts right away, unsaved work is lost. The home folders stay as they are; programs, settings and data outside of them, e.g. databases, go back. User accounts and their passwords stay as they are now. The present state is kept as a snapshot."), when)) {
			a.start(i18n.T("Go back to a snapshot"), "", actionTime, func(ctx context.Context) error { return a.h.RollBack(ctx, id, snapshot) }, func(err error) {
				if err == nil {
					a.info(i18n.T("The PC is restarting with the old state."))
				}
			})
		}
	})
	menuItem(menu, "edit-delete", i18n.T("Delete"), func() {
		if a.confirm(fmt.Sprintf(i18n.T("Delete the snapshot of %s? The PC can then no longer go back to it."), when)) {
			a.start(i18n.T("Delete snapshot"), "", actionTime, func(ctx context.Context) error { return a.h.DeleteSystemSnapshot(ctx, id, snapshot) }, func(error) { reload() })
		}
	})
}
