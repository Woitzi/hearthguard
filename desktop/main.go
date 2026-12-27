// hearthguard-app: parent app (Qt) with a system tray icon. Uses the same core as the
// command-line program (internal/parent, internal/view).
package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/protocol"
	"github.com/Woitzi/hearthguard/internal/view"
)

//go:embed icon.svg
var iconSVG []byte

const (
	title        = "Hearthguard"
	syncInterval = 30 * time.Second
	actionTime   = 2 * time.Minute // also long enough for setup (transferring the agent)
)

// All fields are used only on the Qt main thread (background work reports back through
// mainthread.Start).
type app struct {
	h        *parent.Household
	win      *qt.QMainWindow
	scroll   *qt.QScrollArea
	tray     *qt.QSystemTrayIcon
	retry    *qt.QTimer // catches up on a postponed rebuild
	lockIcon *qt.QIcon
	openIcon *qt.QIcon
	cards    map[string]*card
	layout   string // view.Layout of the content currently shown
	prev     []parent.ChildView
	syncing  bool
	polling  bool            // load is being queried right now
	expanded map[string]bool // devices whose load panel is expanded
	trayHint bool            // the "keeps running in the background" hint was already shown
	shot     string          // for tests only: picture of the window after the first sync
}

type card struct {
	headline, detail, games *qt.QLabel
	bar                     *qt.QProgressBar
	block, remove           *qt.QPushButton
	devices                 map[string]*deviceRow
}

type deviceRow struct {
	line, warn, off   *qt.QLabel
	combo             *qt.QComboBox
	offBtn, cancelBtn *qt.QPushButton
	loadBtn           *qt.QPushButton
	loadPanel         *qt.QWidget
	loadRows          []loadRow
}

// loadRow: one line of the load display (CPU, GPU, …).
type loadRow struct {
	box   *qt.QWidget
	label *qt.QLabel
	bar   *qt.QProgressBar
}

const loadPoll = 3 * time.Second // query interval while a load panel is expanded

