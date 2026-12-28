package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/Woitzi/hearthguard/internal/catalog"
	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
)

// Program profiles: put them together, choose one for a group, install what is missing.

// save runs a quick change of the household file and shows an error; true = saved.
func (a *app) save(err error) bool {
	if err != nil {
		qt.QMessageBox_Warning(qt.QApplication_ActiveWindow(), title, plain(err.Error()))
	}
	return err == nil
}

// profiles returns all profiles; an error is shown.
func (a *app) profiles() []parent.Profile {
	ps, err := a.h.Profiles()
	a.save(err)
	return ps
}

func (a *app) newProfile() (id string, ok bool) {
	name, ok := askName(i18n.T("Name of the new profile:"), "")
	if !ok {
		return "", false
	}
	id, err := a.h.AddProfile(name)
	return id, a.save(err)
}

// profilesDialog: all profiles on the left, the programs of the chosen one on the right.
func (a *app) profilesDialog(chosen string) {
	a.dialog(i18n.T("Program profiles"), qt.QDialogButtonBox__Close, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
		dlg.Resize(760, 480)
		hint := plainLabel()
		hint.SetText(i18n.T("A profile is a list of programs that the PCs of a group should have. Choose it in the \"⋯\" menu of the group. Nothing is ever removed from a PC because of a profile."))
		names, programs := qt.NewQListWidget2(), qt.NewQListWidget2()
		names.SetFixedWidth(240)
		var all []parent.Profile
		current := func() (parent.Profile, bool) {
			if i := names.CurrentRow(); i >= 0 && i < len(all) {
				return all[i], true
			}
			return parent.Profile{}, false
		}
		var needProfile []*qt.QPushButton
		showPrograms := func() {
			programs.Clear()
			p, ok := current()
			for _, x := range p.Programs {
				item := qt.NewQListWidgetItem2(x.Name)
				item.SetToolTip(plain(strings.Join(x.Keys, "\n")))
				programs.AddItemWithItem(item)
			}
			for _, b := range needProfile {
				b.SetEnabled(ok)
			}
		}
		reload := func(id string) {
			all = a.profiles()
			names.BlockSignals(true)
			names.Clear()
			for _, p := range all {
				names.AddItem(p.Name)
			}
			names.SetCurrentRow(max(0, slices.IndexFunc(all, func(p parent.Profile) bool { return p.ID == id })))
			names.BlockSignals(false)
			showPrograms()
		}
		names.OnCurrentRowChanged(func(int) { showPrograms() })
		// with: button for the chosen profile
		with := func(icon, text string, fn func(p parent.Profile)) *qt.QPushButton {
			b := button(icon, text, "", func() {
				if p, ok := current(); ok {
					fn(p)
				}
			})
			b.SetAutoDefault(false)
			needProfile = append(needProfile, b)
			return b
		}
		add := button("list-add", i18n.T("New …"), "", func() {
			if id, ok := a.newProfile(); ok {
				reload(id)
			}
		})
		add.SetAutoDefault(false)
		rename := with("edit-rename", i18n.T("Rename …"), func(p parent.Profile) {
			if n, ok := askName(i18n.T("New name:"), p.Name); ok && a.save(a.h.RenameProfile(p.ID, n)) {
				reload(p.ID)
			}
		})
		remove := with("edit-delete", i18n.T("Delete"), func(p parent.Profile) {
			if a.confirm(fmt.Sprintf(i18n.T("Delete the profile \"%s\"? The programs stay on the PCs."), p.Name)) && a.save(a.h.RemoveProfile(p.ID)) {
				reload("")
			}
		})
		addProgram := with("list-add", i18n.T("Add program …"), func(p parent.Profile) {
			a.addProgramDialog(p)
			reload(p.ID)
		})
		removeProgram := with("list-remove", i18n.T("Take out"), func(p parent.Profile) {
			if i := programs.CurrentRow(); i >= 0 && i < len(p.Programs) && a.save(a.h.RemoveFromProfile(p.ID, p.Programs[i].Keys[0])) {
				reload(p.ID)
				programs.SetCurrentRow(min(i, len(p.Programs)-2))
			}
		})
		column := func(list *qt.QListWidget, buttons ...*qt.QPushButton) *qt.QVBoxLayout {
			col, row := qt.NewQVBoxLayout2(), qt.NewQHBoxLayout2()
			for _, b := range buttons {
				row.AddWidget(b.QWidget)
			}
			row.AddStretch()
			col.AddWidget2(list.QWidget, 1)
			col.AddLayout(row.QLayout)
			return col
		}
		cols := qt.NewQHBoxLayout2()
		cols.AddLayout(column(names, add, rename, remove).QLayout)
		cols.AddLayout2(column(programs, addProgram, removeProgram).QLayout, 1)
		lay.AddWidget(hint.QWidget)
		lay.AddLayout2(cols.QLayout, 1)
		reload(chosen)
	})
}

