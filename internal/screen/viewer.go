package screen

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	slots    = 3
	slotSize = 3840 * 2560 * 4 // the largest picture that is asked for
)

// Picture is one decoded picture, 4 bytes per pixel (blue, green, red, –). Pix stays valid
// until two more have come.
type Picture struct {
	Pix  []byte
	W, H int
	Took time.Duration // from the moment it was read there until it was sent
}

// Events of a Viewer. They are called one after the other from the background.
type Events struct {
	Picture  func(Picture)
	Monitors func(list []Monitor, chosen int)
	Pointer  func(x, y int) // where the pointer is there, -1 = not on this monitor
	State    func(state string)
	Problem  func(kind string)
}

// Viewer is the side of the main PC.
type Viewer struct {
	ev  Events
	out io.WriteCloser

	mu    sync.Mutex
	more  *sync.Cond
	todo  [][]byte // messages that are still to be sent
	ended bool
	pix   []byte
}

// New sends to out, the input of hearthguard-screen on the managed PC.
func New(out io.WriteCloser, ev Events) *Viewer {
	v := &Viewer{ev: ev, out: out}
	v.more = sync.NewCond(&v.mu)
	go v.sender()
	return v
}

func (v *Viewer) queue(kind byte, data ...byte) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if n := len(v.todo); kind == Move && n > 0 && v.todo[n-1][0] == Move {
		v.todo = v.todo[:n-1] // only the last position counts
	}
	v.todo = append(v.todo, append([]byte{kind}, data...))
	v.more.Signal()
}

func (v *Viewer) sender() {
	for {
		v.mu.Lock()
		for len(v.todo) == 0 && !v.ended {
			v.more.Wait()
		}
		list, ended := v.todo, v.ended
		v.todo = nil
		v.mu.Unlock()
		if ended {
			v.out.Close()
			return
		}
		for _, m := range list {
			if Write(v.out, m[0], m[1:]) != nil {
				break // reading ends then, too
			}
		}
	}
}

// Close ends the connection; View returns then.
func (v *Viewer) Close() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.ended = true
	v.more.Signal()
}

// Free gives the memory of the pictures back. Only after View has returned and when nobody
// draws any of them.
func (v *Viewer) Free() {
	if v.pix != nil {
		syscall.Munmap(v.pix)
		v.pix = nil
	}
}

func u16(n int) []byte { return binary.BigEndian.AppendUint16(nil, uint16(n)) }

func press(code int, down bool) []byte {
	b := append(u16(code), 0)
	if down {
		b[2] = 1
	}
	return b
}

// Key: code of the key in the kernel, the same for every keyboard layout.
func (v *Viewer) Key(code int, down bool) { v.queue(Key, press(code, down)...) }

// Button: 0x110 left, 0x111 right, 0x112 middle, 0x113 back, 0x114 forward
func (v *Viewer) Button(code int, down bool) { v.queue(Button, press(code, down)...) }

// Move: position on the chosen monitor, 0–65535.
func (v *Viewer) Move(x, y int) {
	limit := func(n int) int { return min(max(n, 0), 65535) }
	v.queue(Move, append(u16(limit(x)), u16(limit(y))...)...)
}

// Wheel in 1/120 notches, up and right are positive.
func (v *Viewer) Wheel(vertical, horizontal int) {
	v.queue(Wheel, append(u16(vertical), u16(horizontal)...)...)
}

func (v *Viewer) Choose(monitor int) { v.queue(Choose, byte(monitor)) }

// View shows what comes from in until it ends. The error is the reason, nil if the last state
// says everything. video is the path of hearthguard-video on this PC.
func (v *Viewer) View(ctx context.Context, in io.Reader, video string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer v.Close()
	go func() {
		for t := time.NewTicker(2 * time.Second); ; {
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
				v.queue(Alive)
			}
		}
	}()
	fd, err := unix.MemfdCreate("hearthguard-screen", unix.MFD_CLOEXEC)
	if err != nil {
		return err
	}
	mem := os.NewFile(uintptr(fd), "pictures")
	defer mem.Close()
	if err := mem.Truncate(slots * slotSize); err != nil {
		return err
	}
	pix, err := syscall.Mmap(fd, 0, slots*slotSize, syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return err
	}
	v.pix = pix
	cmd := exec.CommandContext(ctx, video, "decode", fmt.Sprint(slotSize))
	cmd.ExtraFiles = []*os.File{mem}
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	var problem strings.Builder
	cmd.Stderr = &problem
	dec, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	ready, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	type sent struct {
		number uint32
		took   time.Duration
	}
	var mu sync.Mutex // the callbacks come from two sides
	waiting := make(chan sent, 64)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for s := bufio.NewScanner(ready); s.Scan(); {
			var slot, w, h int
			f := <-waiting
			v.queue(Ack, binary.BigEndian.AppendUint32(nil, f.number)...)
			if n, _ := fmt.Sscan(s.Text(), &slot, &w, &h); n != 3 {
				v.queue(Refresh)
				continue
			}
			mu.Lock()
			v.ev.Picture(Picture{Pix: pix[slot*slotSize : slot*slotSize+w*h*4], W: w, H: h, Took: f.took})
			mu.Unlock()
		}
	}()
	defer func() {
		dec.Close()
		cmd.Process.Kill()
		<-done
		cmd.Wait()
	}()
	for {
		kind, data, err := Read(in)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if kind == Frame {
			if len(data) < 12 {
				continue
			}
			waiting <- sent{binary.BigEndian.Uint32(data), time.Duration(binary.BigEndian.Uint32(data[8:])) * time.Microsecond}
			b := binary.BigEndian.AppendUint32(make([]byte, 0, len(data)), uint32(len(data)-12))
			if _, err := dec.Write(append(b, data[12:]...)); err != nil {
				<-done
				return fmt.Errorf("hearthguard-video: %s", strings.TrimSpace(problem.String()))
			}
			continue
		}
		mu.Lock()
		switch kind {
		case Outputs:
			v.ev.Monitors(ParseOutputs(string(data)))
		case Pointer:
			x, y := -1, -1
			fmt.Sscan(string(data), &x, &y)
			v.ev.Pointer(x, y)
		case State:
			v.ev.State(string(data))
		case Problem:
			v.ev.Problem(string(data))
		}
		mu.Unlock()
		if kind == Failed {
			return errors.New(string(data))
		}
	}
}
