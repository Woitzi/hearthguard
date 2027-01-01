package main

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	qt "github.com/mappu/miqt/qt6"
)

// How everything looks: calm areas without borders, and white symbols on colored tiles. Light
// or dark follows the setting (theme.go), the colors are always the same.

type theme struct {
	window, side, card, hover, line, track, button, text, muted, link, red, orange, green string
}

var themes = map[bool]theme{ // by dark
	false: {window: "#f4f4f6", side: "#e9e9ed", card: "#ffffff", hover: "#f1f1f4", line: "#e4e4e8", track: "#d9d9df", button: "#ffffff",
		text: "#1d1d1f", muted: "#6e6e74", link: "#0071e3", red: "#d70015", orange: "#b25000", green: "#248a3d"},
	true: {window: "#1c1c1e", side: "#252528", card: "#2a2a2d", hover: "#323236", line: "#3a3a3e", track: "#46464b", button: "#38383c",
		text: "#f5f5f7", muted: "#98989f", link: "#409cff", red: "#ff6961", orange: "#ffb340", green: "#30d158"},
}

const accent = "#0a84ff"

// Colors of the tiles, the same in the light and the dark look.
const (
	tileBlue   = accent
	tileGreen  = "#30b158"
	tileOrange = "#ff9500"
	tileRed    = "#ff453a"
	tilePurple = "#a259e6"
	tileGray   = "#8e8e93"
	tileTeal   = "#2fa8c0"
	tileIndigo = "#5e5ce6"
)

var (
	look  theme
	dark  bool
	gray  string // style of less important texts
	small string // the same, also smaller
)

// systemDark: the setting, otherwise what the desktop says; a palette of our own has to be gone for that.
func systemDark() bool {
	switch cmp.Or(os.Getenv("HEARTHGUARD_THEME"), themeSetting(), portalScheme()) { // the first one is for test pictures
	case themeDark:
		return true
	case themeLight:
		return false
	}
	return qt.QGuiApplication_Palette().ColorWithCr(qt.QPalette__Window).Lightness() < 128
}

func applyLook(isDark bool) {
	dark, look = isDark, themes[isDark]
	gray = "color: " + look.muted + ";"
	small = gray + " font-size: 9pt;"
	clear(pictures)
	clear(icons)

	pal := qt.NewQPalette()
	defer pal.Delete()
	set := func(group qt.QPalette__ColorGroup, color string, roles ...qt.QPalette__ColorRole) {
		c := qt.NewQColor6(color)
		defer c.Delete()
		for _, r := range roles {
			pal.SetColor(group, r, c)
		}
	}
	set(qt.QPalette__All, look.window, qt.QPalette__Window)
	set(qt.QPalette__All, look.card, qt.QPalette__Base, qt.QPalette__ToolTipBase)
	set(qt.QPalette__All, look.hover, qt.QPalette__AlternateBase)
	set(qt.QPalette__All, look.button, qt.QPalette__Button, qt.QPalette__Light)
	set(qt.QPalette__All, look.line, qt.QPalette__Midlight)
	set(qt.QPalette__All, look.track, qt.QPalette__Mid, qt.QPalette__Dark)
	set(qt.QPalette__All, look.text, qt.QPalette__WindowText, qt.QPalette__Text, qt.QPalette__ButtonText, qt.QPalette__ToolTipText)
	set(qt.QPalette__All, look.muted, qt.QPalette__PlaceholderText)
	set(qt.QPalette__Disabled, look.muted, qt.QPalette__WindowText, qt.QPalette__Text, qt.QPalette__ButtonText)
	set(qt.QPalette__All, look.link, qt.QPalette__Link, qt.QPalette__LinkVisited)
	set(qt.QPalette__All, accent, qt.QPalette__Highlight)
	set(qt.QPalette__All, "#ffffff", qt.QPalette__HighlightedText)
	qt.QApplication_SetPalette(pal)
	down, up := arrowFile("down", "m6 9 6 6 6-6"), arrowFile("up", "m6 15 6-6 6 6")
	theApp.SetStyleSheet(strings.NewReplacer("$arrow", down, "$up", up, "$card", look.card, "$hover", look.hover, "$line", look.line, "$track", look.track,
		"$button", look.button, "$text", look.text, "$muted", look.muted, "$accent", accent).Replace(sheet))
}

