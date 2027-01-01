package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

type system struct{}

func output(cmd *exec.Cmd) (string, error) {
	out, err := cmd.Output()
	if e := (*exec.ExitError)(nil); errors.As(err, &e) && len(e.Stderr) > 0 {
		err = errors.New(strings.TrimSpace(string(e.Stderr)))
	}
	return string(out), err
}

func (system) people() ([]person, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	list, err := output(exec.CommandContext(ctx, "loginctl", "list-sessions", "--no-legend"))
	if err != nil {
		return nil, fmt.Errorf("loginctl: %w", err)
	}
	var people []person
	for l := range strings.Lines(list) {
		f := strings.Fields(l)
		if len(f) == 0 {
			continue
		}
		out, err := output(exec.CommandContext(ctx, "loginctl", "show-session", f[0], "-p", "Name", "-p", "User", "-p", "Seat", "-p", "Class", "-p", "Type", "-p", "State", "-p", "Active", "-p", "Display"))
		if err != nil {
			if _, gone := os.Stat("/run/systemd/sessions/" + f[0]); errors.Is(gone, os.ErrNotExist) {
				continue // it has just ended
			}
			return nil, fmt.Errorf("loginctl: %w", err) // nobody may be overlooked
		}
		if p, ok := parseSession(f[0], out); ok {
			people = append(people, p)
		}
	}
	return people, nil
}

func parseSession(id, out string) (person, bool) {
	m := map[string]string{}
	for l := range strings.Lines(out) {
		k, v, _ := strings.Cut(strings.TrimSpace(l), "=")
		m[k] = v
	}
	uid, err := strconv.Atoi(m["User"])
	if err != nil || m["Seat"] == "" || !strings.HasPrefix(m["Class"], "user") || m["State"] == "closing" {
		return person{}, false // over the network, or the login screen
	}
	return person{session: id, name: m["Name"], uid: uid, active: m["Active"] == "yes",
		desktop: m["Type"] == "wayland" || m["Type"] == "x11", display: m["Display"]}, true
}

// asPerson prepares a program that runs with the rights of the person.
func asPerson(ctx context.Context, p person, env []string, name string, args ...string) (*exec.Cmd, error) {
	u, err := user.LookupId(strconv.Itoa(p.uid))
	if err != nil {
		return nil, err
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = "/"
	run := "/run/user/" + strconv.Itoa(p.uid)
	cmd.Env = append([]string{"HOME=" + u.HomeDir, "USER=" + u.Username, "PATH=/usr/local/bin:/usr/bin:/bin", "XDG_RUNTIME_DIR=" + run,
		"DBUS_SESSION_BUS_ADDRESS=unix:path=" + run + "/bus", "HEARTHGUARD_LANG=" + i18n.Lang()}, env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(p.uid), Gid: uint32(gid)}, Pdeathsig: syscall.SIGKILL}
	return cmd, nil
}

// desktopEnv: how a program finds the person's screen. Under Wayland that is Xwayland.
func desktopEnv(p person) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m := map[string]string{"DISPLAY": p.display}
	if cmd, err := asPerson(ctx, p, nil, "systemctl", "--user", "show-environment"); err == nil {
		out, _ := output(cmd)
		for l := range strings.Lines(out) {
			if k, v, _ := strings.Cut(strings.TrimSpace(l), "="); k == "DISPLAY" || k == "XAUTHORITY" || k == "LANG" {
				m[k] = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(v, "$"), "'"), "'")
			}
		}
	}
	if m["XAUTHORITY"] == "" {
		if u, err := user.LookupId(strconv.Itoa(p.uid)); err == nil {
			m["XAUTHORITY"] = filepath.Join(u.HomeDir, ".Xauthority")
		}
	}
	var env []string
	for k, v := range m {
		if v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// program is a window in a process of its own that belongs to the person.
type program struct {
	cmd    *exec.Cmd
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

func (p *program) Wait() (bool, error) {
	<-p.done
	if e := (*exec.ExitError)(nil); errors.As(p.err, &e) && e.ExitCode() == exitNo {
		return false, nil
	}
	return p.err == nil, p.err
}

func (p *program) Close() { p.cancel(); <-p.done }

func open(p person, line func(string), args ...string) (window, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd, err := asPerson(ctx, p, desktopEnv(p), exe, append([]string{"window"}, args...)...)
	if err != nil {
		cancel()
		return nil, err
	}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) } // it takes its notification away
	cmd.WaitDelay = time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	var problem strings.Builder
	cmd.Stderr = &problem
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	w := &program{cmd: cmd, cancel: cancel, done: make(chan struct{})}
	shown := make(chan struct{})
	go func() {
		s, first := bufio.NewScanner(out), true
		for s.Scan() {
			if line != nil {
				line(s.Text())
			}
			if first { // it says something as soon as the window is there
				first = false
				close(shown)
			}
		}
		if w.err = cmd.Wait(); w.err != nil && problem.Len() > 0 {
			if e := (*exec.ExitError)(nil); !errors.As(w.err, &e) || e.ExitCode() != exitNo {
				w.err = errors.New(strings.TrimSpace(problem.String()))
			}
		}
		close(w.done)
	}()
	select {
	case <-shown:
		return w, nil
	case <-w.done:
		cancel()
		return nil, fmt.Errorf("%w", errors.Join(w.err, errNoWindow))
	case <-time.After(10 * time.Second):
		w.Close()
		return nil, errNoWindow
	}
}