// addProgramDialog searches the programs of a PC and adds them to a profile.
func (a *app) addProgramDialog(p parent.Profile) {
	var pcs []parent.DeviceView
	for _, c := range a.prev {
		for _, d := range c.Devices {
			if d.Admin != "" && d.Err == "" && d.Status != nil {
				pcs = append(pcs, d)
			}
		}
	}
	if len(pcs) == 0 {
		qt.QMessageBox_Information(qt.QApplication_ActiveWindow(), title, i18n.T("A connected PC has to be switched on: its program catalog is searched."))
		return
	}
	closed := false
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.dialog(fmt.Sprintf(i18n.T("Add programs to \"%s\""), p.Name), qt.QDialogButtonBox__Close, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
		dlg.Resize(640, 520)
		from := qt.NewQComboBox2()
		for _, d := range pcs {
			from.AddItem(d.Name)
		}
		search := qt.NewQLineEdit2()
		search.SetPlaceholderText(i18n.T("Search programs"))
		state, list := plainLabel(), qt.NewQListWidget2()
		state.SetStyleSheet("color: gray;")
		list.SetAlternatingRowColors(true)
		list.SetWordWrap(true)
		have := map[string]bool{}
		for _, x := range p.Programs {
			for _, k := range x.Keys {
				have[k] = true
			}
		}
		var all, found, shown []catalog.App
		round := 0 // round: answers to older questions are dropped
		show := func() {
			shown = nil
			if strings.TrimSpace(search.Text()) != "" {
				shown = catalog.Search(catalog.Add(all, found), search.Text())
				shown = shown[:min(len(shown), 200)]
			}
			list.Clear()
			for _, x := range shown {
				text := x.Name + "  (" + programKind(x) + ")\n" + x.Summary
				if have[x.Key()] {
					text = "✓ " + text
				}
				list.AddItem(text)
			}
		}
		load := func() {
			round++
			mine, id := round, pcs[max(from.CurrentIndex(), 0)].ID
			all, found = nil, nil
			show()
			state.SetText(i18n.T("Loading the program catalog of this PC … (longer the first time)"))
			go func() {
				ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
				defer cancel()
				apps, hint, err := a.h.Programs(ctx, id, nil)
				mainthread.Start(func() {
					if closed || mine != round {
						return
					}
					all = apps
					if err != nil {
						hint = err.Error()
					}
					if hint == "" {
						hint = i18n.T("Double-click a program to add it.")
					}
					state.SetText(hint)
					show()
				})
			}()
		}
		stop := func() {}
		wait := qt.NewQTimer2(dlg.QObject)
		wait.SetSingleShot(true)
		wait.OnTimeout(func() {
			show()
			stop()
			term := strings.TrimSpace(search.Text())
			if term == "" {
				return
			}
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			stop = cancel
			mine, id := round, pcs[max(from.CurrentIndex(), 0)].ID
			go func() {
				defer cancel()
				more, err := a.h.SearchMore(ctx, id, term)
				mainthread.Start(func() {
					if closed || mine != round || strings.TrimSpace(search.Text()) != term {
						return
					}
					if err != nil {
						state.SetText(err.Error())
					}
					if len(found)+len(more) > 0 {
						found = more
						show()
					}
				})
			}()
		})
		search.OnTextChanged(func(string) { wait.Start(350) })
		from.OnCurrentIndexChanged(func(int) { load(); wait.Start(0) })
		add := func() {
			i := list.CurrentRow()
			if i < 0 || i >= len(shown) {
				return
			}
			if shown[i].Classic { // a profile installs without asking
				state.SetText(i18n.T("This snap runs without confinement. Please install it on the page of that PC."))
				return
			}
			if x := shown[i]; a.putInto(p.ID, x, state.SetText) {
				have[x.Key()] = true
				show()
				list.SetCurrentRow(i)
			}
		}
		list.OnItemDoubleClicked(func(*qt.QListWidgetItem) { add() })
		addBtn := button("list-add", i18n.T("Add"), "", add)
		addBtn.SetDefault(true) // otherwise Enter in the search field closes the window
		form := qt.NewQFormLayout2()
		form.AddRow3(i18n.T("Programs of:"), from.QWidget)
		lay.AddLayout(form.QLayout)
		lay.AddWidget(search.QWidget)
		lay.AddWidget(state.QWidget)
		lay.AddWidget2(list.QWidget, 1)
		lay.AddWidget(addBtn.QWidget)
		search.SetFocus()
		load()
	})
	closed = true
}

