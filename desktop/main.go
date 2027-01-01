// hearthguard-app: main app (Qt) with a system tray icon. Uses the same core as the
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

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/protocol"
	"github.com/Woitzi/hearthguard/internal/view"
)

//go:embed icon.svg
var iconSVG []byte

const (
	title        = "Hearthguard"
	syncInterval = 30 * time.Second
	setupTime    = 10 * time.Minute // installs something there first
	actionTime   = 2 * time.Minute  // also long enough for setup (transferring the agent)
)

// All fields are used only on the Qt main thread (background work reports back through
// mainthread.Start).
type app struct {
	h         *parent.Household
	win       *qt.QMainWindow
	scroll    *qt.QScrollArea
	tray      *qt.QSystemTrayIcon
	retry     *qt.QTimer      // catches up on a postponed rebuild
	side      *qt.QListWidget // the areas, see nav.go
	places    []*place        // what the rows of side lead to, nil = caption
	place     place           // the current page
	shown     place           // the one that was built last
	pageKey   func() string   // if the page has to be built again when this changes
	pageWas   string          // pageKey of the page currently shown
	stale     bool            // it has to be built again
	fresh     []func()        // refresh the values on it
	layout    string          // view.Layout of the content currently shown
	auto      *qt.QAction     // "Start at login" in the tray menu
	span      int             // of the graphs on the page of a PC, index of parent.Spans
	prev      []parent.ChildView
	syncing   bool
	polling   bool               // load is being queried right now
	running   int                // parent actions in the background
	restoring int                // of these: PCs being brought back
	restart   bool               // start again after quitting (new language)
	pages     *qt.QStackedWidget // a.scroll, page of a PC
	bar       *qt.QStatusBar
	sideBox   *qt.QFrame
	recolor   func()                   // after a switch between light and dark
	later     *qt.QTimer               // looks again whether that is possible
	alarms    *qt.QLabel               // number of warnings in the list on the left
	page      *pcPage                  // nil = a.place is shown
	jobs      map[string]*job          // programs and updates being installed, by jobKey
	screens   map[string]*screenWindow // open remote screens, by device
	trayHint  bool                     // the "keeps running in the background" hint was already shown
	shot      string                   // for tests only: picture of the window after the first sync
}

const loadPoll = 5 * time.Second // query interval for the load while the window is open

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
	hidden := flag.Bool("hidden", false, i18n.T("start in the background only (system tray icon), e.g. for autostart"))
	flag.BoolVar(hidden, "versteckt", false, "old name of -hidden")
	flag.Parse()
	sysLanguage := os.Getenv("LANGUAGE")
	os.Setenv("LANGUAGE", i18n.Lang()) // the desktop theme (KDE) loads its own button texts
	qApp := qt.NewQApplication(os.Args)
	qt.QGuiApplication_SetQuitOnLastWindowClosed(false)
	startLook(qApp)
	if i18n.Lang() == "de" { // standard buttons: Yes, Cancel, Close …
		tr := qt.NewQTranslator()
		dirs := []string{qt.QLibraryInfo_Path(qt.QLibraryInfo__TranslationsPath)}
		if exe, err := os.Executable(); err == nil { // inside the AppImage
			dirs = append([]string{filepath.Join(filepath.Dir(exe), "..", "translations")}, dirs...)
		}
		for _, dir := range dirs {
			if tr.Load(filepath.Join(dir, "qtbase_de.qm")) {
				qt.QCoreApplication_InstallTranslator(tr)
				break
			}
		}
	}
	qt.QCoreApplication_SetApplicationName("hearthguard")
	qt.QGuiApplication_SetDesktopFileName("hearthguard") // Wayland: ties the window to the start menu entry and its icon
	qt.QGuiApplication_SetApplicationDisplayName(title)

	h, err := parent.OpenDefault(os.Getenv("HEARTHGUARD_TZ"), parent.SSH{})
	if err != nil {
		qt.QMessageBox_Critical(nil, title, i18n.T("Cannot open the household:\n")+err.Error())
		os.Exit(1)
	}
	a := &app{jobs: map[string]*job{}, screens: map[string]*screenWindow{}, h: h, shot: os.Getenv("HEARTHGUARD_SCREENSHOT")}
	a.build()
	if !*hidden || !qt.QSystemTrayIcon_IsSystemTrayAvailable() {
		a.win.Show()
		mainthread.Start(a.offerKey) // once the window is there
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
	a.h.SaveHistories()
	if a.restart {
		a.tray.Hide()
		os.Setenv("LANGUAGE", sysLanguage) // "Automatic" needs the original value
		if exe, err := os.Executable(); err == nil {
			fmt.Fprintln(os.Stderr, "hearthguard:", syscall.Exec(exe, []string{exe}, os.Environ()))
		}
	}
}

