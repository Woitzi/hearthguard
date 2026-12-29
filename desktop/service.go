package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
	"github.com/Woitzi/hearthguard/internal/view"
)

// The services of a PC and its Docker containers.

func (a *app) servicesTab(p *pcPage) (*qt.QWidget, func()) {
	id := p.id
	filter := &serviceFilter{hide: true}
	return a.loadedTab(p, i18n.T("Services"), func(ctx context.Context) (func(*qt.QVBoxLayout, func()), error) {
		list, err := a.h.Services(ctx, id)
		return func(page *qt.QVBoxLayout, reload func()) { a.serviceRows(page, id, list, filter, reload) }, err
	})
}

// serviceFilter outlives reloading the list.
type serviceFilter struct {
	term string
	hide bool
}

// mark turns the sign of the state before a name (see view.Service) into a colored dot.
func (r *row) mark(name string) string {
	sign, rest, _ := strings.Cut(name, " ")
	r.dot(map[string]string{"●": tileGreen, "✕": tileRed, "○": tileGray}[sign])
	if r.line != nil {
		r.line.SetStyleSheet(lineStyle("") + ".QFrame { margin-left: 34px; }")
	}
	return rest
}

func (a *app) serviceRows(page *qt.QVBoxLayout, id string, list []remote.Service, filter *serviceFilter, reload func()) {
	if len(list) == 0 {
		newSection(page, "", "").add("dialog-information", i18n.T("This PC does not use systemd, so its services cannot be shown."), "")
		return
	}
	search, hide := qt.NewQLineEdit3(filter.term), qt.NewQCheckBox3(i18n.T("Hide system services"))
	search.SetPlaceholderText(i18n.T("Search"))
	search.SetClearButtonEnabled(true)
	hide.SetChecked(filter.hide)
	bar := qt.NewQHBoxLayout2()
	bar.AddWidget2(search.QWidget, 1)
	bar.AddWidget(hide.QWidget)
	bar.SetContentsMargins(0, 0, 0, 8)
	page.AddLayout(bar.QLayout)
	s := newSection(page, "", i18n.T("Services are programs that run in the background. SSH, the network and logging in cannot be changed here: without them, nobody might get to the PC any more."))
	rows := make([]*row, len(list))
	for i, x := range list {
		name, sub, state := view.Service(x)
		r := (*row)(nil)
		r = s.more("", name, sub, func() { a.popup(r, func(menu *qt.QMenu) { a.serviceMenu(menu, id, x, reload) }) })
		r.text.SetText(r.mark(name))
		r.value.SetText(state)
		if x.Failed {
			r.value.SetStyleSheet("color: " + look.red + ";")
		}
		rows[i] = r
	}
	none := s.add("", i18n.T("Nothing found"), "")
	show := func() {
		filter.term, filter.hide = search.Text(), hide.IsChecked()
		first := true
		for i, x := range list {
			on := view.FindService(x, filter.term) && !(filter.hide && x.System)
			rows[i].show(on, !first)
			first = first && !on
		}
		none.show(first, false)
	}
	show()
	search.OnTextChanged(func(string) { show() })
	hide.OnToggled(func(bool) { show() })
}

func (a *app) serviceMenu(menu *qt.QMenu, id string, s remote.Service, reload func()) {
	name := s.Name
	change := func(icon, text, what, question string) {
		menuItem(menu, icon, text, func() {
			if question == "" || a.confirm(question) {
				a.start(name+": "+text, "", actionTime, func(ctx context.Context) error { return a.h.ChangeService(ctx, id, name, what) }, func(error) { reload() })
			}
		})
	}
	if !s.Protected {
		docker := ""
		if name == "docker" || name == "containerd" {
			docker = " " + i18n.T("All Docker containers stop with it.")
		}
		if s.Running || s.Active || s.Failed {
			question := ""
			if docker != "" {
				question = fmt.Sprintf(i18n.T("Restart \"%s\"?"), name) + docker
			}
			change("view-refresh", i18n.T("Restart"), remote.ServiceRestart, question)
		}
		if s.Running || s.Active || s.Restarting || s.OnDemand {
			change("process-stop", i18n.T("Stop"), remote.ServiceStop, fmt.Sprintf(i18n.T("Stop \"%s\"? Whatever needs it no longer works then."), name)+docker)
		}
		if !s.Running && !s.Active && !s.Failed {
			change("media-playback-start", i18n.T("Start"), remote.ServiceStart, "")
		}
		if s.CanEnable && s.Enabled {
			change("dialog-cancel", i18n.T("Switch off for good …"), remote.ServiceOff, fmt.Sprintf(i18n.T("Switch \"%s\" off for good? It then does not start with the PC either."), name)+docker)
		} else if s.CanEnable {
			change("dialog-ok", i18n.T("Always start with the PC"), remote.ServiceOn, "")
		}
	}
	menuItem(menu, "text-x-log", i18n.T("Log"), func() {
		a.showLog(name, func(ctx context.Context) (string, error) { return a.h.ServiceLog(ctx, id, name) })
	})
}

