// hearthguard-screen runs on a managed PC while somebody looks at its screen from the main PC.
// It is started as root over SSH and ends with the connection. It asks the person at the PC,
// shows a bar as long as the screen is shared, and passes on pictures and input.
package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/syslog"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/screen"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "window" {
		os.Exit(windowMain(os.Args[2:]))
	}
	from := flag.String("from", "?", "name of the main PC")
	unattended := flag.Bool("unattended", false, "allowed without asking as long as nobody is logged in")
	video := flag.String("video", "", "path of hearthguard-video")
	width := flag.Int("width", 3840, "largest width of the picture")
	rate := flag.Int("rate", 25000, "kbit/s")
	flag.Parse()
	if os.Getuid() != 0 || *video == "" {
		fmt.Fprintln(os.Stderr, "started by Hearthguard")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer stop()
	signal.Ignore(syscall.SIGPIPE)
	lock, err := onlyOne()
	if err != nil {
		screen.Write(os.Stdout, screen.Failed, []byte(err.Error()))
		os.Exit(1)
	}
	defer lock.Close()
	h := &host{from: *from, unattended: *unattended, out: os.Stdout, sys: system{}}
	if log, err := syslog.New(syslog.LOG_NOTICE|syslog.LOG_AUTH, "hearthguard-screen"); err == nil {
		h.log = func(s string) { log.Notice(s) }
	}
	cmd := exec.CommandContext(ctx, *video, "grab", fmt.Sprint(*width), fmt.Sprint(*rate))
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	in, err1 := cmd.StdinPipe()
	pictures, err2 := cmd.StdoutPipe()
	if err := errors.Join(err1, err2, cmd.Start()); err != nil {
		h.fail(err.Error())
		os.Exit(1)
	}
	h.video = in
	h.run(ctx, os.Stdin, pictures, func() string { cmd.Wait(); return strings.TrimSpace(errOut.String()) })
	cmd.Process.Kill()
}

// onlyOne: two bars would cover each other, and nobody would know who is connected. A
// connection that has broken off is noticed after aliveTime.
func onlyOne() (*os.File, error) {
	f, err := os.OpenFile("/run/hearthguard-screen.lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for until := time.Now().Add(aliveTime + 5*time.Second); ; time.Sleep(200 * time.Millisecond) {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if time.Now().After(until) {
			f.Close()
			return nil, errors.New(i18n.T("Somebody else is connected to the screen of this PC right now."))
		}
	}
}

// person is somebody who is logged in at the PC itself, not over the network.
type person struct {
	session, name string
	uid           int
	active        bool // sits in front of the screen right now
	desktop       bool // has windows
	display       string
}

// window is a question or the bar on the person's screen.
type window interface {
	Wait() (yes bool, err error)
	Close()
}

// what the host needs from the system; tests replace it.
type outside interface {
	people() ([]person, error)
	ask(p person, text string) (window, error)
	notice(p person, text string, places func([]place)) (window, error)
	input() (input, error)
}

type input interface {
	event(typ, code uint16, value int32)
	sync()
	Close()
}

// place of a monitor on the desktop
type place struct {
	name       string
	x, y, w, h int
}

type host struct {
	from       string
	unattended bool
	sys        outside
	log        func(string)
	video      io.Writer

	outMu sync.Mutex
	out   io.Writer

	mu       sync.Mutex // the fields below
	allowed  bool
	dev      input
	monitors []screen.Monitor
	chosen   int
	places   []place
	entered  time.Time // the main PC last pressed Enter or a mouse button
}

func (h *host) send(kind byte, data []byte) {
	h.outMu.Lock()
	defer h.outMu.Unlock()
	screen.Write(h.out, kind, data) // if nobody listens, reading ends as well
}

func (h *host) state(s string) { h.send(screen.State, []byte(s)) }
func (h *host) fail(s string)  { h.send(screen.Failed, []byte(s)) }
func (h *host) record(s string) {
	if h.log != nil {
		h.log(s)
	}
}

