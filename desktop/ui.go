package main

import (
	"sync"
	"time"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/view"
)

// The parts all pages are made of: grouped lists of rows. A row with "›" opens a page, a
// colored one does something, one with a switch turns something on. Colors, fonts and
// icons are those of the desktop, so every light or dark theme fits.

// ".QFrame" means exactly this class: labels are frames, too, and must not get a border.
const (
	cardStyle = `.QFrame { background: palette(base); border: 1px solid palette(midlight); border-radius: 10px; }`
	rowStyle  = `.QFrame { border: none; border-radius: 7px; }`
	// for rows that can be clicked
	clickStyle = rowStyle + ` .QFrame:hover { background: palette(alternate-base); } .QFrame:focus { border: 1px solid palette(highlight); }`
	lineStyle  = `.QFrame { background: palette(midlight); border: none; }`
	gray       = "color: gray;"
)

// turned: when the last page appeared. The second half of a double-click must not hit what
// lies there.
var turned time.Time

var hand = sync.OnceValue(func() *qt.QCursor { return qt.NewQCursor2(qt.PointingHandCursor) })

// onClick makes a frame react to the mouse and the keyboard. Both act when they are let go
// where they were pressed: a key that is held would also answer the question that follows.
func onClick(frame *qt.QFrame, name string, fn func()) {
	frame.SetCursor(hand())
	frame.SetFocusPolicy(qt.TabFocus)
	frame.SetAccessibleName(name)
	mouse, key := false, false
	frame.OnMousePressEvent(func(super func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		super(ev)
		mouse = ev.Button() == qt.LeftButton && time.Since(turned) > time.Duration(qt.QApplication_DoubleClickInterval())*time.Millisecond
	})
	frame.OnMouseReleaseEvent(func(super func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		super(ev)
		if mouse && ev.Button() == qt.LeftButton && frame.UnderMouse() {
			mouse = false
			fn()
		}
	})
	isKey := func(ev *qt.QKeyEvent) bool {
		k := qt.Key(ev.Key())
		return k == qt.Key_Return || k == qt.Key_Enter || k == qt.Key_Space
	}
	frame.OnKeyPressEvent(func(super func(*qt.QKeyEvent), ev *qt.QKeyEvent) {
		if !isKey(ev) {
			super(ev)
		} else if !ev.IsAutoRepeat() {
			key = true
		}
	})
	frame.OnKeyReleaseEvent(func(super func(*qt.QKeyEvent), ev *qt.QKeyEvent) {
		if !isKey(ev) {
			super(ev)
		} else if key && !ev.IsAutoRepeat() {
			key = false
			fn()
		}
	})
}

// section: a card with rows, with a caption above and a note below.
type section struct {
	box   *qt.QWidget
	rows  *qt.QVBoxLayout
	count int
}

func newSection(page *qt.QVBoxLayout, caption, note string) *section {
	s, above, below := &section{box: qt.NewQWidget2()}, plainLabel(), plainLabel()
	lay := qt.NewQVBoxLayout(s.box)
	lay.SetContentsMargins(0, 0, 0, 14)
	lay.SetSpacing(5)
	card := qt.NewQFrame2()
	card.SetStyleSheet(cardStyle)
	s.rows = qt.NewQVBoxLayout(card.QWidget)
	s.rows.SetContentsMargins(4, 4, 4, 4)
	s.rows.SetSpacing(2)
	for _, l := range []*qt.QLabel{above, below} {
		l.SetStyleSheet(gray)
		l.SetContentsMargins(14, 0, 14, 0)
	}
	above.SetText(caption)
	below.SetText(note)
	for _, w := range []*qt.QWidget{above.QWidget, card.QWidget, below.QWidget} {
		lay.AddWidget(w)
	}
	page.AddWidget(s.box)
	above.SetVisible(caption != "") // only now: without a parent it would be a window
	below.SetVisible(note != "")
	return s
}

type row struct {
	line             *qt.QFrame // above it, nil for the first one
	frame            *qt.QFrame
	lay              *qt.QHBoxLayout
	texts            *qt.QVBoxLayout
	text, sub, value *qt.QLabel
}

// show shows or hides a row; line: with a line above it.
func (r *row) show(on, line bool) {
	r.frame.SetVisible(on)
	if r.line != nil {
		r.line.SetVisible(on && line)
	}
}

func (r *row) setSub(text string) {
	r.sub.SetText(text)
	r.sub.SetVisible(text != "")
}