// showLog shows what a service or container has written, the end of it first.
func (a *app) showLog(name string, load func(ctx context.Context) (string, error)) {
	text := ""
	a.start(i18n.T("Load log"), "", actionTime, func(ctx context.Context) (err error) {
		text, err = load(ctx)
		return err
	}, func(err error) {
		if err != nil {
			return
		}
		if strings.TrimSpace(text) == "" {
			text = i18n.T("There is nothing in the log.")
		}
		a.dialog(i18n.T("Log")+" – "+name, qt.QDialogButtonBox__Close, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
			dlg.Resize(900, 560)
			t := qt.NewQPlainTextEdit2()
			t.SetReadOnly(true)
			t.SetFont(qt.QFontDatabase_SystemFont(qt.QFontDatabase__FixedFont))
			t.SetPlainText(text)
			t.MoveCursor(qt.QTextCursor__End)
			lay.AddWidget(t.QWidget)
		})
	})
}

// ── Docker ──

const dockerJob = "docker"

func (a *app) dockerTab(p *pcPage) (*qt.QWidget, func()) {
	id, newer := p.id, false
	return a.loadedTab(p, "Docker", func(ctx context.Context) (func(*qt.QVBoxLayout, func()), error) {
		searched := newer
		newer = false // only when asked for
		list, unknown, err := a.h.Containers(ctx, id, searched)
		return func(page *qt.QVBoxLayout, reload func()) {
			search := func() { newer = true; reload() }
			a.dockerRows(page, &dockerList{id: id, all: list, unknown: unknown, searched: searched, reload: reload, search: search})
		}, err
	})
}

type dockerList struct {
	id             string
	all            []remote.Container
	unknown        []string
	searched       bool // for newer images
	reload, search func()
}