func (h *host) tell(cmd string) { io.WriteString(h.video, cmd+"\n") }

// allow opens or closes the screen for the main PC. Without it no picture leaves the PC and no
// input gets in.
func (h *host) allow(on bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if on == h.allowed {
		return nil
	}
	if on {
		dev, err := h.sys.input()
		if err != nil {
			return err
		}
		h.dev = dev
	} else {
		h.dev.Close() // also lets go of every key
		h.dev = nil
	}
	h.allowed = on
	if on {
		h.tell("go")
	} else {
		h.tell("pause")
	}
	return nil
}

const (
	answerTime = time.Minute      // for the question
	aliveTime  = 10 * time.Second // without a sign of the main PC the connection is over
	loginTime  = 40 * time.Second // a desktop that has just started may take this long to show a window
	enterTime  = 15 * time.Second // from Enter on the login screen until the session is there
)

func (h *host) run(ctx context.Context, in, pictures io.Reader, videoEnd func() string) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer h.allow(false)
	alive := make(chan struct{}, 1)
	go func() {
		defer cancel()
		for {
			kind, data, err := screen.Read(in)
			if err != nil {
				return
			}
			select {
			case alive <- struct{}{}:
			default:
			}
			h.command(kind, data)
		}
	}()
	go func() {
		defer cancel()
		for {
			kind, data, err := screen.Read(pictures)
			if err != nil {
				if ctx.Err() == nil {
					h.fail(i18n.T("The picture of the screen cannot be read there.") + " " + videoEnd())
				}
				return
			}
			h.picture(kind, data)
		}
	}()
	go func() {
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case <-alive:
			case <-time.After(aliveTime):
				return
			}
		}
	}()
	h.watch(ctx)
}

func (h *host) picture(kind byte, data []byte) {
	h.mu.Lock()
	if kind == screen.Outputs {
		h.monitors, h.chosen = screen.ParseOutputs(string(data))
	}
	ok := h.allowed
	h.mu.Unlock()
	if ok || kind == screen.Outputs {
		h.send(kind, data)
	}
}

// decision about who may look, for the person who is there right now
type decision struct {
	state string // screen.Allowed …
	err   error
	bar   window
}

// watch asks whoever is at the PC, again if that changes, and ends when they do not want it.
func (h *host) watch(ctx context.Context) {
	who, first := "", true
	empty, own := false, "" // nobody was logged in; the session the main PC has logged in to itself
	var bar window
	closeBar := func() {
		if bar != nil {
			bar.Close()
			bar = nil
		}
	}
	defer func() { closeBar() }()
	var stopAsking context.CancelFunc = func() {}
	var decided chan decision
	var asking sync.WaitGroup
	forget := func() { // the answer was for a different situation
		stopAsking()
		if old := decided; old != nil {
			decided = nil
			asking.Go(func() {
				if d := <-old; d.bar != nil {
					d.bar.Close()
				}
			})
		}
	}
	defer func() { // the windows need a moment to take their notifications away
		forget()
		asking.Wait()
	}()
	ended := make(chan window, 4)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		people, err := h.sys.people()
		if err != nil {
			h.fail(err.Error())
			return
		}
		now, p, active := "", person{}, 0
		for _, q := range people {
			if now += q.session + " "; q.active {
				now += "* "
				p = q
				active++
			}
		}
		if first || now != who {
			first, who = false, now
			if empty && len(people) == 1 && h.justEntered() {
				own = people[0].session
			}
			empty = len(people) == 0
			h.allow(false)
			forget()
			closeBar()
			switch {
			case len(people) == 0 && !h.unattended:
				h.record("refused, nobody is logged in: " + h.from)
				h.state(screen.Nobody)
				return
			case len(people) == 0:
				if err := h.allow(true); err != nil {
					h.fail(err.Error())
					return
				}
				h.record("nobody is logged in, screen shared with " + h.from)
				h.state(screen.Unattended)
			case active == 0 && len(people) == 1 && people[0].session == own && h.justEntered():
				who = "" // the login screen is still in front: look again
				h.state(screen.Starting)
			case active != 1 || !p.desktop: // several: each has a seat of their own, and all monitors can be seen
				h.state(screen.Unreachable)
				return
			default:
				decide, state := h.question, screen.Asking
				if p.session == own { // whoever would be asked is the one at the main PC
					decide, state = h.ownLogin, screen.Starting
					h.record("logged in from there, not asked: " + h.from)
				}
				h.state(state)
				askCtx, stop := context.WithCancel(ctx)
				stopAsking = stop
				c := make(chan decision, 1)
				decided = c
				go func() {
					c <- decide(askCtx, p)
				}()
			}
		}
		select {
		case <-ctx.Done():
			return
		case d := <-decided:
			decided = nil
			if d.err != nil {
				h.fail(d.err.Error())
				return
			}
			if p.session != own { // nobody was asked there, that is already in the log
				h.record(d.state + " by " + p.name + ": " + h.from)
			}
			if d.state != screen.Allowed {
				h.state(d.state)
				return
			}
			bar = d.bar
			go func() { d.bar.Wait(); ended <- d.bar }()
			if err := h.allow(true); err != nil {
				h.fail(err.Error())
				return
			}
			h.state(screen.Allowed)
		case w := <-ended:
			if w == bar { // closed there, or it crashed: never without the bar
				h.allow(false)
				h.record("ended by " + p.name + ": " + h.from)
				h.state(screen.Ended)
				return
			}
		case <-tick.C:
		}
	}
}

