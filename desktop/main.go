// hearthguard-app: Eltern-App (Qt) mit Symbol in der Kontrollleiste.
// Nutzt denselben Kern wie das Kommandozeilen-Programm (internal/parent,
// internal/view).
package main

import (
	"cmp"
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
	actionTime   = 2 * time.Minute // reicht auch fürs Einrichten (Agent übertragen)
)

// Alle Felder werden nur im Qt-Hauptthread benutzt (Hintergrundarbeit meldet
// sich über mainthread.Start zurück).
type app struct {
	h        *parent.Household
	win      *qt.QMainWindow
	scroll   *qt.QScrollArea
	tray     *qt.QSystemTrayIcon
	retry    *qt.QTimer // holt einen aufgeschobenen Neuaufbau nach
	lockIcon *qt.QIcon
	openIcon *qt.QIcon
	cards    map[string]*card
	layout   string // view.Layout des aufgebauten Inhalts
	prev     []parent.ChildView
	syncing  bool
	polling  bool            // Auslastung wird gerade abgefragt
	expanded map[string]bool // Geräte mit aufgeklappter Auslastung
	trayHint bool            // Hinweis „läuft im Hintergrund weiter“ schon gezeigt
	shot     string          // nur für Tests: Fensterbild nach dem ersten Abgleich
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

// loadRow: eine Zeile der Auslastung (Prozessor, Grafikkarte, …).
type loadRow struct {
	box   *qt.QWidget
	label *qt.QLabel
	bar   *qt.QProgressBar
}

const loadPoll = 3 * time.Second // Abfrage bei aufgeklappter Auslastung

func main() {
	if parent.AskPassMain() { // von ssh als Passwortabfrage gestartet
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "cli" {
		// Kommandozeile im AppImage: „Hearthguard-x86_64.AppImage cli status“
		exe, _ := os.Executable()
		cli := filepath.Join(filepath.Dir(exe), "hearthguard")
		fmt.Fprintln(os.Stderr, "hearthguard:", syscall.Exec(cli, append([]string{cli}, os.Args[2:]...), os.Environ()))
		os.Exit(1)
	}
	hidden := flag.Bool("versteckt", false, "nur im Hintergrund starten (Symbol in der Kontrollleiste), z. B. für den Autostart")
	flag.Parse()
	qt.NewQApplication(os.Args)
	qt.QGuiApplication_SetQuitOnLastWindowClosed(false)
	qt.QCoreApplication_SetApplicationName("hearthguard")
	qt.QGuiApplication_SetApplicationDisplayName(title)

	h, err := parent.OpenDefault(os.Getenv("HEARTHGUARD_TZ"), parent.SSH{})
	if err != nil {
		qt.QMessageBox_Critical(nil, title, "Haushalt kann nicht geöffnet werden:\n"+err.Error())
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

	tb := a.win.AddToolBarWithTitle("Aktionen")
	tb.SetToolButtonStyle(qt.ToolButtonTextBesideIcon)
	tb.SetMovable(false)
	for _, t := range []struct {
		text, icon string
		fn         func()
	}{
		{"Aktualisieren", "view-refresh", a.syncNow},
		{"Kind hinzufügen", "list-add-user", a.addChildDialog},
		{"Gerät hinzufügen", "list-add", a.addDeviceDialog},
		{"Kinder-PC einrichten", "network-connect", a.installDialog},
		{"Alle deinstallieren", "edit-delete", a.uninstallAll},
	} {
		tb.AddAction2(qt.QIcon_FromTheme(t.icon), t.text).OnTriggered(t.fn)
	}

	a.scroll = qt.NewQScrollArea2()
	a.scroll.SetWidgetResizable(true)
	a.win.SetCentralWidget(a.scroll.QWidget)

	a.retry = qt.NewQTimer2(a.win.QObject)
	a.retry.SetSingleShot(true)
	a.retry.OnTimeout(a.render)

	// Fenster schließen = in die Kontrollleiste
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
			a.tray.ShowMessage2(title, "Hearthguard läuft im Hintergrund weiter. Beenden über das Symbol in der Kontrollleiste.")
		}
	})

	menu := qt.NewQMenu(a.win.QWidget)
	menu.AddActionWithText("Öffnen").OnTriggered(a.showWindow)
	menu.AddActionWithText("Aktualisieren").OnTriggered(a.syncNow)
	auto := menu.AddActionWithText("Bei der Anmeldung starten")
	auto.SetCheckable(true)
	auto.SetChecked(parent.Autostart())
	auto.OnTriggeredWithChecked(func(on bool) {
		if err := parent.SetAutostart(on); err != nil {
			auto.SetChecked(parent.Autostart())
			qt.QMessageBox_Warning(a.win.QWidget, title, plain("Autostart: "+err.Error()))
		}
	})
	menu.AddSeparator()
	menu.AddActionWithText("Beenden").OnTriggered(qt.QCoreApplication_Quit)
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

// ── Hintergrundarbeit ──

// syncNow gleicht alle Geräte im Hintergrund ab (nie zweimal gleichzeitig).
// Spielnamen werden danach gesucht, ohne die Anzeige aufzuhalten.
func (a *app) syncNow() {
	if a.syncing {
		return
	}
	a.syncing = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), actionTime)
		a.h.SyncAll(ctx) // Fehler stehen je Gerät in der Ansicht
		cancel()
		mainthread.Start(func() {
			a.syncing = false
			a.render()
			a.status("Abgeglichen um "+time.Now().Format("15:04:05"), 0)
			if a.shot != "" { // nur für Tests: Bild nach der ersten Auslastungsabfrage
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

// pollLoads fragt die Auslastung der aufgeklappten Geräte ab – nie zweimal
// gleichzeitig, nicht bei verstecktem Fenster. done (darf nil sein) läuft
// danach im Hauptthread, auch wenn es nichts abzufragen gab.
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

// do führt eine Eltern-Aktion im Hintergrund aus (SSH dauert ein paar
// Sekunden) und zeigt danach Ergebnis oder Fehler.
func (a *app) do(what string, fn func(ctx context.Context) error, onErr func(error)) {
	a.doHint(what, "Gespeicherte Regeln erreichen nicht erreichbare Geräte beim nächsten Abgleich.", fn, onErr)
}

// doHint wie do, mit eigenem Hinweis unter einer Fehlermeldung ("" = keiner).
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
				a.status(what+" – erledigt", 5000)
			case onErr != nil:
				onErr(err)
			default:
				a.status(what+" – nicht alles hat geklappt", 5000)
				msg := what + ":\n\n" + err.Error()
				if hint != "" {
					msg += "\n\n" + hint
				}
				qt.QMessageBox_Warning(a.win.QWidget, title, plain(msg))
			}
		})
	}()
}

