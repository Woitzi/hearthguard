package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
	"github.com/Woitzi/hearthguard/internal/view"
)

// The page of a single PC: a list of its sections, each of them opens on a page of its own.

const (
	secHome = iota
	secCPU
	secMemory
	secGPU
	secStorage
	secNetwork
	secPrograms
	secUpdates
	secSettings
	secInfo
	secAccounts
	secBackup
	secSnapshots
	secServices
	secDocker
	sections
)

type pcPage struct {
	id                    string
	root                  *qt.QWidget
	section               int // the one that is shown
	open                  func(section int)
	usage                 *usage
	alerts                *section // leads to the warnings
	alert                 *row
	name                  *qt.QLabel
	picture, state        *qt.QLabel
	warn, reason, restart *qt.QLabel
	planned               *section
	power                 []*qt.QPushButton // to restart it and to shut it down
	device                *row
	off                   *row
	emergency             *row
	services, docker      *row
	mon                   *monitor
	programDone           func(key string) // a program was installed or removed, or it failed
	updatesDone           func(j *job)
	updateLine            func(j *job, line string, show bool) // news from a running update
	release               func()                               // drops the program catalog: the bindings never free the slots that use it
	closed                bool                                 // the page was left; late answers are ignored
	problem               string                               // why the PC does not answer
}

// fail shows why the values stay away (nil = they arrive again).
func (p *pcPage) fail(err error) {
	text := ""
	if err != nil {
		text = err.Error()
	}
	if text == p.problem {
		return
	}
	p.problem = text
	p.reason.SetText(text)
	p.reason.SetVisible(text != "")
	p.mon.waiting.SetVisible(text != "" || p.mon.info.OS == "")
	if p.mon.waiting.SetText(text); text == "" {
		p.mon.waiting.SetText(i18n.T("Loading …"))
		p.mon.asked = time.Time{} // right away
	}
	for _, l := range p.mon.side {
		if text != "" {
			l.SetText(lines(text))
		}
	}
}

// find: a PC as last displayed, with the group it belongs to.
func (a *app) find(id string) (parent.DeviceView, parent.ChildView, bool) {
	for _, c := range a.prev {
		for _, d := range c.Devices {
			if d.ID == id {
				return d, c, true
			}
		}
	}
	return parent.DeviceView{}, parent.ChildView{}, false
}

func (a *app) closePC() {
	p := a.page
	if p == nil {
		return
	}
	p.closed, turned = true, time.Now()
	p.release()
	for _, c := range p.mon.charts() {
		c.lines = [2][]point{}
	}
	for _, s := range p.usage.all() {
		s.points = nil
	}
	a.pages.SetCurrentIndex(0)
	a.pages.RemoveWidget(p.root)
	p.root.DeleteLater()
	a.page = nil
}