// justEntered: did the main PC confirm something just now, like a password on the login screen?
// Somebody at the PC could log in at the same moment; they still get the bar and can end it.
func (h *host) justEntered() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return time.Since(h.entered) < enterTime
}

// patiently opens a window on a desktop that may still be starting.
func patiently(ctx context.Context, open func() (window, error)) (window, error) {
	w, err := open()
	for until := time.Now().Add(loginTime); err != nil && time.Now().Before(until); w, err = open() {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return w, err
}

func (h *host) bar(p person) (window, error) {
	return h.sys.notice(p, fmt.Sprintf(i18n.T("“%s” sees and controls this screen"), h.from), func(l []place) {
		h.mu.Lock()
		h.places = l
		h.mu.Unlock()
	})
}

// ownLogin needs no answer, but the bar like everybody else.
func (h *host) ownLogin(ctx context.Context, p person) decision {
	bar, err := patiently(ctx, func() (window, error) { return h.bar(p) })
	return decision{state: screen.Allowed, bar: bar, err: err}
}

func (h *host) question(ctx context.Context, p person) (d decision) {
	text := fmt.Sprintf(i18n.T("“%s” would like to see and control your screen."), h.from) + "\n" +
		i18n.T("Everything on it can be seen, also open messages. You can end it at any time with the bar at the top of the screen.")
	w, err := patiently(ctx, func() (window, error) { return h.sys.ask(p, text) })
	if err != nil {
		return decision{err: fmt.Errorf("%s %w", i18n.T("The question cannot be shown on the screen there."), err)}
	}
	type answer struct {
		yes bool
		err error
	}
	c := make(chan answer, 1)
	go func() { yes, err := w.Wait(); c <- answer{yes, err} }()
	defer w.Close()
	select {
	case <-ctx.Done():
		return d
	case <-time.After(answerTime):
		return decision{state: screen.NoAnswer}
	case a := <-c:
		if a.err != nil {
			return decision{err: fmt.Errorf("%s %w", i18n.T("The question cannot be shown on the screen there."), a.err)}
		}
		if !a.yes {
			return decision{state: screen.Declined}
		}
	}
	bar, err := h.bar(p)
	return decision{state: screen.Allowed, bar: bar, err: err}
}

// command carries out what the main PC sends.
func (h *host) command(kind byte, d []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	u16 := func(i int) uint16 { return binary.BigEndian.Uint16(d[i:]) }
	switch {
	case kind == screen.Ack && len(d) == 4:
		h.tell(fmt.Sprintf("ack %d", binary.BigEndian.Uint32(d)))
	case kind == screen.Choose && len(d) == 1:
		h.tell(fmt.Sprintf("output %d", d[0]))
	case kind == screen.Refresh:
		h.tell("key")
	case !h.allowed:
	case kind == screen.Key && len(d) == 3 && u16(0) > 0 && u16(0) < firstButton:
		if d[2]&1 == 1 && (u16(0) == keyEnter || u16(0) == keyPadEnter) {
			h.entered = time.Now()
		}
		h.dev.event(evKey, u16(0), int32(d[2]&1))
		h.dev.sync()
	case kind == screen.Button && len(d) == 3 && u16(0) >= firstButton && u16(0) < firstButton+buttons:
		if d[2]&1 == 1 {
			h.entered = time.Now()
		}
		h.dev.event(evKey, u16(0), int32(d[2]&1))
		h.dev.sync()
	case kind == screen.Move && len(d) == 4:
		x, y := onDesktop(h.monitors, h.chosen, h.places, int(u16(0)), int(u16(2)))
		h.dev.event(evAbs, 0, x)
		h.dev.event(evAbs, 1, y)
		h.dev.sync()
	case kind == screen.Wheel && len(d) == 4:
		h.wheel(relWheel, wheelHiRes, int16(u16(0)))
		h.wheel(relHWheel, hWheelHiRes, int16(u16(2)))
		h.dev.sync()
	}
}

func (h *host) wheel(code, fine uint16, v int16) {
	if v != 0 {
		h.dev.event(evRel, fine, int32(v))
		if n := int32(v) / 120; n != 0 {
			h.dev.event(evRel, code, n)
		}
	}
}

const absMax = 65535

// onDesktop turns a point on a monitor into one on the whole desktop, because that is what the
// pointer of a virtual mouse refers to.
func onDesktop(monitors []screen.Monitor, chosen int, places []place, x, y int) (int32, int32) {
	if len(monitors) < 2 || chosen >= len(monitors) {
		return int32(x), int32(y)
	}
	p := findPlace(monitors, chosen, places)
	if p == nil { // nobody knows how they are arranged: usually side by side
		places = nil
		at := 0
		for _, m := range monitors {
			places = append(places, place{m.Name, at, 0, m.W, m.H})
			at += m.W
		}
		p = &places[chosen]
	}
	x0, y0, x1, y1 := p.x, p.y, p.x+p.w, p.y+p.h
	for _, q := range places {
		x0, y0, x1, y1 = min(x0, q.x), min(y0, q.y), max(x1, q.x+q.w), max(y1, q.y+q.h)
	}
	scale := func(from, size, v, low, high int) int32 {
		return int32(((from-low)*absMax + size*v) / max(high-low, 1))
	}
	return scale(p.x, p.w, x, x0, x1), scale(p.y, p.h, y, y0, y1)
}

func findPlace(monitors []screen.Monitor, chosen int, places []place) *place {
	m := monitors[chosen]
	short := func(s string) string { return strings.ReplaceAll(s, "HDMI-A-", "HDMI-") } // the name under X11
	byName := func(name string) *place {
		for i := range places {
			if short(places[i].name) == short(name) {
				return &places[i]
			}
		}
		return nil
	}
	// some drivers count differently under X11: then the same name means another monitor
	if !slices.ContainsFunc(monitors, func(m screen.Monitor) bool { return byName(m.Name) == nil }) {
		return byName(m.Name)
	}
	var same []*place
	for i := range places {
		if places[i].w == m.W && places[i].h == m.H {
			same = append(same, &places[i])
		}
	}
	if len(same) == 1 {
		return same[0]
	}
	if len(places) == len(monitors) {
		return &places[chosen]
	}
	return nil
}
