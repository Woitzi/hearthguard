package main

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/xproto"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// The question and the bar are drawn with X11 only: that works on every desktop without
// anything being installed there (Wayland desktops bring Xwayland). Such windows, which the
// window manager leaves alone, stay above all others.

const exitNo = 3

const minAnswer = time.Second // nobody should agree by accident with a click that was meant for something else

var (
	dark   = color.RGBA{0x23, 0x26, 0x2b, 255}
	light  = color.RGBA{0xf4, 0xf4, 0xf5, 255}
	red    = color.RGBA{0xc6, 0x28, 0x28, 255}
	green  = color.RGBA{0x2e, 0x7d, 0x32, 255}
	accent = color.RGBA{0xff, 0xb3, 0x00, 255}
)

func windowMain(args []string) int {
	if len(args) != 2 {
		return 2
	}
	yes, err := show(args[0] == "ask", args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !yes {
		return exitNo
	}
	return 0
}

type button struct {
	text string
	fill color.RGBA
	yes  bool
	at   image.Rectangle
}

type fonts struct {
	normal, bold font.Face
	scale        float64
}

func newFonts(scale float64) (f fonts, err error) {
	face := func(ttf []byte, size float64) font.Face {
		p, e := opentype.Parse(ttf)
		if e != nil {
			err = e
			return nil
		}
		c, e := opentype.NewFace(p, &opentype.FaceOptions{Size: size * scale, DPI: 72, Hinting: font.HintingFull})
		if e != nil {
			err = e
		}
		return c
	}
	return fonts{face(goregular.TTF, 15), face(gobold.TTF, 15), scale}, err
}

func (f fonts) px(n int) int { return int(float64(n)*f.scale + 0.5) }

func textWidth(f font.Face, s string) int { return font.MeasureString(f, s).Ceil() }

func drawText(img draw.Image, f font.Face, c color.Color, x, middle int, s string) {
	m := f.Metrics()
	d := font.Drawer{Dst: img, Src: image.NewUniform(c), Face: f, Dot: fixed.P(x, middle+(m.Ascent-m.Descent).Ceil()/2)}
	d.DrawString(s)
}

func wrap(f font.Face, s string, width int) (lines []string) {
	for part := range strings.Lines(s) {
		line := ""
		for _, w := range strings.Fields(part) {
			if line != "" && textWidth(f, line+" "+w) > width {
				lines, line = append(lines, line), ""
			}
			line = strings.TrimSpace(line + " " + w)
		}
		lines = append(lines, line)
	}
	return lines
}

func (f fonts) button(img draw.Image, b *button, right, middle int) {
	w, h := textWidth(f.bold, b.text)+f.px(32), f.px(34)
	b.at = image.Rect(right-w, middle-h/2, right, middle-h/2+h)
	draw.Draw(img, b.at, image.NewUniform(b.fill), image.Point{}, draw.Src)
	drawText(img, f.bold, color.White, b.at.Min.X+f.px(16), middle, b.text)
}

// question draws the window that asks; the first line of the text is the question itself.
func (f fonts) question(text string) (*image.RGBA, []*button) {
	pad, width, line := f.px(24), f.px(560), f.px(23)
	first, rest, _ := strings.Cut(text, "\n")
	head, body := wrap(f.bold, first, width-2*pad), wrap(f.normal, rest, width-2*pad)
	height := pad + line*(len(head)+len(body)) + f.px(10) + f.px(24) + f.px(34) + pad
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(accent), image.Point{}, draw.Src)
	draw.Draw(img, img.Bounds().Inset(f.px(2)), image.NewUniform(dark), image.Point{}, draw.Src)
	y := pad + line/2
	for _, l := range head {
		drawText(img, f.bold, color.White, pad, y, l)
		y += line
	}
	y += f.px(10)
	for _, l := range body {
		drawText(img, f.normal, light, pad, y, l)
		y += line
	}
	yes := &button{text: i18n.T("Allow"), fill: green, yes: true}
	no := &button{text: i18n.T("Decline"), fill: red}
	middle := height - pad - f.px(17)
	f.button(img, yes, width-pad, middle)
	f.button(img, no, yes.at.Min.X-f.px(12), middle)
	drawText(img, f.bold, accent, pad, middle, "Hearthguard")
	return img, []*button{yes, no}
}

