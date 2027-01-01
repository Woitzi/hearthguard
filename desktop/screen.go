package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/screen"
)

// screenWindow shows the screen of a PC. Its fields belong to the Qt main thread, except
// next and drawing.
type screenWindow struct {
	win     *qt.QMainWindow
	canvas  *qt.QWidget
	info    *qt.QLabel
	choice  *qt.QComboBox
	keys    *qt.QPushButton
	v       *screen.Viewer
	cancel  context.CancelFunc
	pic     screen.Picture
	image   *qt.QImage
	text    string // instead of the picture
	closed  bool
	open    bool // the last state lets pictures through; older ones may still arrive after another
	done    bool // View has returned
	down    map[int]bool
	x, y    int       // where the pointer is there
	moved   time.Time // the last time it was moved from here
	frames  int
	mu      sync.Mutex
	next    screen.Picture
	pending bool // a call that takes next over is on its way
}

func (a *app) openScreen(id, name string) {
	if w := a.screens[id]; w != nil && w.done {
		w.win.Close() // over; try again
	}
	if w := a.screens[id]; w != nil {
		if w.win != nil { // otherwise it is still connecting
			w.win.Raise()
			w.win.ActivateWindow()
		}
		return
	}
	a.screens[id] = &screenWindow{}
	ctx, cancel := context.WithCancel(context.Background())
	var l parent.ScreenLink
	a.start(i18n.T("Open the screen"), "", setupTime, func(limit context.Context) (err error) {
		// the time limit is for connecting only
		stop := context.AfterFunc(limit, cancel)
		l, err = a.h.OpenScreen(ctx, id)
		stop()
		return err
	}, func(err error) {
		if err != nil {
			cancel()
			delete(a.screens, id)
			return
		}
		a.showScreen(ctx, cancel, id, name, l)
	})
}

func (a *app) showScreen(ctx context.Context, cancel context.CancelFunc, id, name string, l parent.ScreenLink) {
	w := &screenWindow{cancel: cancel, down: map[int]bool{}, x: -1, y: -1, text: i18n.T("Connecting …")}
	a.screens[id] = w
	w.win = qt.NewQMainWindow2()
	w.win.SetWindowTitle(name + " – " + title)
	w.win.SetWindowIcon(a.win.WindowIcon())
	w.win.Resize(1280, 780)
	w.build()
	w.v = screen.New(l.In, screen.Events{
		Picture: w.picture,
		Monitors: func(list []screen.Monitor, chosen int) {
			mainthread.Start(func() { w.monitors(list, chosen) })
		},
		Pointer: func(x, y int) {
			mainthread.Start(func() {
				w.x, w.y = x, y
				w.update()
			})
		},
		State:   func(s string) { mainthread.Start(func() { w.state(s) }) },
		Problem: func(k string) { mainthread.Start(func() { w.problem(k) }) },
	})
	w.win.OnCloseEvent(func(super func(*qt.QCloseEvent), e *qt.QCloseEvent) {
		super(e)
		if w.closed {
			return
		}
		w.closed = true
		delete(a.screens, id)
		w.v.Close()
		time.AfterFunc(2*time.Second, cancel) // if it does not end by itself
		w.free()
	})
	second := qt.NewQTimer2(w.win.QObject)
	second.OnTimeout(w.second)
	second.Start(1000)
	w.win.Show()
	w.canvas.SetFocus()
	go func() {
		err := w.v.View(ctx, l.Out, l.Video)
		if err != nil {
			cancel() // nobody reads what else comes, so ssh would never end
		}
		end := l.Wait()
		cancel()
		mainthread.Start(func() {
			w.done = true
			if !w.closed {
				if err != nil {
					w.show(err.Error())
				} else if !final[w.text] {
					reason := i18n.T("The connection has ended.")
					if end != nil {
						reason += "\n" + end.Error()
					}
					w.show(reason)
				}
			}
			w.free()
		})
	}()
}

