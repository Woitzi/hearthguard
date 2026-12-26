package agent

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/Woitzi/hearthguard/internal/protocol"
)

// fanotify-Konstanten (linux/fanotify.h) – die Standardbibliothek hat nur die
// Systemaufruf-Nummern.
const (
	fanCloexec        = 0x1
	fanClassContent   = 0x4
	fanUnlimitedQueue = 0x10
	fanUnlimitedMarks = 0x20
	fanMarkAdd        = 0x1
	fanMarkFilesystem = 0x100
	fanOpenExecPerm   = 0x40000
	fanQOverflow      = 0x4000
	fanAllow          = 0x1
	fanDeny           = 0x2
	fanMetaVersion    = 3
	fanMetaSize       = 24
	oLargefile        = 0x8000
)

// Dateisysteme, aus denen nie jemand Programme startet (keine Markierung).
var pseudoFS = map[string]bool{
	"proc": true, "sysfs": true, "cgroup": true, "cgroup2": true, "devpts": true, "mqueue": true,
	"debugfs": true, "tracefs": true, "securityfs": true, "bpf": true, "pstore": true, "configfs": true,
	"fusectl": true, "binfmt_misc": true, "autofs": true, "hugetlbfs": true, "efivarfs": true,
	"nsfs": true, "rpc_pipefs": true, "selinuxfs": true, "devtmpfs": true,
}

// decideTimeout: so lange darf eine Entscheidung dauern (Prüfsumme großer
// Dateien); danach wird gesperrt – andere Starts warten nie darauf.
const decideTimeout = 10 * time.Second

// RunExecGuard schaltet die Programmstart-Sperre im Kernel ein und
// beantwortet die Anfragen, bis ein schwerer Fehler auftritt. ready (darf nil
// sein) läuft, sobald die Sperre steht. Bei jedem Ende wird die Überwachung
// geschlossen – der Kernel gibt dann alle wartenden Starts frei.
func RunExecGuard(p *ExecPolicy, ready func()) error {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		return errors.New("Programmstart-Sperre nur auf 64-Bit-Systemen")
	}
	r, _, e := syscall.Syscall(syscall.SYS_FANOTIFY_INIT, fanClassContent|fanCloexec|fanUnlimitedQueue|fanUnlimitedMarks,
		uintptr(syscall.O_RDONLY|syscall.O_CLOEXEC|oLargefile), 0)
	if e != 0 {
		return fmt.Errorf("fanotify nicht verfügbar: %w", e)
	}
	g := &guard{fd: int(r), p: p, marked: map[string]bool{}, failed: map[string]bool{}}
	defer syscall.Close(g.fd)
	if err := g.markAll(); err != nil {
		return err
	}
	stop := make(chan struct{})
	defer close(stop)
	go g.watchMounts(stop)
	if ready != nil {
		ready()
	}
	buf := make([]byte, 64<<10)
	for {
		n, err := syscall.Read(g.fd, buf)
		if err == syscall.EINTR || err == syscall.EAGAIN {
			continue
		}
		if err != nil {
			return fmt.Errorf("fanotify lesen: %w", err)
		}
		for off := 0; off+fanMetaSize <= n; {
			evLen := int(binary.NativeEndian.Uint32(buf[off:]))
			if buf[off+4] != fanMetaVersion {
				return fmt.Errorf("fanotify: unbekannte Version %d", buf[off+4])
			}
			if evLen < fanMetaSize {
				return errors.New("fanotify: kaputtes Ereignis")
			}
			mask := binary.NativeEndian.Uint64(buf[off+8:])
			fd := int(int32(binary.NativeEndian.Uint32(buf[off+16:])))
			pid := int(int32(binary.NativeEndian.Uint32(buf[off+20:])))
			off += evLen
			if mask&fanQOverflow != 0 {
				log.Print("Programmstart-Sperre: Warteschlange übergelaufen")
			}
			if fd >= 0 {
				g.handle(fd, pid, mask)
			}
		}
	}
}

type guard struct {
	fd     int
	p      *ExecPolicy
	mu     sync.Mutex
	marked map[string]bool // Einhängungen (mountinfo-ID + Gerät), schon markiert
	failed map[string]bool // Fehler schon gemeldet (nur einmal ins Protokoll)
}