// arrowFile: a style sheet can only show pictures from files. "" if it cannot be written.
func arrowFile(name, path string) string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	file := filepath.Join(dir, "hearthguard", name+strings.TrimPrefix(look.muted, "#")+".svg")
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="%s" %s stroke="%s" stroke-width="2.4"/></svg>`, path, strokes, look.muted)
	if os.MkdirAll(filepath.Dir(file), 0o700) != nil || os.WriteFile(file, []byte(svg), 0o600) != nil {
		return ""
	}
	return file
}

var theApp *qt.QApplication

// startLook: once, before the first window.
func startLook(app *qt.QApplication) {
	theApp = app
	isDark := systemDark()
	qt.QApplication_SetStyleWithStyle("Fusion") // the others paint over some of the colors
	families := qt.QFontDatabase_Families()
	for _, f := range []string{"Inter", "Inter Variable", "Adwaita Sans"} { // if one is there: made for screens
		if slices.Contains(families, f) {
			font := qt.QApplication_Font()
			font.SetFamily(f)
			qt.QApplication_SetFont(font)
			break
		}
	}
	applyLook(isDark)
}

// followDesktop: the desktop may have switched between light and dark. Everything is built again
// then, so it waits until nobody can lose what they are typing: no other window is open, and no
// page of a PC except its first one.
func (a *app) followDesktop() {
	busy := dialogOpen() || a.page != nil && a.page.section != secHome
	for _, w := range qt.QApplication_TopLevelWidgets() { // only ours have a title, the symbol in the tray can be one, too
		busy = busy || w.IsVisible() && w.WindowTitle() != "" && w.UnsafePointer() != a.win.QWidget.UnsafePointer()
	}
	if busy {
		a.later.Start(1000)
		return
	}
	system := qt.NewQPalette()
	qt.QApplication_SetPalette(system) // back to that of the desktop
	system.Delete()
	was := dark
	applyLook(systemDark())
	if dark == was {
		return
	}
	a.recolor()
	a.fillSidebar()
	a.markSidebar()
	a.reload()
	if p := a.page; p != nil {
		a.openPC(p.id, p.section)
	}
}

const sheet = `
QToolTip { background: $card; color: $text; border: 1px solid $line; padding: 5px; }
QPushButton { background: $button; color: $text; border: 1px solid $line; border-radius: 8px; padding: 6px 14px; }
QPushButton:hover { background: $hover; }
QPushButton:pressed, QPushButton:on { background: $track; }
QPushButton:focus { border-color: $accent; }
QPushButton:default { background: $accent; border-color: $accent; color: white; }
QPushButton:disabled { color: $muted; }
QPushButton:flat { background: transparent; border-color: transparent; padding: 5px 8px; }
QPushButton:flat:hover { background: $track; }
QPushButton:flat:focus { border-color: $accent; }
QPushButton::menu-indicator { image: none; width: 0; }
QLineEdit { background: $card; color: $text; border: 1px solid $line; border-radius: 8px; padding: 6px 9px; }
QPlainTextEdit { background: $card; color: $text; border: 1px solid $line; border-radius: 10px; padding: 6px; }
QLineEdit:focus, QPlainTextEdit:focus { border-color: $accent; }
QLineEdit:disabled { color: $muted; }
QComboBox, QAbstractSpinBox { background: $button; color: $text; border: 1px solid $line; border-radius: 8px; padding: 5px 9px; }
QComboBox:focus, QAbstractSpinBox:focus { border-color: $accent; }
QComboBox:disabled, QAbstractSpinBox:disabled { color: $muted; }
QComboBox::drop-down { border: none; width: 26px; }
QComboBox::down-arrow { image: url("$arrow"); width: 14px; height: 14px; }
QComboBox QAbstractItemView { background: $card; color: $text; border: 1px solid $line; selection-background-color: $track; selection-color: $text; outline: none; }
QAbstractSpinBox::up-button, QAbstractSpinBox::down-button { border: none; background: transparent; width: 22px; }
QAbstractSpinBox::up-arrow { image: url("$up"); width: 11px; height: 11px; }
QAbstractSpinBox::down-arrow { image: url("$arrow"); width: 11px; height: 11px; }
QTreeWidget { background: $card; border: 1px solid $line; border-radius: 10px; outline: none; }
QTreeWidget::item { padding: 5px 2px; }
QTreeWidget::item:selected { background: $track; color: $text; }
QHeaderView::section { background: $card; color: $muted; border: none; border-bottom: 1px solid $line; padding: 6px; }
QListWidget { outline: none; }
QListWidget::item { border-radius: 8px; }
QListWidget::item:hover { background: $hover; }
QListWidget::item:selected { background: $track; color: $text; }
QMenu { background: $card; color: $text; border: 1px solid $line; padding: 5px; }
QMenu::item { padding: 7px 22px 7px 10px; border-radius: 6px; }
QMenu::item:selected { background: $track; }
QMenu::item:disabled { color: $muted; }
QMenu::icon { padding-left: 8px; }
QMenu::separator { height: 1px; background: $line; margin: 5px 8px; }
QProgressBar { background: $track; color: $text; border: none; border-radius: 6px; text-align: center; }
QProgressBar::chunk { background: $accent; border-radius: 6px; }
QStatusBar { background: transparent; color: $muted; }
QStatusBar::item { border: none; }
QScrollBar:vertical { background: transparent; width: 11px; margin: 2px; }
QScrollBar:horizontal { background: transparent; height: 11px; margin: 2px; }
QScrollBar::handle { background: $track; border-radius: 3px; }
QScrollBar::handle:vertical { min-height: 32px; }
QScrollBar::handle:horizontal { min-width: 32px; }
QScrollBar::add-line, QScrollBar::sub-line { width: 0; height: 0; }
QScrollBar::add-page, QScrollBar::sub-page { background: transparent; }
`

// ── Symbols ──

// glyphs are drawn in a square of 24, as lines. They are our own: those of the desktop look
// different everywhere and do not fit on a tile.
var glyphs = map[string]string{
	"pc":       `<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M9 20h6M12 16v4"/>`,
	"laptop":   `<rect x="5" y="5" width="14" height="10" rx="1.5"/><path d="M2.5 19h19"/>`,
	"server":   `<rect x="4" y="4" width="16" height="6.5" rx="2"/><rect x="4" y="13.5" width="16" height="6.5" rx="2"/><path d="M8 7.25v.1M8 16.75v.1"/>`,
	"pcs":      `<rect x="2.5" y="5" width="12" height="9" rx="1.8"/><path d="M6 18h5M17.5 9H20a1.5 1.5 0 0 1 1.5 1.5v7A1.5 1.5 0 0 1 20 19h-4a1.5 1.5 0 0 1-1.5-1.5"/>`,
	"warning":  `<path d="M12 4 2.8 19.5h18.4z"/><path d="M12 10v4.5M12 17v.1"/>`,
	"info":     `<circle cx="12" cy="12" r="8.5"/><path d="M12 11v5M12 8v.1"/>`,
	"home":     `<path d="M4 11 12 4l8 7v8.5H4z"/><path d="M10 19.5v-5h4v5"/>`,
	"office":   `<rect x="3" y="8" width="18" height="12" rx="2"/><path d="M9 8V5.5h6V8M3 13h18"/>`,
	"grid":     `<rect x="4" y="4" width="6.5" height="6.5" rx="1.5"/><rect x="13.5" y="4" width="6.5" height="6.5" rx="1.5"/><rect x="4" y="13.5" width="6.5" height="6.5" rx="1.5"/><rect x="13.5" y="13.5" width="6.5" height="6.5" rx="1.5"/>`,
	"sliders":  `<path d="M4 7h9M17 7h3M4 17h3M11 17h9"/><circle cx="15" cy="7" r="2"/><circle cx="9" cy="17" r="2"/>`,
	"plus":     `<path d="M12 5v14M5 12h14"/>`,
	"minus":    `<path d="M5 12h14"/>`,
	"cross":    `<path d="m6.5 6.5 11 11M17.5 6.500l-11 11"/>`,
	"check":    `<path d="m5 12.5 4.8 4.800L19 7.5"/>`,
	"sync":     `<path d="M19.5 9.500A8 8 0 0 0 5 8.200M4.5 14.500A8 8 0 0 0 19 15.8"/><path d="M5 3.800v4.400h4.400M19 20.200v-4.400h-4.4"/>`,
	"restart":  `<path d="M19.5 12a7.5 7.5 0 1 1-2.5-5.6"/><path d="M19.5 3.500V8H15"/>`,
	"undo":     `<path d="M8.5 5 4 9.5 8.5 14"/><path d="M4.5 9.500H15a5 5 0 0 1 0 10h-4"/>`,
	"power":    `<path d="M12 3.500V12M7 6.500a7.5 7.5 0 1 0 10 0"/>`,
	"screen":   `<rect x="3" y="4" width="18" height="13" rx="2"/><path d="m10 7.7 5 2.8-5 2.800z"/><path d="M8 20.500h8"/>`,
	"terminal": `<rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="m7.5 9 3 3-3 3M13 15h4"/>`,
	"bag":      `<path d="M5 8h14l-1 12H6z"/><path d="M9 10.500V7a3 3 0 0 1 6 0v3.5"/>`,
	"download": `<path d="M12 4v11M7 10.500l5 5 5-5M5 20h14"/>`,
	"box":      `<path d="M12 3.5 4 7.800v8.400l8 4.3 8-4.300V7.800z"/><path d="M4 7.8 12 12l8-4.200M12 12v8.5"/>`,
	"user":     `<circle cx="12" cy="8" r="4"/><path d="M4.5 20c.7-4.3 3.5-6 7.5-6s6.8 1.7 7.5 6"/>`,
	"users":    `<circle cx="9" cy="8.5" r="3.5"/><path d="M2.5 19.500c.6-4 3-5.5 6.5-5.500s5.9 1.5 6.5 5.500M16 5.300a3.5 3.5 0 0 1 0 6.400M18 14.500c2 .8 3.2 2.3 3.5 5"/>`,
	"shield":   `<path d="M12 3.5 5 6v6c0 4.5 3 7 7 8.5 4-1.5 7-4 7-8.500V6z"/><path d="m9 12 2.2 2.2 4-4.2"/>`,
	"clock":    `<circle cx="12" cy="12" r="8.5"/><path d="M12 7v5l3.5 2"/>`,
	"calendar": `<rect x="4" y="5.5" width="16" height="14.5" rx="2.5"/><path d="M4 10.500h16M8.5 3.500v3.500M15.5 3.500v3.5"/>`,
	"link":     `<path d="M10 14a4 4 0 0 0 5.7 0l3-3A4 4 0 0 0 13 5.300l-1 1"/><path d="M14 10a4 4 0 0 0-5.7 0l-3 3A4 4 0 0 0 11 18.700l1-1"/>`,
	"unlink":   `<path d="m13 5.3-1 1M18.7 11l-3 3M11 18.700l1-1M5.3 13l3-3M4 4l16 16"/>`,
	"globe":    `<circle cx="12" cy="12" r="8.5"/><path d="M3.5 12h17M12 3.500c5 5 5 12 0 17M12 3.500c-5 5-5 12 0 17"/>`,
	"lock":     `<rect x="5" y="10.5" width="14" height="10" rx="2.5"/><path d="M8 10.500V8a4 4 0 0 1 8 0v2.5"/>`,
	"unlock":   `<rect x="5" y="10.5" width="14" height="10" rx="2.5"/><path d="M8 10.500V8a4 4 0 0 1 7.5-2"/>`,
	"key":      `<circle cx="8" cy="15.5" r="4"/><path d="M11 12.5 19.5 4M16 7.500l2.8 2.8"/>`,
	"stop":     `<circle cx="12" cy="12" r="8.5"/><path d="M9.3 9.300h5.400v5.400H9.300z"/>`,
	"play":     `<path d="M7.5 5v14l11-7z"/>`,
	"trash":    `<path d="M4.5 7h15M9.5 7V4.500h5V7M6.5 7l1 13h9l1-13M10.5 11v5.500M13.5 11v5.5"/>`,
	"pencil":   `<path d="m4.5 19.5.8-4L16 4.800l3.2 3.200L8.5 18.700z"/>`,
	"copy":     `<rect x="8.5" y="8.5" width="11" height="11.5" rx="2"/><path d="M15.5 5.500a2 2 0 0 0-2-1.500h-7a2 2 0 0 0-2 2v7.500a2 2 0 0 0 1.5 2"/>`,
	"page":     `<path d="M6 3.500h8l4.5 4.500v12.500H6z"/><path d="M9.5 12.500h5.500M9.5 16h5.5"/>`,
	"bookmark": `<path d="M7 4h10v16l-5-4-5 4z"/>`,
	"cloud":    `<path d="M7.5 18.500a4.5 4.5 0 0 1-.5-9 5.5 5.5 0 0 1 10.5 1.2 4 4 0 0 1-.5 7.800z"/>`,
	"disk":     `<path d="M6.5 5h11l3 9v5h-17v-5z"/><path d="M3.5 14h17M16.5 16.600v.1"/>`,
	"keyboard": `<rect x="2.5" y="6" width="19" height="12" rx="2"/><path d="M6 10v.1M9 10v.1M12 10v.1M15 10v.1M18 10v.1M8 14h8"/>`,
	"game":     `<path d="M7.5 7.500h9A5 5 0 0 1 21 13l-.3 2.500a2.5 2.5 0 0 1-4.5 1L15 15H9l-1.2 1.500a2.5 2.5 0 0 1-4.5-1L3 13a5 5 0 0 1 4.5-5.500z"/><path d="M8.5 9.800v3M7 11.300h3M16 11.300v.1"/>`,
	"book":     `<path d="M12 6.500C10 5 7 4.5 4 5v13c3-.5 6 0 8 1.5 2-1.5 5-2 8-1.500V5c-3-.5-6 0-8 1.500zM12 6.500v13"/>`,
	"palette":  `<path d="M12 3.500a8.5 8.5 0 0 0 0 17c1.5 0 2-1 1.6-2.2-.5-1.5.4-2.8 2-2.800H18c1.7 0 2.5-1.3 2.5-3.500a8.5 8.5 0 0 0-8.5-8.500z"/><path d="M8 11v.1M11 7.700v.1M15.5 8.500v.1"/>`,
	"code":     `<path d="m8 7-5 5 5 5M16 7l5 5-5 5"/>`,
	"wrench":   `<path d="M20 7.500a5 5 0 0 1-6.7 5.500L7 19.500a2 2 0 0 1-2.8-2.800L10.8 10A5 5 0 0 1 16.5 4L14 6.500l.5 3 3 .5z"/>`,
	"window":   `<rect x="3.5" y="4.5" width="17" height="15" rx="2.5"/><path d="M3.5 9.500h17M6.5 7v.1M9 7v.1"/>`,
	"back":     `<path d="m14.5 5-7 7 7 7"/>`,
	"next":     `<path d="m9.5 6 6 6-6 6"/>`,
	"more":     `<path d="M5.5 12v.1M12 12v.1M18.5 12v.1"/>`,
	"search":   `<circle cx="11" cy="11" r="6.5"/><path d="m16 16 4.5 4.5"/>`,
}