func main() {
	if parent.AskPassMain() { // started by ssh to ask for the password
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "cli" {
		// Command line inside the AppImage: "Hearthguard-x86_64.AppImage cli status"
		exe, _ := os.Executable()
		cli := filepath.Join(filepath.Dir(exe), "hearthguard")
		fmt.Fprintln(os.Stderr, "hearthguard:", syscall.Exec(cli, append([]string{cli}, os.Args[2:]...), os.Environ()))
		os.Exit(1)
	}
	hidden := flag.Bool("hidden", false, "start in the background only (system tray icon), e.g. for autostart")
	flag.BoolVar(hidden, "versteckt", false, "old name of -hidden (autostart entries from before 0.7.0)")
	flag.Parse()
	qt.NewQApplication(os.Args)
	qt.QGuiApplication_SetQuitOnLastWindowClosed(false)
	qt.QCoreApplication_SetApplicationName("hearthguard")
	qt.QGuiApplication_SetApplicationDisplayName(title)

	h, err := parent.OpenDefault(os.Getenv("HEARTHGUARD_TZ"), parent.SSH{})
	if err != nil {
		qt.QMessageBox_Critical(nil, title, "Cannot open the household:\n"+err.Error())
		os.Exit(1)
	}
	a := &app{h: h, cards: map[string]*card{}, layout: "\x00", shot: os.Getenv("HEARTHGUARD_SCREENSHOT"),
		expanded: map[string]bool{}}
	a.build()
	if !*hidden || !qt.QSystemTrayIcon_IsSystemTrayAvailable() {
		a.win.Show()
	}
	a.render()
	a.syncNow()
	timer := qt.NewQTimer2(a.win.QObject)
	timer.OnTimeout(a.syncNow)
	timer.Start(int(syncInterval / time.Millisecond))
	poll := qt.NewQTimer2(a.win.QObject)
	poll.OnTimeout(func() { a.pollLoads(nil) })
	poll.Start(int(loadPoll / time.Millisecond))
	qt.QApplication_Exec()
}

func (a *app) build() {
	icon := qt.QIcon_FromTheme("security-high")
	if pm := qt.NewQPixmap(); pm.LoadFromData4(iconSVG, "SVG") {
		icon = qt.NewQIcon2(pm)
	}
	a.lockIcon, a.openIcon = qt.QIcon_FromTheme("object-locked"), qt.QIcon_FromTheme("object-unlocked")
	a.win = qt.NewQMainWindow2()
	a.win.SetWindowTitle(title)
	a.win.SetWindowIcon(icon)
	a.win.Resize(800, 680)

	tb := a.win.AddToolBarWithTitle("Actions")
	tb.SetToolButtonStyle(qt.ToolButtonTextBesideIcon)
	tb.SetMovable(false)
	for _, t := range []struct {
		text, icon string
		fn         func()
	}{
		{"Refresh", "view-refresh", a.syncNow},
		{"Add child", "list-add-user", a.addChildDialog},
		{"Add device", "list-add", a.addDeviceDialog},
		{"Set up child PC", "network-connect", a.installDialog},
		{"Uninstall all", "edit-delete", a.uninstallAll},
	} {
		tb.AddAction2(qt.QIcon_FromTheme(t.icon), t.text).OnTriggered(t.fn)
	}

	a.scroll = qt.NewQScrollArea2()
	a.scroll.SetWidgetResizable(true)
	a.win.SetCentralWidget(a.scroll.QWidget)

	a.retry = qt.NewQTimer2(a.win.QObject)
	a.retry.SetSingleShot(true)
	a.retry.OnTimeout(a.render)

	// closing the window = minimize to the system tray
	a.win.OnCloseEvent(func(super func(*qt.QCloseEvent), ev *qt.QCloseEvent) {
		if !qt.QSystemTrayIcon_IsSystemTrayAvailable() {
			super(ev)
			qt.QCoreApplication_Quit()
			return
		}
		ev.Ignore()
		a.win.Hide()
		if !a.trayHint {
			a.trayHint = true
			a.tray.ShowMessage2(title, "Hearthguard keeps running in the background. Quit it from the system tray icon.")
		}
	})

	menu := qt.NewQMenu(a.win.QWidget)
	menu.AddActionWithText("Open").OnTriggered(a.showWindow)
	menu.AddActionWithText("Refresh").OnTriggered(a.syncNow)
	auto := menu.AddActionWithText("Start at login")
	auto.SetCheckable(true)
	auto.SetChecked(parent.Autostart())
	auto.OnTriggeredWithChecked(func(on bool) {
		if err := parent.SetAutostart(on); err != nil {
			auto.SetChecked(parent.Autostart())
			qt.QMessageBox_Warning(a.win.QWidget, title, plain("Autostart: "+err.Error()))
		}
	})
	menu.AddSeparator()
	menu.AddActionWithText("Quit").OnTriggered(qt.QCoreApplication_Quit)
	a.tray = qt.NewQSystemTrayIcon4(icon, a.win.QObject)
	a.tray.SetContextMenu(menu)
	a.tray.OnActivated(func(r qt.QSystemTrayIcon__ActivationReason) {
		if r == qt.QSystemTrayIcon__Trigger {
			if a.win.IsVisible() {
				a.win.Hide()
			} else {
				a.showWindow()
			}
		}
	})
	a.tray.OnMessageClicked(a.showWindow)
	a.tray.Show()
}

func (a *app) showWindow() {
	a.win.ShowNormal()
	a.win.Raise()
	a.win.ActivateWindow()
}

func (a *app) status(msg string, ms int) { a.win.StatusBar().ShowMessage2(msg, ms) }

// ── Background work ──

// syncNow syncs all devices in the background (never twice at once). Game names are
// looked up afterwards without holding up the display.
func (a *app) syncNow() {
	if a.syncing {
		return
	}
	a.syncing = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), actionTime)
		a.h.SyncAll(ctx) // errors are shown per device in the view
		cancel()
		mainthread.Start(func() {
			a.syncing = false
			a.render()
			a.status("Synced at "+time.Now().Format("15:04:05"), 0)
			if a.shot != "" { // for tests only: picture after the first load query
				a.pollLoads(func() {
					a.win.Grab().Save(a.shot)
					qt.QCoreApplication_Quit()
				})
			}
		})
		if a.h.LookupGameNames() {
			mainthread.Start(a.render)
		}
	}()
}

// pollLoads queries the load of the expanded devices – never twice at once, not while
// the window is hidden. done (may be nil) then runs on the main thread, even if there was
// nothing to query.
func (a *app) pollLoads(done func()) {
	var ids []string
	for id, open := range a.expanded {
		if open {
			ids = append(ids, id)
		}
	}
	if a.polling || !a.win.IsVisible() || len(ids) == 0 {
		if done != nil {
			done()
		}
		return
	}
	a.polling = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		var wg sync.WaitGroup
		for _, id := range ids {
			wg.Go(func() { a.h.PollLoad(ctx, id) })
		}
		wg.Wait()
		cancel()
		mainthread.Start(func() {
			a.polling = false
			a.render()
			if done != nil {
				done()
			}
		})
	}()
}

// do runs a parent action in the background (SSH takes a few seconds) and then shows the
// result or the error.
func (a *app) do(what string, fn func(ctx context.Context) error, onErr func(error)) {
	a.doHint(what, "Saved rules reach unreachable devices at the next sync.", fn, onErr)
}