// free gives the memory of the pictures back once nothing can use it any more.
func (w *screenWindow) free() {
	if w.done && (w.closed || w.text != "") {
		if w.image != nil {
			w.image.Delete()
			w.image = nil
		}
		w.v.Free()
	}
	if w.done && w.closed {
		w.win.DeleteLater()
	}
}

// final: texts after which nothing else comes
var final = map[string]bool{}

var stateTexts = map[string]string{
	screen.Asking:      i18n.T("The person at the PC is being asked for permission …"),
	screen.Starting:    i18n.T("Logged in. The screen comes back as soon as the desktop there has started …"),
	screen.Declined:    i18n.T("The person at the PC has declined."),
	screen.NoAnswer:    i18n.T("Nobody at the PC has answered the question. Perhaps nobody is there, or the screen is locked."),
	screen.Ended:       i18n.T("The person at the PC has ended the connection."),
	screen.Nobody:      i18n.T("Nobody is logged in on this PC who could agree. In its settings you can allow opening the screen without asking in this case."),
	screen.Unreachable: i18n.T("Somebody is logged in on this PC but cannot be asked, for example because the text console or another account is in front."),
}

func init() {
	for _, s := range []string{screen.Declined, screen.NoAnswer, screen.Ended, screen.Nobody, screen.Unreachable} {
		final[stateTexts[s]] = true
	}
}

func (w *screenWindow) state(s string) {
	if w.closed {
		return
	}
	w.open = s == screen.Allowed || s == screen.Unattended
	if w.open {
		w.text = i18n.T("Waiting for the picture …")
		w.update()
		return
	}
	w.down = map[int]bool{} // the other side has let go of everything
	w.show(stateTexts[s])
}

func (w *screenWindow) problem(kind string) {
	text := i18n.T("The picture of the screen cannot be read there.")
	if kind == "off" {
		text = i18n.T("The monitor there is switched off. Move the mouse or press a key to wake it up.")
	}
	if !w.closed && !w.done && w.open {
		w.show(text)
	}
}

// show replaces the picture with a text.
func (w *screenWindow) show(text string) {
	w.text = text
	w.info.SetText("")
	w.update()
}

func (w *screenWindow) update() {
	if !w.closed {
		w.canvas.Update()
	}
}

// picture comes from the background. Only the newest one is drawn.
func (w *screenWindow) picture(p screen.Picture) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.next = p
	if w.pending {
		return
	}
	w.pending = true
	mainthread.Start(func() {
		w.mu.Lock()
		p := w.next
		w.pending = false
		w.mu.Unlock()
		if w.closed || w.done || !w.open {
			return
		}
		if w.image != nil {
			w.image.Delete()
		}
		w.pic, w.text = p, ""
		w.image = qt.NewQImage6(&p.Pix[0], p.W, p.H, int64(p.W*4), qt.QImage__Format_RGB32)
		w.frames++
		w.update()
	})
}

func (w *screenWindow) second() {
	if w.closed || w.text != "" {
		return
	}
	w.info.SetText(fmt.Sprintf(i18n.T("%d × %d · %d pictures per second"), w.pic.W, w.pic.H, w.frames))
	w.frames = 0
}

func (w *screenWindow) monitors(list []screen.Monitor, chosen int) {
	if w.closed {
		return
	}
	w.choice.BlockSignals(true)
	w.choice.Clear()
	for i, m := range list {
		w.choice.AddItem(fmt.Sprintf(i18n.T("Monitor %d (%s)"), i+1, m.Name))
	}
	w.choice.SetCurrentIndex(chosen)
	w.choice.BlockSignals(false)
	w.choice.SetVisible(len(list) > 1)
}

// codes of keys and buttons in the kernel
const (
	keyEsc, keyTab, keyCtrl, keyAlt, keyF1, keyDelete, keySuper, keySysRq = 1, 15, 29, 56, 59, 111, 125, 99
	buttonLeft                                                            = 0x110
)