// add appends a row that only shows something.
func (s *section) add(icon, text, sub string) *row {
	r := &row{frame: qt.NewQFrame2(), text: plainLabel(), sub: plainLabel(), value: plainLabel()}
	if s.count > 0 {
		line := qt.NewQFrame2()
		line.SetStyleSheet(lineStyle)
		line.SetFixedHeight(1)
		s.rows.AddWidget(line.QWidget)
		r.line = line
	}
	s.count++
	r.frame.SetStyleSheet(rowStyle)
	r.frame.SetMinimumHeight(42)
	r.lay = qt.NewQHBoxLayout(r.frame.QWidget)
	r.lay.SetContentsMargins(12, 7, 12, 7)
	r.lay.SetSpacing(12)
	if icon != "" {
		picture := qt.NewQLabel3("")
		picture.SetPixmap(qt.QIcon_FromTheme(icon).Pixmap2(22, 22))
		r.lay.AddWidget(picture.QWidget)
	}
	r.texts = qt.NewQVBoxLayout2()
	r.texts.SetSpacing(2)
	r.text.SetText(text)
	r.sub.SetStyleSheet(gray)
	r.value.SetStyleSheet(gray)
	r.value.SetWordWrap(false)
	r.texts.AddWidget(r.text.QWidget)
	r.texts.AddWidget(r.sub.QWidget)
	r.lay.AddLayout2(r.texts.QLayout, 1)
	r.lay.AddWidget(r.value.QWidget)
	s.rows.AddWidget(r.frame.QWidget)
	r.setSub(sub) // only now: without a parent it would be a window
	return r
}

func (s *section) clickable(icon, text, sub string, fn func()) *row {
	r := s.add(icon, text, sub)
	r.frame.SetStyleSheet(clickStyle)
	onClick(r.frame, text, fn)
	return r
}

// open appends a row that leads to another page.
func (s *section) open(icon, text, sub string, fn func()) *row {
	r := s.clickable(icon, text, sub, fn)
	arrow := qt.NewQLabel3("›")
	arrow.SetStyleSheet("color: gray; font-size: 15pt;")
	r.lay.AddWidget(arrow.QWidget)
	return r
}

// action appends a row that does something.
func (s *section) action(icon, text, sub string, fn func()) *row {
	r := s.clickable(icon, text, sub, fn)
	r.text.SetStyleSheet("color: palette(link);")
	return r
}

// danger is action for what cannot simply be taken back.
func (s *section) danger(icon, text, sub string, fn func()) *row {
	r := s.action(icon, text, sub, fn)
	r.text.SetStyleSheet("color: " + view.Blocked.Color() + ";")
	return r
}

// choice appends a row of a list from which one is chosen.
func (s *section) choice(text, sub string, chosen bool, fn func()) *row {
	r := s.clickable("", text, sub, fn)
	if chosen {
		r.value.SetText("✓")
		r.value.SetStyleSheet("color: palette(link); font-weight: 700;")
	}
	return r
}

// toggle appends a row with a switch. fn returns whether it worked; otherwise the switch
// goes back.
func (s *section) toggle(icon, text, sub string, on bool, fn func(on bool) bool) *row {
	r := s.add(icon, text, sub)
	sw := newSwitch(on)
	sw.SetAccessibleName(text)
	sw.OnClickedWithChecked(func(on bool) {
		if !fn(on) {
			sw.SetChecked(!on)
		}
	})
	r.lay.AddWidget(sw.QWidget)
	return r
}

// ink is the text color of a widget, more or less transparent. It has to be a copy: the
// palette hands out the color all texts of the program use.
func ink(w *qt.QWidget, alpha int) *qt.QColor {
	c := qt.NewQColor10(w.Palette().ColorWithCr(qt.QPalette__Text))
	c.GoGC()
	c.SetAlpha(alpha)
	return c
}

// newSwitch is a checkbox that looks like a switch.
func newSwitch(on bool) *qt.QCheckBox {
	const w, h = 42, 24
	sw := qt.NewQCheckBox2()
	sw.SetFixedSize2(w, h)
	sw.SetCursor(hand())
	sw.SetChecked(on)
	sw.OnHitButton(func(func(*qt.QPoint) bool, *qt.QPoint) bool { return true })
	sw.OnPaintEvent(func(func(*qt.QPaintEvent), *qt.QPaintEvent) {
		pal := sw.Palette()
		track, x := ink(sw.QWidget, 90), 3
		if sw.IsChecked() {
			track, x = pal.ColorWithCr(qt.QPalette__Highlight), w-h+3
		}
		p := qt.NewQPainter2(sw.QPaintDevice)
		p.SetRenderHint(qt.QPainter__Antialiasing)
		p.SetPenWithStyle(qt.NoPen)
		back, knob := qt.NewQBrush3(track), qt.NewQBrush4(qt.White)
		defer back.Delete()
		defer knob.Delete()
		p.SetBrush(back)
		p.DrawRoundedRect2(0, 0, w, h, h/2, h/2)
		p.SetBrush(knob)
		p.DrawEllipse2(x, 3, h-6, h-6)
		if sw.HasFocus() {
			p.SetBrushWithStyle(qt.NoBrush)
			p.SetPen(pal.ColorWithCr(qt.QPalette__Text))
			p.DrawRoundedRect2(1, 1, w-2, h-2, h/2-1, h/2-1)
		}
		p.End()
		p.Delete()
	})
	return sw
}

