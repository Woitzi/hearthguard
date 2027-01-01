package main

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/screen"
)

// fake is a PC with people, windows and input devices that only exist here.
type fake struct {
	mu     sync.Mutex
	there  []person
	answer chan bool     // to the question
	end    chan struct{} // the person closes the bar
	bars   int
	events []int32
	noBar  bool
}

func (f *fake) people() ([]person, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.there), nil
}

type fakeWindow struct {
	wait  func(closed chan struct{}) bool
	gone  chan struct{}
	once  sync.Once
	after func()
}

func (w *fakeWindow) Wait() (bool, error) { return w.wait(w.gone), nil }
func (w *fakeWindow) Close()              { w.once.Do(func() { close(w.gone); w.after() }) }

func (f *fake) ask(person, string) (window, error) {
	return &fakeWindow{gone: make(chan struct{}), after: func() {}, wait: func(c chan struct{}) bool {
		select {
		case a := <-f.answer:
			return a
		case <-c:
			return false
		}
	}}, nil
}

func (f *fake) notice(person, string, func([]place)) (window, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.noBar {
		return nil, errors.New("no bar")
	}
	f.bars++
	return &fakeWindow{gone: make(chan struct{}), after: func() { f.mu.Lock(); f.bars--; f.mu.Unlock() }, wait: func(c chan struct{}) bool {
		select {
		case <-f.end:
		case <-c:
		}
		return false
	}}, nil
}

func (f *fake) input() (input, error) { return f, nil }
func (f *fake) event(typ, code uint16, v int32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, int32(typ), int32(code), v)
}
func (f *fake) sync()  {}
func (f *fake) Close() {}

type session struct {
	t        *testing.T
	f        *fake
	in       *io.PipeWriter
	pictures *io.PipeWriter
	got      chan string // state or the kind of another message
	over     chan struct{}
}

func start(t *testing.T, f *fake, unattended bool) *session {
	f.answer, f.end = make(chan bool), make(chan struct{})
	inR, inW := io.Pipe()
	picR, picW := io.Pipe()
	outR, outW := io.Pipe()
	s := &session{t, f, inW, picW, make(chan string, 100), make(chan struct{})}
	h := &host{from: "main", unattended: unattended, sys: f, out: outW, video: io.Discard}
	go func() {
		h.run(context.Background(), inR, picR, func() string { return "" })
		outW.Close()
		close(s.over)
	}()
	go func() {
		for {
			kind, data, err := screen.Read(outR)
			if err != nil {
				return
			}
			if kind == screen.State {
				s.got <- string(data)
			} else {
				s.got <- string(kind)
			}
		}
	}()
	t.Cleanup(func() { inW.Close(); <-s.over })
	return s
}

func (s *session) want(what string) {
	s.t.Helper()
	select {
	case got := <-s.got:
		if got != what {
			s.t.Fatalf("got %q, want %q", got, what)
		}
	case <-time.After(5 * time.Second):
		s.t.Fatalf("%q did not come", what)
	}
}

func (s *session) ends() {
	s.t.Helper()
	select {
	case <-s.over:
	case <-time.After(5 * time.Second):
		s.t.Fatal("still running")
	}
}

// try sends a picture and a key; did they get through?
func (s *session) try() (picture, key bool) {
	s.t.Helper()
	s.f.mu.Lock()
	s.f.events = nil
	s.f.mu.Unlock()
	screen.Write(s.in, screen.Key, []byte{0, 30, 1})
	screen.Write(s.in, screen.Refresh, nil) // read after the key is done
	screen.Write(s.pictures, screen.Frame, make([]byte, 12))
	screen.Write(s.pictures, screen.Outputs, []byte("0 A:10:10")) // always gets through
	for {
		select {
		case g := <-s.got:
			if g == "f" {
				picture = true
				continue
			}
			if g != "o" {
				s.t.Fatalf("got %q", g)
			}
		case <-time.After(5 * time.Second):
			s.t.Fatal("nothing came")
		}
		break
	}
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	return picture, len(s.f.events) > 0
}

func (s *session) open(want bool) {
	s.t.Helper()
	if p, k := s.try(); p != want || k != want {
		s.t.Fatalf("picture %v, key %v, want %v", p, k, want)
	}
}