func (a *app) openPC(id string, section int) {
	d, c, ok := a.find(id)
	if !ok {
		return
	}
	a.closePC()
	p := &pcPage{id: id, root: qt.NewQWidget2(), mon: newMonitor()}
	content := qt.NewQStackedWidget2()
	home := a.pcHome(p, d)
	programs, loadPrograms := a.storeTab(p, d.Name)
	updates, checkUpdates := a.updatesTab(p, d.Name)
	accounts, loadAccounts := a.accountsTab(p)
	backups, loadBackups := a.backupTab(p)
	snapshots, loadSnapshots := a.snapshotTab(p)
	services, loadServices := a.servicesTab(p)
	docker, loadDocker := a.dockerTab(p)
	for _, w := range [sections]*qt.QWidget{
		secHome:      home,
		secCPU:       p.mon.resource(secCPU, i18n.T("CPU"), nil, p.mon.cpu),
		secMemory:    p.mon.memoryPage(),
		secGPU:       p.mon.resource(secGPU, i18n.T("Graphics card"), nil, p.mon.gpu, p.mon.vram),
		secStorage:   p.mon.storagePage(),
		secNetwork:   p.mon.resource(secNetwork, i18n.T("Network"), nil, p.mon.net),
		secPrograms:  titled(i18n.T("Programs"), column(programs, 12, 14)),
		secUpdates:   titled(i18n.T("Updates"), column(updates, 12, 14)),
		secAccounts:  titled(i18n.T("User accounts"), accounts),
		secBackup:    titled(i18n.T("Backup"), backups),
		secSnapshots: titled(i18n.T("System snapshots"), snapshots),
		secServices:  titled(i18n.T("Services"), services),
		secDocker:    titled("Docker", docker),
		secSettings:  titled(i18n.T("Settings"), scrolled(column(a.settingsTab(d, c), 12, 14))),
		secInfo: p.mon.overviewPage(func(section int) {
			if section != secGPU || !p.usage.gpu.frame.IsHidden() { // graphics card without values
				p.open(section)
			}
		}),
	} {
		content.AddWidget(w)
	}
	lay := qt.NewQVBoxLayout(p.root)
	lay.SetContentsMargins(0, 0, 0, 0)
	lay.SetSpacing(0)
	top := qt.NewQWidget2()
	bar := qt.NewQVBoxLayout(top)
	bar.SetContentsMargins(0, 0, 0, 0)
	up := i18n.T("All PCs")
	if g, ok := a.child(a.place.id); ok && a.place.area == atGroup {
		up = g.Name
	}
	back := topBar(bar, "", func() {
		if p.section == secHome {
			a.closePC()
		} else {
			p.open(secHome)
		}
	})
	lay.AddWidget(column(top, 12, 0))
	lay.AddWidget2(content.QWidget, 1)

	checkUpdates = sync.OnceFunc(checkUpdates)
	p.open = func(section int) { // some load their data only when they are opened
		p.section, turned = section, time.Now()
		text := d.Name
		if section == secHome {
			text = up
		}
		back.SetText(strings.ReplaceAll(text, "&", "&&"))
		content.SetCurrentIndex(section)
		switch section {
		case secHome:
			p.usage.refresh()
		case secPrograms:
			loadPrograms()
		case secUpdates:
			checkUpdates()
		case secAccounts:
			loadAccounts()
		case secBackup:
			loadBackups()
		case secSnapshots:
			loadSnapshots()
		case secServices:
			loadServices()
		case secDocker:
			loadDocker()
		}
	}
	a.page = p
	a.updatePage(p, d)
	a.pages.AddWidget(p.root)
	a.pages.SetCurrentWidget(p.root)
	p.open(section)
	tick := qt.NewQTimer2(p.root.QObject)
	tick.OnTimeout(func() { a.poll(p) })
	tick.Start(int(samplePoll / time.Millisecond))
	a.poll(p)
}