func languageName(l string) string {
	return map[string]string{i18n.Auto: i18n.T("Automatic (system language)"), "de": "Deutsch", "en": "English"}[l]
}

// setLanguage saves the language; it applies after a restart of the app.
func (a *app) setLanguage(l string) {
	if l == i18n.Setting() || !a.save(i18n.SaveSetting(l)) {
		return
	}
	if a.running > 0 { // e.g. a managed PC is being set up: do not cut it off
		qt.QMessageBox_Information(a.win.QWidget, title, i18n.T("The language changes when Hearthguard is started again."))
		return
	}
	if a.confirm(i18n.T("The language changes when Hearthguard is started again. Restart it now?")) && a.running == 0 {
		a.restart = true
		qt.QCoreApplication_Exit()
	}
}

func (a *app) setAutostart(on bool) bool {
	ok := a.save(parent.SetAutostart(on))
	a.auto.SetChecked(parent.Autostart())
	return ok
}

func (a *app) build() {
	icon := qt.QIcon_FromTheme("security-high")
	if pm := qt.NewQPixmap(); pm.LoadFromData4(iconSVG, "SVG") {
		icon = qt.NewQIcon2(pm)
	}
	a.win = qt.NewQMainWindow2()
	a.win.SetWindowTitle(title)
	a.win.SetWindowIcon(icon)
	a.win.Resize(1120, 800)
	if a.shot != "" {
		a.win.Resize(1120, 900) // docs/*.png
	}

	a.scroll = newScroll()
	a.pages = qt.NewQStackedWidget2()
	a.pages.AddWidget(a.scroll.QWidget)
	center := qt.NewQWidget2()
	lay := qt.NewQHBoxLayout(center)
	lay.SetContentsMargins(0, 0, 0, 0)
	lay.SetSpacing(0)
	lay.AddWidget(a.sidebar())
	a.bar = qt.NewQStatusBar2()
	a.bar.SetSizeGripEnabled(false)
	right := qt.NewQVBoxLayout2()
	right.SetSpacing(0)
	right.AddWidget2(a.pages.QWidget, 1)
	right.AddWidget(a.bar.QWidget)
	lay.AddLayout2(right.QLayout, 1)
	a.win.SetCentralWidget(center)

	a.later = qt.NewQTimer2(a.win.QObject)
	a.later.SetSingleShot(true)
	a.later.OnTimeout(a.followDesktop)
	watchScheme(func() { a.later.Start(0) })
	a.retry = qt.NewQTimer2(a.win.QObject)
	a.retry.SetSingleShot(true)
	a.retry.OnTimeout(a.render)

	a.win.OnEvent(func(super func(*qt.QEvent) bool, ev *qt.QEvent) bool {
		if ev.Type() == qt.QEvent__ThemeChange {
			a.later.Start(0) // not in the middle of the event
		}
		return super(ev)
	})
	// closing the window = minimize to the system tray
	a.win.OnCloseEvent(func(super func(*qt.QCloseEvent), ev *qt.QCloseEvent) {
		if !qt.QSystemTrayIcon_IsSystemTrayAvailable() {
			if !a.mayQuit() {
				ev.Ignore()
				return
			}
			super(ev)
			qt.QCoreApplication_Exit()
			return
		}
		ev.Ignore()
		a.win.Hide()
		if !a.trayHint {
			a.trayHint = true
			a.tray.ShowMessage2(title, i18n.T("Hearthguard keeps running in the background. Quit it from the system tray icon."))
		}
	})

	menu := qt.NewQMenu(a.win.QWidget)
	menu.AddActionWithText(i18n.T("Open")).OnTriggered(a.showWindow)
	menu.AddActionWithText(i18n.T("Refresh")).OnTriggered(a.refresh)
	a.auto = menu.AddActionWithText(i18n.T("Start at login"))
	a.auto.SetCheckable(true)
	a.auto.SetChecked(parent.Autostart())
	a.auto.OnTriggeredWithChecked(func(on bool) {
		a.setAutostart(on)
		a.reload() // the switch in the settings
	})
	menu.AddSeparator()
	menu.AddActionWithText(i18n.T("Quit")).OnTriggered(func() {
		if a.mayQuit() {
			qt.QCoreApplication_Exit()
		}
	})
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
	if !a.win.IsVisible() { // it is not told about a switch before it was shown once
		a.followDesktop()
	}
	a.win.ShowNormal()
	a.win.Raise()
	a.win.ActivateWindow()
	a.offerKey()
}

