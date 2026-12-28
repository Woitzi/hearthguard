package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
	"github.com/Woitzi/hearthguard/internal/view"
)

// The page of a single PC. It takes the whole window: the sections on the left, their
// content on the right.

const (
	secOverview = iota
	secCPU
	secMemory
	secGPU
	secStorage
	secNetwork
	secPrograms
	secUpdates
	secSettings
)

type pcPage struct {
	id               string
	root             *qt.QWidget
	nav              *qt.QListWidget
	names            []string // of the sections
	name, state, off *qt.QLabel
	power, cancel    *qt.QPushButton
	mon              *monitor
	programDone      func(key string) // a program was installed or removed, or it failed
	updatesDone      func(j *job)
	updateLine       func(j *job, line string, show bool) // news from a running update
	release          func()                               // drops the program catalog: the bindings never free the slots that use it
	closed           bool                                 // the page was left; late answers are ignored
	problem          string                               // why the PC does not answer
}

// value shows a value below the name of a section.
func (p *pcPage) value(section int, v string) {
	p.nav.Item(section).SetText(p.names[section] + "\n" + v)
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
	p.closed = true
	p.release()
	for _, c := range p.mon.charts() {
		c.lines = [2][]point{}
	}
	a.pages.SetCurrentIndex(0)
	a.pages.RemoveWidget(p.root)
	p.root.DeleteLater()
	a.page = nil
	a.toolbar.SetVisible(true)
}

