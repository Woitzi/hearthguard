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

func (a *app) profilesPage(page *qt.QVBoxLayout) {
	heading(page, i18n.T("Program profiles"))
	s := newSection(page, "", i18n.T("A profile is a list of programs that the PCs of a group should have. Open one to change it and to choose its groups. Nothing is ever removed from a PC because of a profile."))
	for _, p := range a.profiles() {
		var groups []string
		for _, c := range a.prev {
			if c.Profile == p.ID {
				groups = append(groups, c.Name)
			}
		}
		used := ""
		if len(groups) > 0 {
			used = i18n.T("Groups") + ": " + strings.Join(groups, ", ")
		}
		s.open("view-list-details", p.Name, used, func() { a.goTo(place{atProfile, p.ID}) }).
			value.SetText(fmt.Sprintf(i18n.T("%d programs"), len(p.Programs)))
	}
	s.action("list-add", i18n.T("New profile"), "", func() {
		if id, ok := a.newProfile(); ok {
			a.goTo(place{atProfile, id})
		}
	})
}

func (a *app) profilePage(page *qt.QVBoxLayout, id string) {
	all := a.profiles()
	i := slices.IndexFunc(all, func(p parent.Profile) bool { return p.ID == id })
	if i < 0 { // deleted
		a.place = place{area: atProfiles}
		a.profilesPage(page)
		return
	}
	p := all[i]
	topBar(page, i18n.T("Program profiles"), func() { a.goTo(place{area: atProfiles}) })
	heading(page, p.Name)
	if len(a.prev) > 0 {
		s := newSection(page, i18n.T("Groups with this profile"), i18n.T("Nothing is installed yet by switching this on. That is done on the page of the group."))
		for _, c := range a.prev {
			now := ""
			if i := slices.IndexFunc(all, func(o parent.Profile) bool { return o.ID == c.Profile && o.ID != id }); i >= 0 {
				now = fmt.Sprintf(i18n.T("has \"%s\" now"), all[i].Name)
			}
			s.toggle("folder", c.Name, now, c.Profile == id, func(on bool) bool {
				chosen := ""
				if on {
					chosen = id
				}
				ok := a.save(a.h.SetGroupProfile(c.ID, chosen))
				a.reload()
				return ok
			})
		}
	}
	s := newSection(page, i18n.T("Programs"), "")
	for _, x := range p.Programs {
		r := s.add("", x.Name, "")
		r.frame.SetToolTip(plain(strings.Join(x.Keys, "\n")))
		out := button("list-remove", "", i18n.T("Take out"), func() {
			if a.save(a.h.RemoveFromProfile(id, x.Keys[0])) {
				a.reload()
			}
		})
		out.SetFlat(true)
		out.SetAccessibleName(i18n.T("Take out") + ": " + x.Name)
		r.lay.AddWidget(out.QWidget)
	}
	s.action("list-add", i18n.T("Add program"), "", func() {
		a.addProgramDialog(p)
		a.reload()
	})
	s = newSection(page, i18n.T("Profile"), "")
	s.action("edit-rename", i18n.T("Rename"), "", func() {
		if n, ok := askName(i18n.T("New name:"), p.Name); ok && a.save(a.h.RenameProfile(id, n)) {
			a.reload()
		}
	})
	s.danger("edit-delete", i18n.T("Delete"), i18n.T("The programs stay on the PCs"), func() {
		if a.confirm(fmt.Sprintf(i18n.T("Delete the profile \"%s\"? The programs stay on the PCs."), p.Name)) && a.save(a.h.RemoveProfile(id)) {
			a.goTo(place{area: atProfiles})
		}
	})
}

// choosePage: which profile does a group have?
func (a *app) choosePage(page *qt.QVBoxLayout, groupID string) {
	c, _ := a.child(groupID)
	back := func() { a.goTo(place{atGroup, groupID}) }
	topBar(page, c.Name, back)
	heading(page, i18n.T("Program profile"))
	s := newSection(page, "", i18n.T("Nothing is installed yet by choosing. The page of the group then shows what is missing and installs it."))
	entry := func(name, sub, id string) {
		s.choice(name, sub, id == c.Profile, func() {
			if a.save(a.h.SetGroupProfile(groupID, id)) {
				back()
			}
		})
	}
	entry(i18n.T("none"), "", "")
	for _, p := range a.profiles() {
		var names []string
		for _, x := range p.Programs {
			names = append(names, x.Name)
		}
		entry(p.Name, strings.Join(names, ", "), p.ID)
	}
	newSection(page, "", "").open("configure", i18n.T("Edit profiles"), "", func() { a.goTo(place{area: atProfiles}) })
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