func (a *app) status(msg string, ms int) { a.bar.ShowMessage2(msg, ms) }

// ── Background work ──

// refresh: somebody wants to know it now, including the warnings.
func (a *app) refresh() {
	a.h.CheckSoon("")
	a.syncNow()
}

// checkWarnings must not run on the main thread.
func (a *app) checkWarnings() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	news, _ := a.h.CheckWarnings(ctx) // if it keeps failing, that is a warning, too
	mainthread.Start(func() {
		a.render()
		if n, ok := view.WarningNotice(news, a.h.Loc); ok {
			a.tray.ShowMessage4(n.Title, n.Text, qt.QSystemTrayIcon__Warning)
		}
	})
}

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
			a.status(i18n.T("Synced at ")+time.Now().Format(time.TimeOnly), 0)
			if a.shot != "" { // for tests only: picture after the first load query
				a.pollLoads(func() {
					t := qt.NewQTimer2(a.win.QObject) // let the layout settle first
					t.SetSingleShot(true)
					t.OnTimeout(func() {
						a.win.Grab().Save(a.shot)
						qt.QCoreApplication_Exit()
					})
					if a.testPage() {
						t.Start(20000)
					} else {
						t.Start(1000)
					}
				})
			}
		})
		ctx, cancel = context.WithTimeout(context.Background(), syncInterval)
		a.h.RecordAll(ctx)
		cancel()
		if a.h.LookupGameNames() {
			mainthread.Start(a.render)
		}
		a.checkWarnings()
		ctx, cancel = context.WithTimeout(context.Background(), parent.CleanTime)
		defer cancel()
		a.h.CheckBackupGuardDue(ctx)
		a.h.CleanDue(ctx) // does nothing if one is still running
	}()
}

// pollLoads queries the load of all PCs that can be reached – never twice at once, not while
// the window is hidden. done (may be nil) then runs on the main thread, even if there was
// nothing to query.
func (a *app) pollLoads(done func()) {
	var ids []string
	for _, c := range a.prev {
		for _, d := range c.Devices {
			if d.Err == "" {
				ids = append(ids, d.ID)
			}
		}
	}
	if a.polling || !a.win.IsVisible() || a.page != nil || len(ids) == 0 { // a page has its own values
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
	a.doHint(what, i18n.T("Saved rules reach unreachable devices at the next sync."), fn, onErr)
}

// doHint is like do, with its own hint below an error message ("" = none).
func (a *app) doHint(what, hint string, fn func(ctx context.Context) error, onErr func(error)) {
	if onErr == nil {
		a.start(what, hint, actionTime, fn, nil)
		return
	}
	a.run(what, actionTime, fn, func(err error) {
		if err == nil {
			a.status(what+i18n.T(" – done"), 5000)
		} else {
			onErr(err)
		}
	})
}

// start runs an action, shows its result or error and then calls done (may be nil).
func (a *app) start(what, hint string, limit time.Duration, fn func(ctx context.Context) error, done func(error)) {
	a.run(what, limit, fn, func(err error) {
		if err == nil {
			a.status(what+i18n.T(" – done"), 5000)
		} else {
			a.status(what+i18n.T(" – not everything worked"), 5000)
			msg := what + ":\n\n" + err.Error()
			if hint != "" {
				msg += "\n\n" + hint
			}
			qt.QMessageBox_Warning(a.win.QWidget, title, plain(msg))
		}
		if done != nil {
			done(err)
		}
	})
}

// run runs an action in the background and then calls done on the main thread. If it needs
// the password of an admin account, or somebody has to confirm the SSH key of a new PC, that
// is asked for and the action starts again.
func (a *app) run(what string, limit time.Duration, fn func(ctx context.Context) error, done func(error)) {
	a.status(what+" …", 0)
	short := limit <= actionTime // longer ones say so themselves, the program stays usable
	if short {
		qt.QGuiApplication_SetOverrideCursor(qt.NewQCursor2(qt.BusyCursor))
	}
	a.running++
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		err := fn(ctx)
		cancel()
		mainthread.Start(func() {
			a.running--
			if short {
				qt.QGuiApplication_RestoreOverrideCursor()
			}
			a.render()
			var need *parent.PasswordError
			if errors.As(err, &need) && a.askPassword(need) {
				a.run(what, limit, fn, done)
				return
			}
			var host *parent.HostKeyError
			if errors.As(err, &host) && a.confirm(host.Question()) {
				if err = host.Trust(context.Background()); err == nil {
					a.run(what, limit, fn, done)
					return
				}
			}
			done(err)
		})
	}()
}