// pcHome: the first page of a PC.
func (a *app) pcHome(p *pcPage, d parent.DeviceView) *qt.QWidget {
	id, name := d.ID, d.Name
	w, page := newPage(4)
	icon, color := machineIcon(d)
	p.picture = tileLabel(icon, color, 60)
	p.name = pageTitle(name)
	p.name.SetTextFormat(qt.RichText)
	texts := qt.NewQVBoxLayout2()
	texts.SetSpacing(2)
	texts.AddStretch()
	texts.AddWidget(p.name.QWidget)
	for _, l := range []**qt.QLabel{&p.state, &p.warn, &p.reason} {
		*l = plainLabel()
		(*l).SetStyleSheet(gray)
		texts.AddWidget((*l).QWidget)
	}
	p.restart = badge(i18n.T("Restart needed"), look.orange)
	texts.AddSpacing(4)
	texts.AddWidget3(p.restart.QWidget, 0, qt.AlignLeft)
	texts.AddStretch()
	p.reason.Hide()
	p.warn.SetStyleSheet("color: " + look.red + ";")
	head := qt.NewQHBoxLayout2()
	head.SetContentsMargins(0, 0, 0, 18)
	head.SetSpacing(16)
	head.AddWidget3(p.picture.QWidget, 0, qt.AlignTop)
	head.AddLayout2(texts.QLayout, 1)
	act := func(icon, text, tip string, fn func(b *qt.QPushButton)) *qt.QPushButton {
		var b *qt.QPushButton
		box, b := roundButton(icon, text, tip, func() { fn(b) })
		box.SetMinimumWidth(66)
		head.AddWidget3(box, 0, qt.AlignTop)
		return b
	}
	if d.SSH && !d.Local {
		act("video-display", i18n.T("Screen"), i18n.T("See and control the screen. The person there is asked first."), func(*qt.QPushButton) { a.openScreen(id, name) })
	}
	tip := i18n.T("Terminal with SSH to the admin account")
	if d.Local {
		tip = i18n.T("Terminal on this PC")
	}
	act("utilities-terminal", i18n.T("Console"), tip, func(*qt.QPushButton) { a.openConsole(id, name) })
	for _, x := range []struct {
		icon, text string
		restart    bool
	}{{"system-reboot", i18n.T("Restart"), true}, {"system-shutdown", i18n.T("Shut down"), false}} {
		p.power = append(p.power, act(x.icon, x.text, i18n.T("now or later"), func(b *qt.QPushButton) {
			a.popupBelow(b.QWidget, 0, func(menu *qt.QMenu) { a.powerMenu(menu, id, name, x.restart) })
		}))
	}
	page.AddLayout(head.QLayout)

	p.usage = a.usageTiles(page, id, func(section int) { p.open(section) })
	p.alerts = newSection(page, "", "")
	p.alert = p.alerts.open("dialog-warning", i18n.T("Warnings"), "", func() { a.goTo(place{area: atWarnings}) })
	p.planned = newSection(page, "", "")
	p.off = p.planned.add("system-shutdown", "", "")
	p.planned.action("dialog-cancel", i18n.T("Cancel"), "", func() { a.cancelShutdown(id) })

	open := func(s *section, section int, icon, text string) *row {
		return s.open(icon, text, "", func() { p.open(section) })
	}
	s := newSection(page, i18n.T("Programs and services"), "")
	open(s, secPrograms, "system-software-install", i18n.T("Programs"))
	open(s, secUpdates, "system-software-update", i18n.T("Updates"))
	p.docker = open(s, secDocker, "application-x-container", "Docker")
	p.services = open(s, secServices, "preferences-system-services", i18n.T("Services"))
	s = newSection(page, i18n.T("Data and accounts"), "")
	open(s, secBackup, "folder-sync", i18n.T("Backup"))
	open(s, secSnapshots, "camera-photo", i18n.T("System snapshots"))
	open(s, secAccounts, "system-users", i18n.T("User accounts"))
	s = newSection(page, i18n.T("This PC"), "")
	p.device = open(s, secInfo, "documentinfo", i18n.T("Device information"))
	open(s, secSettings, "configure", i18n.T("Settings"))
	if !d.SSH { // these belong to the service
		s = newSection(page, i18n.T("Hearthguard service"), "")
		p.emergency = s.danger("process-stop", i18n.T("Emergency off"), "", func() {
			d, _, _ := a.find(id)
			a.emergencyOff(id, name, d.Status == nil || !d.Status.EmergencyOff)
		})
		s.danger("edit-delete", i18n.T("Uninstall"), "", func() { a.uninstallDevice(id, name) })
	}
	page.AddStretch()
	return scrolled(w)
}

// updatePage refreshes what comes with every sync.
func (a *app) updatePage(p *pcPage, d parent.DeviceView) {
	ds := view.Device(d, a.h.Loc)
	p.name.SetText(nameText(d.Name, ds.Online, "12pt"))
	icon, color := machineIcon(d)
	p.picture.SetPixmap(tilePicture(icon, color, 60))
	text, restart := ds.Line, false
	if d.Status != nil && d.Status.Info != nil && ds.Online {
		i := d.Status.Info
		restart = i.RebootNeeded
		for _, t := range []string{i.OS, view.Uptime(i)} {
			if t != "" {
				text += " · " + t
			}
		}
	}
	p.state.SetText(text)
	p.restart.SetVisible(restart)
	p.state.SetToolTip(plain(d.Host + "\n" + ds.Error))
	p.device.setSub(ds.Specs)
	p.warn.SetText(ds.Warning)
	p.warn.SetVisible(ds.Warning != "")
	if d.Status != nil && ds.Online {
		for _, b := range view.Storage(d.Status.Info) {
			p.usage.disk.setNow(percent(float64(b.Percent)), fmt.Sprintf(i18n.T("%d GB free"), d.Status.Info.DiskFree/1e9))
		}
	}
	if d.Status != nil { // Docker only where it is installed
		p.services.show(d.Status.Services > 0, true)
		p.services.value.SetText(fmt.Sprintf(i18n.T("%d running"), d.Status.Services))
		p.docker.show(d.Status.Docker, true)
		p.docker.value.SetText(fmt.Sprintf(i18n.T("%d running"), d.Status.Containers))
	} else {
		p.services.show(false, false)
		p.docker.show(false, false)
	}
	texts := view.Warnings(d, a.h.Loc, time.Now())
	p.alert.setSub(strings.Join(texts, "\n"))
	p.alerts.box.SetVisible(len(texts) > 0)
	planned := ds.Shutdown != ""
	p.off.text.SetText(ds.Shutdown)
	p.planned.box.SetVisible(planned)
	for _, b := range p.power {
		b.SetEnabled(!planned && ds.Online)
	}
	if p.emergency != nil {
		off := d.Status != nil && d.Status.EmergencyOff
		p.emergency.text.SetText(map[bool]string{true: i18n.T("Switch on again"), false: i18n.T("Emergency off")}[off])
	}
}