var anna = person{session: "2", name: "anna", uid: 1000, active: true, desktop: true}

func TestOnlyWithConsent(t *testing.T) {
	f := &fake{there: []person{anna}}
	s := start(t, f, true) // the exception does not count while somebody is logged in
	s.want(screen.Asking)
	s.open(false)
	f.answer <- true
	s.want(screen.Allowed)
	s.open(true)
	if f.bars != 1 {
		t.Error("no bar")
	}
	f.end <- struct{}{}
	s.want(screen.Ended)
	s.ends()
}

func TestDeclined(t *testing.T) {
	f := &fake{there: []person{anna}}
	s := start(t, f, false)
	s.want(screen.Asking)
	f.answer <- false
	s.want(screen.Declined)
	s.ends()
}

func TestNoBarNoPicture(t *testing.T) {
	f := &fake{there: []person{anna}, noBar: true}
	s := start(t, f, false)
	s.want(screen.Asking)
	f.answer <- true
	s.want("E")
	s.ends()
	if len(f.events) > 0 {
		t.Error("got in")
	}
}

func TestNobody(t *testing.T) {
	s := start(t, &fake{}, false)
	s.want(screen.Nobody)
	s.ends()

	f := &fake{}
	s = start(t, f, true)
	s.want(screen.Unattended)
	s.open(true)
	// somebody logs in: from now on they decide
	f.mu.Lock()
	f.there = []person{anna}
	f.mu.Unlock()
	s.want(screen.Asking)
	s.open(false)
	// and logs out again while being asked
	f.mu.Lock()
	f.there = nil
	f.mu.Unlock()
	s.want(screen.Unattended)
	s.open(true)
	// the text console, or the login screen in front of somebody's session
	other := anna
	other.active = false
	f.mu.Lock()
	f.there = []person{other}
	f.mu.Unlock()
	s.want(screen.Unreachable)
	s.ends()

	// two people at seats of their own: one cannot agree for the other
	second := person{session: "5", name: "ben", uid: 1001, active: true, desktop: true}
	s = start(t, &fake{there: []person{anna, second}}, true)
	s.want(screen.Unreachable)
	s.ends()
}

// Whoever logs in through the open screen is the one at the main PC: asking would be pointless.
func TestOwnLogin(t *testing.T) {
	login := func(s *session, kind byte, data []byte, p person) {
		screen.Write(s.in, kind, data)
		screen.Write(s.in, screen.Refresh, nil) // read after the input is done
		s.f.mu.Lock()
		s.f.there = []person{p}
		s.f.mu.Unlock()
	}
	for _, in := range []struct {
		kind byte
		data []byte
	}{{screen.Key, []byte{0, keyEnter, 1}}, {screen.Key, []byte{0, keyPadEnter, 1}}, {screen.Button, []byte{1, 0x10, 1}}} {
		f := &fake{}
		s := start(t, f, true)
		s.want(screen.Unattended)
		login(s, in.kind, in.data, anna)
		s.want(screen.Starting)
		s.want(screen.Allowed)
		s.open(true)
		f.mu.Lock()
		if f.bars != 1 {
			t.Error("no bar")
		}
		// somebody else is in front now: that is not the login from here
		away := anna
		away.active = false
		f.there = []person{away, {session: "5", name: "ben", uid: 1001, active: true, desktop: true}}
		f.mu.Unlock()
		s.want(screen.Asking)
		s.open(false)
		// back in the own session
		f.mu.Lock()
		f.there = []person{anna}
		f.mu.Unlock()
		s.want(screen.Starting)
		s.want(screen.Allowed)
		f.end <- struct{}{}
		s.want(screen.Ended)
		s.ends()
	}

	// the login screen may still be in front for a moment
	late := anna
	late.active = false
	f := &fake{}
	s := start(t, f, true)
	s.want(screen.Unattended)
	login(s, screen.Key, []byte{0, keyEnter, 1}, late)
	s.want(screen.Starting)
	s.open(false)
	f.mu.Lock()
	f.there = []person{anna}
	f.mu.Unlock()
	for got := screen.Starting; got != screen.Allowed; {
		if got = <-s.got; got != screen.Starting && got != screen.Allowed {
			t.Fatal(got)
		}
	}
	s.open(true)

	// moving the mouse or letting go of a key logs nobody in
	for _, in := range []struct {
		kind byte
		data []byte
	}{{screen.Move, []byte{0, 1, 0, 1}}, {screen.Key, []byte{0, keyEnter, 0}}} {
		s := start(t, &fake{}, true)
		s.want(screen.Unattended)
		login(s, in.kind, in.data, anna)
		s.want(screen.Asking)
	}
}