var errNoWindow = errors.New(i18n.T("no window possible"))

func (system) ask(p person, text string) (window, error) { return open(p, nil, "ask", text) }

func (system) notice(p person, text string, places func([]place)) (window, error) {
	return open(p, func(l string) { places(parsePlaces(l)) }, "notice", text)
}

// parsePlaces reads "name:x:y:width:height …"
func parsePlaces(l string) (list []place) {
	for _, m := range strings.Fields(l) {
		f := strings.Split(m, ":")
		if len(f) != 5 {
			continue
		}
		var n [4]int
		for i := range n {
			n[i], _ = strconv.Atoi(f[i+1])
		}
		list = append(list, place{f[0], n[0], n[1], n[2], n[3]})
	}
	return list
}

// ── Virtual keyboard and mouse ──

const (
	evSyn, evKey, evRel, evAbs = 0, 1, 2, 3
	relHWheel, relWheel        = 6, 8
	wheelHiRes, hWheelHiRes    = 11, 12 // the same in 1/120 notches
	firstButton, buttons       = 0x110, 5
	lastKey                    = 248
	keyEnter, keyPadEnter      = 28, 96

	uiSetEvBit, uiSetKeyBit, uiSetRelBit, uiSetAbsBit = 0x40045564, 0x40045565, 0x40045566, 0x40045567
	uiDevCreate, uiDevDestroy                         = 0x5501, 0x5502
)

// devices: a keyboard and a mouse whose position is absolute, like the one of a virtual machine
type devices struct{ keyboard, mouse *os.File }

func (system) input() (input, error) {
	if _, err := os.Stat("/dev/uinput"); err != nil {
		exec.Command("modprobe", "uinput").Run()
	}
	keyboard, err := device("Hearthguard keyboard", func(set func(req, bit uintptr)) {
		set(uiSetEvBit, evKey)
		for k := uintptr(1); k <= lastKey; k++ {
			set(uiSetKeyBit, k)
		}
	})
	if err != nil {
		return nil, err
	}
	mouse, err := device("Hearthguard mouse", func(set func(req, bit uintptr)) {
		set(uiSetEvBit, evKey)
		for b := uintptr(0); b < buttons; b++ {
			set(uiSetKeyBit, firstButton+b)
		}
		set(uiSetEvBit, evRel)
		for _, r := range []uintptr{relWheel, relHWheel, wheelHiRes, hWheelHiRes} {
			set(uiSetRelBit, r)
		}
		set(uiSetEvBit, evAbs)
		set(uiSetAbsBit, 0)
		set(uiSetAbsBit, 1)
	})
	if err != nil {
		keyboard.Close()
		return nil, err
	}
	return &devices{keyboard, mouse}, nil
}

func device(name string, bits func(set func(req, bit uintptr))) (*os.File, error) {
	f, err := os.OpenFile("/dev/uinput", os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("keyboard and mouse cannot be controlled there: %w"), err)
	}
	var failed syscall.Errno
	ioctl := func(req, v uintptr) {
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), req, v); e != 0 {
			failed = e
		}
	}
	bits(ioctl)
	// struct uinput_user_dev
	var d struct {
		Name                           [80]byte
		Bus, Vendor, Product, Version  uint16
		FF                             uint32
		AbsMax, AbsMin, AbsFuzz, AbsFl [64]int32
	}
	copy(d.Name[:], name)
	d.Bus, d.Vendor, d.Product, d.Version = 0x06, 0x4847, 1, 1 // virtual
	d.AbsMax[0], d.AbsMax[1] = absMax, absMax
	if _, err := f.Write(unsafe.Slice((*byte)(unsafe.Pointer(&d)), unsafe.Sizeof(d))); err != nil {
		f.Close()
		return nil, err
	}
	ioctl(uiDevCreate, 0)
	if failed != 0 {
		f.Close()
		return nil, fmt.Errorf(i18n.T("keyboard and mouse cannot be controlled there: %w"), failed)
	}
	return f, nil
}

func (d *devices) event(typ, code uint16, value int32) {
	f := d.mouse
	if typ == evKey && code < firstButton {
		f = d.keyboard
	}
	write(f, typ, code, value)
}

func write(f *os.File, typ, code uint16, value int32) {
	e := struct {
		Time       syscall.Timeval
		Type, Code uint16
		Value      int32
	}{Type: typ, Code: code, Value: value}
	f.Write(unsafe.Slice((*byte)(unsafe.Pointer(&e)), unsafe.Sizeof(e)))
}

func (d *devices) sync() { write(d.keyboard, evSyn, 0, 0); write(d.mouse, evSyn, 0, 0) }

func (d *devices) Close() { d.keyboard.Close(); d.mouse.Close() } // the kernel removes them