// titled puts a title above a section.
func titled(title string, content *qt.QWidget) *qt.QWidget {
	w := qt.NewQWidget2()
	lay := qt.NewQVBoxLayout(w)
	lay.SetContentsMargins(0, 0, 0, 0)
	lay.SetSpacing(0)
	lay.AddWidget(column(pageTitle(title).QWidget, 0, 0))
	lay.AddWidget2(content, 1)
	return w
}

// scrolled puts content into a scroll area without a frame.
func scrolled(content *qt.QWidget) *qt.QWidget {
	s := newScroll()
	s.SetWidget(content)
	return s.QWidget
}

func newScroll() *qt.QScrollArea {
	s := qt.NewQScrollArea2()
	s.SetWidgetResizable(true)
	s.SetFrameShape(qt.QFrame__NoFrame)
	return s
}

// loadedTab is a section whose rows are read from the PC every time it opens (or by reload).
func (a *app) loadedTab(p *pcPage, what string, load func(ctx context.Context) (fill func(page *qt.QVBoxLayout, reload func()), err error)) (*qt.QWidget, func()) {
	area := newScroll()
	show := func(fill func(page *qt.QVBoxLayout)) {
		content, page := newPage(12)
		fill(page)
		page.AddStretch()
		area.SetWidget(content) // deletes the old one
	}
	idle := whenIdle(area.QObject, func() bool { return !p.closed })
	var reload func()
	read := func() {
		show(func(page *qt.QVBoxLayout) { newSection(page, "", "").add("", i18n.T("Loading …"), "") })
		var fill func(*qt.QVBoxLayout, func())
		a.run(what, actionTime, func(ctx context.Context) (err error) {
			fill, err = load(ctx)
			return err
		}, func(err error) {
			a.status("", 0)
			idle(func() {
				show(func(page *qt.QVBoxLayout) {
					if err != nil {
						newSection(page, "", "").add("dialog-error", err.Error(), "")
						return
					}
					fill(page, reload)
				})
			})
		})
	}
	reload = func() { idle(read) }
	return area.QWidget, reload
}

// ── Updates ──