func (a *app) openPC(id string, section int) {
	d, c, ok := a.find(id)
	if !ok {
		return
	}
	a.closePC()
	p := &pcPage{id: id, root: qt.NewQWidget2(), nav: qt.NewQListWidget2(), name: plainLabel(), state: plainLabel(), off: plainLabel(), mon: newMonitor()}
	p.name.SetStyleSheet("font-size: 13pt; font-weight: 600;")
	p.state.SetStyleSheet("color: gray;")

	back := button("go-previous", i18n.T("All PCs"), "", a.closePC)
	back.SetFlat(true)
	var menu *qt.QMenu
	p.power, menu = menuButton("system-shutdown", i18n.T("Power"), i18n.T("Shut down or restart, now or later"))
	a.powerMenu(menu, id, d.Name, false)
	a.powerMenu(menu, id, d.Name, true)
	p.cancel = button("", i18n.T("Cancel"), "", func() { a.cancelShutdown(id) })

	p.nav.SetFrameShape(qt.QFrame__NoFrame)
	p.nav.SetIconSize(qt.NewQSize2(24, 24))
	p.nav.SetStyleSheet("QListWidget { background: transparent; } QListWidget::item { padding: 6px; border-radius: 6px; } " +
		"QListWidget::item:selected { background: palette(highlight); color: palette(highlighted-text); }")
	p.nav.SetHorizontalScrollBarPolicy(qt.ScrollBarAlwaysOff)
	content := qt.NewQStackedWidget2()
	programs, loadPrograms := a.storeTab(p, d.Name)
	updates, checkUpdates := a.updatesTab(p, d.Name)
	for _, s := range []struct { // in the order of the constants
		name, icon string
		page       *qt.QWidget
	}{
		{i18n.T("Overview"), "computer", p.mon.overviewPage(func(section int) {
			if !p.nav.Item(section).IsHidden() { // graphics card without values
				p.nav.SetCurrentRow(section)
			}
		})},
		{i18n.T("CPU"), "cpu", p.mon.resource(secCPU, i18n.T("CPU"), nil, p.mon.cpu)},
		{i18n.T("Memory"), "memory", p.mon.memoryPage()},
		{i18n.T("Graphics card"), "video-display", p.mon.resource(secGPU, i18n.T("Graphics card"), nil, p.mon.gpu, p.mon.vram)},
		{i18n.T("Storage"), "drive-harddisk", p.mon.storagePage()},
		{i18n.T("Network"), "network-wired", p.mon.resource(secNetwork, i18n.T("Network"), nil, p.mon.net)},
		{i18n.T("Programs"), "system-software-install", titled(i18n.T("Programs"), programs)},
		{i18n.T("Updates"), "system-software-update", titled(i18n.T("Updates"), updates)},
		{i18n.T("Settings"), "configure", titled(i18n.T("Settings"), a.settingsTab(d, c))},
	} {
		p.names = append(p.names, s.name)
		p.nav.AddItemWithItem(qt.NewQListWidgetItem3(qt.QIcon_FromTheme(s.icon), s.name))
		content.AddWidget(s.page)
	}
	p.nav.Item(secGPU).SetHidden(true) // until the PC reports one

	side := qt.NewQWidget2()
	side.SetFixedWidth(230)
	bar := qt.NewQVBoxLayout(side)
	bar.SetContentsMargins(10, 10, 6, 10)
	bar.SetSpacing(6)
	top := qt.NewQHBoxLayout2()
	top.AddWidget(back.QWidget)
	top.AddStretch()
	bar.AddLayout(top.QLayout)
	for _, w := range []*qt.QWidget{p.name.QWidget, p.state.QWidget} {
		bar.AddWidget(w)
	}
	bar.AddWidget2(p.nav.QWidget, 1)
	for _, w := range []*qt.QWidget{p.off.QWidget, p.cancel.QWidget, p.power.QWidget} {
		bar.AddWidget(w)
	}
	lay := qt.NewQHBoxLayout(p.root)
	lay.SetContentsMargins(0, 0, 0, 0)
	lay.SetSpacing(0)
	lay.AddWidget(side)
	line := qt.NewQFrame2()
	line.SetFrameShape(qt.QFrame__VLine)
	line.SetFrameShadow(qt.QFrame__Sunken)
	lay.AddWidget(line.QWidget)
	lay.AddWidget2(content.QWidget, 1)

	a.page = p
	a.updatePage(p, d)
	a.toolbar.SetVisible(false)
	a.pages.AddWidget(p.root)
	a.pages.SetCurrentWidget(p.root)
	checkUpdates = sync.OnceFunc(checkUpdates)
	enter := func(i int) { // these load their data only when they are opened
		content.SetCurrentIndex(i)
		switch i {
		case secPrograms:
			loadPrograms()
		case secUpdates:
			checkUpdates()
		}
	}
	p.nav.SetCurrentRow(section)
	p.nav.OnCurrentRowChanged(enter)
	enter(section)
	tick := qt.NewQTimer2(p.root.QObject)
	tick.OnTimeout(func() { a.poll(p) })
	tick.Start(int(samplePoll / time.Millisecond))
	a.poll(p)
}

// updatePage refreshes what comes with every sync.
func (a *app) updatePage(p *pcPage, d parent.DeviceView) {
	ds := view.Device(d, a.h.Loc)
	p.name.SetText(d.Name)
	text := ds.Line
	if ds.Info != "" && ds.Online {
		text += "\n" + ds.Info
	}
	if ds.Warning != "" {
		text += "\n⚠ " + ds.Warning
	}
	p.state.SetText(text)
	p.state.SetToolTip(plain(d.Host + "\n" + ds.Error))
	planned := ds.Shutdown != ""
	p.off.SetText("⏻ " + ds.Shutdown)
	p.off.SetVisible(planned)
	p.cancel.SetVisible(planned)
	p.power.SetVisible(!planned)
	p.power.SetEnabled(ds.Online)
}

// titled puts a title above a section.
func titled(title string, content *qt.QWidget) *qt.QWidget {
	w := qt.NewQWidget2()
	lay := qt.NewQVBoxLayout(w)
	lay.SetContentsMargins(20, 14, 20, 14)
	lay.SetSpacing(6)
	lay.AddWidget(pageTitle(title).QWidget)
	lay.AddWidget2(content, 1)
	return w
}