// symbols: which glyph and which color of the tile belongs to the name of an icon.
var symbols = map[string][2]string{
	"computer": {"pc", tileBlue}, "computer-laptop": {"laptop", tileBlue}, "network-server": {"server", tileBlue},
	"dialog-warning": {"warning", tileOrange}, "dialog-error": {"warning", tileRed}, "dialog-information": {"info", tileGray},
	"dialog-ok": {"check", tileGreen}, "dialog-cancel": {"cross", tileGray}, "dialog-password": {"key", tileGray},
	"documentinfo": {"info", tileGray}, "configure": {"sliders", tileGray}, "view-list-details": {"grid", tilePurple},
	"folder": {"home", tileGreen}, "go-home": {"home", tileGreen}, "applications-office": {"office", tileIndigo},
	"list-add": {"plus", tileBlue}, "list-remove": {"minus", tileRed}, "list-add-user": {"users", tilePurple},
	"view-refresh": {"sync", tileBlue}, "system-reboot": {"restart", tileOrange}, "system-shutdown": {"power", tileRed},
	"edit-undo": {"undo", tileIndigo}, "edit-rename": {"pencil", tileGray}, "edit-delete": {"trash", tileRed}, "edit-copy": {"copy", tileGray},
	"edit-clear-history": {"trash", tileOrange}, "document-save": {"check", tileBlue}, "document-open": {"page", tileBlue}, "document-encrypt": {"lock", tileGray},
	"system-software-install": {"bag", tileBlue}, "system-software-update": {"download", tileGreen}, "download": {"download", tileGreen},
	"preferences-system-services": {"server", tileGray}, "application-x-container": {"box", tileTeal},
	"system-users": {"users", tilePurple}, "user-identity": {"user", tilePurple}, "folder-sync": {"shield", tileGreen},
	"camera-photo": {"clock", tileIndigo}, "video-display": {"screen", tileBlue}, "utilities-terminal": {"terminal", tileGray},
	"network-connect": {"link", tileTeal}, "network-disconnect": {"unlink", tileGray}, "network-vpn": {"globe", tileTeal},
	"network-workgroup": {"pcs", tileBlue}, "folder-remote": {"server", tileIndigo}, "folder-cloud": {"cloud", tileBlue},
	"process-stop": {"stop", tileRed}, "media-playback-start": {"play", tileGreen}, "text-x-log": {"page", tileGray},
	"system-run": {"play", tileGray}, "system-lock-screen": {"lock", tileGray}, "object-locked": {"lock", tileRed}, "object-unlocked": {"unlock", tileGreen},
	"preferences-system-time": {"clock", tileGray}, "view-calendar": {"calendar", tileGray}, "view-calendar-upcoming": {"calendar", tileOrange},
	"input-keyboard": {"keyboard", tileGray}, "drive-harddisk": {"disk", tileGray}, "bookmark-new": {"bookmark", tileOrange},
	"checkmark": {"check", tileGreen}, "go-previous": {"back", tileGray}, "go-next": {"next", tileGray}, "view-more": {"more", tileGray},
	"edit-find": {"search", tileGray}, "application-x-executable": {"window", tileGray},
	"applications-games": {"game", tilePurple}, "applications-education": {"book", tileGreen}, "applications-graphics": {"palette", tileOrange},
	"applications-internet": {"globe", tileBlue}, "applications-development": {"code", tileGray}, "applications-utilities": {"wrench", tileTeal},
}

