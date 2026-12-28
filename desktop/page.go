package main

import (
	"context"
	"fmt"
	"html"
	"os"
	"strings"
	"sync"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// The page of a single PC: the same card as in the overview, below it the tabs.

const (
	tabDetails = iota
	tabPrograms
	tabUpdates
	tabSettings
)

// detailsPoll: the exact values change more slowly than the load.
const detailsPoll = 15 * time.Second

type pcPage struct {
	id      string
	root    *qt.QWidget
	row     *deviceRow
	tabs    *qt.QTabWidget
	details *qt.QLabel
	asked   time.Time // when the exact values were queried last
	release func()    // drops the program catalog: the bindings never free the slots that use it
	asking  bool      // exact values are being queried
	closed  bool      // the page was left; late answers are ignored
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
	if a.page == nil {
		return
	}
	a.page.closed = true
	a.page.release()
	a.pages.SetCurrentIndex(0)
	a.pages.RemoveWidget(a.page.root)
	a.page.root.DeleteLater()
	a.page = nil
}

func (a *app) openPC(id string, tab int) {
	d, c, ok := a.find(id)
	if !ok {
		return
	}
	a.closePC()
	p := &pcPage{id: id, root: qt.NewQWidget2(), tabs: qt.NewQTabWidget2()}
	lay := qt.NewQVBoxLayout(p.root)
	lay.SetContentsMargins(24, 16, 24, 16)
	lay.SetSpacing(10)
	back := button("go-previous", i18n.T("All PCs"), "", a.closePC)
	back.SetFlat(true)
	top := qt.NewQHBoxLayout2()
	top.AddWidget(back.QWidget)
	top.AddStretch()
	lay.AddLayout(top.QLayout)
	var frame *qt.QFrame
	p.row, frame = a.deviceCard(d, true)
	lay.AddWidget(frame.QWidget)

	p.tabs.SetDocumentMode(true)
	p.tabs.AddTab(a.detailsTab(p), i18n.T("Overview"))
	programs, loadPrograms := a.storeTab(p, d.Name)
	p.tabs.AddTab(programs, i18n.T("Programs"))
	updates, checkUpdates := a.updatesTab(p)
	p.tabs.AddTab(updates, i18n.T("Updates"))
	p.tabs.AddTab(a.settingsTab(d, c), i18n.T("Settings"))
	lay.AddWidget2(p.tabs.QWidget, 1)

	a.page = p
	a.pages.AddWidget(p.root)
	a.pages.SetCurrentWidget(p.root)
	a.updateDevice(p.row, d)
	p.tabs.SetCurrentIndex(tab)
	loadPrograms, checkUpdates = sync.OnceFunc(loadPrograms), sync.OnceFunc(checkUpdates)
	enter := func(i int) { // each tab loads its data only when it is opened
		switch i {
		case tabDetails:
			a.loadDetails(true)
		case tabPrograms:
			loadPrograms()
		case tabUpdates:
			checkUpdates()
		}
	}
	p.tabs.OnCurrentChanged(enter)
	enter(tab)
}

// scrolled puts content into a scroll area without a frame.
func scrolled(content *qt.QWidget) *qt.QWidget {
	s := qt.NewQScrollArea2()
	s.SetWidgetResizable(true)
	s.SetFrameShape(qt.QFrame__NoFrame)
	s.SetWidget(content)
	return s.QWidget
}

// ── Overview ──

func (a *app) detailsTab(p *pcPage) *qt.QWidget {
	w := qt.NewQWidget2()
	lay := qt.NewQVBoxLayout(w)
	lay.SetContentsMargins(6, 14, 6, 6)
	p.details = qt.NewQLabel3(i18n.T("Loading …"))
	p.details.SetTextFormat(qt.RichText)
	p.details.SetWordWrap(true)
	p.details.SetTextInteractionFlags(qt.TextSelectableByMouse)
	lay.AddWidget(p.details.QWidget)
	lay.AddStretch()
	return scrolled(w)
}

// loadDetails refreshes the exact values if their tab is visible; now = without waiting for
// the next turn.
func (a *app) loadDetails(now bool) {
	p := a.page
	if p == nil || p.asking || p.tabs.CurrentIndex() != tabDetails || !a.win.IsVisible() {
		return
	}
	d, _, ok := a.find(p.id)
	if !ok || !now && (d.Err != "" || time.Since(p.asked) < detailsPoll) {
		return
	}
	if d.Admin == "" {
		p.details.SetText(html.EscapeString(parent.ErrNoAdmin.Error()))
		return
	}
	p.asking, p.asked = true, time.Now()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		v, err := a.h.Details(ctx, p.id)
		cancel()
		mainthread.Start(func() {
			if p.closed {
				return
			}
			p.asking = false
			if err != nil {
				p.details.SetText(html.EscapeString(err.Error()))
			} else {
				p.details.SetText(detailsHTML(v))
			}
		})
	}()
}