// doHint is like do, with its own hint below an error message ("" = none).
func (a *app) doHint(what, hint string, fn func(ctx context.Context) error, onErr func(error)) {
	a.status(what+" …", 0)
	qt.QGuiApplication_SetOverrideCursor(qt.NewQCursor2(qt.BusyCursor))
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), actionTime)
		err := fn(ctx)
		cancel()
		mainthread.Start(func() {
			qt.QGuiApplication_RestoreOverrideCursor()
			a.render()
			switch {
			case err == nil:
				a.status(what+" – done", 5000)
			case onErr != nil:
				onErr(err)
			default:
				a.status(what+" – not everything worked", 5000)
				msg := what + ":\n\n" + err.Error()
				if hint != "" {
					msg += "\n\n" + hint
				}
				qt.QMessageBox_Warning(a.win.QWidget, title, plain(msg))
			}
		})
	}()
}

// ── Display ──

func (a *app) render() {
	children := a.h.Children()
	if key := view.Layout(children); key != a.layout {
		// Rebuilding deletes the old buttons. While a dialog or drop-down list is open,
		// one of them may be "in use" (the dialog runs inside its click signal) – then
		// try again shortly; until then only the texts are refreshed.
		if qt.QApplication_ActiveModalWidget() != nil || qt.QApplication_ActivePopupWidget() != nil {
			a.retry.Start(300)
		} else {
			a.rebuild(children)
			a.layout = key
		}
	}
	for _, c := range children {
		a.update(a.cards[c.ID], c)
	}
	a.tray.SetToolTip(view.Tooltip(children))
	if n, ok := view.Merge(view.Notices(a.prev, children)); ok {
		a.tray.ShowMessage4(n.Title, n.Text, qt.QSystemTrayIcon__Warning)
	}
	a.prev = children
}

// child: last displayed state of a child (without reading the file again).
func (a *app) child(id string) (parent.ChildView, bool) {
	i := slices.IndexFunc(a.prev, func(c parent.ChildView) bool { return c.ID == id })
	if i < 0 {
		return parent.ChildView{}, false
	}
	return a.prev[i], true
}

func (a *app) rebuild(children []parent.ChildView) {
	content := qt.NewQWidget2()
	list := qt.NewQVBoxLayout(content)
	a.cards = map[string]*card{}
	if len(children) == 0 {
		hint := qt.NewQLabel3("<h3>Welcome to Hearthguard</h3>" +
			"<p>1. <b>Add child</b> – name and daily screen time.</p>" +
			"<p>2. <b>Set up child PC</b> – installs Hearthguard on the child PC over SSH and assigns it to the child.</p>" +
			"<p>(<b>Add device</b> is only for PCs that are already set up.)</p>")
		hint.SetWordWrap(true)
		list.AddWidget(hint.QWidget)
	}
	for _, c := range children {
		list.AddWidget(a.newCard(c).QWidget)
	}
	list.AddStretch()
	if old := a.scroll.TakeWidget(); old != nil {
		old.DeleteLater() // delete only once the current event handling has finished
	}
	a.scroll.SetWidget(content)
}

// button: button with icon (if the theme has it), text, tooltip and action.
func button(icon, text, tip string, fn func()) *qt.QPushButton {
	b := qt.NewQPushButton4(qt.QIcon_FromTheme(icon), text)
	if tip != "" {
		b.SetToolTip(tip)
	}
	b.OnClicked(fn)
	return b
}

// plainLabel: label that never interprets its text as HTML (names of games and devices
// come from outside).
func plainLabel() *qt.QLabel {
	l := qt.NewQLabel3("")
	l.SetTextFormat(qt.PlainText)
	l.SetWordWrap(true)
	return l
}