// bar draws the sign that is there as long as the screen is shared.
func (f fonts) bar(text string) (*image.RGBA, []*button) {
	end := &button{text: i18n.T("End"), fill: dark}
	pad := f.px(14)
	width := pad + f.px(22) + textWidth(f.bold, text) + pad + textWidth(f.bold, end.text) + f.px(32) + f.px(5)
	height := f.px(44)
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(red), image.Point{}, draw.Src)
	r := f.px(6)
	for y := -r; y <= r; y++ {
		for x := -r; x <= r; x++ {
			if x*x+y*y <= r*r {
				img.Set(pad+r+x, height/2+y, color.White)
			}
		}
	}
	drawText(img, f.bold, color.White, pad+f.px(22), height/2, text)
	f.button(img, end, width-f.px(5), height/2)
	return img, []*button{end}
}

func show(ask bool, text string) (bool, error) {
	xgb.Logger.SetOutput(discard{})
	c, err := xgb.NewConn()
	if err != nil {
		return false, err
	}
	defer c.Close()
	root := xproto.Setup(c).DefaultScreen(c)
	if root.RootDepth != 24 && root.RootDepth != 32 {
		return false, errors.New("color depth of the screen")
	}
	if err := randr.Init(c); err != nil {
		return false, err
	}
	randr.QueryVersion(c, 1, 5).Reply()
	f, err := newFonts(scaleOf(c, root.Root))
	if err != nil {
		return false, err
	}
	draw := f.bar
	if ask {
		draw = f.question
	}
	img, buttons := draw(text)
	size := img.Bounds().Size()
	all, main := monitors(c, root)
	where := func() (x, y int) {
		x = main.x + (main.w-size.X)/2
		if ask {
			return x, main.y + (main.h-size.Y)/2
		}
		return x, main.y
	}
	x, y := where()

	win, err := xproto.NewWindowId(c)
	if err != nil {
		return false, err
	}
	err = xproto.CreateWindowChecked(c, root.RootDepth, win, root.Root, int16(x), int16(y), uint16(size.X), uint16(size.Y), 0,
		xproto.WindowClassInputOutput, root.RootVisual, xproto.CwBackPixel|xproto.CwOverrideRedirect|xproto.CwEventMask,
		[]uint32{0, 1, xproto.EventMaskExposure | xproto.EventMaskButtonPress | xproto.EventMaskButtonRelease | xproto.EventMaskButtonMotion | xproto.EventMaskVisibilityChange | xproto.EventMaskStructureNotify}).Check()
	if err != nil {
		return false, err
	}
	xproto.ChangeProperty(c, xproto.PropModeReplace, win, xproto.AtomWmName, xproto.AtomString, 8, 11, []byte("Hearthguard"))
	gc, err := xproto.NewGcontextId(c)
	if err != nil {
		return false, err
	}
	xproto.CreateGC(c, gc, xproto.Drawable(win), 0, nil)
	if err := xproto.MapWindowChecked(c, win).Check(); err != nil {
		return false, err
	}
	paint := func() { put(c, win, gc, root.RootDepth, img) }
	raise := func() { xproto.ConfigureWindow(c, win, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove}) }
	paint()
	fmt.Println(all)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM)
	first, _, _ := strings.Cut(text, "\n")
	told := make(chan func(), 1)
	go func() { told <- notify(first) }() // may take a while if the service has to start
	defer func() {
		select {
		case close := <-told:
			close()
		case <-time.After(500 * time.Millisecond):
		}
	}()

	events := make(chan xgb.Event)
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		for {
			e, err := c.WaitForEvent()
			if e == nil && err == nil {
				return // the desktop has ended
			}
			if e != nil {
				events <- e
			}
		}
	}()
	start, raised := time.Now(), time.Time{}
	var pressed *button
	var grab *image.Point // the bar is being moved to the side
	at := func(x, y int16) *button {
		for _, b := range buttons {
			if image.Pt(int(x), int(y)).In(b.at) {
				return b
			}
		}
		return nil
	}
	tick := time.NewTicker(2 * time.Second)
	for {
		select {
		case <-stop:
			return false, nil
		case <-gone:
			return false, errors.New("the desktop has ended")
		case <-tick.C:
			raise()
			now, m := monitors(c, root)
			if now != all { // other monitors, or arranged differently
				all, main = now, m
				x, y = where()
				xproto.ConfigureWindow(c, win, xproto.ConfigWindowX|xproto.ConfigWindowY, []uint32{uint32(int32(x)), uint32(int32(y))})
				fmt.Println(all)
			}
		case e := <-events:
			switch e := e.(type) {
			case xproto.ExposeEvent:
				if e.Count == 0 {
					paint()
				}
			case xproto.VisibilityNotifyEvent:
				if e.State != xproto.VisibilityUnobscured && time.Since(raised) > 200*time.Millisecond {
					raised = time.Now()
					raise()
				}
			case xproto.UnmapNotifyEvent, xproto.DestroyNotifyEvent:
				return false, nil
			case xproto.ButtonPressEvent:
				if e.Detail == 1 {
					if pressed = at(e.EventX, e.EventY); pressed == nil && !ask {
						grab = &image.Point{X: int(e.RootX) - x, Y: 0}
					}
				}
			case xproto.MotionNotifyEvent:
				if grab != nil { // sideways only, and never out of the monitor
					x = min(max(int(e.RootX)-grab.X, main.x), max(main.x, main.x+main.w-size.X))
					xproto.ConfigureWindow(c, win, xproto.ConfigWindowX, []uint32{uint32(int32(x))})
				}
			case xproto.ButtonReleaseEvent:
				if e.Detail != 1 {
					continue
				}
				grab = nil
				if b := at(e.EventX, e.EventY); b != nil && b == pressed && (!b.yes || time.Since(start) >= minAnswer) {
					return b.yes, nil
				}
				pressed = nil
			}
		}
	}
}

