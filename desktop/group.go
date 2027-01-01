package main

import (
	"context"
	"errors"
	"fmt"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/Woitzi/hearthguard/internal/catalog"
	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// Actions on all PCs of a group, with a window that shows the result of each PC.

type groupAction struct {
	title string
	what  string // the job it is on every PC (see jobKey), "" = short, no job
	alone bool   // not while anything else is being installed there
	power bool   // it ends this PC as well, see withThisPC
	run   func(ctx context.Context, id string, live func(line string)) (note string, err error)
	then  func() // when all are done; may be nil
}

// runGroup starts an action. The window may be closed, the action continues.
func (a *app) runGroup(devices []parent.DeviceView, act groupAction) {
	dlg := qt.NewQDialog(a.win.QWidget)
	dlg.SetAttribute(qt.WA_DeleteOnClose)
	dlg.SetWindowTitle(act.title)
	dlg.Resize(620, 340)
	lay := qt.NewQVBoxLayout(dlg.QWidget)
	list := qt.NewQTreeWidget2()
	list.SetHeaderLabels([]string{"PC", i18n.T("Result")})
	list.SetRootIsDecorated(false)
	list.SetSelectionMode(qt.QAbstractItemView__NoSelection)
	list.SetWordWrap(true)
	list.SetColumnWidth(0, 180)
	lay.AddWidget(list.QWidget)
	lay.AddWidget(button("", i18n.T("Close"), i18n.T("What has been started continues."), func() { dlg.Close() }).QWidget)
	open := true
	dlg.OnDestroyed(func() { open = false })

	rows := map[string]*qt.QTreeWidgetItem{}
	say := func(id, icon, text string) {
		if open {
			rows[id].SetText(1, text)
			rows[id].SetToolTip(1, plain(text))
			rows[id].SetIcon(1, iconOf(icon))
		}
	}
	jobs := map[string]*job{}
	var ids []string
	for _, d := range devices {
		id := d.ID
		rows[id] = qt.NewQTreeWidgetItem2([]string{d.Name, ""})
		list.AddTopLevelItem(rows[id])
		if j := a.jobs[jobKey(id, act.what)]; act.what != "" && j != nil && !j.done {
			say(id, "dialog-information", i18n.T("is already running"))
			continue
		}
		if act.alone && a.working(id) {
			say(id, "dialog-warning", i18n.T("left out: updates or programs are being installed there"))
			continue
		}
		ids = append(ids, id)
	}
	dlg.Show()

	failed := 0
	finish := func(r parent.Result) {
		if j := jobs[r.DeviceID]; j != nil {
			a.jobDone(r.DeviceID, act.what, j, r.Err)
		}
		icon := "dialog-ok"
		if r.Err != nil {
			failed++
			icon = "dialog-error"
		}
		say(r.DeviceID, icon, r.Text())
	}
	var start func(ids []string)
	start = func(ids []string) {
		live := map[string]func(string){} // made here: jobs belongs to the main thread
		for _, id := range ids {
			say(id, "", i18n.T("Working …"))
			if act.what != "" {
				jobs[id] = &job{progress: remote.NewProgress(0)}
				a.jobs[jobKey(id, act.what)] = jobs[id]
			}
			live[id] = a.jobLive(id, jobs[id])
		}
		a.running++
		go func() {
			results := a.h.ForEach(context.Background(), ids, func(ctx context.Context, id string) (string, error) {
				return act.run(ctx, id, live[id])
			}, func(r parent.Result) {
				if need := (*parent.PasswordError)(nil); errors.As(r.Err, &need) {
					return // asked for below, when nothing else is running
				}
				mainthread.Start(func() { finish(r) })
			})
			mainthread.Start(func() {
				a.running--
				var again []string
				for _, r := range results {
					need := (*parent.PasswordError)(nil)
					if !errors.As(r.Err, &need) {
						continue
					}
					if a.askPassword(need) {
						again = append(again, r.DeviceID)
					} else {
						finish(r)
					}
				}
				if len(again) > 0 {
					start(again)
					return
				}
				if failed == 0 {
					a.status(act.title+i18n.T(" – done"), 5000)
				} else {
					a.status(act.title+i18n.T(" – not everything worked"), 5000)
					if !open { // nobody saw it
						a.tray.ShowMessage4(act.title, fmt.Sprintf(i18n.T("%d PCs reported an error."), failed), qt.QSystemTrayIcon__Warning)
					}
				}
				if act.then != nil {
					act.then()
				}
				a.syncNow()
			})
		}()
	}
	if len(ids) > 0 {
		start(ids)
	}
}

// groupActions adds the actions for all PCs of a group.
func (a *app) groupActions(s *section, groupID string) {
	entry := func(icon, text, question string, act groupAction) {
		s.action(icon, text, "", func() {
			c, ok := a.child(groupID)
			q := fmt.Sprintf(question, len(c.Devices), c.Name)
			if act.power {
				q += withThisPC(c)
			}
			if ok && a.confirm(q) {
				a.runGroup(c.Devices, act)
			}
		})
	}
	entry("system-software-update", i18n.T("Update all"), i18n.T("Install the updates on all %d PCs of \"%s\"? They are not restarted."), groupAction{
		title: i18n.T("Update all"), what: updatesJob, alone: true,
		run: func(ctx context.Context, id string, live func(string)) (string, error) {
			return i18n.T("updated"), a.h.Update(ctx, id, live)
		}})
	var r *row
	r = s.action("folder-sync", i18n.T("Back up all"), i18n.T("Save the home folders of all PCs every day"), func() {
		a.popup(r, func(menu *qt.QMenu) {
			a.targetMenu(menu, func(string) bool { return true }, func(target, name string) {
				c, ok := a.child(groupID)
				if ok && a.confirm(fmt.Sprintf(i18n.T("Back up all %d PCs of \"%s\" to \"%s\" every day?"), len(c.Devices), c.Name, name)) {
					a.runGroup(c.Devices, groupAction{title: i18n.T("Back up all"), run: func(ctx context.Context, id string, _ func(string)) (string, error) {
						return i18n.T("switched on, the first backup is running"), a.h.StartBackup(ctx, id, target)
					}})
				}
			})
		})
	})
	entry("system-reboot", i18n.T("Restart all"), i18n.T("Restart all %d PCs of \"%s\" in 5 minutes? The users are warned."), groupAction{
		title: i18n.T("Restart all"), alone: true, power: true,
		run: func(ctx context.Context, id string, _ func(string)) (string, error) {
			return i18n.T("restarts in 5 minutes"), a.h.Restart(ctx, id, 5)
		}})
	s.action("system-shutdown", i18n.T("Shut down all"), "", func() {
		c, ok := a.child(groupID)
		if ok && a.confirm(fmt.Sprintf(i18n.T("Shut down all PCs of \"%s\" in 5 minutes? The users are warned."), c.Name)+withThisPC(c)) {
			a.doPower(parent.HasService([]parent.ChildView{c}), i18n.T("Shut down all"), func(ctx context.Context) error { return a.h.ShutdownGroup(ctx, groupID, 5) })
		}
	})
}

// installEverywhere installs a program on all PCs of the group that this PC belongs to;
// started is called once it has been confirmed.
func (a *app) installEverywhere(id string, x catalog.App, started func()) {
	_, c, ok := a.find(id)
	if !ok || !a.confirm(fmt.Sprintf(i18n.T("Install %s on all %d PCs of \"%s\"?"), x.Name, len(c.Devices), c.Name)) {
		return
	}
	a.runGroup(c.Devices, groupAction{title: i18n.T("Install") + ": " + x.Name, what: x.Key(),
		run: func(ctx context.Context, id string, _ func(string)) (string, error) {
			return a.h.EnsureProgram(ctx, id, x.Key(), x.Remote)
		}})
	started()
}
