package agent

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"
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
	fanReportTID      = 0x100 // Thread statt Prozess melden (für /proc/<tid>/syscall)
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
// beantwortet die Anfragen, bis ein schwerer Fehler auftritt. status (darf
// nil sein) bekommt nach jedem Abgleich der Einhängungen nil oder die Liste
// nicht überwachter Dateisysteme. Bei jedem Ende wird die Überwachung
// geschlossen – der Kernel gibt dann alle wartenden Starts frei.
func RunExecGuard(p *ExecPolicy, status func(error)) error {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		return errors.New("Programmstart-Sperre nur auf 64-Bit-Systemen")
	}
	r, _, e := syscall.Syscall(syscall.SYS_FANOTIFY_INIT, fanClassContent|fanCloexec|fanUnlimitedQueue|fanUnlimitedMarks|fanReportTID,
		uintptr(syscall.O_RDONLY|syscall.O_CLOEXEC|oLargefile), 0)
	if e != 0 {
		return fmt.Errorf("fanotify nicht verfügbar: %w", e)
	}
	if status == nil {
		status = func(error) {}
	}
	g := &guard{fd: int(r), p: p, status: status, marked: map[string]bool{}, failed: map[string]bool{}}
	defer syscall.Close(g.fd)
	if err := g.markAll(); err != nil {
		return err
	}
	stop, done := make(chan struct{}), make(chan struct{})
	defer func() { close(stop); <-done }() // vor dem Schließen des fd (defer oben)
	go func() { defer close(done); g.watchMounts(stop) }()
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
	status func(error)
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
				// Fehler im Agenten (z. B. kaputte ELF-Datei des Kindes): nur
				// dieser eine Start des Kindes wird gesperrt – sonst ließe
				// sich die Sperre mit einer präparierten Datei aushebeln
				if r := recover(); r != nil {
					log.Printf("Programmstart-Sperre: %v", r)
					allow, b = false, nil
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
		select {
		case <-stop: // inzwischen beendet: Fehler nicht überschreiben
			return
		default:
		}
		g.markAll()
	}
}

// markAll markiert jedes (neue) Dateisystem aus /proc/self/mountinfo und
// meldet, was nicht überwacht ist. Eingesteckte Datenträger merkt sich die
// Sperre am Gerät; selbst eingehängte FUSE-Dateisysteme des Kindes (sshfs,
// AppImage …) werden nicht überwacht, sondern auf noexec gestellt: Ihr
// Programm könnte das Öffnen für den Agenten endlos hinauszögern und so alle
// Starts am PC anhalten.
func (g *guard) markAll() error {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	defer f.Close()
	g.mu.Lock()
	defer g.mu.Unlock()
	seen := map[string]bool{}
	media := map[uint64]bool{}
	var problems []string
	defer func() {
		g.p.SetMedia(media)
		if len(problems) > 0 {
			g.status(errors.New("nicht überwacht: " + strings.Join(problems, ", ")))
		} else {
			g.status(nil)
		}
	}()
	defer func() { // ausgehängt: vergessen (die Nummern werden wiederverwendet)
		gone := func(k string, _ bool) bool { return !seen[k] }
		maps.DeleteFunc(g.marked, gone)
		maps.DeleteFunc(g.failed, gone)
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
		mount, fstype := unescapeMount(fields[4]), fields[sep+1]
		if within(mount, "/run/media") || within(mount, "/media") {
			media[devOf(fields[2])] = true
			var st syscall.Stat_t // btrfs: eigene Gerätenummer je Teilvolumen
			if !strings.HasPrefix(fstype, "fuse") && syscall.Stat(mount, &st) == nil {
				media[uint64(st.Dev)] = true
			}
		}
		if owner, ok := fuseOwner(fields[sep+1:]); ok && owner != 0 {
			// erledigt ist nur, was laut Kernel wirklich noexec ist (jeder Durchgang)
			if slices.Contains(strings.Split(fields[5], ","), "noexec") || !g.p.childUID(owner) || !g.p.Active() {
				continue // fremd oder Sperre aus: nicht anfassen, später erneut prüfen
			}
			if g.p.Audit() { // Prüfmodus ändert nichts
				g.logOnce(key, "PRÜFMODUS: würde %s (%s) auf noexec stellen", mount, fstype)
				continue
			}
			if err := noexecMount(mount, fields[0]); err != nil {
				problems = append(problems, mount)
				g.logOnce(key, "Programmstart-Sperre: %s (%s) nicht auf noexec: %v", mount, fstype, err)
			}
			continue
		}
		if g.marked[key] {
			continue
		}
		path, err := syscall.BytePtrFromString(mount)
		if err != nil {
			continue
		}
		dirfd := atFdcwd
		_, _, e := syscall.Syscall6(syscall.SYS_FANOTIFY_MARK, uintptr(g.fd), fanMarkAdd|fanMarkFilesystem,
			fanOpenExecPerm, uintptr(dirfd), uintptr(unsafe.Pointer(path)), 0)
		if e == 0 {
			g.marked[key] = true
		} else { // beim nächsten Durchgang erneut versuchen
			problems = append(problems, mount)
			g.logOnce(key, "Programmstart-Sperre: %s (%s) nicht überwacht: %v", mount, fstype, e)
		}
	}
	return sc.Err()
}