var (
	pictures = map[string]*qt.QPixmap{}
	icons    = map[string]*qt.QIcon{}
)

// picture draws an SVG with the size of 24 or, with a tile, 28 units; it is kept.
func picture(key, svg string, size int) *qt.QPixmap {
	if pm := pictures[key]; pm != nil {
		return pm
	}
	scale := 2.0
	if s := qt.QGuiApplication_PrimaryScreen(); s != nil {
		scale = max(scale, s.DevicePixelRatio())
	}
	px := int(float64(size) * scale)
	pm := qt.NewQPixmap()
	pm.LoadFromData4([]byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" %s</svg>`, px, px, svg)), "SVG")
	pm.SetDevicePixelRatio(scale)
	pictures[key] = pm
	return pm
}

const strokes = `fill="none" stroke-linecap="round" stroke-linejoin="round"`

// glyph: only the lines, in one color.
func glyph(icon, color string, size int) *qt.QPixmap {
	return picture(fmt.Sprint(icon, color, size), fmt.Sprintf(`viewBox="0 0 24 24"><g %s stroke="%s" stroke-width="1.9">%s</g>`, strokes, color, glyphs[symbols[icon][0]]), size)
}

// tilePicture: the symbol in white on its color; color "" = the usual one.
func tilePicture(icon, color string, size int) *qt.QPixmap {
	s, ok := symbols[icon]
	if !ok {
		s = [2]string{"window", tileGray}
	}
	if color == "" {
		color = s[1]
	}
	return picture(fmt.Sprint("tile", icon, color, size), fmt.Sprintf(`viewBox="0 0 28 28"><rect width="28" height="28" rx="7" fill="%s"/><g transform="translate(5 5) scale(.75)" %s stroke="#fff" stroke-width="2.1">%s</g>`,
		color, strokes, glyphs[s[0]]), size)
}

// iconOf: for buttons and menus, in the color of the text.
func iconOf(name string) *qt.QIcon { return tintedIcon(name, look.text) }

func tintedIcon(name, color string) *qt.QIcon {
	if _, ok := symbols[name]; !ok {
		return qt.NewQIcon()
	}
	key := name + color
	if icons[key] == nil {
		ic := qt.NewQIcon2(glyph(name, color, 18))
		ic.AddPixmap2(glyph(name, look.muted, 18), qt.QIcon__Disabled)
		icons[key] = ic
	}
	return icons[key]
}

// tileIcon: for lists.
func tileIcon(name, color string) *qt.QIcon {
	key := "tile" + name + color
	if icons[key] == nil {
		pm := tilePicture(name, color, 24)
		ic := qt.NewQIcon2(pm)
		ic.AddPixmap2(pm, qt.QIcon__Selected) // otherwise Qt colors it
		icons[key] = ic
	}
	return icons[key]
}

func pictureLabel(pm *qt.QPixmap, size int) *qt.QLabel {
	l := qt.NewQLabel3("")
	l.SetPixmap(pm)
	l.SetFixedSize2(size, size)
	return l
}

func tileLabel(icon, color string, size int) *qt.QLabel {
	return pictureLabel(tilePicture(icon, color, size), size)
}

// badge: a short text on a pale area of its color.
func badge(text, color string) *qt.QLabel {
	l := plainLabel()
	l.SetWordWrap(false)
	l.SetText(text)
	c := qt.NewQColor6(color)
	defer c.Delete()
	l.SetStyleSheet(fmt.Sprintf("color: %s; background: rgba(%d, %d, %d, 38); border-radius: 7px; padding: 3px 8px; font-size: 9pt; font-weight: 600;",
		color, c.Red(), c.Green(), c.Blue()))
	return l
}