func (a *app) newCard(c parent.ChildView) *qt.QGroupBox {
	box := qt.NewQGroupBox3(c.Name)
	box.SetStyleSheet("QGroupBox { font-weight: bold; }")
	lay := qt.NewQVBoxLayout(box.QWidget)
	k := &card{devices: map[string]*deviceRow{}, headline: qt.NewQLabel3(""), detail: plainLabel(),
		games: plainLabel(), bar: qt.NewQProgressBar2()}
	a.cards[c.ID] = k
	id, name := c.ID, c.Name
	for _, w := range []*qt.QWidget{k.headline.QWidget, k.bar.QWidget, k.detail.QWidget, k.games.QWidget} {
		lay.AddWidget(w)
	}

	buttons := qt.NewQHBoxLayout2()
	for _, m := range []int{15, 30, 60, -15} {
		text, what := fmt.Sprintf("+%d min", m), fmt.Sprintf("Give %d minutes", m)
		if m < 0 {
			text, what = fmt.Sprintf("−%d min", -m), fmt.Sprintf("Take away %d minutes", -m)
		}
		buttons.AddWidget(button("", text, "for today", func() {
			a.do(what, func(ctx context.Context) error { return a.h.AddTime(ctx, id, m) }, nil)
		}).QWidget)
	}
	k.block = button("", "", "", func() { a.toggleBlock(id) })
	buttons.AddWidget(k.block.QWidget)
	buttons.AddWidget(button("configure", "Rules …", "Daily limit and allowed hours", func() { a.rulesDialog(id) }).QWidget)
	k.remove = button("edit-delete", "Remove", "Remove child (remove all of its devices first)", func() {
		if a.confirm("Remove child \"" + name + "\"?") {
			a.do("Remove child", func(context.Context) error { return a.h.RemoveChild(id) }, nil)
		}
	})
	buttons.AddStretch()
	buttons.AddWidget(k.remove.QWidget)
	lay.AddLayout(buttons.QLayout)

	if len(c.Devices) == 0 {
		lay.AddWidget(qt.NewQLabel3("<i>No device yet – assign one with \"Add device\".</i>").QWidget)
	}
	for _, d := range c.Devices {
		lay.AddWidget(a.newDeviceRow(k, d).QWidget)
	}
	return box
}

func (a *app) newDeviceRow(k *card, d parent.DeviceView) *qt.QFrame {
	frame := qt.NewQFrame2()
	frame.SetFrameShape(qt.QFrame__StyledPanel)
	lay := qt.NewQVBoxLayout(frame.QWidget)
	top := qt.NewQHBoxLayout2()
	r := &deviceRow{line: qt.NewQLabel3(""), warn: plainLabel(), off: qt.NewQLabel3(""), combo: qt.NewQComboBox2()}
	k.devices[d.ID] = r
	id, name := d.ID, d.Name
	r.line.SetWordWrap(true)
	r.warn.SetStyleSheet("color: #c62828;")
	top.AddStretch()

	r.combo.AddItems([]string{"now", "in 5 min", "in 15 min", "in 30 min", "in 60 min"})
	minutes := []int{0, 5, 15, 30, 60}
	r.offBtn = button("system-shutdown", "Shut down", "", func() {
		m := minutes[max(r.combo.CurrentIndex(), 0)]
		q := fmt.Sprintf("Shut down %s in %d minutes?", name, m)
		if m == 0 {
			q = name + ": shut down now? Unsaved game progress will be lost."
		}
		if a.confirm(q) {
			a.do("Schedule shutdown", func(ctx context.Context) error { return a.h.Shutdown(ctx, id, m) }, nil)
		}
	})
	r.cancelBtn = button("", "Cancel", "", func() {
		a.do("Cancel shutdown", func(ctx context.Context) error { return a.h.CancelShutdown(ctx, id) }, nil)
	})
	rm := button("edit-delete", "Remove", "Remove device (the child PC is released)",
		func() { a.removeDevice(id, name) })
	uninstall := button("edit-delete", "Uninstall", "Remove Hearthguard from this PC completely",
		func() { a.uninstallDevice(id, name) })
	console := button("utilities-terminal", "Console", "Open a terminal with SSH to this PC's admin account "+
		"(e.g. to install something there)", func() { a.openConsole(id, name) })
	for _, w := range []*qt.QWidget{r.off.QWidget, r.combo.QWidget, r.offBtn.QWidget, r.cancelBtn.QWidget, console.QWidget, rm.QWidget, uninstall.QWidget} {
		top.AddWidget(w)
	}
	lay.AddWidget(r.line.QWidget)
	lay.AddWidget(r.warn.QWidget)
	lay.AddLayout(top.QLayout)

	// expandable load panel
	r.loadBtn = qt.NewQPushButton3("")
	r.loadBtn.SetCheckable(true)
	if a.shot != "" {
		a.expanded[id] = true // the test picture shows the load
	}
	r.loadBtn.SetChecked(a.expanded[id])
	r.loadBtn.SetToolTip("Show CPU, graphics card and memory of this PC")
	r.loadPanel = qt.NewQWidget2()
	panel := qt.NewQVBoxLayout(r.loadPanel)
	panel.SetContentsMargins(0, 0, 0, 0)
	for range 4 {
		lr := loadRow{box: qt.NewQWidget2(), label: qt.NewQLabel3(""), bar: qt.NewQProgressBar2()}
		row := qt.NewQHBoxLayout(lr.box)
		row.SetContentsMargins(0, 0, 0, 0)
		lr.label.SetFixedWidth(130)
		lr.bar.SetRange(0, 100)
		row.AddWidget(lr.label.QWidget)
		row.AddWidget(lr.bar.QWidget)
		panel.AddWidget(lr.box)
		r.loadRows = append(r.loadRows, lr)
	}
	show := func(on bool) {
		r.loadPanel.SetVisible(on)
		r.loadBtn.SetText(map[bool]string{true: "Load ▾", false: "Load ▸"}[on])
	}
	show(a.expanded[id])
	r.loadBtn.OnToggled(func(on bool) {
		a.expanded[id] = on
		show(on)
		if on {
			a.pollLoads(nil)
		}
	})
	top.InsertWidget(0, r.loadBtn.QWidget) // on the left of the button row
	lay.AddWidget(r.loadPanel)
	return frame
}