type discard struct{}

func (discard) Write(b []byte) (int, error) { return len(b), nil }

// put sends the picture in strips, because the length of a request is limited.
func put(c *xgb.Conn, win xproto.Window, gc xproto.Gcontext, depth byte, img *image.RGBA) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	rows := max(200_000/(w*4), 1)
	for y := 0; y < h; y += rows {
		n := min(rows, h-y)
		data := make([]byte, 0, w*n*4)
		for p := img.Pix[y*img.Stride : (y+n)*img.Stride]; len(p) > 0; p = p[4:] {
			data = append(data, p[2], p[1], p[0], 255)
		}
		xproto.PutImage(c, xproto.ImageFormatZPixmap, xproto.Drawable(win), gc, uint16(w), uint16(n), 0, int16(y), 0, depth, data)
	}
}

// monitors in the form that parsePlaces reads, and the most important one
func monitors(c *xgb.Conn, root *xproto.ScreenInfo) (string, place) {
	main := place{w: int(root.WidthInPixels), h: int(root.HeightInPixels)}
	r, err := randr.GetMonitors(c, root.Root, true).Reply()
	if err != nil || len(r.Monitors) == 0 {
		return "-", main
	}
	var all []string
	for i, m := range r.Monitors {
		name := "?"
		if a, err := xproto.GetAtomName(c, m.Name).Reply(); err == nil {
			name = strings.NewReplacer(" ", "_", ":", "_").Replace(a.Name)
		}
		p := place{name, int(m.X), int(m.Y), int(m.Width), int(m.Height)}
		if i == 0 || m.Primary {
			main = p
		}
		all = append(all, fmt.Sprintf("%s:%d:%d:%d:%d", p.name, p.x, p.y, p.w, p.h))
	}
	return strings.Join(all, " "), main
}

// scaleOf: desktops with a larger display say so in the resources of the X server.
func scaleOf(c *xgb.Conn, root xproto.Window) float64 {
	r, err := xproto.GetProperty(c, false, root, xproto.AtomResourceManager, xproto.AtomString, 0, 1<<16).Reply()
	if err != nil {
		return 1
	}
	for l := range strings.Lines(string(r.Value)) {
		if v, ok := strings.CutPrefix(l, "Xft.dpi:"); ok {
			if dpi, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
				return min(max(dpi/96, 1), 4)
			}
		}
	}
	return 1
}
