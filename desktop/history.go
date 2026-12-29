package main

import (
	"fmt"
	"slices"
	"time"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
)

// The load of a PC on its first page: a tile with a small graph for each value, over one
// of several spans of time.

// spark: tile with a caption, the current value and its course. With the mouse over the
// graph it shows the value at that time instead.
type spark struct {
	frame  *qt.QFrame
	area   *qt.QWidget
	value  *qt.QLabel
	sub    *qt.QLabel // what belongs to the value, or the time under the mouse
	color  string
	kinds  []int // parent.HistCPU …; several are added up
	format func(float64) string
	top    float64 // value at the upper edge, 0 = follows the values
	now    string  // the current value as text
	about  string  // text of sub
	points []parent.Point
	span   parent.Span
	until  time.Time // right edge
	mouse  int       // x of the mouse, -1 = elsewhere
}

func newSpark(caption, color string, top float64, format func(float64) string, open func(), kinds ...int) *spark {
	s := &spark{frame: cardFrame(caption, open), area: qt.NewQWidget2(), value: plainLabel(), sub: plainLabel(), color: color, kinds: kinds, top: top, format: format, now: "–", mouse: -1}
	lay := qt.NewQVBoxLayout(s.frame.QWidget)
	lay.SetContentsMargins(1, 11, 1, 1)
	lay.SetSpacing(1)
	name := plainLabel()
	name.SetText(caption)
	name.SetStyleSheet(small)
	s.sub.SetStyleSheet(small)
	s.value.SetStyleSheet("font-size: 15pt; font-weight: 600;")
	for _, l := range []*qt.QLabel{name, s.value, s.sub} {
		l.SetWordWrap(false)
		l.SetSizePolicy2(qt.QSizePolicy__Ignored, qt.QSizePolicy__Fixed) // all tiles are equally wide
		l.SetContentsMargins(13, 0, 8, 0)
		lay.AddWidget(l.QWidget)
	}
	lay.AddSpacing(6)
	s.area.SetFixedHeight(46)
	s.area.SetMouseTracking(true)
	s.area.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) { s.paint() })
	s.area.OnMouseMoveEvent(func(super func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		super(ev)
		s.mouse = ev.X()
		s.show()
	})
	s.area.OnLeaveEvent(func(super func(*qt.QEvent), ev *qt.QEvent) {
		super(ev)
		s.mouse = -1
		s.show()
	})
	lay.AddWidget(s.area)
	s.show()
	return s
}

func (s *spark) set(points []parent.Point, span parent.Span) {
	s.points = nil
	for _, p := range points {
		if s.v(p) >= 0 {
			s.points = append(s.points, p)
		}
	}
	s.span, s.until = span, time.Now()
	s.show()
}

// v is the value of a point, negative = not measured.
func (s *spark) v(p parent.Point) (sum float64) {
	for _, k := range s.kinds {
		if p.V[k] < 0 {
			return -1
		}
		sum += p.V[k]
	}
	return sum
}

func (s *spark) setNow(text, about string) {
	s.now, s.about = text, about
	s.show()
}

// x of a point; the newest step ends at the right edge.
func (s *spark) x(p parent.Point) float64 {
	ago := s.until.Sub(time.Unix(p.At, 0).Add(s.span.Step))
	return float64(s.area.Width()) * (1 - max(float64(ago), 0)/float64(s.span.Length))
}

// under returns the point under the mouse.
func (s *spark) under() (best parent.Point, ok bool) {
	near := 12.0
	for _, p := range s.points {
		if d := max(s.x(p)-float64(s.mouse), float64(s.mouse)-s.x(p)); s.mouse >= 0 && d <= near {
			best, near, ok = p, d, true
		}
	}
	return best, ok
}

func (s *spark) show() {
	if p, ok := s.under(); ok {
		s.value.SetText(s.format(s.v(p)))
		s.sub.SetText(s.when(p))
	} else {
		s.value.SetText(s.now)
		s.sub.SetText(s.about)
	}
	s.area.Update()
}

func (s *spark) when(p parent.Point) string {
	at := time.Unix(p.At, 0)
	switch {
	case s.span.Length < time.Hour:
		ago := int(max(s.until.Sub(at.Add(s.span.Step)), 0).Seconds())
		return fmt.Sprintf(i18n.T("%d:%02d min ago"), ago/60, ago%60)
	case s.span.Length <= 24*time.Hour:
		return at.Format("15:04")
	}
	return at.Format(i18n.T("Jan 2 15:04"))
}