func (a *app) update(k *card, c parent.ChildView) {
	if k == nil {
		return // a rebuild is still pending
	}
	s := view.Child(c)
	k.headline.SetText(fmt.Sprintf(`<span style="font-size:15pt; font-weight:bold; color:%s">%s</span>`,
		s.Kind.Color(), html.EscapeString(s.Headline)))
	k.detail.SetText(s.Detail)
	limit := max(s.LimitMin, 1)
	k.bar.SetRange(0, limit)
	k.bar.SetValue(min(s.UsedMin, limit))
	k.bar.SetFormat(fmt.Sprintf("%d of %d min", s.UsedMin, s.LimitMin))
	k.games.SetText(s.Games)
	k.games.SetVisible(s.Games != "")
	if c.Blocked {
		k.block.SetText("Unlock again")
		k.block.SetIcon(a.openIcon)
	} else {
		k.block.SetText("Lock now")
		k.block.SetIcon(a.lockIcon)
	}
	k.remove.SetEnabled(len(c.Devices) == 0)
	for _, d := range c.Devices {
		r := k.devices[d.ID]
		if r == nil {
			continue
		}
		ds := view.Device(d, a.h.Loc)
		dot := "#9e9e9e"
		if ds.Online {
			dot = view.OK.Color()
		}
		r.line.SetText(fmt.Sprintf(`<span style="color:%s">●</span> <b>%s</b> <span style="color:gray">(%s)</span> – %s`,
			dot, html.EscapeString(d.Name), html.EscapeString(d.Host), html.EscapeString(ds.Line)))
		r.line.SetToolTip(plain(ds.Error)) // details on hover
		r.warn.SetText("⚠ " + ds.Warning)
		r.warn.SetVisible(ds.Warning != "")
		planned := ds.Shutdown != ""
		r.off.SetText(ds.Shutdown)
		r.off.SetVisible(planned)
		r.cancelBtn.SetVisible(planned)
		r.combo.SetVisible(!planned)
		r.offBtn.SetVisible(!planned)
		var bars []view.LoadBar
		if d.Status != nil && d.Err == "" {
			bars = view.Loads(d.Status.Load)
		}
		if len(bars) == 0 {
			bars = []view.LoadBar{{Label: "not available", Text: "PC not reachable or agent too old"}}
		}
		for i, lr := range r.loadRows {
			lr.box.SetVisible(i < len(bars))
			if i < len(bars) {
				lr.label.SetText(bars[i].Label)
				lr.bar.SetValue(bars[i].Percent)
				lr.bar.SetFormat(bars[i].Text)
			}
		}
	}
}

// ── Actions with confirmation ──

// plain: text that dialogs and hints never interpret as HTML (it contains device names
// and error messages from outside). Otherwise Qt guesses from the content; "<qt>" forces
// HTML rendering, everything else is escaped.
func plain(s string) string {
	if s == "" {
		return ""
	}
	return "<qt>" + strings.ReplaceAll(html.EscapeString(s), "\n", "<br>") + "</qt>"
}

// confirm asks a yes/no question.
func (a *app) confirm(question string) bool {
	return qt.QMessageBox_Question(a.win.QWidget, title, plain(question)) == qt.QMessageBox__Yes
}

func (a *app) toggleBlock(id string) {
	c, ok := a.child(id)
	switch {
	case !ok:
	case c.Blocked:
		a.do("Unlock", func(ctx context.Context) error { return a.h.Unblock(ctx, id) }, nil)
	case a.confirm(c.Name + ": lock for the rest of the day? The child is logged out immediately."):
		a.do("Lock", func(ctx context.Context) error { return a.h.Block(ctx, id) }, nil)
	}
}

