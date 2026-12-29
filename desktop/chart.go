package main

import (
	"math"
	"time"

	qt "github.com/mappu/miqt/qt6"
)

// Graphs over the last minute, drawn by hand: grid, filled line, a second line dashed.

const chartSpan = time.Minute

type rgb struct{ r, g, b int }

var (
	blue   = rgb{10, 132, 255}
	green  = rgb{48, 177, 88}
	orange = rgb{255, 149, 0}
	violet = rgb{162, 89, 230}
	indigo = rgb{94, 92, 230}
)

func (c rgb) color(alpha int) *qt.QColor {
	q := qt.NewQColor11(c.r, c.g, c.b, alpha)
	q.GoGC()
	return q
}

type point struct {
	at time.Time
	v  float64
}

type chart struct {
	box, area *qt.QWidget
	maxLabel  *qt.QLabel
	color     rgb
	top       float64 // value at the upper edge; 0 = follows the values
	format    func(float64) string
	lines     [2][]point
}

func newChart(caption string, color rgb, top float64, format func(float64) string) *chart {
	c := &chart{box: qt.NewQWidget2(), area: qt.NewQWidget2(), maxLabel: qt.NewQLabel3(""), color: color, top: top, format: format}
	lay := qt.NewQVBoxLayout(c.box)
	lay.SetContentsMargins(0, 0, 0, 0)
	lay.SetSpacing(3)
	name := qt.NewQLabel3(caption)
	row := qt.NewQHBoxLayout2()
	for _, l := range []*qt.QLabel{name, c.maxLabel} {
		l.SetStyleSheet("font-size: 8pt;")
		row.AddWidget(l.QWidget)
	}
	row.InsertStretch(1)
	lay.AddLayout(row.QLayout)
	c.area.SetMinimumHeight(110)
	lay.AddWidget2(c.area, 1)
	c.area.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) { c.paint() })
	return c
}

func (c *chart) add(at time.Time, values ...float64) {
	for i, v := range values {
		l := append(c.lines[i], point{at, v})
		for len(l) > 2 && at.Sub(l[1].at) > chartSpan { // one point beyond the edge stays
			l = l[1:]
		}
		c.lines[i] = l
	}
	c.maxLabel.SetText(c.format(c.limit()))
	c.area.Update()
}

func (c *chart) limit() float64 {
	if c.top > 0 {
		return c.top
	}
	top := 100.0 * 1024
	for _, l := range c.lines {
		for _, p := range l {
			top = max(top, p.v)
		}
	}
	return roundUp(top)
}

// roundUp to 1, 2 or 5 times a power of ten (in units of 1024).
func roundUp(v float64) float64 {
	unit := math.Pow(1024, math.Floor(math.Log(v)/math.Log(1024)))
	v /= unit
	ten := math.Pow(10, math.Floor(math.Log10(v)))
	for _, f := range []float64{1, 2, 5} {
		if v <= f*ten {
			return f * ten * unit
		}
	}
	return 10 * ten * unit
}

// frame starts painting: rounded border, everything else stays inside of it.
func frame(area *qt.QWidget, color rgb) (p *qt.QPainter, finish func()) {
	p = qt.NewQPainter2(area.QPaintDevice)
	p.SetRenderHint(qt.QPainter__Antialiasing)
	border := qt.NewQPainterPath()
	border.AddRoundedRect2(0.5, 0.5, float64(area.Width())-1, float64(area.Height())-1, 6, 6)
	p.SetClipPath(border)
	return p, func() {
		p.SetPen(color.color(255))
		p.DrawPath(border)
		p.End()
		p.Delete()
		border.Delete()
	}
}

func (c *chart) paint() {
	p, finish := frame(c.area, c.color)
	defer finish()
	w, h := c.area.Width(), c.area.Height()
	p.SetPen(c.color.color(45))
	for i := 1; i < 20; i++ {
		p.DrawLine2(w*i/20, 0, w*i/20, h)
	}
	for i := 1; i < 10; i++ {
		p.DrawLine2(0, h*i/10, w, h*i/10)
	}
	top := c.limit()
	for i, l := range c.lines {
		if len(l) < 2 {
			continue
		}
		now := l[len(l)-1].at
		x := func(pt point) float64 { return float64(w) * (1 - float64(now.Sub(pt.at))/float64(chartSpan)) }
		y := func(pt point) float64 { return float64(h) * (1 - min(max(pt.v/top, 0), 1)) }
		line := qt.NewQPainterPath()
		line.MoveTo2(x(l[0]), y(l[0]))
		for _, pt := range l[1:] {
			line.LineTo2(x(pt), y(pt))
		}
		pen := qt.NewQPen3(c.color.color(255))
		pen.SetWidthF(1.3)
		if i == 0 {
			fill := qt.NewQPainterPath()
			fill.MoveTo2(x(l[0]), float64(h))
			for _, pt := range l {
				fill.LineTo2(x(pt), y(pt))
			}
			fill.LineTo2(float64(w), float64(h))
			brush := qt.NewQBrush3(c.color.color(95))
			p.FillPath(fill, brush)
			brush.Delete()
			fill.Delete()
		} else {
			pen.SetStyle(qt.DashLine)
		}
		p.StrokePath(line, pen)
		pen.Delete()
		line.Delete()
	}
}

// splitBar shows how a whole is made up, e.g. the memory.
type splitBar struct {
	area  *qt.QWidget
	color rgb
	parts []float64 // shares, each paler than the one before
}

func newSplitBar(color rgb) *splitBar {
	b := &splitBar{area: qt.NewQWidget2(), color: color}
	b.area.SetFixedHeight(46)
	b.area.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) {
		p, finish := frame(b.area, b.color)
		defer finish()
		x, w := 0, b.area.Width()
		for i, share := range b.parts {
			part := int(share * float64(w))
			p.FillRect5(x, 0, part, b.area.Height(), b.color.color(110/(i*2+1)))
			x += part
			p.SetPen(b.color.color(255))
			p.DrawLine2(x, 0, x, b.area.Height())
		}
	})
	return b
}

func (b *splitBar) set(parts ...float64) {
	b.parts = parts
	b.area.Update()
}