func TestSessions(t *testing.T) {
	out := func(class, seat, typ, state string) string {
		return "Name=anna\nUser=1000\nSeat=" + seat + "\nClass=" + class + "\nType=" + typ + "\nState=" + state + "\nActive=yes\nDisplay=:0\n"
	}
	for _, c := range []struct {
		out  string
		want bool
	}{
		{out("user", "seat0", "wayland", "active"), true}, {out("user", "seat0", "tty", "active"), true},
		{out("user-early", "seat0", "x11", "active"), true}, {out("user", "", "tty", "active"), false},
		{out("greeter", "seat0", "wayland", "active"), false}, {out("user", "seat0", "x11", "closing"), false}, {"", false},
	} {
		if p, ok := parseSession("1", c.out); ok != c.want || ok && (p.name != "anna" || p.desktop != !strings.Contains(c.out, "tty")) {
			t.Errorf("%q: %+v %v", c.out, p, ok)
		}
	}
}

func TestOnDesktop(t *testing.T) {
	two := []screen.Monitor{{Name: "DP-4", W: 2560, H: 1440}, {Name: "HDMI-A-2", W: 1920, H: 1080}}
	places := parsePlaces("HDMI-2:0:0:1920:1080 DP-4:1920:0:2560:1440")
	for _, c := range []struct {
		chosen, x, y int
		places       []place
		wx, wy       int32
	}{
		{0, 0, 0, places, 1920 * 65535 / 4480, 0}, {0, 65535, 65535, places, 65535, 65535},
		{1, 65535, 65535, places, 1920 * 65535 / 4480, 1080 * 65535 / 1440},
		{1, 0, 0, nil, 2560 * 65535 / 4480, 0},
	} {
		if x, y := onDesktop(two, c.chosen, c.places, c.x, c.y); max(x-c.wx, c.wx-x, y-c.wy, c.wy-y) > 1 {
			t.Errorf("%+v: %d %d", c, x, y)
		}
	}
	same := []screen.Monitor{{Name: "HDMI-A-1", W: 1920, H: 1080}, {Name: "HDMI-A-2", W: 1920, H: 1080}}
	if p := findPlace(same, 0, parsePlaces("HDMI-A-0:0:0:1920:1080 HDMI-A-1:1920:0:1920:1080")); p == nil || p.x != 0 {
		t.Error("another way of counting", p)
	}
	if x, y := onDesktop(two[:1], 0, places, 5, 6); x != 5 || y != 6 {
		t.Error(x, y)
	}
}

func TestCommandsAreChecked(t *testing.T) {
	f := &fake{}
	h := &host{allowed: true, dev: f, video: io.Discard}
	for _, d := range [][]byte{nil, {1}, {0, 0, 1}, {1, 0x10, 1}, {0xff, 0xff, 1}} {
		h.command(screen.Key, d) // too short, or not a key
	}
	h.command(screen.Button, []byte{0, 30, 1})
	h.command(screen.Move, []byte{1})
	h.command(screen.Wheel, []byte{1})
	h.command('?', nil)
	if len(f.events) > 0 {
		t.Error(f.events)
	}
	down := int16(-240)
	h.command(screen.Wheel, binary.BigEndian.AppendUint16(nil, uint16(down))[:2:2])
	h.command(screen.Wheel, append(binary.BigEndian.AppendUint16(nil, uint16(down)), 0, 0))
	if !slices.Equal(f.events, []int32{evRel, wheelHiRes, -240, evRel, relWheel, -2}) {
		t.Error(f.events)
	}
}