// openConsole opens a terminal with SSH to the admin account of the child PC. The admin
// account is asked for the first time and then remembered.
func (a *app) openConsole(id, name string) {
	argv, err := a.h.ConsoleCommand(id)
	if errors.Is(err, parent.ErrNoAdmin) {
		var ok bool
		admin := qt.QInputDialog_GetText4(a.win.QWidget, title, "Admin account on "+name+
			" (the same one as during setup):", qt.QLineEdit__Normal, "", &ok)
		if !ok || strings.TrimSpace(admin) == "" {
			return
		}
		if err = a.h.SetAdmin(id, admin); err == nil {
			argv, err = a.h.ConsoleCommand(id)
		}
	}
	if err == nil {
		argv, err = parent.TerminalCommand(nil, argv)
	}
	if err == nil {
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // independent window
		if err = cmd.Start(); err == nil {
			go cmd.Wait()
			a.status("Console for "+name+" opened – enter the password in the terminal", 8000)
			return
		}
	}
	qt.QMessageBox_Warning(a.win.QWidget, title, plain("Open console: "+err.Error()))
}

const uninstallNote = "\n\nAll locks, the service and this app's access will be deleted there. " +
	"SSH stays on, and admin rights taken from the child account are not given back. " +
	"A boot menu password set before version 0.6.0 stays as well."

func (a *app) uninstallDevice(id, name string) {
	if a.confirm("Uninstall Hearthguard from " + name + "?" + uninstallNote) {
		a.doHint("Uninstall", "", func(ctx context.Context) error { return a.h.UninstallDevice(ctx, id) }, nil)
	}
}

func (a *app) uninstallAll() {
	var names []string
	for _, c := range a.prev {
		for _, d := range c.Devices {
			names = append(names, d.Name+" ("+c.Name+")")
		}
	}
	if len(names) == 0 {
		qt.QMessageBox_Information(a.win.QWidget, title, "No child PC is registered.")
		return
	}
	if a.confirm("Uninstall Hearthguard from ALL child PCs?\n\n" + strings.Join(names, "\n") + uninstallNote) {
		a.doHint("Uninstall all", "", a.h.UninstallAll, nil)
	}
}

func (a *app) removeDevice(id, name string) {
	if !a.confirm(name + ": remove this device? The child PC is released (no more rules).") {
		return
	}
	a.do("Remove device", func(ctx context.Context) error { return a.h.RemoveDevice(ctx, id, false) }, func(err error) {
		if a.confirm(err.Error() + "\n\nRemove it anyway? The child PC then keeps enforcing the " +
			"last rules until Hearthguard is uninstalled there.") {
			a.do("Remove device", func(ctx context.Context) error { return a.h.RemoveDevice(ctx, id, true) }, nil)
		}
	})
}

// ── Dialogs ──

// dialog shows a window with the given buttons; fill adds the content. true = confirmed
// with OK.
func (a *app) dialog(caption string, buttons qt.QDialogButtonBox__StandardButton, fill func(dlg *qt.QDialog, lay *qt.QVBoxLayout)) bool {
	dlg := qt.NewQDialog(a.win.QWidget)
	dlg.SetWindowTitle(caption)
	lay := qt.NewQVBoxLayout(dlg.QWidget)
	fill(dlg, lay)
	bb := qt.NewQDialogButtonBox4(buttons)
	bb.OnAccepted(dlg.Accept)
	bb.OnRejected(dlg.Reject)
	lay.AddWidget(bb.QWidget)
	return dlg.Exec() == int(qt.QDialog__Accepted)
}

// form: dialog with input fields and OK/Cancel.
func (a *app) form(caption string, fill func(f *qt.QFormLayout)) bool {
	return a.dialog(caption, qt.QDialogButtonBox__Ok|qt.QDialogButtonBox__Cancel, func(_ *qt.QDialog, lay *qt.QVBoxLayout) {
		f := qt.NewQFormLayout2()
		fill(f)
		lay.AddLayout(f.QLayout)
	})
}

func minutesBox(val int) *qt.QSpinBox {
	sp := qt.NewQSpinBox2()
	sp.SetRange(0, 24*60)
	sp.SetSingleStep(15)
	sp.SetSuffix(" min")
	sp.SetValue(val)
	return sp
}

func (a *app) addChildDialog() {
	name := qt.NewQLineEdit2()
	name.SetPlaceholderText("e.g. Mia")
	limit := minutesBox(90)
	if !a.form("Add child", func(f *qt.QFormLayout) {
		f.AddRow3("Name:", name.QWidget)
		f.AddRow3("Screen time per day:", limit.QWidget)
	}) {
		return
	}
	n, m := name.Text(), limit.Value()
	a.do("Add child", func(context.Context) error { _, err := a.h.AddChild(n, m); return err }, nil)
}