// noexecMount stellt genau die Einhängung mit der mountinfo-ID id auf noexec.
// Der Einhängepunkt liegt oft in einem Ordner des Kindes – es könnte ihn
// zwischendurch austauschen (Verknüpfung auf „/“ …). Darum: ohne
// Verknüpfungen öffnen, prüfen, dass es wirklich diese FUSE-Einhängung ist,
// und nur über den geöffneten Griff ändern (mount_setattr, behält „ro“ usw.).
func noexecMount(mount, id string) error {
	name, err := syscall.BytePtrFromString(mount)
	if err != nil {
		return err
	}
	how := [3]uint64{oPath | syscall.O_CLOEXEC | syscall.O_NOFOLLOW, 0, resolveNoSymlinks}
	dirfd := atFdcwd
	r, _, e := syscall.Syscall6(sysOpenat2, uintptr(dirfd), uintptr(unsafe.Pointer(name)),
		uintptr(unsafe.Pointer(&how)), unsafe.Sizeof(how), 0, 0)
	if e != 0 {
		return e
	}
	fd := int(r)
	defer syscall.Close(fd)
	info, err := os.ReadFile("/proc/self/fdinfo/" + strconv.Itoa(fd))
	if err != nil {
		return err
	}
	var sfs syscall.Statfs_t
	if !slices.Contains(strings.Split(string(info), "\n"), "mnt_id:\t"+id) ||
		syscall.Fstatfs(fd, &sfs) != nil || int64(sfs.Type) != fuseMagic {
		return errors.New("Einhängung hat sich verändert")
	}
	attr := [4]uint64{mountAttrNosuid | mountAttrNodev | mountAttrNoexec, 0, 0, 0}
	empty := [1]byte{}
	_, _, e = syscall.Syscall6(sysMountSetattr, uintptr(fd), uintptr(unsafe.Pointer(&empty[0])), atEmptyPath,
		uintptr(unsafe.Pointer(&attr)), unsafe.Sizeof(attr), 0)
	if e == syscall.ENOSYS { // Kernel < 5.12: klassisch, aber über denselben Griff
		flags := uintptr(syscall.MS_REMOUNT | syscall.MS_BIND | syscall.MS_NOEXEC | syscall.MS_NOSUID | syscall.MS_NODEV)
		if sfs.Flags&syscall.MS_RDONLY != 0 {
			flags |= syscall.MS_RDONLY
		}
		return syscall.Mount("", "/proc/self/fd/"+strconv.Itoa(fd), "", flags, "")
	}
	if e != 0 {
		return e
	}
	return nil
}

const (
	sysMountSetattr   = 442 // gleich auf amd64 und arm64 (Kernel ≥ 5.12)
	mountAttrNosuid   = 0x2
	mountAttrNodev    = 0x4
	mountAttrNoexec   = 0x8
	resolveNoSymlinks = 0x4
)

// logOnce: Fehler je Einhängung nur einmal ins Protokoll (Abgleich alle 2 s).
func (g *guard) logOnce(key, format string, args ...any) {
	if !g.failed[key] {
		g.failed[key] = true
		log.Printf(format, args...)
	}
}

// fuseOwner: Konto, das ein FUSE-Dateisystem eingehängt hat (user_id= in
// den Optionen hinter dem „-“ in mountinfo: Typ, Quelle, Optionen).
func fuseOwner(tail []string) (uint32, bool) {
	if len(tail) < 3 || !strings.HasPrefix(tail[0], "fuse") {
		return 0, false
	}
	for _, o := range strings.Split(tail[2], ",") {
		if v, ok := strings.CutPrefix(o, "user_id="); ok {
			n, err := strconv.ParseUint(v, 10, 32)
			return uint32(n), err == nil
		}
	}
	return 0, false
}

// devOf: „Major:Minor“ aus mountinfo als Gerätenummer wie in stat.
func devOf(mm string) uint64 {
	a, b, _ := strings.Cut(mm, ":")
	major, _ := strconv.ParseUint(a, 10, 32)
	minor, _ := strconv.ParseUint(b, 10, 32)
	return (major&0xfff)<<8 | (major&^0xfff)<<32 | minor&0xff | (minor&^0xff)<<12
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