// dialogOpen: whoever clicked a row or a button may still be busy with the dialog or menu it
// opened. Until that is closed, the row must not be deleted.
func dialogOpen() bool {
	return qt.QApplication_ActiveModalWidget() != nil || qt.QApplication_ActivePopupWidget() != nil
}

// whenIdle returns a function that runs something as soon as no dialog is open, the last one
// counts. Nothing runs any more once alive says no.
func whenIdle(owner *qt.QObject, alive func() bool) func(fn func()) {
	var pending func()
	var t *qt.QTimer
	try := func() {
		if !alive() || dialogOpen() {
			return
		}
		t.Stop()
		if fn := pending; fn != nil {
			pending = nil
			fn()
		}
	}
	t = qt.NewQTimer2(owner)
	t.OnTimeout(try)
	return func(fn func()) {
		if alive() {
			pending = fn
			t.Start(200)
			try()
		}
	}
}

// popup shows a menu below a row.
func (a *app) popup(r *row, fill func(menu *qt.QMenu)) {
	menu := qt.NewQMenu(a.win.QWidget)
	fill(menu)
	menu.OnAboutToHide(func() { menu.DeleteLater() })
	menu.Popup(r.frame.MapToGlobalWithQPoint(qt.NewQPoint2(40, r.frame.Height())))
}

func menuItem(menu *qt.QMenu, icon, text string, fn func()) {
	menu.AddAction2(qt.QIcon_FromTheme(icon), text).OnTriggered(fn)
}

// topBar: the way back, named after the page it leads to.
func topBar(page *qt.QVBoxLayout, text string, fn func()) *qt.QPushButton {
	b := button("go-previous", text, i18n.T("Back"), fn)
	b.SetFlat(true)
	row := qt.NewQHBoxLayout2()
	row.AddWidget(b.QWidget)
	row.AddStretch()
	page.AddLayout(row.QLayout)
	return b
}

// newPage: empty page for sections; it does not get wider than text is easy to read.
func newPage() (*qt.QWidget, *qt.QVBoxLayout) {
	w, inner := qt.NewQWidget2(), qt.NewQWidget2()
	inner.SetMaximumWidth(860)
	outer := qt.NewQHBoxLayout(w)
	outer.SetContentsMargins(24, 14, 24, 14)
	outer.AddStretchWithStretch(1)
	outer.AddWidget2(inner, 100)
	outer.AddStretchWithStretch(1)
	lay := qt.NewQVBoxLayout(inner)
	lay.SetContentsMargins(0, 0, 0, 0)
	lay.SetSpacing(4)
	return w, lay
}

// heading: the large title of a page, with buttons on the right.
func heading(page *qt.QVBoxLayout, text string, buttons ...*qt.QPushButton) *qt.QLabel {
	head, l := qt.NewQHBoxLayout2(), pageTitle(text)
	head.SetContentsMargins(0, 0, 0, 10)
	head.AddWidget2(l.QWidget, 1)
	for _, b := range buttons {
		head.AddWidget(b.QWidget)
	}
	page.AddLayout(head.QLayout)
	return l
}

// matchIcons: Breeze has a set of icons for light and one for dark windows. Qt reads the icons
// and the colors separately, so with only one of them set, the icons would be white on white.
func matchIcons() {
	old, want := qt.QIcon_ThemeName(), "breeze"
	if old != "breeze" && old != "breeze-dark" {
		return
	}
	if qt.QGuiApplication_Palette().ColorWithCr(qt.QPalette__Window).Lightness() < 128 {
		want = "breeze-dark"
	}
	if want == old {
		return
	}
	qt.QIcon_SetThemeName(want)
	if !qt.QIcon_HasThemeIcon("list-add") { // not installed
		qt.QIcon_SetThemeName(old)
	}
}