// ── Anzeige ──

func (a *app) render() {
	children := a.h.Children()
	if key := view.Layout(children); key != a.layout {
		// Neu aufbauen löscht die alten Knöpfe. Solange ein Dialog oder eine
		// Auswahlliste offen ist, kann gerade einer davon „in Benutzung“ sein
		// (der Dialog läuft in dessen Klick-Signal) – dann kurz darauf erneut
		// versuchen; bis dahin werden nur Texte erneuert.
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

// child: letzter angezeigter Stand eines Kindes (ohne die Datei neu zu lesen).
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
		hint := qt.NewQLabel3("<h3>Willkommen bei Hearthguard</h3>" +
			"<p>1. <b>Kind hinzufügen</b> – Name und tägliche Bildschirmzeit.</p>" +
			"<p>2. <b>Kinder-PC einrichten</b> – installiert Hearthguard per SSH auf dem Kinder-PC und ordnet ihn dem Kind zu.</p>" +
			"<p>(<b>Gerät hinzufügen</b> ist nur für PCs, die schon eingerichtet sind.)</p>")
		hint.SetWordWrap(true)
		list.AddWidget(hint.QWidget)
	}
	for _, c := range children {
		list.AddWidget(a.newCard(c).QWidget)
	}
	list.AddStretch()
	if old := a.scroll.TakeWidget(); old != nil {
		old.DeleteLater() // erst löschen, wenn die laufende Ereignisverarbeitung fertig ist
	}
	a.scroll.SetWidget(content)
}