var mouseButtons = map[qt.MouseButton]int{qt.LeftButton: buttonLeft, qt.RightButton: 0x111, qt.MiddleButton: 0x112, qt.BackButton: 0x113, qt.ForwardButton: 0x114}

func (w *screenWindow) build() {
	box := qt.NewQWidget2()
	lay := qt.NewQVBoxLayout(box)
	lay.SetContentsMargins(0, 0, 0, 0)
	lay.SetSpacing(0)
	top := qt.NewQHBoxLayout2()
	top.SetContentsMargins(8, 6, 8, 6)
	w.info = qt.NewQLabel2()
	w.info.SetStyleSheet(gray)
	top.AddWidget(w.info.QWidget)
	top.AddStretch()
	w.choice = qt.NewQComboBox2()
	w.choice.SetFocusPolicy(qt.NoFocus)
	w.choice.Hide()
	w.choice.OnCurrentIndexChanged(func(i int) {
		if i >= 0 {
			w.v.Choose(i)
		}
	})
	top.AddWidget(w.choice.QWidget)
	quiet := func(text string) *qt.QPushButton { // never takes the keyboard away from the picture
		b := qt.NewQPushButton3(text)
		b.SetFocusPolicy(qt.NoFocus)
		top.AddWidget(b.QWidget)
		return b
	}
	w.keys = quiet(i18n.T("Send keys"))
	menu := qt.NewQMenu(w.keys.QWidget)
	for _, k := range []struct {
		text  string
		codes []int
	}{
		{i18n.T("Ctrl + Alt + Del"), []int{keyCtrl, keyAlt, keyDelete}},
		{i18n.T("Super key (start menu)"), []int{keySuper}},
		{i18n.T("Alt + Tab"), []int{keyAlt, keyTab}},
		{i18n.T("Alt + F4"), []int{keyAlt, keyF1 + 3}},
		{i18n.T("Super + L (lock)"), []int{keySuper, 38}},
		{i18n.T("Esc"), []int{keyEsc}},
		{i18n.T("Print screen"), []int{keySysRq}},
	} {
		menuItem(menu, "input-keyboard", k.text, func() {
			for _, c := range k.codes {
				w.v.Key(c, true)
			}
			for i := range k.codes {
				w.v.Key(k.codes[len(k.codes)-1-i], false)
			}
		})
	}
	w.keys.SetMenu(menu)
	quiet(i18n.T("Full screen")).OnClicked(func() {
		if w.win.IsFullScreen() {
			w.win.ShowNormal()
		} else {
			w.win.ShowFullScreen()
		}
	})
	quiet(i18n.T("End connection")).OnClicked(func() { w.win.Close() })
	lay.AddLayout(top.QLayout)

	c := qt.NewQWidget2()
	w.canvas = c
	c.SetFocusPolicy(qt.StrongFocus)
	c.SetMouseTracking(true)
	c.SetAttribute2(qt.WA_OpaquePaintEvent, true)
	c.SetAttribute2(qt.WA_InputMethodEnabled, false)
	lay.AddWidget2(c, 1)
	w.win.SetCentralWidget(box)

	c.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) { w.paint() })
	c.OnFocusNextPrevChild(func(_ func(bool) bool, _ bool) bool { return false }) // Tab belongs to the other PC
	c.OnEvent(func(super func(*qt.QEvent) bool, e *qt.QEvent) bool {
		if e.Type() == qt.QEvent__ShortcutOverride {
			e.Accept()
			return true
		}
		return super(e)
	})
	key := func(e *qt.QKeyEvent, down bool) {
		e.Accept()
		if e.IsAutoRepeat() { // the other PC repeats by itself
			return
		}
		if code := int(e.NativeScanCode()) - 8; code > 0 { // X11 and Wayland count from 8
			w.press(code, down)
		}
	}
	c.OnKeyPressEvent(func(_ func(*qt.QKeyEvent), e *qt.QKeyEvent) { key(e, true) })
	c.OnKeyReleaseEvent(func(_ func(*qt.QKeyEvent), e *qt.QKeyEvent) { key(e, false) })
	c.OnFocusOutEvent(func(super func(*qt.QFocusEvent), e *qt.QFocusEvent) {
		super(e)
		for code := range w.down { // nobody sees them being released any more
			w.press(code, false)
		}
	})
	c.OnMouseMoveEvent(func(_ func(*qt.QMouseEvent), e *qt.QMouseEvent) { w.move(e.Position()) })
	button := func(e *qt.QMouseEvent, down bool) {
		w.move(e.Position())
		if code := mouseButtons[e.Button()]; code != 0 {
			w.press(code, down)
		}
	}
	c.OnMousePressEvent(func(_ func(*qt.QMouseEvent), e *qt.QMouseEvent) { button(e, true) })
	c.OnMouseDoubleClickEvent(func(_ func(*qt.QMouseEvent), e *qt.QMouseEvent) { button(e, true) })
	c.OnMouseReleaseEvent(func(_ func(*qt.QMouseEvent), e *qt.QMouseEvent) { button(e, false) })
	c.OnWheelEvent(func(_ func(*qt.QWheelEvent), e *qt.QWheelEvent) {
		d := e.AngleDelta()
		w.v.Wheel(d.Y(), -d.X())
		e.Accept()
	})
}