// ── Display ──

func (a *app) render() {
	children, prev := a.h.Children(), a.prev
	a.prev = children
	if key := view.Layout(children) + fmt.Sprint(parent.HasService(children)); key != a.layout || a.stale || a.pageKey != nil && a.pageKey() != a.pageWas {
		// Rebuilding deletes the old buttons. While a dialog or drop-down list is open,
		// one of them may be "in use" (the dialog runs inside its click signal) – then
		// try again shortly; until then only the texts are refreshed.
		if dialogOpen() {
			a.retry.Start(300)
		} else {
			if key != a.layout {
				a.fillSidebar()
			}
			a.layout, a.stale = key, false
			a.rebuild()
		}
	}
	a.markWarnings()
	for _, f := range a.fresh {
		f()
	}
	a.tray.SetToolTip(view.Tooltip(children))
	if n, ok := view.Merge(view.Notices(prev, children)); ok {
		a.tray.ShowMessage4(n.Title, n.Text, qt.QSystemTrayIcon__Warning)
	}
	if p := a.page; p != nil {
		if d, _, ok := a.find(p.id); ok {
			a.updatePage(p, d)
		} else { // removed
			a.closePC()
		}
	}
}

// child: last displayed state of a child (without reading the file again).
func (a *app) child(id string) (parent.ChildView, bool) {
	i := slices.IndexFunc(a.prev, func(c parent.ChildView) bool { return c.ID == id })
	if i < 0 {
		return parent.ChildView{}, false
	}
	return a.prev[i], true
}