// button: Knopf mit Symbol (falls im Thema vorhanden), Text, Hinweis, Aktion.
func button(icon, text, tip string, fn func()) *qt.QPushButton {
	b := qt.NewQPushButton4(qt.QIcon_FromTheme(icon), text)
	if tip != "" {
		b.SetToolTip(tip)
	}
	b.OnClicked(fn)
	return b
}

// plainLabel: Beschriftung, die Text nie als HTML deutet (Namen von Spielen
// und Geräten kommen von außen).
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
		text, what := fmt.Sprintf("+%d Min", m), fmt.Sprintf("%d Minuten geben", m)
		if m < 0 {
			text, what = fmt.Sprintf("−%d Min", -m), fmt.Sprintf("%d Minuten abziehen", -m)
		}
		buttons.AddWidget(button("", text, "für heute", func() {
			a.do(what, func(ctx context.Context) error { return a.h.AddTime(ctx, id, m) }, nil)
		}).QWidget)
	}
	k.block = button("", "", "", func() { a.toggleBlock(id) })
	buttons.AddWidget(k.block.QWidget)
	buttons.AddWidget(button("configure", "Regeln …", "Tageslimit und erlaubte Uhrzeiten", func() { a.rulesDialog(id) }).QWidget)
	buttons.AddWidget(button("application-x-executable", "Programme …",
		"freigegebene Programme ansehen und Freigaben zurücknehmen", func() { a.approvalsDialog(id) }).QWidget)
	k.remove = button("edit-delete", "Entfernen", "Kind entfernen (erst alle Geräte entfernen)", func() {
		if a.confirm("Kind „" + name + "“ entfernen?") {
			a.do("Kind entfernen", func(context.Context) error { return a.h.RemoveChild(id) }, nil)
		}
	})
	buttons.AddStretch()
	buttons.AddWidget(k.remove.QWidget)
	lay.AddLayout(buttons.QLayout)
	if len(c.Requests) > 0 {
		lay.AddWidget(a.requestsBox(c).QWidget)
	}

	if len(c.Devices) == 0 {
		lay.AddWidget(qt.NewQLabel3("<i>Noch kein Gerät – über „Gerät hinzufügen“ zuordnen.</i>").QWidget)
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

	r.combo.AddItems([]string{"sofort", "in 5 Min", "in 15 Min", "in 30 Min", "in 60 Min"})
	minutes := []int{0, 5, 15, 30, 60}
	r.offBtn = button("system-shutdown", "Ausschalten", "", func() {
		m := minutes[max(r.combo.CurrentIndex(), 0)]
		q := fmt.Sprintf("%s in %d Minuten ausschalten?", name, m)
		if m == 0 {
			q = name + " jetzt ausschalten? Nicht gespeicherte Spielstände gehen verloren."
		}
		if a.confirm(q) {
			a.do("Ausschalten planen", func(ctx context.Context) error { return a.h.Shutdown(ctx, id, m) }, nil)
		}
	})
	r.cancelBtn = button("", "Abbrechen", "", func() {
		a.do("Ausschalten abbrechen", func(ctx context.Context) error { return a.h.CancelShutdown(ctx, id) }, nil)
	})
	rm := button("edit-delete", "Entfernen", "Gerät entfernen (der Kinder-PC wird dabei freigegeben)",
		func() { a.removeDevice(id, name) })
	uninstall := button("edit-delete", "Deinstallieren", "Hearthguard ganz von diesem PC entfernen",
		func() { a.uninstallDevice(id, name) })
	console := button("utilities-terminal", "Konsole", "Terminal mit SSH zum Admin-Konto dieses PCs öffnen "+
		"(z. B. um dort etwas zu installieren)", func() { a.openConsole(id, name) })
	for _, w := range []*qt.QWidget{r.off.QWidget, r.combo.QWidget, r.offBtn.QWidget, r.cancelBtn.QWidget, console.QWidget, rm.QWidget, uninstall.QWidget} {
		top.AddWidget(w)
	}
	lay.AddWidget(r.line.QWidget)
	lay.AddWidget(r.warn.QWidget)
	lay.AddLayout(top.QLayout)

	// Auslastung zum Aufklappen
	r.loadBtn = qt.NewQPushButton3("")
	r.loadBtn.SetCheckable(true)
	if a.shot != "" {
		a.expanded[id] = true // Testbild zeigt die Auslastung
	}
	r.loadBtn.SetChecked(a.expanded[id])
	r.loadBtn.SetToolTip("Prozessor, Grafikkarte und Speicher dieses PCs anzeigen")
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
		r.loadBtn.SetText(map[bool]string{true: "Auslastung ▾", false: "Auslastung ▸"}[on])
	}
	show(a.expanded[id])
	r.loadBtn.OnToggled(func(on bool) {
		a.expanded[id] = on
		show(on)
		if on {
			a.pollLoads(nil)
		}
	})
	top.InsertWidget(0, r.loadBtn.QWidget) // links in der Knopfzeile
	lay.AddWidget(r.loadPanel)
	return frame
}