func (a *app) updatesTab(p *pcPage, pcName string) (*qt.QWidget, func()) {
	w := qt.NewQWidget2()
	lay := qt.NewQVBoxLayout(w)
	lay.SetContentsMargins(0, 0, 0, 0)
	state, step, planned, logTitle := plainLabel(), plainLabel(), plainLabel(), plainLabel()
	step.SetStyleSheet(gray)
	planned.SetText(i18n.T("What is being updated:"))
	logTitle.SetText(i18n.T("Log:"))
	bar := qt.NewQProgressBar2()
	text := func() *qt.QPlainTextEdit {
		t := qt.NewQPlainTextEdit2()
		t.SetReadOnly(true)
		t.SetMaximumBlockCount(5000)
		return t
	}
	list, log := text(), text()
	var check, install *qt.QPushButton
	key := jobKey(p.id, updatesJob)
	var found remote.Updates
	plan := ""
	// what is visible: the list alone, or an update with its log
	layout := func(j *job) {
		running := j != nil && !j.done
		list.SetVisible(plan != "")
		planned.SetVisible(j != nil && plan != "")
		log.SetVisible(j != nil)
		logTitle.SetVisible(j != nil)
		bar.SetVisible(running)
		step.SetVisible(running)
		check.SetEnabled(!running)
		install.SetEnabled(!running)
	}
	progress := func(j *job) {
		if v := j.progress.Percent; v < 0 {
			bar.SetRange(0, 0) // moves without a number
		} else {
			bar.SetRange(0, 100)
			bar.SetValue(v)
		}
		if n, of := j.progress.Step(); of > 0 {
			step.SetText(strings.TrimSuffix(fmt.Sprintf(i18n.T("Step %d of %d"), n, of)+" · "+j.progress.Item, " · "))
		}
	}
	p.updateLine = func(j *job, line string, show bool) {
		if show {
			log.AppendPlainText(line)
		}
		progress(j)
	}
	p.updatesDone = func(j *job) {
		layout(j)
		install.SetEnabled(j.err != nil) // done: first look what is new
		if j.err != nil {
			state.SetText(j.err.Error())
		} else {
			state.SetText(i18n.T("The updates are installed."))
		}
	}
	look := func() {
		if j := a.jobs[key]; j != nil && !j.done {
			return
		}
		delete(a.jobs, key)
		plan = ""
		layout(nil)
		state.SetText(i18n.T("Checking for updates …"))
		check.SetEnabled(false)
		install.SetEnabled(false)
		var u remote.Updates
		a.start(i18n.T("Check for updates"), "", 5*time.Minute, func(ctx context.Context) (err error) {
			u, err = a.h.Updates(ctx, p.id)
			return err
		}, func(err error) {
			if p.closed {
				return
			}
			found = u
			none := u.System == "" && len(u.Apps) == 0
			switch {
			case err != nil:
				state.SetText(err.Error())
			case none && u.Note() != "":
				state.SetText(u.Note())
			case none:
				state.SetText(i18n.T("Everything is up to date."))
			default:
				state.SetText(i18n.T("Updates are available. The PC is not restarted; if that is needed, it says so on the page of the PC."))
				var parts []string
				if u.Note() != "" {
					parts = append(parts, u.Note())
				}
				if u.System != "" {
					parts = append(parts, i18n.T("System:")+"\n"+u.System)
				}
				if len(u.Apps) > 0 {
					parts = append(parts, i18n.T("Programs:")+"\n"+strings.Join(u.Apps, "\n"))
				}
				plan = strings.Join(parts, "\n\n")
				list.SetPlainText(plan)
			}
			layout(nil)
			install.SetEnabled(err == nil) // always: it looks again, with fresh lists
		})
	}
	show := func(j *job) {
		plan, found = j.planned, j.found
		list.SetPlainText(plan)
		log.SetPlainText(strings.Join(j.log, "\n"))
		if j.done {
			p.updatesDone(j)
			return
		}
		state.SetText(i18n.T("Installing updates … This can take a while."))
		layout(j)
		progress(j)
	}
	check = button("view-refresh", i18n.T("Check again"), "", look)
	install = mainButton("system-software-update", i18n.T("Install updates"), "", func() {
		q := fmt.Sprintf(i18n.T("Are you sure you want to install the updates on %s now?"), pcName)
		if !a.confirm(q) {
			return
		}
		j := &job{planned: plan, found: found, progress: remote.NewProgress(found.Flatpaks())}
		a.startJob(p.id, updatesJob, i18n.T("Install updates"), j, func(ctx context.Context, live func(string)) error { return a.h.Update(ctx, p.id, live) })
		show(j)
	})
	install.SetEnabled(false)
	row := qt.NewQHBoxLayout2()
	row.AddWidget(install.QWidget)
	row.AddWidget(check.QWidget)
	row.AddStretch()
	for _, x := range []*qt.QWidget{state.QWidget, bar.QWidget, step.QWidget, planned.QWidget} {
		lay.AddWidget(x)
	}
	lay.AddWidget2(list.QWidget, 1)
	lay.AddWidget(logTitle.QWidget)
	lay.AddWidget2(log.QWidget, 1)
	lay.AddLayout(row.QLayout)
	lay.AddStretch()
	layout(nil)
	install.SetEnabled(false)
	return w, func() {
		if j := a.jobs[key]; j != nil {
			show(j)
			return
		}
		look()
	}
}

// ── Settings ──