func (a *app) rulesDialog(id string) {
	c, ok := a.child(id)
	if !ok {
		return
	}
	limit := minutesBox(c.Rules.LimitSeconds / 60)
	window := qt.NewQCheckBox3("Only within this time window")
	window.SetChecked(c.Rules.From != "")
	timeEdit := func(hm string, defHour int) *qt.QTimeEdit {
		te := qt.NewQTimeEdit2()
		te.SetDisplayFormat("HH:mm")
		t := qt.NewQTime2(defHour, 0)
		if m, ok := protocol.ParseHM(hm); ok {
			t = qt.NewQTime2(m/60, m%60)
		}
		te.SetTime(*t)
		return te
	}
	from, until := timeEdit(c.Rules.From, 8), timeEdit(c.Rules.Until, 20)
	if !a.form("Rules for "+c.Name, func(f *qt.QFormLayout) {
		f.AddRow3("Screen time per day:", limit.QWidget)
		f.AddRowWithWidget(window.QWidget)
		f.AddRow3("Allowed from:", from.QWidget)
		f.AddRow3("Allowed until:", until.QWidget)
	}) {
		return
	}
	m, fromS, untilS := limit.Value(), "", ""
	if window.IsChecked() {
		fromS, untilS = from.Time().ToStringWithFormat("HH:mm"), until.Time().ToStringWithFormat("HH:mm")
	}
	a.do("Save rules", func(ctx context.Context) error { return a.h.SetRules(ctx, id, m, fromS, untilS) }, nil)
}

func (a *app) addDeviceDialog() {
	children := a.prev
	if len(children) == 0 {
		qt.QMessageBox_Information(a.win.QWidget, title, "Please add a child first.")
		return
	}
	host := qt.NewQLineEdit2()
	host.SetPlaceholderText("Host name or IP, e.g. 192.168.1.50")
	combo := qt.NewQComboBox2()
	for _, c := range children {
		combo.AddItem(c.Name)
	}
	if !a.form("Add device", func(f *qt.QFormLayout) {
		hint := qt.NewQLabel3("The child PC must already be set up (see \"Set up child PC\").")
		hint.SetWordWrap(true)
		f.AddRowWithWidget(hint.QWidget)
		f.AddRow3("Address:", host.QWidget)
		f.AddRow3("Belongs to:", combo.QWidget)
	}) {
		return
	}
	h, id := host.Text(), children[max(combo.CurrentIndex(), 0)].ID
	a.do("Add device", func(ctx context.Context) error { return a.h.AddDevice(ctx, h, id) }, nil)
}