// profileMenu: choice of the profile of a group, and what can be done with it.
func (a *app) profileMenu(menu *qt.QMenu, groupID string) {
	sub := menu.AddMenu2(qt.QIcon_FromTheme("view-list-details"), i18n.T("Program profile"))
	sub.OnAboutToShow(func() {
		sub.Clear()
		chosen, ok := a.h.GroupProfile(groupID)
		entry := func(text, id string) {
			act := sub.AddActionWithText(text)
			act.SetCheckable(true)
			act.SetChecked(id == chosen.ID)
			act.OnTriggered(func() {
				if a.save(a.h.SetGroupProfile(groupID, id)) && id != "" {
					a.runProfile(groupID, false)
				}
			})
		}
		entry(i18n.T("none"), "")
		for _, p := range a.profiles() {
			entry(strings.ReplaceAll(p.Name, "&", "&&"), p.ID)
		}
		sub.AddSeparator()
		check := sub.AddAction2(qt.QIcon_FromTheme("view-refresh"), i18n.T("Check what is missing"))
		check.OnTriggered(func() { a.runProfile(groupID, false) })
		install := sub.AddAction2(qt.QIcon_FromTheme("download"), i18n.T("Install what is missing"))
		install.OnTriggered(func() { a.runProfile(groupID, true) })
		check.SetEnabled(ok)
		install.SetEnabled(ok)
		sub.AddAction2(qt.QIcon_FromTheme("configure"), i18n.T("Edit profiles …")).OnTriggered(func() { a.profilesDialog(chosen.ID) })
	})
}

// runProfile checks the PCs of a group against its profile or installs what is missing.
func (a *app) runProfile(groupID string, install bool) {
	c, found := a.child(groupID)
	p, ok := a.h.GroupProfile(groupID)
	if !found || !ok || len(c.Devices) == 0 {
		return
	}
	if !install {
		a.runGroup(c.Devices, groupAction{title: fmt.Sprintf(i18n.T("Check: %s"), p.Name),
			run: func(ctx context.Context, id string, _ func(string)) (string, error) {
				return a.h.CheckProfile(ctx, id, p)
			}})
		return
	}
	if a.confirm(fmt.Sprintf(i18n.T("Install the missing programs of \"%s\" on all %d PCs of \"%s\"?"), p.Name, len(c.Devices), c.Name)) {
		a.applyProfile(c.Devices, p)
	}
}

func (a *app) applyProfile(devices []parent.DeviceView, p parent.Profile) {
	a.runGroup(devices, groupAction{title: fmt.Sprintf(i18n.T("Install: %s"), p.Name), what: "profile", alone: true,
		run: func(ctx context.Context, id string, _ func(string)) (string, error) {
			return a.h.ApplyProfile(ctx, id, p)
		}})
}

// offerProfile: a new PC may get the programs of its group right away.
func (a *app) offerProfile(id string) {
	d, c, found := a.find(id)
	p, ok := a.h.GroupProfile(c.ID)
	if found && ok && a.confirm(fmt.Sprintf(i18n.T("Install the programs of the profile \"%s\" on %s now?"), p.Name, d.Name)) {
		a.applyProfile([]parent.DeviceView{d}, p)
	}
}

// putInto adds a program to a profile and says what became of it.
func (a *app) putInto(profile string, x catalog.App, say func(string)) bool {
	same, err := a.h.AddToProfile(profile, x.Name, x.Key())
	if !a.save(err) {
		return false
	}
	text := fmt.Sprintf(i18n.T("%s is in the profile."), x.Name)
	if same != "" && same != x.Name {
		text = x.Name + ": " + fmt.Sprintf(i18n.T("added as another way to get %s"), same)
	}
	say(text)
	return true
}

// profileButton puts a program into a profile, from its page in the store.
func (a *app) profileButton(x catalog.App) *qt.QPushButton {
	b, menu := menuButton("view-list-details", i18n.T("To profile"), i18n.T("Put this program into a program profile"))
	menu.OnAboutToShow(func() {
		menu.Clear()
		put := func(id, name string) {
			a.putInto(id, x, func(text string) { a.status(name+": "+text, 5000) })
		}
		for _, p := range a.profiles() {
			menu.AddActionWithText(strings.ReplaceAll(p.Name, "&", "&&")).OnTriggered(func() { put(p.ID, p.Name) })
		}
		menu.AddSeparator()
		menu.AddAction2(qt.QIcon_FromTheme("list-add"), i18n.T("New …")).OnTriggered(func() {
			if id, ok := a.newProfile(); ok {
				put(id, i18n.T("Program profile"))
			}
		})
	})
	return b
}