// handle: Starts anderer Konten sofort erlauben (der Normalfall, ohne
// Wartezeit), die des Kindes im Hintergrund prüfen.
func (g *guard) handle(fd, pid int, mask uint64) {
	if mask&fanOpenExecPerm == 0 || !g.p.Active() || !g.p.isChild(pid) {
		g.respond(fd, true)
		syscall.Close(fd)
		return
	}
	var once sync.Once
	answer := func(allow bool) { once.Do(func() { g.respond(fd, allow) }) }
	timer := time.AfterFunc(decideTimeout, func() { answer(g.p.Audit()) })
	go func() {
		f := os.NewFile(uintptr(fd), "")
		allow, b := true, (*protocol.Blocked)(nil)
		func() {
			defer func() {
				if r := recover(); r != nil { // Fehler im Agenten: PC nicht lahmlegen
					log.Printf("Programmstart-Sperre: %v", r)
					allow, b = true, nil
				}
			}()
			path, _ := os.Readlink("/proc/self/fd/" + strconv.Itoa(fd))
			allow, b = g.p.decide(pid, f, path)
		}()
		timer.Stop()
		audit := g.p.Audit()
		if b != nil {
			b.At = time.Now()
			if audit {
				log.Printf("PRÜFMODUS: würde sperren: %s (%s)", b.Path, b.Reason)
			}
			if g.p.Report != nil {
				go g.p.Report(*b)
			}
		}
		answer(allow || audit)
		f.Close()
	}()
}

func (g *guard) respond(fd int, allow bool) {
	resp := uint32(fanDeny)
	if allow {
		resp = fanAllow
	}
	var b [8]byte
	binary.NativeEndian.PutUint32(b[0:], uint32(int32(fd)))
	binary.NativeEndian.PutUint32(b[4:], resp)
	if _, err := syscall.Write(g.fd, b[:]); err != nil {
		log.Printf("Programmstart-Sperre antworten: %v", err)
	}
}

// watchMounts markiert neue Einhängungen (USB-Stick) sofort: Der Kernel
// meldet jede Änderung an /proc/self/mountinfo (POLLPRI). Zur Sicherheit
// zusätzlich alle 2 Sekunden.
func (g *guard) watchMounts(stop <-chan struct{}) {
	mi, err := os.Open("/proc/self/mountinfo")
	ep, err2 := syscall.EpollCreate1(syscall.EPOLL_CLOEXEC)
	if err == nil && err2 == nil {
		defer mi.Close()
		defer syscall.Close(ep)
		ev := syscall.EpollEvent{Events: syscall.EPOLLPRI | syscall.EPOLLERR, Fd: int32(mi.Fd())}
		if syscall.EpollCtl(ep, syscall.EPOLL_CTL_ADD, int(mi.Fd()), &ev) != nil {
			syscall.Close(ep)
			ep = -1
		}
	} else {
		ep = -1
	}
	events := make([]syscall.EpollEvent, 1)
	buf := make([]byte, 64<<10)
	for {
		select {
		case <-stop:
			return
		default:
		}
		if ep >= 0 {
			syscall.EpollWait(ep, events, 2000)
			mi.Seek(0, 0) // Meldung quittieren
			for n, _ := mi.Read(buf); n == len(buf); n, _ = mi.Read(buf) {
			}
		} else {
			time.Sleep(2 * time.Second)
		}
		g.markAll()
	}
}

// markAll markiert jedes (neue) Dateisystem aus /proc/self/mountinfo.
func (g *guard) markAll() error {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	defer f.Close()
	g.mu.Lock()
	defer g.mu.Unlock()
	seen := map[string]bool{}
	defer func() { // ausgehängt: vergessen (die Nummern werden wiederverwendet)
		for k := range g.marked {
			if !seen[k] {
				delete(g.marked, k)
			}
		}
		for k := range g.failed {
			if !seen[k] {
				delete(g.failed, k)
			}
		}
	}()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		sep := -1
		for i, x := range fields {
			if x == "-" {
				sep = i
				break
			}
		}
		if len(fields) < 5 || sep < 0 || sep+1 >= len(fields) || pseudoFS[fields[sep+1]] {
			continue
		}
		key := fields[0] + "/" + fields[2] // Einhängung + Gerät
		seen[key] = true
		if g.marked[key] {
			continue
		}
		mount := unescapeMount(fields[4])
		path, err := syscall.BytePtrFromString(mount)
		if err != nil {
			continue
		}
		dirfd := -100 // AT_FDCWD
		_, _, e := syscall.Syscall6(syscall.SYS_FANOTIFY_MARK, uintptr(g.fd), fanMarkAdd|fanMarkFilesystem,
			fanOpenExecPerm, uintptr(dirfd), uintptr(unsafe.Pointer(path)), 0)
		switch {
		case e == 0:
			g.marked[key] = true
		case !g.failed[key]: // beim nächsten Durchgang erneut versuchen
			g.failed[key] = true
			log.Printf("Programmstart-Sperre: %s (%s) nicht überwacht: %v", mount, fields[sep+1], e)
		}
	}
	return sc.Err()
}

// unescapeMount: mountinfo schreibt Leerzeichen usw. als \040 (oktal).
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