// installDialog sets up a child PC over SSH (copy the agent, run "setup" with sudo) and
// then assigns it to the child.
func (a *app) installDialog() {
	children := a.prev
	if len(children) == 0 {
		qt.QMessageBox_Information(a.win.QWidget, title, "Please add a child first.")
		return
	}
	host, admin, pass, child := qt.NewQLineEdit2(), qt.NewQLineEdit2(), qt.NewQLineEdit2(), qt.NewQLineEdit2()
	host.SetPlaceholderText("Host name or IP, e.g. 192.168.1.50")
	admin.SetText(os.Getenv("USER")) // exactly like this, upper/lower case matters
	admin.SetPlaceholderText("Your account on the child PC (with sudo rights)")
	pass.SetEchoMode(qt.QLineEdit__Password)
	pass.SetPlaceholderText("is not stored")
	child.SetPlaceholderText("The child's user name, e.g. mia")
	combo := qt.NewQComboBox2()
	for _, c := range children {
		combo.AddItem(c.Name)
	}
	lock := qt.NewQCheckBox3("Block installing software and system settings (recommended)")
	lock.SetChecked(true)
	lock.SetToolTip("The child cannot install anything, change system services, the clock or the firewall, or start\n" +
		"admin programs. Wi-Fi, shutting down, USB sticks and sound stay allowed.\n" +
		"Self-installed Flatpaks (possible without admin) are closed when they start.")
	rmAdmin := qt.NewQCheckBox3("Remove admin rights from the child account")
	rmAdmin.SetChecked(true)
	rmAdmin.SetToolTip("Only if there is another admin account on the child PC (e.g. yours).")
	grub1, grub2 := qt.NewQLineEdit2(), qt.NewQLineEdit2()
	for _, g := range []*qt.QLineEdit{grub1, grub2} {
		g.SetEchoMode(qt.QLineEdit__Password)
	}
	grub1.SetPlaceholderText("leave empty = do not change")
	grub1.SetToolTip("Protects the boot menu: starting needs no password, but editing entries (and thereby\n" +
		"bypassing Hearthguard) does. Keep it safe – it can only be reset at the child PC.")
	grub2.SetPlaceholderText("Repeat the boot menu password")
	manual := false
	if !a.form("Set up child PC", func(f *qt.QFormLayout) {
		hint := qt.NewQLabel3("Hearthguard is copied to the child PC over SSH and set up there. " +
			"SSH must be enabled on the child PC – run this once in a terminal there:<br>" +
			"<code>sudo systemctl enable --now sshd</code>")
		hint.SetWordWrap(true)
		f.AddRowWithWidget(hint.QWidget)
		f.AddRow3("Address:", host.QWidget)
		f.AddRow3("Admin account:", admin.QWidget)
		f.AddRow3("Password:", pass.QWidget)
		f.AddRow3("Child account:", child.QWidget)
		f.AddRow3("Belongs to:", combo.QWidget)
		f.AddRowWithWidget(lock.QWidget)
		f.AddRowWithWidget(rmAdmin.QWidget)
		f.AddRow3("Boot menu password:", grub1.QWidget)
		f.AddRow3("", grub2.QWidget)
		f.AddRowWithWidget(button("", "Set up without SSH (show command) …", "", func() {
			manual = true
			qt.QApplication_ActiveModalWidget().Close()
		}).QWidget)
	}) {
		if manual {
			a.setupDialog()
		}
		return
	}
	if grub1.Text() != grub2.Text() {
		qt.QMessageBox_Warning(a.win.QWidget, title, "The two boot menu passwords do not match.")
		return
	}
	askpass, _ := os.Executable()
	o := parent.InstallOptions{Host: host.Text(), Admin: admin.Text(), ChildUser: child.Text(),
		Password: pass.Text(), AskPass: askpass, Lockdown: lock.IsChecked(), RemoveAdmin: rmAdmin.IsChecked(),
		GrubPassword: grub1.Text()}
	id := children[max(combo.CurrentIndex(), 0)].ID
	a.doHint("Set up child PC", "", func(ctx context.Context) error {
		out, err := parent.Install(ctx, o)
		if err != nil {
			return err
		}
		// the service is just restarting – wait briefly if it does not answer yet
		for try := 0; ; try++ {
			err = a.h.AddDevice(ctx, o.Host, id)
			if errors.Is(err, parent.ErrPartlySynced) { // assigned; other devices catch up later
				out += "\n\n" + err.Error()
				err = nil
			}
			if err == nil || try == 4 || ctx.Err() != nil {
				break
			}
			time.Sleep(2 * time.Second)
		}
		if err != nil {
			return fmt.Errorf("set up, but assigning it failed (do it later with \"Add device\"): %w", err)
		}
		a.h.SetAdminForHost(o.Host, o.Admin) // for the console
		mainthread.Start(func() {
			qt.QMessageBox_Information(a.win.QWidget, title, plain("Child PC set up and assigned.\n\n"+out))
		})
		return nil
	}, nil)
}

func (a *app) setupDialog() {
	key, err := parent.PublicKey()
	if err != nil {
		qt.QMessageBox_Information(a.win.QWidget, title, "To connect to the child PCs, this PC needs "+
			"an SSH key.\n\nCreate one in a terminal with:\n  ssh-keygen -t ed25519\n\n(Confirm the questions with Enter.) "+
			"Then open this dialog again.")
		return
	}
	cmd := "sudo ./hearthguard-agent setup -lock -remove-admin -user CHILDACCOUNT -key '" + key + "'"
	a.dialog("Set up child PC", qt.QDialogButtonBox__Close, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
		dlg.Resize(640, 360)
		text := qt.NewQLabel3("<p><b>Once on every child PC:</b></p><ol>" +
			"<li>The child needs its own account <b>without</b> administrator rights.</li>" +
			"<li>Copy the program <code>hearthguard-agent</code> to the child PC (e.g. on a USB stick).</li>" +
			"<li>Run this command in a terminal in that folder – replace <code>CHILDACCOUNT</code> with the " +
			"child's user name:</li></ol>")
		text.SetWordWrap(true)
		lay.AddWidget(text.QWidget)
		box := qt.NewQPlainTextEdit3(cmd)
		box.SetReadOnly(true)
		lay.AddWidget(box.QWidget)
		after := qt.NewQLabel3("The command sets up the service and allows this PC to run <b>only</b> " +
			"Hearthguard commands over SSH – no login, no command line. Then use \"Add device\" here.")
		after.SetWordWrap(true)
		lay.AddWidget(after.QWidget)
		var copyBtn *qt.QPushButton
		copyBtn = button("edit-copy", "Copy command", "", func() {
			qt.QGuiApplication_Clipboard().SetText(cmd)
			copyBtn.SetText("Copied ✓")
		})
		lay.AddWidget(copyBtn.QWidget)
	})
}