func (a *app) settingsTab(d parent.DeviceView, c parent.ChildView) *qt.QWidget {
	w := qt.NewQWidget2()
	lay := qt.NewQVBoxLayout(w)
	lay.SetContentsMargins(0, 0, 0, 0)
	lay.SetSpacing(10)
	name, host, admin, group := qt.NewQLineEdit2(), qt.NewQLineEdit2(), qt.NewQLineEdit2(), qt.NewQComboBox2()
	name.SetText(d.Name)
	host.SetText(d.Host)
	admin.SetText(d.Admin)
	groups := a.prev
	for i, g := range groups {
		group.AddItem(g.Name)
		if g.ID == c.ID {
			group.SetCurrentIndex(i)
		}
	}
	host.SetEnabled(d.SSH && !d.Local) // the service has to learn these, too
	group.SetEnabled(d.SSH)
	admin.SetEnabled(!d.Local)
	f := qt.NewQFormLayout2()
	f.AddRow3(i18n.T("Name:"), name.QWidget)
	f.AddRow3(i18n.T("Address:"), host.QWidget)
	f.AddRow3(i18n.T("Admin account:"), admin.QWidget)
	f.AddRow3(i18n.T("Group:"), group.QWidget)
	lay.AddLayout(f.QLayout)
	save := mainButton("document-save", i18n.T("Save"), "", func() {
		n, h, ad, g := name.Text(), host.Text(), admin.Text(), groups[max(group.CurrentIndex(), 0)].ID
		a.start(i18n.T("Save settings"), "", actionTime, func(ctx context.Context) error {
			if err := a.h.EditDevice(d.ID, n, h, ad, g); err != nil {
				return err
			}
			a.h.SyncChild(ctx, g) // an error is shown on the card
			return nil
		}, func(err error) {
			if err == nil && a.page != nil && a.page.id == d.ID && a.page.section == secSettings {
				a.openPC(d.ID, secSettings) // with the new name everywhere
			}
		})
	})
	row := qt.NewQHBoxLayout2()
	row.AddWidget(save.QWidget)
	row.AddStretch()
	lay.AddLayout(row.QLayout)

	lay.AddSpacing(14)
	if d.SSH && !d.Local {
		s := newSection(lay, "", i18n.T("The person at the PC has to agree every time before you see the screen. If nobody is logged in, nobody can agree; with this exception you still get in then, for example to log in. If you log in there yourself this way, nobody is asked. If somebody else logs in, they are."))
		s.toggle("video-display", i18n.T("Open the screen without asking while nobody is logged in"), "", d.ScreenUnattended, func(on bool) bool {
			if err := a.h.SetScreenUnattended(d.ID, on); err != nil {
				qt.QMessageBox_Warning(a.win.QWidget, title, plain(err.Error()))
				return false
			}
			return true
		})
	}
	if v := a.h.VPN(); d.SSH && !d.Local && v.Server != d.ID {
		s := newSection(lay, "", i18n.T("With this, Hearthguard also reaches the PC when it is not in your network."))
		again := func() {
			if a.page != nil && a.page.id == d.ID && a.page.section == secSettings {
				a.openPC(d.ID, secSettings)
			}
		}
		if _, byRouter := a.h.VPNRouter(); v.On() || byRouter {
			a.vpnToggle(s, d, i18n.T("Home office"), again)
		} else {
			s.open("network-vpn", i18n.T("Home office"), i18n.T("First set up the VPN in the settings"), func() { a.goTo(place{atSettings, setVPN}) })
		}
	}
	newSection(lay, "", "").danger("list-remove", i18n.T("Remove from the list"), i18n.T("Nothing is uninstalled there"), func() { a.removeDevice(d.ID, d.Name) })
	lay.AddStretch()
	return w
}

// testPage opens a page for a test picture (HEARTHGUARD_SCREENSHOT_TAB = number of the
// section, optionally HEARTHGUARD_SCREENSHOT_PC = name); true = give it time to load.
func (a *app) testPage() bool {
	section, name := os.Getenv("HEARTHGUARD_SCREENSHOT_TAB"), os.Getenv("HEARTHGUARD_SCREENSHOT_PC")
	n, err := strconv.Atoi(section)
	if err != nil || n < 0 || n >= sections {
		return false
	}
	for _, c := range a.prev {
		for _, d := range c.Devices {
			if name == "" || d.Name == name {
				a.openPC(d.ID, n)
				return true
			}
		}
	}
	return false
}