func (s *spark) paint() {
	color := func(alpha int) *qt.QColor {
		c := qt.NewQColor6(s.color)
		c.GoGC()
		c.SetAlpha(alpha)
		return c
	}
	p := qt.NewQPainter2(s.area.QPaintDevice)
	defer p.Delete()
	defer p.End()
	p.SetRenderHint(qt.QPainter__Antialiasing)
	w, h := s.area.Width(), s.area.Height()
	corners := qt.NewQPainterPath() // the graph ends where the tile does
	defer corners.Delete()
	corners.AddRoundedRect2(0, -20, float64(w), float64(h+20), 11, 11)
	p.SetClipPath(corners)
	top := s.top
	if top == 0 {
		top = 1024 // bytes per second; less is only noise
		for _, pt := range s.points {
			top = max(top, s.v(pt))
		}
	}
	y := func(pt parent.Point) float64 { return 4 + float64(h-6)*(1-min(s.v(pt)/top, 1)) }
	pen := qt.NewQPen3(color(255))
	pen.SetWidthF(1.8)
	defer pen.Delete()
	fillBrush := qt.NewQBrush3(color(40))
	defer fillBrush.Delete()
	// the points in pieces: where nothing was measured there is no line
	for from := 0; from < len(s.points); {
		to := from + 1
		for to < len(s.points) && time.Duration(s.points[to].At-s.points[to-1].At)*time.Second <= s.span.Gap() {
			to++
		}
		part := s.points[from:to]
		from = to
		first, last := s.x(part[0]), s.x(part[len(part)-1])
		if len(part) == 1 { // a single value would not be visible
			first -= 3
		}
		line, fill := qt.NewQPainterPath(), qt.NewQPainterPath()
		line.MoveTo2(first, y(part[0]))
		fill.MoveTo2(first, float64(h))
		fill.LineTo2(first, y(part[0]))
		for _, pt := range part {
			line.LineTo2(s.x(pt), y(pt))
			fill.LineTo2(s.x(pt), y(pt))
		}
		fill.LineTo2(last, float64(h))
		p.FillPath(fill, fillBrush)
		p.StrokePath(line, pen)
		line.Delete()
		fill.Delete()
	}
	if pt, ok := s.under(); ok {
		p.SetPen(color(150))
		p.DrawLine2(int(s.x(pt)), 0, int(s.x(pt)), h)
		p.SetPenWithStyle(qt.NoPen)
		dot := qt.NewQBrush3(color(255))
		p.SetBrush(dot)
		p.DrawEllipse2(int(s.x(pt))-3, int(y(pt))-3, 7, 7)
		dot.Delete()
	}
}

// usage: all tiles of a PC and the choice of the span.
type usage struct {
	cpu, memory, net, disk, gpu *spark
	refresh                     func()    // reads the history again
	at                          time.Time // of the last time
}

func (u *usage) all() []*spark { return []*spark{u.cpu, u.memory, u.gpu, u.disk, u.net} }

func (a *app) usageTiles(page *qt.QVBoxLayout, id string, open func(section int)) *usage {
	to := func(section int) func() { return func() { open(section) } }
	u := &usage{
		cpu:    newSpark(i18n.T("CPU"), tileBlue, 100, percent, to(secCPU), parent.HistCPU),
		memory: newSpark(i18n.T("Memory"), tileGreen, 100, percent, to(secMemory), parent.HistMemory),
		gpu:    newSpark(i18n.T("Graphics card"), tileIndigo, 100, percent, to(secGPU), parent.HistGPU),
		disk:   newSpark(i18n.T("Storage"), tileOrange, 100, percent, to(secStorage), parent.HistDisk),
		net:    newSpark(i18n.T("Network"), tilePurple, 0, rate, to(secNetwork), parent.HistReceived, parent.HistSent),
	}
	u.refresh = func() {
		u.at = time.Now()
		points := a.h.History(id, a.span)
		for _, s := range u.all() {
			s.set(points, parent.Spans[a.span])
		}
	}

	// like the segments of a switch
	choice := qt.NewQFrame2()
	choice.SetStyleSheet(`.QFrame { background: palette(mid); border: none; border-radius: 8px; }
QPushButton { border: 1px solid transparent; border-radius: 6px; padding: 3px 11px; background: transparent; font-size: 9pt; }
QPushButton:checked { background: palette(button); font-weight: 600; }
QPushButton:focus { border-color: palette(highlight); }`)
	row := qt.NewQHBoxLayout(choice.QWidget)
	row.SetContentsMargins(2, 2, 2, 2)
	row.SetSpacing(2)
	group := qt.NewQButtonGroup2(choice.QObject)
	for i, text := range []string{i18n.T("10 minutes"), i18n.T("24 hours"), i18n.T("7 days"), i18n.T("30 days")} { // parent.Spans
		b := qt.NewQPushButton3(text)
		b.SetCheckable(true)
		b.SetChecked(i == a.span)
		b.OnClicked(func() {
			a.span = i
			u.refresh()
		})
		group.AddButton(b.QAbstractButton)
		row.AddWidget(b.QWidget)
	}
	head, caption := qt.NewQHBoxLayout2(), qt.NewQLabel3(i18n.T("Usage"))
	head.SetContentsMargins(14, 0, 0, 3)
	caption.SetStyleSheet(gray + captions)
	head.AddWidget2(caption.QWidget, 1)
	head.AddWidget(choice.QWidget)
	page.AddLayout(head.QLayout)
	line := qt.NewQHBoxLayout2()
	line.SetSpacing(10)
	for _, s := range u.all() {
		line.AddWidget2(s.frame.QWidget, 1)
	}
	page.AddLayout(line.QLayout)
	// only for a graphics card that reports something
	u.gpu.frame.SetVisible(slices.ContainsFunc(a.h.History(id, len(parent.Spans)-1), func(p parent.Point) bool { return p.V[parent.HistGPU] >= 0 }))
	page.AddSpacing(14)
	u.refresh()
	return u
}