func (a *app) update(k *card, c parent.ChildView) {
	if k == nil {
		return // Neuaufbau steht noch aus
	}
	s := view.Child(c)
	k.headline.SetText(fmt.Sprintf(`<span style="font-size:15pt; font-weight:bold; color:%s">%s</span>`,
		s.Kind.Color(), html.EscapeString(s.Headline)))
	k.detail.SetText(s.Detail)
	limit := max(s.LimitMin, 1)
	k.bar.SetRange(0, limit)
	k.bar.SetValue(min(s.UsedMin, limit))
	k.bar.SetFormat(fmt.Sprintf("%d von %d Min", s.UsedMin, s.LimitMin))
	k.games.SetText(s.Games)
	k.games.SetVisible(s.Games != "")
	if c.Blocked {
		k.block.SetText("Wieder freigeben")
		k.block.SetIcon(a.openIcon)
	} else {
		k.block.SetText("Jetzt sperren")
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
		r.line.SetToolTip(plain(ds.Error)) // Einzelheiten beim Darüberfahren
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
			bars = []view.LoadBar{{Label: "nicht verfügbar", Text: "PC nicht erreichbar oder Agent zu alt"}}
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

// ── Aktionen mit Rückfrage ──

// plain: Text, der in Dialogen und Hinweisen nie als HTML gedeutet wird (er
// enthält Gerätenamen und Fehlermeldungen von außen). Qt rät sonst anhand des
// Inhalts; „<qt>“ erzwingt die HTML-Darstellung, alles Übrige ist maskiert.
func plain(s string) string {
	if s == "" {
		return ""
	}
	return "<qt>" + strings.ReplaceAll(html.EscapeString(s), "\n", "<br>") + "</qt>"
}

// confirm fragt mit Ja/Nein nach.
func (a *app) confirm(question string) bool {
	return qt.QMessageBox_Question(a.win.QWidget, title, plain(question)) == qt.QMessageBox__Yes
}

func (a *app) toggleBlock(id string) {
	c, ok := a.child(id)
	switch {
	case !ok:
	case c.Blocked:
		a.do("Freigeben", func(ctx context.Context) error { return a.h.Unblock(ctx, id) }, nil)
	case a.confirm(c.Name + " für den Rest des Tages sperren? Das Kind wird sofort abgemeldet."):
		a.do("Sperren", func(ctx context.Context) error { return a.h.Block(ctx, id) }, nil)
	}
}

// openConsole öffnet ein Terminal mit SSH zum Admin-Konto des Kinder-PCs.
// Das Admin-Konto wird beim ersten Mal erfragt und gemerkt.
func (a *app) openConsole(id, name string) {
	argv, err := a.h.ConsoleCommand(id)
	if errors.Is(err, parent.ErrNoAdmin) {
		var ok bool
		admin := qt.QInputDialog_GetText4(a.win.QWidget, title, "Admin-Konto auf "+name+
			" (dasselbe wie beim Einrichten):", qt.QLineEdit__Normal, "", &ok)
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
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // eigenständiges Fenster
		if err = cmd.Start(); err == nil {
			go cmd.Wait()
			a.status("Konsole zu "+name+" geöffnet – Passwort im Terminal eingeben", 8000)
			return
		}
	}
	qt.QMessageBox_Warning(a.win.QWidget, title, plain("Konsole öffnen: "+err.Error()))
}

const uninstallNote = "\n\nAlle Sperren, der Dienst und der Zugang dieser App werden dort gelöscht. " +
	"SSH bleibt an, und entzogene Admin-Rechte des Kinderkontos bleiben entzogen. " +
	"Ein Startmenü-Passwort, das vor Version 0.6.0 gesetzt wurde, bleibt ebenfalls."

func (a *app) uninstallDevice(id, name string) {
	if a.confirm("Hearthguard von " + name + " deinstallieren?" + uninstallNote) {
		a.doHint("Deinstallieren", "", func(ctx context.Context) error { return a.h.UninstallDevice(ctx, id) }, nil)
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
		qt.QMessageBox_Information(a.win.QWidget, title, "Es ist kein Kinder-PC eingetragen.")
		return
	}
	if a.confirm("Hearthguard von ALLEN Kinder-PCs deinstallieren?\n\n" + strings.Join(names, "\n") + uninstallNote) {
		a.doHint("Alle deinstallieren", "", a.h.UninstallAll, nil)
	}
}

func (a *app) removeDevice(id, name string) {
	if !a.confirm(name + " entfernen? Der Kinder-PC wird dabei freigegeben (keine Regeln mehr).") {
		return
	}
	a.do("Gerät entfernen", func(ctx context.Context) error { return a.h.RemoveDevice(ctx, id, false) }, func(err error) {
		if a.confirm(err.Error() + "\n\nTrotzdem entfernen? Der Kinder-PC sperrt dann weiter nach den " +
			"letzten Regeln, bis Hearthguard dort deinstalliert wird.") {
			a.do("Gerät entfernen", func(ctx context.Context) error { return a.h.RemoveDevice(ctx, id, true) }, nil)
		}
	})
}

// ── Dialoge ──

// dialog zeigt ein Fenster mit den Knöpfen buttons; fill füllt den Inhalt.
// true = mit OK bestätigt.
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

// form: Dialog mit Eingabefeldern und OK/Abbrechen.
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
	sp.SetSuffix(" Min")
	sp.SetValue(val)
	return sp
}

func (a *app) addChildDialog() {
	name := qt.NewQLineEdit2()
	name.SetPlaceholderText("z. B. Mia")
	limit := minutesBox(90)
	if !a.form("Kind hinzufügen", func(f *qt.QFormLayout) {
		f.AddRow3("Name:", name.QWidget)
		f.AddRow3("Bildschirmzeit pro Tag:", limit.QWidget)
	}) {
		return
	}
	n, m := name.Text(), limit.Value()
	a.do("Kind anlegen", func(context.Context) error { _, err := a.h.AddChild(n, m); return err }, nil)
}

// requestsBox: gesperrte Programmstarts des Kindes mit Erlauben/Ablehnen.
func (a *app) requestsBox(c parent.ChildView) *qt.QGroupBox {
	box := qt.NewQGroupBox3("Gesperrte Programme – " + c.Name + " fragt")
	box.SetStyleSheet("QGroupBox { font-weight: normal; }")
	lay := qt.NewQVBoxLayout(box.QWidget)
	id, now := c.ID, time.Now()
	for _, r := range c.Requests {
		row := qt.NewQHBoxLayout2()
		text := plainLabel()
		text.SetText(fmt.Sprintf("%s – %s · %d× · %s auf %s", r.Name, r.Reason, r.Count,
			parent.RequestAge(r.At.Local(), now), strings.Join(r.Devices, ", ")))
		text.SetToolTip(plain(r.Path))
		row.AddWidget2(text.QWidget, 1)
		key, name := r.Key(), r.Name // voller Schlüssel – die kurze Kennung könnte zwei treffen
		allow := button("dialog-ok-apply", "Erlauben", "genau diese Datei auf allen PCs von "+c.Name+" erlauben", func() {
			if a.confirm("„" + name + "“ für " + c.Name + " erlauben?\n\nNur erlauben, wenn Sie wissen, was das Programm ist. " +
				"Die Freigabe gilt für genau diese Datei – eine neue Version fragt erneut.") {
				a.do("Programm erlauben", func(ctx context.Context) error { return a.h.AllowExec(ctx, id, key) }, nil)
			}
		})
		allow.SetEnabled(r.CanAllow())
		if !r.CanAllow() {
			allow.SetToolTip("lässt sich nicht freigeben")
		}
		deny := button("dialog-cancel", "Ablehnen", "bleibt gesperrt, Anfrage verschwindet", func() {
			a.do("Anfrage ablehnen", func(ctx context.Context) error { return a.h.DismissExec(ctx, id, key) }, nil)
		})
		row.AddWidget(allow.QWidget)
		row.AddWidget(deny.QWidget)
		lay.AddLayout(row.QLayout)
	}
	return box
}

// approvalsDialog: freigegebene Programme eines Kindes, mit „Entziehen“.
func (a *app) approvalsDialog(id string) {
	c, ok := a.child(id)
	if !ok {
		return
	}
	a.dialog("Freigegebene Programme – "+c.Name, qt.QDialogButtonBox__Close, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
		dlg.Resize(520, 200)
		intro := qt.NewQLabel3("Abgeriegelt darf " + html.EscapeString(c.Name) + " nur vom Admin installierte Programme starten. " +
			"Hier stehen die Ausnahmen, die Sie erlaubt haben. Gesperrte Starts erscheinen als Anfrage in der Übersicht " +
			"(oder per Kommandozeile: <tt>hearthguard anfragen</tt>).")
		intro.SetWordWrap(true)
		lay.AddWidget(intro.QWidget)
		if len(c.Approvals) == 0 {
			lay.AddWidget(qt.NewQLabel3("<i>Noch keine Freigaben.</i>").QWidget)
		}
		for _, ap := range c.Approvals {
			row := qt.NewQHBoxLayout2()
			name := plainLabel()
			name.SetText(cmp.Or(ap.Name, ap.SHA256))
			name.SetToolTip("Prüfsumme " + ap.SHA256)
			row.AddWidget2(name.QWidget, 1)
			key, label := ap.SHA256, cmp.Or(ap.Name, ap.ID)
			row.AddWidget(button("edit-delete", "Entziehen", "", func() {
				if a.confirm("Freigabe für „" + label + "“ zurücknehmen?") {
					dlg.Accept()
					a.do("Freigabe entziehen", func(ctx context.Context) error { return a.h.RevokeExec(ctx, id, key) }, nil)
				}
			}).QWidget)
			lay.AddLayout(row.QLayout)
		}
	})
}

