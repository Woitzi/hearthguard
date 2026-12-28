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
	kind   int // parent.HistCPU …
	format func(float64) string
	top    float64 // value at the upper edge, 0 = follows the values
	now    string  // the current value as text
	points []parent.Point
	span   parent.Span
	until  time.Time // right edge
	mouse  int       // x of the mouse, -1 = elsewhere
}

func newSpark(caption string, kind int, top float64, format func(float64) string, open func()) *spark {
	s := &spark{frame: cardFrame(caption, open), area: qt.NewQWidget2(), value: plainLabel(), kind: kind, top: top, format: format, now: "–", mouse: -1}
	lay := qt.NewQVBoxLayout(s.frame.QWidget)
	lay.SetContentsMargins(16, 12, 16, 12)
	name := qt.NewQLabel3(caption)
	name.SetStyleSheet("font-weight: 600;")
	s.value.SetWordWrap(false)
	head := qt.NewQHBoxLayout2()
	head.AddWidget2(name.QWidget, 1)
	head.AddWidget(s.value.QWidget)
	lay.AddLayout(head.QLayout)
	s.area.SetFixedHeight(72)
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
		if p.V[s.kind] >= 0 {
			s.points = append(s.points, p)
		}
	}
	s.span, s.until = span, time.Now()
	s.show()
}

func (s *spark) setNow(text string) {
	s.now = text
	s.show()
}

// x of a point; the newest step ends at the right edge.
func (s *spark) x(p parent.Point) float64 {
	ago := s.until.Sub(time.Unix(p.At, 0).Add(s.span.Step))
	return float64(s.area.Width()-4) * (1 - max(float64(ago), 0)/float64(s.span.Length))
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
		s.value.SetText(s.when(p) + "  " + s.format(p.V[s.kind]))
	} else {
		s.value.SetText(s.now)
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
	ink := func(alpha int) *qt.QColor { return ink(s.area, alpha) }
	p := qt.NewQPainter2(s.area.QPaintDevice)
	defer p.Delete()
	defer p.End()
	p.SetRenderHint(qt.QPainter__Antialiasing)
	w, h := s.area.Width(), s.area.Height()-6
	p.SetPen(ink(50))
	p.DrawLine2(0, h, w, h)
	top := s.top
	if top == 0 {
		top = 1024 // bytes per second; less is only noise
		for _, pt := range s.points {
			top = max(top, pt.V[s.kind])
		}
	}
	y := func(pt parent.Point) float64 { return 4 + float64(h-4)*(1-min(pt.V[s.kind]/top, 1)) }
	pen := qt.NewQPen3(ink(150))
	pen.SetWidthF(1.6)
	defer pen.Delete()
	fillBrush := qt.NewQBrush3(ink(24))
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
		p.SetPen(ink(110))
		p.DrawLine2(int(s.x(pt)), 0, int(s.x(pt)), h)
		p.SetPenWithStyle(qt.NoPen)
		dot := qt.NewQBrush3(ink(255))
		p.SetBrush(dot)
		p.DrawEllipse2(int(s.x(pt))-3, int(y(pt))-3, 7, 7)
		dot.Delete()
	}
}

// usage: all tiles of a PC and the choice of the span.
type usage struct {
	cpu, memory, received, sent, disk, gpu *spark
	refresh                                func()    // reads the history again
	at                                     time.Time // of the last time
}

func (u *usage) all() []*spark {
	return []*spark{u.cpu, u.memory, u.received, u.sent, u.disk, u.gpu}
}

func (a *app) usageTiles(page *qt.QVBoxLayout, id string, open func(section int)) *usage {
	to := func(section int) func() { return func() { open(section) } }
	u := &usage{
		cpu:      newSpark(i18n.T("CPU"), parent.HistCPU, 100, percent, to(secCPU)),
		memory:   newSpark(i18n.T("Memory"), parent.HistMemory, 100, percent, to(secMemory)),
		received: newSpark(i18n.T("Receiving")+" ↓", parent.HistReceived, 0, rate, to(secNetwork)),
		sent:     newSpark(i18n.T("Sending")+" ↑", parent.HistSent, 0, rate, to(secNetwork)),
		disk:     newSpark(i18n.T("Storage"), parent.HistDisk, 100, percent, to(secStorage)),
		gpu:      newSpark(i18n.T("Graphics card"), parent.HistGPU, 100, percent, to(secGPU)),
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
	choice.SetStyleSheet(`.QFrame { background: palette(midlight); border: none; border-radius: 8px; }
QPushButton { border: 1px solid transparent; border-radius: 6px; padding: 5px 12px; background: transparent; }
QPushButton:checked { background: palette(base); font-weight: 600; }
QPushButton:focus { border-color: palette(highlight); }`)
	row := qt.NewQHBoxLayout(choice.QWidget)
	row.SetContentsMargins(3, 3, 3, 3)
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
	middle := qt.NewQHBoxLayout2()
	middle.AddStretch()
	middle.AddWidget(choice.QWidget)
	middle.AddStretch()
	page.AddLayout(middle.QLayout)
	page.AddSpacing(6)
	for _, pair := range [][2]*spark{{u.cpu, u.memory}, {u.received, u.sent}, {u.gpu, u.disk}} {
		line := qt.NewQHBoxLayout2()
		line.SetSpacing(10)
		line.AddWidget2(pair[0].frame.QWidget, 1)
		line.AddWidget2(pair[1].frame.QWidget, 1)
		page.AddLayout(line.QLayout)
		page.AddSpacing(6)
	}
	// without a graphics card that reports something the storage has the whole line
	u.gpu.frame.SetVisible(slices.ContainsFunc(a.h.History(id, len(parent.Spans)-1), func(p parent.Point) bool { return p.V[parent.HistGPU] >= 0 }))
	page.AddSpacing(8)
	u.refresh()
	return u
}