// button: button with icon (if the theme has it), text, tooltip and action.
func button(icon, text, tip string, fn func()) *qt.QPushButton {
	b := qt.NewQPushButton4(iconOf(icon), text)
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

// ── Actions with confirmation ──

// plain: text that dialogs and hints never interpret as HTML (it contains device names
// and error messages from outside). Otherwise Qt guesses from the content; "<qt>" forces
// HTML rendering, everything else is escaped.
func plain(s string) string {
	if s == "" {
		return ""
	}
	return "<qt>" + lines(s) + "</qt>"
}

// lines: text as HTML
func lines(s string) string { return strings.ReplaceAll(html.EscapeString(s), "\n", "<br>") }

// confirm asks a yes/no question.
func (a *app) confirm(question string) bool {
	return qt.QMessageBox_Question(a.win.QWidget, title, plain(question)) == qt.QMessageBox__Yes
}

func (a *app) toggleBlock(id string) {
	c, ok := a.child(id)
	switch {
	case !ok:
	case c.Blocked:
		a.do(i18n.T("Unlock"), func(ctx context.Context) error { return a.h.Unblock(ctx, id) }, nil)
	case a.confirm(c.Name + i18n.T(": lock for the rest of the day? The child is logged out immediately.")):
		a.do(i18n.T("Lock"), func(ctx context.Context) error { return a.h.Block(ctx, id) }, nil)
	}
}

// openConsole opens a terminal with SSH to the admin account of the managed PC. The admin
// account is asked for the first time and then remembered.
func (a *app) openConsole(id, name string) {
	var argv []string
	a.run(i18n.T("Console"), actionTime, func(context.Context) (err error) {
		argv, err = a.h.ConsoleCommand(id)
		return err
	}, func(err error) {
		a.status("", 0)
		if errors.Is(err, parent.ErrNoAdmin) {
			admin, ok := askName(i18n.T("Admin account on ")+name+i18n.T(" (the same one as during setup):"), "")
			if !ok || strings.TrimSpace(admin) == "" {
				return
			}
			if err = a.h.SetAdmin(id, admin); err == nil {
				a.openConsole(id, name)
				return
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
				if d, ok := a.thisPC(); !ok || d.ID != id {
					a.status(i18n.T("Console for ")+name+i18n.T(" opened – enter the password in the terminal"), 8000)
				}
				return
			}
		}
		qt.QMessageBox_Warning(a.win.QWidget, title, plain(i18n.T("Open console: ")+err.Error()))
	})
}

var uninstallNote = i18n.T("\n\nAll locks, the service and this app's access will be deleted there. ") +
	i18n.T("SSH stays on, and admin rights taken from the managed account are not given back. ") +
	i18n.T("A boot menu password set before version 0.6.0 stays as well.") +
	i18n.T("\n\nIf the service there is older than this app and updates run without a password, end that there yourself: ") +
	protocol.RemoveUpdater

func (a *app) uninstallDevice(id, name string) {
	if a.confirm(i18n.T("Uninstall Hearthguard from ") + name + i18n.T("?") + uninstallNote) {
		a.doHint(i18n.T("Uninstall"), "", func(ctx context.Context) error { return a.h.UninstallDevice(ctx, id) }, nil)
	}
}

func (a *app) emergencyOffAll() {
	if a.confirm(i18n.T("EMERGENCY OFF for ALL PCs? All restrictions are lifted until you switch each PC on again.")) {
		a.doHint(i18n.T("Emergency off"), "", func(ctx context.Context) error { return a.h.EmergencyOffAll(ctx, true) }, nil)
	}
}

func (a *app) uninstallAll() {
	var names []string
	for _, c := range a.prev {
		for _, d := range c.Devices {
			if !d.SSH { // nothing is installed on the others
				names = append(names, d.Name+" ("+c.Name+")")
			}
		}
	}
	if len(names) == 0 {
		qt.QMessageBox_Information(a.win.QWidget, title, i18n.T("No managed PC is registered."))
		return
	}
	if a.confirm(i18n.T("Uninstall Hearthguard from ALL managed PCs?\n\n") + strings.Join(names, "\n") + uninstallNote) {
		a.doHint(i18n.T("Uninstall all"), "", a.h.UninstallAll, nil)
	}
}

func (a *app) stillManaged() string {
	if s := a.h.StillManaged(); s != "" {
		return "\n\n" + s
	}
	return ""
}

func (a *app) removeDevice(id, name string) {
	remove := func(ctx context.Context) error { return a.h.RemoveDevice(ctx, id, false) }
	if d, _, ok := a.find(id); ok && d.SSH {
		rights := i18n.T("Also take back the full rights of this PC there (recommended)")
		if d.Local {
			rights = i18n.T("Also end installing without a password (recommended)")
		}
		takeBack := qt.NewQCheckBox3(rights)
		takeBack.SetChecked(true)
		if !a.dialog(i18n.T("Remove device"), qt.QDialogButtonBox__Ok|qt.QDialogButtonBox__Cancel, func(_ *qt.QDialog, lay *qt.QVBoxLayout) {
			l := plainLabel()
			text := fmt.Sprintf(i18n.T("Remove %s from the list?\n\nWith the tick, this PC's key no longer opens root's account there, and the helper for updates is deleted. The key stays in the account \"%s\", so that you do not lock yourself out. To end that as well, delete its line there in ~/.ssh/authorized_keys."), name, d.Admin) + a.stillManaged()
			if d.Local {
				text = fmt.Sprintf(i18n.T("Remove %s from the list?\n\nWith the tick, updates and programs need your password again on this PC."), name)
			}
			l.SetText(text)
			l.SetMinimumSize2(480, l.HeightForWidth(480))
			lay.AddWidget(l.QWidget)
			lay.AddWidget(takeBack.QWidget)
		}) {
			return
		}
		if takeBack.IsChecked() {
			remove = func(ctx context.Context) error { return a.h.RemoveAndTakeBack(ctx, id) }
		}
	} else if !a.confirm(name + i18n.T(": remove this device? The managed PC is released (no more rules).")) {
		return
	}
	a.do(i18n.T("Remove device"), remove, func(err error) {
		anyway := i18n.T("\n\nRemove it anyway? The managed PC then keeps enforcing the ") + i18n.T("last rules until Hearthguard is uninstalled there.")
		if d, _, ok := a.find(id); ok && d.SSH {
			anyway = "\n\n" + i18n.T("Remove it anyway? The PC then keeps what could not be undone: daily backups with the password of the backup server, and this PC's full rights. This command there takes the rights back:") + "\n" + protocol.RemoveUpdater
		}
		if a.confirm(err.Error() + anyway) {
			a.do(i18n.T("Remove device"), func(ctx context.Context) error { return a.h.RemoveDevice(ctx, id, true) }, nil)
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

// askName asks for a name; false = cancelled.
func askName(question, old string) (string, bool) {
	var ok bool
	n := qt.QInputDialog_GetText4(qt.QApplication_ActiveWindow(), title, question, qt.QLineEdit__Normal, old, &ok)
	return n, ok
}

// form: dialog with input fields and OK/Cancel.
func (a *app) form(caption string, fill func(f *qt.QFormLayout)) bool {
	return a.dialog(caption, qt.QDialogButtonBox__Ok|qt.QDialogButtonBox__Cancel, func(_ *qt.QDialog, lay *qt.QVBoxLayout) {
		f := qt.NewQFormLayout2()
		fill(f)
		lay.AddLayout(f.QLayout)
	})
}

func formHint(f *qt.QFormLayout, text string) {
	l := plainLabel()
	l.SetStyleSheet(gray)
	l.SetText(text)
	l.SetMinimumSize2(480, l.HeightForWidth(480)) // otherwise long texts are cut off
	f.AddRowWithWidget(l.QWidget)
}

func minutesBox(val int) *qt.QSpinBox {
	sp := qt.NewQSpinBox2()
	sp.SetRange(0, 24*60)
	sp.SetSingleStep(15)
	sp.SetSuffix(i18n.T(" min"))
	sp.SetValue(val)
	return sp
}

func addGroupText() string {
	if parent.ScreenTimeEnabled {
		return i18n.T("Add child / office")
	}
	return i18n.T("Add group")
}

// addGroupDialog asks: at home (a child with screen time) or in the office (no time rules)?
func (a *app) addGroupDialog(office bool) {
	if !a.h.ScreenTime { // only a name
		if name, ok := askName(i18n.T("Name of the group, e.g. Family:"), ""); ok {
			a.do(addGroupText(), func(context.Context) error { _, err := a.h.AddOffice(name); return err }, nil)
		}
		return
	}
	name := qt.NewQLineEdit2()
	home, work := qt.NewQRadioButton3(i18n.T("At home – screen time for children")), qt.NewQRadioButton3(i18n.T("In the office – no time limits"))
	limit := minutesBox(90)
	note := qt.NewQLabel3(i18n.T("In the office no usage times are recorded. Locking down, shutting down, console and overview work as usual."))
	note.SetWordWrap(true)
	show := func(isOffice bool) {
		limit.SetEnabled(!isOffice)
		note.SetVisible(isOffice)
		name.SetPlaceholderText(map[bool]string{true: i18n.T("e.g. Accounting"), false: i18n.T("e.g. Mia")}[isOffice])
	}
	work.OnToggled(show)
	home.SetChecked(!office)
	work.SetChecked(office)
	show(office)
	if !a.form(i18n.T("Add child / office"), func(f *qt.QFormLayout) {
		f.AddRow3(i18n.T("Where?"), home.QWidget)
		f.AddRow3("", work.QWidget)
		f.AddRow3("Name:", name.QWidget)
		f.AddRow3(i18n.T("Screen time per day:"), limit.QWidget)
		f.AddRowWithWidget(note.QWidget)
	}) {
		return
	}
	n, m, isOffice := name.Text(), limit.Value(), work.IsChecked()
	a.do(i18n.T("Add child / office"), func(context.Context) error {
		if isOffice {
			_, err := a.h.AddOffice(n)
			return err
		}
		_, err := a.h.AddChild(n, m)
		return err
	}, nil)
}

func (a *app) rulesDialog(id string) {
	c, ok := a.child(id)
	if !ok {
		return
	}
	limit := minutesBox(c.Rules.LimitSeconds / 60)
	window := qt.NewQCheckBox3(i18n.T("Only within this time window"))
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
	if !a.form(i18n.T("Rules for ")+c.Name, func(f *qt.QFormLayout) {
		f.AddRow3(i18n.T("Screen time per day:"), limit.QWidget)
		f.AddRowWithWidget(window.QWidget)
		f.AddRow3(i18n.T("Allowed from:"), from.QWidget)
		f.AddRow3(i18n.T("Allowed until:"), until.QWidget)
	}) {
		return
	}
	m, fromS, untilS := limit.Value(), "", ""
	if window.IsChecked() {
		fromS, untilS = from.Time().ToStringWithFormat("HH:mm"), until.Time().ToStringWithFormat("HH:mm")
	}
	a.do(i18n.T("Save rules"), func(ctx context.Context) error { return a.h.SetRules(ctx, id, m, fromS, untilS) }, nil)
}

func (a *app) addDeviceDialog() {
	children := a.prev
	if len(children) == 0 {
		qt.QMessageBox_Information(a.win.QWidget, title, i18n.T("Please add a child or an office first."))
		return
	}
	host := qt.NewQLineEdit2()
	host.SetPlaceholderText(i18n.T("Host name or IP, e.g. 192.168.1.50"))
	combo := qt.NewQComboBox2()
	for _, c := range children {
		combo.AddItem(c.Name)
	}
	if !a.form(i18n.T("Add device"), func(f *qt.QFormLayout) {
		hint := qt.NewQLabel3(i18n.T("The managed PC must already be set up (see \"Set up PC\")."))
		hint.SetWordWrap(true)
		f.AddRowWithWidget(hint.QWidget)
		f.AddRow3(i18n.T("Address:"), host.QWidget)
		f.AddRow3(i18n.T("Belongs to:"), combo.QWidget)
	}) {
		return
	}
	h, id := host.Text(), children[max(combo.CurrentIndex(), 0)].ID
	a.do(i18n.T("Add device"), func(ctx context.Context) error { return a.h.AddDevice(ctx, h, id) }, nil)
}

// installDialog sets up a managed PC over SSH (copy the agent, run "setup" with sudo) and
// then assigns it to the child.
func (a *app) installDialog() {
	children := a.prev
	if len(children) == 0 {
		qt.QMessageBox_Information(a.win.QWidget, title, i18n.T("Please add a child or an office first."))
		return
	}
	host, admin, pass, child := qt.NewQLineEdit2(), qt.NewQLineEdit2(), qt.NewQLineEdit2(), qt.NewQLineEdit2()
	host.SetPlaceholderText(i18n.T("Host name or IP, e.g. 192.168.1.50"))
	admin.SetText(os.Getenv("USER")) // exactly like this, upper/lower case matters
	admin.SetPlaceholderText(i18n.T("Your account on the managed PC (with sudo rights)"))
	pass.SetEchoMode(qt.QLineEdit__Password)
	pass.SetPlaceholderText(i18n.T("is not stored"))
	child.SetPlaceholderText(i18n.T("User name on that PC, e.g. mia"))
	combo := qt.NewQComboBox2()
	for _, c := range children {
		combo.AddItem(c.Name)
	}
	lock := qt.NewQCheckBox3(i18n.T("Block installing software and system settings (recommended)"))
	lock.SetChecked(true)
	lock.SetToolTip(i18n.T("Installing software, system services, clock, firewall and admin programs then need the password\nof an admin. Wi-Fi, shutting down, USB sticks and sound stay allowed.\nSelf-installed Flatpaks (possible without admin) are closed when they start."))
	rmAdmin := qt.NewQCheckBox3(i18n.T("Remove admin rights from the managed account"))
	rmAdmin.SetChecked(true)
	rmAdmin.SetToolTip(i18n.T("Admins are never locked, so rules only apply to accounts without admin rights.\nHappens only if there is another admin account on the managed PC (e.g. yours)."))
	grub1, grub2 := qt.NewQLineEdit2(), qt.NewQLineEdit2()
	for _, g := range []*qt.QLineEdit{grub1, grub2} {
		g.SetEchoMode(qt.QLineEdit__Password)
	}
	grub1.SetPlaceholderText(i18n.T("leave empty = do not change"))
	grub1.SetToolTip(i18n.T("Protects the boot menu: starting needs no password, but editing entries (and thereby\n") +
		i18n.T("bypassing Hearthguard) does. Keep it safe – it can only be reset at the managed PC."))
	grub2.SetPlaceholderText(i18n.T("Repeat the boot menu password"))
	manual := false
	if !a.form(i18n.T("Set up PC"), func(f *qt.QFormLayout) {
		hint := qt.NewQLabel3(i18n.T("Hearthguard is copied to the managed PC over SSH and set up there. ") +
			i18n.T("SSH must be enabled on the managed PC – run this once in a terminal there:<br>") +
			"<code>sudo systemctl enable --now sshd</code>")
		hint.SetWordWrap(true)
		f.AddRowWithWidget(hint.QWidget)
		f.AddRow3(i18n.T("Address:"), host.QWidget)
		f.AddRow3(i18n.T("Admin account:"), admin.QWidget)
		f.AddRow3(i18n.T("Password:"), pass.QWidget)
		f.AddRow3(i18n.T("Managed account:"), child.QWidget)
		f.AddRow3(i18n.T("Belongs to:"), combo.QWidget)
		f.AddRowWithWidget(lock.QWidget)
		f.AddRowWithWidget(rmAdmin.QWidget)
		f.AddRow3(i18n.T("Boot menu password:"), grub1.QWidget)
		f.AddRow3("", grub2.QWidget)
		f.AddRowWithWidget(button("", i18n.T("Set up without SSH (show command) …"), "", func() {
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
		qt.QMessageBox_Warning(a.win.QWidget, title, i18n.T("The two boot menu passwords do not match."))
		return
	}
	askpass, _ := os.Executable()
	o := parent.InstallOptions{Host: host.Text(), Admin: admin.Text(), ChildUser: child.Text(),
		Password: pass.Text(), AskPass: askpass, Lockdown: lock.IsChecked(), RemoveAdmin: rmAdmin.IsChecked(),
		GrubPassword: grub1.Text()}
	id := children[max(combo.CurrentIndex(), 0)].ID
	a.doHint(i18n.T("Set up PC"), "", func(ctx context.Context) error {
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
			return fmt.Errorf(i18n.T("set up, but assigning it failed (do it later with \"Add device\"): %w"), err)
		}
		a.h.SetAdminForHost(o.Host, o.Admin) // for the console
		mainthread.Start(func() {
			qt.QMessageBox_Information(a.win.QWidget, title, plain(i18n.T("PC set up and assigned.\n\n")+out))
		})
		return nil
	}, nil)
}

func (a *app) setupDialog() {
	key, err := parent.CreateKey(context.Background())
	if err != nil {
		qt.QMessageBox_Critical(a.win.QWidget, title, plain(err.Error()))
		return
	}
	cmd := i18n.T("sudo ./hearthguard-agent setup -lock -remove-admin -user ACCOUNT -key '") + key + "'"
	a.dialog(i18n.T("Set up PC"), qt.QDialogButtonBox__Close, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
		dlg.Resize(640, 360)
		text := qt.NewQLabel3(i18n.T("<p><b>Once on every managed PC:</b></p><ol>") +
			i18n.T("<li>The person at the PC needs their own account <b>without</b> administrator rights.</li>") +
			i18n.T("<li>Copy the program <code>hearthguard-agent</code> to the managed PC (e.g. on a USB stick).</li>") +
			i18n.T("<li>Run this command in a terminal in that folder – replace <code>ACCOUNT</code> with the ") +
			i18n.T("user name of that account:</li></ol>"))
		text.SetWordWrap(true)
		lay.AddWidget(text.QWidget)
		box := qt.NewQPlainTextEdit3(cmd)
		box.SetReadOnly(true)
		lay.AddWidget(box.QWidget)
		after := qt.NewQLabel3(i18n.T("The command sets up the service and allows this PC to run <b>only</b> ") +
			i18n.T("Hearthguard commands over SSH – no login, no command line. Then use \"Add device\" here."))
		after.SetWordWrap(true)
		lay.AddWidget(after.QWidget)
		var copyBtn *qt.QPushButton
		copyBtn = button("edit-copy", i18n.T("Copy command"), "", func() {
			qt.QGuiApplication_Clipboard().SetText(cmd)
			copyBtn.SetText(i18n.T("Copied ✓"))
		})
		lay.AddWidget(copyBtn.QWidget)
	})
}