func (a *app) rulesDialog(id string) {
	c, ok := a.child(id)
	if !ok {
		return
	}
	limit := minutesBox(c.Rules.LimitSeconds / 60)
	window := qt.NewQCheckBox3("Nur in diesem Zeitfenster")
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
	if !a.form("Regeln für "+c.Name, func(f *qt.QFormLayout) {
		f.AddRow3("Bildschirmzeit pro Tag:", limit.QWidget)
		f.AddRowWithWidget(window.QWidget)
		f.AddRow3("Erlaubt ab:", from.QWidget)
		f.AddRow3("Erlaubt bis:", until.QWidget)
	}) {
		return
	}
	m, fromS, untilS := limit.Value(), "", ""
	if window.IsChecked() {
		fromS, untilS = from.Time().ToStringWithFormat("HH:mm"), until.Time().ToStringWithFormat("HH:mm")
	}
	a.do("Regeln speichern", func(ctx context.Context) error { return a.h.SetRules(ctx, id, m, fromS, untilS) }, nil)
}

func (a *app) addDeviceDialog() {
	children := a.prev
	if len(children) == 0 {
		qt.QMessageBox_Information(a.win.QWidget, title, "Bitte zuerst ein Kind hinzufügen.")
		return
	}
	host := qt.NewQLineEdit2()
	host.SetPlaceholderText("Rechnername oder IP, z. B. 192.168.1.50")
	combo := qt.NewQComboBox2()
	for _, c := range children {
		combo.AddItem(c.Name)
	}
	if !a.form("Gerät hinzufügen", func(f *qt.QFormLayout) {
		hint := qt.NewQLabel3("Der Kinder-PC muss schon eingerichtet sein (siehe „Kinder-PC einrichten“).")
		hint.SetWordWrap(true)
		f.AddRowWithWidget(hint.QWidget)
		f.AddRow3("Adresse:", host.QWidget)
		f.AddRow3("Gehört zu:", combo.QWidget)
	}) {
		return
	}
	h, id := host.Text(), children[max(combo.CurrentIndex(), 0)].ID
	a.do("Gerät hinzufügen", func(ctx context.Context) error { return a.h.AddDevice(ctx, h, id) }, nil)
}