func (w *screenWindow) press(code int, down bool) {
	if down && code >= buttonLeft && w.text != "" {
		return // nobody can see what would be clicked
	}
	if down {
		w.down[code] = true
	} else if !w.down[code] {
		return
	} else {
		delete(w.down, code)
	}
	if code >= buttonLeft {
		w.v.Button(code, down)
	} else {
		w.v.Key(code, down)
	}
}

// area of the picture in the window: as large as possible, never larger than it is
func (w *screenWindow) area() (x, y, width, height float64) {
	cw, ch := float64(w.canvas.Width()), float64(w.canvas.Height())
	pw, ph := float64(max(w.pic.W, 1)), float64(max(w.pic.H, 1))
	f := min(cw/pw, ch/ph)
	if limit := 1 / w.canvas.DevicePixelRatioF(); f > limit && !w.win.IsFullScreen() {
		f = limit
	}
	return (cw - pw*f) / 2, (ch - ph*f) / 2, pw * f, ph * f
}

func (w *screenWindow) move(p *qt.QPointF) {
	if w.image == nil {
		return
	}
	x, y, width, height := w.area()
	w.moved = time.Now()
	w.v.Move(int((p.X()-x)/width*65535), int((p.Y()-y)/height*65535))
}

func (w *screenWindow) paint() {
	p := qt.NewQPainter2(w.canvas.QPaintDevice)
	defer p.Delete()
	defer p.End()
	p.FillRect6(w.canvas.Rect(), qt.NewQColor3(24, 25, 28))
	if w.text != "" || w.image == nil {
		p.SetPen(qt.NewQColor3(220, 220, 222))
		r := w.canvas.Rect().Adjusted(40, 40, -40, -40)
		p.DrawText6(r, int(qt.AlignCenter)|int(qt.TextWordWrap), w.text)
		return
	}
	x, y, width, height := w.area()
	p.SetRenderHint2(qt.QPainter__SmoothPixmapTransform, true)
	p.DrawImage5(qt.NewQRectF4(x, y, width, height), w.image)
	if w.x >= 0 && time.Since(w.moved) > time.Second { // the person there moves the pointer
		px, py := x+float64(w.x)/65535*width, y+float64(w.y)/65535*height
		p.SetRenderHint2(qt.QPainter__Antialiasing, true)
		p.SetPen(qt.NewQColor3(255, 255, 255))
		p.SetBrush(qt.NewQBrush3(qt.NewQColor3(198, 40, 40)))
		p.DrawEllipse3(qt.NewQPointF3(px, py), 6, 6)
	}
}