func detailsHTML(d remote.Details) string {
	var b strings.Builder
	section := func(title string, rows [][2]string) {
		fmt.Fprintf(&b, `<p style="font-size:11pt; font-weight:600; margin-top:10px; margin-bottom:4px">%s</p><table cellpadding="3">`, html.EscapeString(title))
		for _, r := range rows {
			if r[1] != "" {
				fmt.Fprintf(&b, `<tr><td width="170" style="color:gray">%s</td><td>%s</td></tr>`, html.EscapeString(r[0]),
					strings.ReplaceAll(html.EscapeString(r[1]), "\n", "<br>"))
			}
		}
		b.WriteString("</table>")
	}
	cpu := d.CPU
	if d.Cores > 0 {
		cpu += fmt.Sprintf(i18n.T(" · %d threads"), d.Cores)
	}
	temp, battery := "", ""
	if d.Temperature > 0 {
		temp = fmt.Sprintf("%.0f °C", d.Temperature)
	}
	if d.Battery >= 0 {
		battery = fmt.Sprintf("%d %%", d.Battery)
		if d.Charging {
			battery += i18n.T(" (plugged in)")
		}
	}
	section(i18n.T("Device"), [][2]string{{i18n.T("CPU"), cpu}, {i18n.T("Temperature"), temp}, {i18n.T("Average load"), d.Load},
		{i18n.T("Graphics card"), strings.Join(d.Graphics, "\n")}, {i18n.T("Battery"), battery}})
	section(i18n.T("System"), [][2]string{{i18n.T("Kernel"), d.Kernel}, {i18n.T("Network"), strings.Join(d.Addresses, "\n")},
		{i18n.T("Accounts"), strings.Join(d.Accounts, ", ")}})
	var disks, procs [][2]string
	for _, x := range d.Disks {
		disks = append(disks, [2]string{x.Mount, fmt.Sprintf(i18n.T("%d of %d GB used"), x.Used/1e9, x.Total/1e9)})
	}
	for _, x := range d.Processes {
		procs = append(procs, [2]string{x.Name, fmt.Sprintf("%d MB", x.Memory>>20)})
	}
	section(i18n.T("Storage"), disks)
	section(i18n.T("Largest programs in memory"), procs)
	return b.String()
}

// ── Updates ──

func (a *app) updatesTab(p *pcPage) (*qt.QWidget, func()) {
	w := qt.NewQWidget2()
	lay := qt.NewQVBoxLayout(w)
	lay.SetContentsMargins(6, 14, 6, 6)
	state := plainLabel()
	list := qt.NewQPlainTextEdit2()
	list.SetReadOnly(true)
	list.Hide()
	var check, install *qt.QPushButton
	busy := func(text string) {
		state.SetText(text)
		check.SetEnabled(false)
		install.SetEnabled(false)
	}
	look := func() {
		busy(i18n.T("Checking for updates …"))
		list.Hide()
		var u remote.Updates
		a.start(i18n.T("Check for updates"), "", 5*time.Minute, func(ctx context.Context) (err error) {
			u, err = a.h.Updates(ctx, p.id)
			return err
		}, func(err error) {
			if p.closed {
				return
			}
			check.SetEnabled(true)
			switch {
			case err != nil:
				state.SetText(err.Error())
			case u.System == "" && len(u.Apps) == 0 && u.NoSystem:
				state.SetText(remote.ErrSystemUpdates.Error())
			case u.System == "" && len(u.Apps) == 0:
				state.SetText(i18n.T("Everything is up to date."))
			default:
				state.SetText(i18n.T("Updates are available. The PC is not restarted; if that is needed, it says so above."))
				var parts []string
				if u.NoSystem {
					parts = append(parts, remote.ErrSystemUpdates.Error())
				}
				if u.System != "" {
					parts = append(parts, i18n.T("System:")+"\n"+u.System)
				}
				if len(u.Apps) > 0 {
					parts = append(parts, i18n.T("Programs:")+"\n"+strings.Join(u.Apps, "\n"))
				}
				list.SetPlainText(strings.Join(parts, "\n\n"))
				list.Show()
				install.SetEnabled(true)
			}
		})
	}
	check = button("view-refresh", i18n.T("Check again"), "", look)
	install = button("system-software-update", i18n.T("Install updates"), "", func() {
		busy(i18n.T("Installing updates … This can take a while."))
		a.start(i18n.T("Install updates"), "", parent.LongAction, func(ctx context.Context) error { return a.h.Update(ctx, p.id) }, func(err error) {
			if p.closed {
				return
			}
			check.SetEnabled(true)
			if err != nil {
				state.SetText(err.Error())
				return
			}
			list.Hide()
			state.SetText(i18n.T("The updates are installed."))
			a.syncNow()
		})
	})
	install.SetEnabled(false)
	row := qt.NewQHBoxLayout2()
	row.AddWidget(install.QWidget)
	row.AddWidget(check.QWidget)
	row.AddStretch()
	lay.AddWidget(state.QWidget)
	lay.AddWidget2(list.QWidget, 1)
	lay.AddLayout(row.QLayout)
	lay.AddStretch()
	return w, look
}

// ── Settings ──

func (a *app) settingsTab(d parent.DeviceView, c parent.ChildView) *qt.QWidget {
	w := qt.NewQWidget2()
	lay := qt.NewQVBoxLayout(w)
	lay.SetContentsMargins(6, 14, 6, 6)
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
			if err == nil && a.page != nil && a.page.id == d.ID {
				a.openPC(d.ID, tabSettings) // with the new name everywhere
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
// tab); true = give it time to load.
func (a *app) testPage() bool {
	tab := os.Getenv("HEARTHGUARD_SCREENSHOT_TAB")
	if len(tab) != 1 || len(a.prev) == 0 || len(a.prev[0].Devices) == 0 {
		return false
	}
	a.openPC(a.prev[0].Devices[0].ID, int(tab[0]-'0'))
	return true
}