// installDialog richtet einen Kinder-PC per SSH ein (Agent hinüberschieben,
// „setup“ mit sudo) und ordnet ihn danach dem Kind zu.
func (a *app) installDialog() {
	children := a.prev
	if len(children) == 0 {
		qt.QMessageBox_Information(a.win.QWidget, title, "Bitte zuerst ein Kind hinzufügen.")
		return
	}
	host, admin, pass, child := qt.NewQLineEdit2(), qt.NewQLineEdit2(), qt.NewQLineEdit2(), qt.NewQLineEdit2()
	host.SetPlaceholderText("Rechnername oder IP, z. B. 192.168.1.50")
	admin.SetText(os.Getenv("USER")) // genau so, Groß-/Kleinschreibung zählt
	admin.SetPlaceholderText("Ihr Konto auf dem Kinder-PC (mit sudo-Rechten)")
	pass.SetEchoMode(qt.QLineEdit__Password)
	pass.SetPlaceholderText("wird nicht gespeichert")
	child.SetPlaceholderText("Benutzername des Kindes, z. B. mia")
	combo := qt.NewQComboBox2()
	for _, c := range children {
		combo.AddItem(c.Name)
	}
	lock := qt.NewQCheckBox3("Installieren und Systemeinstellungen sperren (empfohlen)")
	lock.SetChecked(true)
	lock.SetToolTip("Kind darf nichts installieren, keine Systemdienste, Uhrzeit oder Firewall ändern und keine\n" +
		"Admin-Programme starten. WLAN, Ausschalten, USB-Sticks und Ton bleiben erlaubt.\n" +
		"Selbst installierte Flatpaks (ohne Admin möglich) werden beim Start beendet.")
	rmAdmin := qt.NewQCheckBox3("Admin-Rechte des Kinderkontos entfernen")
	rmAdmin.SetChecked(true)
	rmAdmin.SetToolTip("Nur wenn es auf dem Kinder-PC noch ein anderes Admin-Konto gibt (z. B. Ihres).")
	grub1, grub2 := qt.NewQLineEdit2(), qt.NewQLineEdit2()
	for _, g := range []*qt.QLineEdit{grub1, grub2} {
		g.SetEchoMode(qt.QLineEdit__Password)
	}
	grub1.SetPlaceholderText("leer lassen = nicht ändern")
	grub1.SetToolTip("Schützt das Startmenü: Starten geht ohne Passwort, Einträge ändern (und damit\n" +
		"Hearthguard umgehen) nur mit diesem Passwort. Gut aufheben – es lässt sich nur am Kinder-PC zurücksetzen.")
	grub2.SetPlaceholderText("Startmenü-Passwort wiederholen")
	manual := false
	if !a.form("Kinder-PC einrichten", func(f *qt.QFormLayout) {
		hint := qt.NewQLabel3("Hearthguard wird über SSH auf den Kinder-PC übertragen und dort eingerichtet. " +
			"Dafür muss SSH auf dem Kinder-PC eingeschaltet sein – einmalig dort im Terminal:<br>" +
			"<code>sudo systemctl enable --now sshd</code>")
		hint.SetWordWrap(true)
		f.AddRowWithWidget(hint.QWidget)
		f.AddRow3("Adresse:", host.QWidget)
		f.AddRow3("Admin-Konto:", admin.QWidget)
		f.AddRow3("Passwort:", pass.QWidget)
		f.AddRow3("Kinderkonto:", child.QWidget)
		f.AddRow3("Gehört zu:", combo.QWidget)
		f.AddRowWithWidget(lock.QWidget)
		f.AddRowWithWidget(rmAdmin.QWidget)
		f.AddRow3("Startmenü-Passwort:", grub1.QWidget)
		f.AddRow3("", grub2.QWidget)
		f.AddRowWithWidget(button("", "Ohne SSH einrichten (Befehl anzeigen) …", "", func() {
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
		qt.QMessageBox_Warning(a.win.QWidget, title, "Die beiden Startmenü-Passwörter stimmen nicht überein.")
		return
	}
	askpass, _ := os.Executable()
	o := parent.InstallOptions{Host: host.Text(), Admin: admin.Text(), ChildUser: child.Text(),
		Password: pass.Text(), AskPass: askpass, Lockdown: lock.IsChecked(), RemoveAdmin: rmAdmin.IsChecked(),
		GrubPassword: grub1.Text()}
	id := children[max(combo.CurrentIndex(), 0)].ID
	a.doHint("Kinder-PC einrichten", "", func(ctx context.Context) error {
		out, err := parent.Install(ctx, o)
		if err != nil {
			return err
		}
		// der Dienst startet gerade neu – kurz warten, falls er noch nicht antwortet
		for try := 0; ; try++ {
			err = a.h.AddDevice(ctx, o.Host, id)
			if errors.Is(err, parent.ErrPartlySynced) { // zugeordnet; andere Geräte holen später auf
				out += "\n\n" + err.Error()
				err = nil
			}
			if err == nil || try == 4 || ctx.Err() != nil {
				break
			}
			time.Sleep(2 * time.Second)
		}
		if err != nil {
			return fmt.Errorf("eingerichtet, aber Zuordnen fehlgeschlagen (später über „Gerät hinzufügen“): %w", err)
		}
		a.h.SetAdminForHost(o.Host, o.Admin) // für die Konsole
		mainthread.Start(func() {
			qt.QMessageBox_Information(a.win.QWidget, title, plain("Kinder-PC eingerichtet und zugeordnet.\n\n"+out))
		})
		return nil
	}, nil)
}

func (a *app) setupDialog() {
	key, err := parent.PublicKey()
	if err != nil {
		qt.QMessageBox_Information(a.win.QWidget, title, "Für die Verbindung zu den Kinder-PCs braucht dieser PC "+
			"einen SSH-Schlüssel.\n\nIm Terminal anlegen mit:\n  ssh-keygen -t ed25519\n\n(Fragen mit Enter bestätigen.) "+
			"Danach diesen Dialog erneut öffnen.")
		return
	}
	cmd := "sudo ./hearthguard-agent setup -sperren -admin-entfernen -user KINDERKONTO -key '" + key + "'"
	a.dialog("Kinder-PC einrichten", qt.QDialogButtonBox__Close, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
		dlg.Resize(640, 360)
		text := qt.NewQLabel3("<p><b>Einmalig auf jedem Kinder-PC:</b></p><ol>" +
			"<li>Das Kind braucht ein eigenes Konto <b>ohne</b> Administrator-Rechte.</li>" +
			"<li>Das Programm <code>hearthguard-agent</code> auf den Kinder-PC kopieren (z. B. per USB-Stick).</li>" +
			"<li>Dort im Terminal in dessen Ordner diesen Befehl ausführen – <code>KINDERKONTO</code> durch den " +
			"Benutzernamen des Kindes ersetzen:</li></ol>")
		text.SetWordWrap(true)
		lay.AddWidget(text.QWidget)
		box := qt.NewQPlainTextEdit3(cmd)
		box.SetReadOnly(true)
		lay.AddWidget(box.QWidget)
		after := qt.NewQLabel3("Der Befehl richtet den Dienst ein und erlaubt diesem PC per SSH <b>nur</b> " +
			"Hearthguard-Befehle – keine Anmeldung, keine Kommandozeile. Danach hier „Gerät hinzufügen“.")
		after.SetWordWrap(true)
		lay.AddWidget(after.QWidget)
		var copyBtn *qt.QPushButton
		copyBtn = button("edit-copy", "Befehl kopieren", "", func() {
			qt.QGuiApplication_Clipboard().SetText(cmd)
			copyBtn.SetText("Kopiert ✓")
		})
		lay.AddWidget(copyBtn.QWidget)
	})
}