// scrolled puts content into a scroll area without a frame.
func scrolled(content *qt.QWidget) *qt.QWidget {
	s := qt.NewQScrollArea2()
	s.SetWidgetResizable(true)
	s.SetFrameShape(qt.QFrame__NoFrame)
	s.SetWidget(content)
	return s.QWidget
}

// ── Updates ──

func (a *app) updatesTab(p *pcPage, pcName string) (*qt.QWidget, func()) {
	w := qt.NewQWidget2()
	lay := qt.NewQVBoxLayout(w)
	lay.SetContentsMargins(0, 10, 0, 0)
	state, step, planned, logTitle := plainLabel(), plainLabel(), plainLabel(), plainLabel()
	step.SetStyleSheet("color: gray;")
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
				state.SetText(i18n.T("Updates are available. The PC is not restarted; if that is needed, it says so on the left."))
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
	install = button("system-software-update", i18n.T("Install updates"), "", func() {
		q := fmt.Sprintf(i18n.T("Are you sure you want to install the updates on %s now?"), pcName)
		if !found.Allowed {
			q += "\n\n" + i18n.T("Only this first time the password of the admin account there may be needed. With it, that PC is told to allow this one action – installing updates – without a password from now on.")
		}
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
	lay.SetContentsMargins(0, 10, 0, 0)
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
	host.SetEnabled(d.SSH) // the service has to learn these, too
	group.SetEnabled(d.SSH)
	f := qt.NewQFormLayout2()
	f.AddRow3(i18n.T("Name:"), name.QWidget)
	f.AddRow3(i18n.T("Address:"), host.QWidget)
	f.AddRow3(i18n.T("Admin account:"), admin.QWidget)
	f.AddRow3(i18n.T("Group:"), group.QWidget)
	lay.AddLayout(f.QLayout)
	save := button("document-save", i18n.T("Save"), "", func() {
		n, h, ad, g := name.Text(), host.Text(), admin.Text(), groups[max(group.CurrentIndex(), 0)].ID
		a.start(i18n.T("Save settings"), "", actionTime, func(ctx context.Context) error {
			if err := a.h.EditDevice(d.ID, n, h, ad, g); err != nil {
				return err
			}
			a.h.SyncChild(ctx, g) // an error is shown on the card
			return nil
		}, func(err error) {
			if err == nil && a.page != nil && a.page.id == d.ID && a.page.nav.CurrentRow() == secSettings {
				a.openPC(d.ID, secSettings) // with the new name everywhere
			}
		})
	})
	row := qt.NewQHBoxLayout2()
	row.AddWidget(save.QWidget)
	row.AddStretch()
	lay.AddLayout(row.QLayout)

	heading := qt.NewQLabel3(i18n.T("Actions"))
	heading.SetStyleSheet("font-size: 11pt; font-weight: 600; margin-top: 14px;")
	lay.AddWidget(heading.QWidget)
	acts := qt.NewQHBoxLayout2()
	acts.AddWidget(button("utilities-terminal", i18n.T("Open console"), i18n.T("Terminal with SSH to the admin account"), func() { a.openConsole(d.ID, d.Name) }).QWidget)
	acts.AddWidget(button("list-remove", i18n.T("Remove from the list"), "", func() { a.removeDevice(d.ID, d.Name) }).QWidget)
	acts.AddStretch()
	lay.AddLayout(acts.QLayout)
	lay.AddStretch()
	return scrolled(w)
}

// testPage opens a page for a test picture (HEARTHGUARD_SCREENSHOT_TAB = number of the
// section, optionally HEARTHGUARD_SCREENSHOT_PC = name); true = give it time to load.
func (a *app) testPage() bool {
	section, name := os.Getenv("HEARTHGUARD_SCREENSHOT_TAB"), os.Getenv("HEARTHGUARD_SCREENSHOT_PC")
	if len(section) != 1 {
		return false
	}
	for _, c := range a.prev {
		for _, d := range c.Devices {
			if name == "" || d.Name == name {
				a.openPC(d.ID, int(section[0]-'0'))
				return true
			}
		}
	}
	return false
}