func containerIDs(list []remote.Container, want func(remote.Container) bool) (ids []string) {
	for _, c := range list {
		if want(c) {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

func renewable(c remote.Container) bool { return c.Renewable }

func (a *app) dockerRows(page *qt.QVBoxLayout, l *dockerList) {
	if len(l.all) == 0 {
		newSection(page, "", "").add("dialog-information", i18n.T("There are no containers on this PC."), "")
		return
	}
	running := containerIDs(l.all, remote.Container.Running)
	state := plainLabel()
	state.SetStyleSheet(gray)
	state.SetText(fmt.Sprintf(i18n.T("%d containers running, %d stopped"), len(running), len(l.all)-len(running)))
	top := qt.NewQHBoxLayout2()
	top.SetContentsMargins(0, 0, 0, 14)
	top.AddWidget2(state.QWidget, 1)
	top.AddWidget(mainButton("edit-find", i18n.T("Search for updates"), "", l.search).QWidget)
	page.AddLayout(top.QLayout)
	if l.searched {
		newer := containerIDs(l.all, func(c remote.Container) bool { return c.Newer })
		icon, found, missing := "dialog-ok", i18n.T("All images are up to date"), ""
		if len(newer) > 0 {
			icon, found = "system-software-update", fmt.Sprintf(i18n.T("Newer versions found: %d"), len(newer))
		} else if len(l.unknown) > 0 {
			icon, found = "dialog-information", i18n.T("No newer versions found")
		}
		if len(l.unknown) > 0 {
			missing = i18n.T("Could not be checked: ") + strings.Join(l.unknown, ", ")
		}
		newSection(page, "", "").add(icon, found, missing)
	}
	names, groups := view.Projects(l.all)
	for _, name := range names {
		list, note := groups[name], ""
		caption := name
		if name == "" {
			caption = i18n.T("Started on their own")
			note = i18n.T("Hearthguard cannot update these: only a Compose file says with which settings they have to be made again.")
		}
		head := qt.NewQHBoxLayout2()
		head.SetContentsMargins(14, 0, 4, 0)
		label := plainLabel()
		label.SetText(caption)
		label.SetStyleSheet(gray + captions)
		head.AddWidget2(label.QWidget, 1)
		if ids := containerIDs(list, remote.Container.Running); len(ids) > 0 && name != "" {
			head.AddWidget(linkButton("system-reboot", i18n.T("Restart"), "", func() { a.restartContainers(l, caption, ids) }).QWidget)
		}
		if ids := containerIDs(list, renewable); len(ids) > 0 {
			head.AddWidget(linkButton("system-software-update", i18n.T("Update"), "", func() { a.updateContainers(l, caption, ids, false) }).QWidget)
		}
		page.AddLayout(head.QLayout)
		s := newSection(page, "", note)
		for _, c := range list {
			title, sub, state, bad := view.Container(c, time.Now())
			r := (*row)(nil)
			r = s.more("", title, sub, func() { a.popup(r, func(menu *qt.QMenu) { a.containerMenu(menu, l, c) }) })
			r.text.SetText(r.mark(title))
			if c.Newer {
				r.badge(i18n.T("New version"), look.link)
			}
			r.value.SetText(state)
			if bad {
				r.value.SetStyleSheet("color: " + look.red + ";")
			}
		}
	}
	s := newSection(page, i18n.T("All containers"), i18n.T("Updating fetches the newest image and makes the container again. What it stored in volumes or folders of the PC stays, everything else in it is lost. Some programs convert their data then and cannot go back, so please make a backup first. The old images stay on the PC."))
	if len(running) > 0 {
		s.action("system-reboot", i18n.T("Restart all"), "", func() { a.restartContainers(l, i18n.T("All containers"), running) })
	}
	if ids := containerIDs(l.all, renewable); len(ids) > 0 {
		s.action("system-software-update", i18n.T("Update all"), "", func() { a.updateContainers(l, i18n.T("All containers"), ids, false) })
	}
	s.box.SetVisible(s.count > 0)
}

func (a *app) containerMenu(menu *qt.QMenu, l *dockerList, c remote.Container) {
	ids := []string{c.ID}
	if c.Running() {
		menuItem(menu, "view-refresh", i18n.T("Restart"), func() { a.changeContainers(l, c.Name, remote.ContainerRestart, ids) })
		menuItem(menu, "process-stop", i18n.T("Stop"), func() {
			if a.confirm(fmt.Sprintf(i18n.T("Stop \"%s\"? Whatever needs it no longer works then."), c.Name)) {
				a.changeContainers(l, c.Name, remote.ContainerStop, ids)
			}
		})
	} else if c.State != "paused" {
		menuItem(menu, "media-playback-start", i18n.T("Start"), func() { a.changeContainers(l, c.Name, remote.ContainerStart, ids) })
	}
	if c.Renewable {
		menuItem(menu, "system-software-update", i18n.T("Update"), func() { a.updateContainers(l, c.Name, ids, false) })
	}
	menuItem(menu, "text-x-log", i18n.T("Log"), func() {
		a.showLog(c.Name, func(ctx context.Context) (string, error) { return a.h.ContainerLog(ctx, l.id, c.ID) })
	})
}

// dockerWork runs something with containers that takes a while, one after the other.
func (a *app) dockerWork(l *dockerList, what string, fn func(ctx context.Context) error, done func(err error)) {
	key := jobKey(l.id, dockerJob)
	if j := a.jobs[key]; j != nil {
		a.info(i18n.T("Something is still being done with the containers of this PC. Please wait until that is finished."))
		return
	}
	a.jobs[key] = &job{}
	a.start(what, "", parent.LongAction, fn, func(err error) {
		delete(a.jobs, key)
		done(err)
		l.reload()
	})
}

func (a *app) changeContainers(l *dockerList, name, what string, ids []string) {
	text := map[string]string{remote.ContainerStart: i18n.T("Start"), remote.ContainerStop: i18n.T("Stop"), remote.ContainerRestart: i18n.T("Restart")}[what]
	a.dockerWork(l, name+": "+text, func(ctx context.Context) error { return a.h.ChangeContainers(ctx, l.id, what, ids) }, func(error) {})
}

func (a *app) restartContainers(l *dockerList, name string, ids []string) {
	if a.confirm(fmt.Sprintf(i18n.T("%s: restart %d containers? They cannot be reached for a moment."), name, len(ids))) {
		a.changeContainers(l, name, remote.ContainerRestart, ids)
	}
}

func (a *app) updateContainers(l *dockerList, name string, ids []string, force bool) {
	if !force {
		text := name + ": " + i18n.T("Fetch the newest images and make the containers again? What is stored in volumes or folders of the PC stays, but some programs convert it and cannot go back. Is there a backup?")
		if names := view.NoStorage(l.all, ids); names != "" {
			text += "\n\n" + parent.NoStorage + names
		}
		if !a.confirm(text) {
			return
		}
	}
	var changed []remote.Container
	a.dockerWork(l, name+": "+i18n.T("Update"), func(ctx context.Context) (err error) {
		changed, err = a.h.UpdateContainers(ctx, l.id, ids, force)
		return err
	}, func(error) {
		var names, left []string
		for _, c := range changed {
			names, left = append(names, c.Name), append(left, c.ID)
		}
		slices.Sort(names)
		if len(left) > 0 && a.confirm(fmt.Sprintf(i18n.T("Not updated: %s\n\nTheir Compose file no longer matches what is running: it was changed since, or it uses settings that only apply to a certain account. In the worst case the program starts without its data (which is not deleted).\n\nApply the file as it is now anyway?"), strings.Join(names, ", "))) {
			a.updateContainers(l, name, left, true)
		}
	})
}
