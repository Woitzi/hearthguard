package agent

// Stufe 2c: Programmstart-Sperre. Das Kind darf nur Programme starten, die es
// nicht selbst verändern kann – also was ein Admin installiert hat. Eigene
// Downloads, AppImages, Programme vom USB-Stick, selbst installierte Flatpaks
// sind gesperrt, bis die Eltern genau diese Datei (Prüfsumme) freigeben.
//
// Technik: fanotify mit FAN_OPEN_EXEC_PERM. Der Kernel hält jeden
// Programmstart an, bis der Agent „ja“ oder „nein“ sagt. Starts anderer Konten
// werden sofort durchgewinkt; stürzt der Agent ab, gibt der Kernel alles frei.

import (
	"bytes"
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/Woitzi/hearthguard/internal/protocol"
)

// Gründe für eine Sperre (so sehen sie die Eltern).
const (
	reasonOwn    = "selbst heruntergeladen oder kopiert"
	reasonWine   = "Windows-Programm (Wine) außerhalb von Steam, Heroic oder Lutris"
	reasonLoader = "Programmlader direkt aufgerufen (Umgehungsversuch)"
)

const fuseMagic = 0x65735546

// ExecPolicy entscheidet über Programmstarts des Kindes. Sie wird vom Agenten
// gepflegt (Set) und von der fanotify-Schleife befragt (decide) – beides darf
// gleichzeitig passieren.
type ExecPolicy struct {
	procRoot string // "/proc" (Tests: Nachbau)
	hostNS   string // Einhängungs-Namensraum des Systems (Prozess 1)

	mu      sync.RWMutex
	on      bool
	uid     uint32
	home    string   // echter Pfad (Verknüpfungen aufgelöst: /home → /var/home)
	steam   []string // Steam-Ordner des Kindes (normal und als Flatpak)
	allowed map[string]bool
	subuids [][2]uint32     // Bereiche der „Container-Konten“ des Kindes (/etc/subuid)
	audit   bool            // nur protokollieren (Prüfmodus)
	media   map[uint64]bool // Geräte eingesteckter Datenträger (/run/media, /media)

	// Report bekommt jeden gesperrten Start – im Hintergrund, nie blockierend.
	Report func(protocol.Blocked)

	hashes hashCache
	lastMu sync.Mutex
	last   map[int]lastExec // Prozess → letzter Programmstart (Lader-Trick)
}

// lastExec: erlaubter Programmstart, dessen Lader (PT_INTERP) gleich folgen darf.
type lastExec struct {
	target [2]uint64 // Datei, die der laufende execve-Aufruf startet (Gerät, Inode)
	loader [2]uint64 // erwarteter Lader; {0,0} = nicht ermittelbar (dann bindet target allein)
	at     time.Time
}

func NewExecPolicy(procRoot string) *ExecPolicy {
	hostNS, _ := os.Readlink(filepath.Join(procRoot, "1/ns/mnt")) // ändert sich nie
	return &ExecPolicy{procRoot: procRoot, hostNS: hostNS, last: map[int]lastExec{}}
}

// SetChild: Kinderkonto (einmal beim Start – ändert sich nicht).
func (p *ExecPolicy) SetChild(uid uint32, name, home string) {
	real, err := filepath.EvalSymlinks(home)
	if err != nil {
		real = home
	}
	subs := subIDs("/etc/subuid", name, uid)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.uid, p.home, p.subuids = uid, real, subs
	p.steam = []string{filepath.Join(real, ".local/share/Steam"), filepath.Join(real, ".var/app/com.valvesoftware.Steam")}
}

// Set: Sperre an/aus, Kinderkonto und Freigaben (SHA-256).
func (p *ExecPolicy) Set(on bool, allowed []string) {
	m := map[string]bool{}
	for _, h := range allowed {
		m[strings.ToLower(h)] = true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.on, p.allowed = on, m
}

// SetMedia: Geräte eingesteckter Datenträger (kommt von der Einhängungs-Liste).
func (p *ExecPolicy) SetMedia(m map[uint64]bool) { p.mu.Lock(); p.media = m; p.mu.Unlock() }

// childUID: Konto des Kindes oder eines seiner „Container-Konten“?
func (p *ExecPolicy) childUID(u uint32) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return u == p.uid || inRanges(u, p.subuids)
}

// SetAudit: nur protokollieren, nichts sperren (Prüfmodus).
func (p *ExecPolicy) SetAudit(on bool) { p.mu.Lock(); p.audit = on; p.mu.Unlock() }

func (p *ExecPolicy) Audit() bool { p.mu.RLock(); defer p.mu.RUnlock(); return p.audit }

// Active: Sperre an?
func (p *ExecPolicy) Active() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.on
}

// isChild: Gehört der Prozess zum Kind? Auch über seine Anmeldung
// (loginuid – erbt jeder Prozess der Sitzung, nicht änderbar) und über seine
// „Container-Konten“ (subuid, z. B. podman oder unshare).
func (p *ExecPolicy) isChild(pid int) bool {
	p.mu.RLock()
	uid, subs := p.uid, p.subuids
	p.mu.RUnlock()
	if u, ok := uidOf(p.procRoot, pid); ok && (u == uid || inRanges(u, subs)) {
		return true
	}
	b, err := os.ReadFile(filepath.Join(p.procRoot, strconv.Itoa(pid), "loginuid"))
	if err != nil {
		return false
	}
	l, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 32)
	return err == nil && uint32(l) == uid
}

func inRanges(u uint32, r [][2]uint32) bool {
	return slices.ContainsFunc(r, func(x [2]uint32) bool { return u >= x[0] && u-x[0] < x[1] })
}

// subIDs liest die Bereiche eines Kontos aus /etc/subuid („name:start:anzahl“,
// statt des Namens auch die Nummer).
func subIDs(file, name string, uid uint32) [][2]uint32 {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var out [][2]uint32
	for line := range strings.Lines(string(b)) {
		f := strings.Split(strings.TrimSpace(line), ":")
		if len(f) != 3 || (f[0] != name && f[0] != strconv.FormatUint(uint64(uid), 10)) {
			continue
		}
		start, err1 := strconv.ParseUint(f[1], 10, 32)
		n, err2 := strconv.ParseUint(f[2], 10, 32)
		if err1 == nil && err2 == nil {
			out = append(out, [2]uint32{uint32(start), uint32(n)})
		}
	}
	return out
}

// decide: Darf Prozess pid die Datei f (Pfad path) ausführen? Bei „nein“
// kommt die Anfrage für die Eltern mit.
func (p *ExecPolicy) decide(pid int, f *os.File, path string) (bool, *protocol.Blocked) {
	p.mu.RLock()
	on, steam, allowed, media := p.on, p.steam, p.allowed, p.media
	p.mu.RUnlock()
	if !on {
		return true, nil
	}
	var st syscall.Stat_t
	var sfs syscall.Statfs_t
	if syscall.Fstat(int(f.Fd()), &st) != nil || syscall.Fstatfs(int(f.Fd()), &sfs) != nil {
		return true, nil // Datei nicht prüfbar: lieber nicht den PC lahmlegen
	}
	// Vertrauenswürdig ist nur, was root gehört und sonst niemand ändern kann
	// (auch keine „Container-Konten“ des Kindes) – und nicht auf einem
	// eingesteckten Datenträger liegt (dort kann „root“ woanders vergeben
	// sein; erkannt am Gerät, der Pfad allein ließe sich umhängen) oder in
	// einem FUSE-Dateisystem (Besitzer frei erfunden). Selbst eingehängte
	// FUSE-Dateisysteme des Kindes sind gar nicht überwacht, sondern noexec
	// (siehe markAll) – das Lesen daraus könnte den Agenten aufhalten.
	fuse := int64(sfs.Type) == fuseMagic
	removable := media[uint64(st.Dev)] || within(path, "/run/media") || within(path, "/media")
	trusted := st.Uid == 0 && st.Mode&0o002 == 0 && (st.Mode&0o020 == 0 || st.Gid == 0) && !fuse && !removable
	interp, soname := elfInfo(f, trusted)
	// allow merkt sich einen erlaubten Start samt dem Lader, den er braucht –
	// gebunden an den laufenden execve-Aufruf (ein gescheiterter Start, z. B.
	// mit zu langen Argumenten, öffnet sonst dem nächsten die Tür).
	allow := func() (bool, *protocol.Blocked) {
		if interp != "" {
			target, _ := execTarget(p.procRoot, pid) // {0,0} = unbekannt, muss dann beim Lader auch unbekannt sein
			p.setLast(pid, lastExec{target: target, loader: idInRoot(filepath.Join(p.procRoot, strconv.Itoa(pid), "root"), interp)}, true)
		} else {
			p.setLast(pid, lastExec{}, false)
		}
		return true, nil
	}
	blocked := func(reason string, hash bool) (bool, *protocol.Blocked) {
		b := &protocol.Blocked{Name: filepath.Base(path), Path: path, Reason: reason, Count: 1}
		if hash {
			sum, err := p.hashes.sum(f, &st)
			if err == nil && allowed[sum] {
				return allow()
			}
			b.SHA256 = sum
		}
		p.setLast(pid, lastExec{}, false)
		return false, b
	}

	// Lader am Namen erkennen – oder am Inhalt (auch umbenannt oder unter
	// anderem Namen eingehängt): kein eigener Lader, aber Lader-SONAME. Nur
	// bei Vertrauenswürdigem nötig, alles andere braucht ohnehin eine Freigabe.
	if isLoader(path) || interp == "" && loaderName.MatchString(soname) {
		// Normaler Start: erst das Programm, gleich danach genau der Lader, den
		// es in sich nennt (derselbe Prozess). Kommt ein Lader allein, ruft
		// jemand ihn direkt mit einem eigenen Programm auf – das sähe die
		// Sperre sonst nie.
		prev, ok := p.takeLast(pid)
		if ok && time.Since(prev.at) < 2*time.Second && prev.target == first(execTarget(p.procRoot, pid)) &&
			(prev.loader == [2]uint64{} || prev.loader == [2]uint64{uint64(st.Dev), st.Ino}) {
			return true, nil
		}
		if p.context(pid, steam).steam {
			return true, nil // Steam-Laufzeit (Grauzone, siehe KONZEPT.md)
		}
		return blocked(reasonLoader, false)
	}

	if trusted {
		if isWine(path) && !p.context(pid, steam).launcher {
			return blocked(reasonWine, true)
		}
		return allow() // vom Admin installiert
	}
	inSteam := strings.Contains(path, "/steamapps/") || slices.ContainsFunc(steam, func(d string) bool { return within(path, d) })
	if c := p.context(pid, steam); c.steam && inSteam || // auch Bibliotheken auf zweiter Platte/SD-Karte
		slices.ContainsFunc(c.dirs, func(d string) bool { return within(path, d) }) {
		return allow() // von Steam gestartet bzw. Wine von Heroic/Lutris
	}
	return blocked(reasonOwn, true)
}

// execTarget: Datei, die Thread tid gerade per execve/execveat startet –
// gelesen aus /proc/<tid>/syscall (er wartet ja im Aufruf auf uns) und
// seinem Speicher. ok=false: nicht ermittelbar.
func execTarget(procRoot string, tid int) ([2]uint64, bool) {
	dir := filepath.Join(procRoot, strconv.Itoa(tid))
	b, err := os.ReadFile(filepath.Join(dir, "syscall"))
	f := strings.Fields(string(b))
	if err != nil || len(f) < 6 {
		return [2]uint64{}, false
	}
	arg := func(i int) uint64 {
		v, _ := strconv.ParseUint(strings.TrimPrefix(f[1+i], "0x"), 16, 64)
		return v
	}
	nr, _ := strconv.Atoi(f[0])
	dirfd, ptr, flags := int64(atFdcwd), uint64(0), uint64(0)
	switch {
	case nr == sysExecve, nr == compatExecve:
		ptr = arg(0)
	case nr == sysExecveat, nr == compatExecveat:
		dirfd, ptr, flags = int64(int32(arg(0))), arg(1), arg(4)
	default:
		return [2]uint64{}, false
	}
	name, ok := readCString(filepath.Join(dir, "mem"), ptr)
	var id [2]uint64
	switch {
	case !ok:
		return [2]uint64{}, false
	case name == "" && flags&atEmptyPath != 0: // fexecve
		id = statID(filepath.Join(dir, "fd", strconv.FormatInt(dirfd, 10)))
	case strings.HasPrefix(name, "/"):
		id = idInRoot(filepath.Join(dir, "root"), name)
	// relativ: nicht mit filepath.Join (das „säubert“ ../ weg) – der Kernel
	// löst „/proc/<tid>/cwd/../x“ richtig ab dem Arbeitsordner auf
	case dirfd == atFdcwd:
		id = statID(dir + "/cwd/" + name)
	default:
		id = statID(dir + "/fd/" + strconv.FormatInt(dirfd, 10) + "/" + name)
	}
	return id, id != [2]uint64{}
}

// readCString liest eine nullterminierte Zeichenkette (max. 4 KiB) aus dem
// Speicher eines Prozesses.
func readCString(mem string, addr uint64) (string, bool) {
	f, err := os.Open(mem)
	if err != nil || addr == 0 || addr > 1<<62 {
		if f != nil {
			f.Close()
		}
		return "", false
	}
	defer f.Close()
	buf := make([]byte, 4096)
	n, _ := f.ReadAt(buf, int64(addr))
	i := bytes.IndexByte(buf[:n], 0)
	if i < 0 {
		return "", false
	}
	return string(buf[:i]), true
}

func statID(path string) [2]uint64 {
	var st syscall.Stat_t
	if syscall.Stat(path, &st) != nil {
		return [2]uint64{}
	}
	return [2]uint64{uint64(st.Dev), st.Ino}
}

// idInRoot: Gerät und Inode von name, so wie ein Prozess mit der Wurzel
// rootDir (/proc/<pid>/root) ihn sieht – in einer Flatpak-Sandbox liegt der
// Lader woanders als auf dem System (openat2 RESOLVE_IN_ROOT). {0,0} = nicht
// ermittelbar.
func idInRoot(rootDir, interp string) [2]uint64 {
	root, err := syscall.Open(rootDir, oPath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return [2]uint64{}
	}
	defer syscall.Close(root)
	name, err := syscall.BytePtrFromString(strings.TrimPrefix(interp, "/"))
	if err != nil {
		return [2]uint64{}
	}
	how := [3]uint64{oPath | syscall.O_CLOEXEC, 0, resolveInRoot}
	fd, _, e := syscall.Syscall6(sysOpenat2, uintptr(root), uintptr(unsafe.Pointer(name)),
		uintptr(unsafe.Pointer(&how)), unsafe.Sizeof(how), 0, 0)
	if e != 0 {
		return [2]uint64{}
	}
	defer syscall.Close(int(fd))
	var st syscall.Stat_t
	if syscall.Fstat(int(fd), &st) != nil {
		return [2]uint64{}
	}
	return [2]uint64{uint64(st.Dev), st.Ino}
}

const (
	sysOpenat2    = 437      // gleich auf amd64 und arm64
	resolveInRoot = 0x10     // RESOLVE_IN_ROOT
	oPath         = 0x200000 // O_PATH (fehlt im Paket syscall)
	atFdcwd       = -100
	atEmptyPath   = 0x1000
)

// Systemaufruf-Nummern von execve/execveat (je Architektur verschieden),
// dazu die von 32-Bit-Programmen (ia32 auf amd64: 11/358 – während eines
// Programmstarts kann dort nichts anderes laufen; arm64: keine).
var sysExecve, sysExecveat, compatExecve, compatExecveat = func() (int, int, int, int) {
	if runtime.GOARCH == "arm64" {
		return 221, 281, -1, -1
	}
	return 59, 322, 11, 358 // amd64
}()

// elfInfo: Lader, den ein ELF-Programm braucht ("" = keiner, z. B. Skript
// oder statisches Programm), und – nur mit wantSoname, also für
// vertrauenswürdige Dateien – sein SONAME (bei Bibliotheken und Ladern).
// Gepackte oder riesige Abschnitte werden nie gelesen (Speicherbombe).
func elfInfo(f *os.File, wantSoname bool) (interp, soname string) {
	e, err := elf.NewFile(f)
	if err != nil {
		return "", ""
	}
	defer e.Close()
	interp = interpreter(e)
	if !wantSoname || interp != "" {
		return interp, ""
	}
	for _, s := range e.Sections {
		if (s.Type == elf.SHT_DYNAMIC || s.Type == elf.SHT_STRTAB) && (s.Flags&elf.SHF_COMPRESSED != 0 || s.Size > 4<<20) {
			return interp, ""
		}
	}
	if s, err := e.DynString(elf.DT_SONAME); err == nil && len(s) > 0 {
		soname = s[0]
	}
	return interp, soname
}

func interpreter(e *elf.File) string {
	for _, prog := range e.Progs {
		if prog.Type == elf.PT_INTERP && prog.Filesz < 4096 {
			b := make([]byte, prog.Filesz)
			if _, err := prog.ReadAt(b, 0); err != nil {
				return ""
			}
			return strings.TrimRight(string(b), "\x00")
		}
	}
	return ""
}

// setLast merkt sich, welcher Lader für pid gleich folgen darf (ok=false: keiner).
func (p *ExecPolicy) setLast(pid int, e lastExec, ok bool) {
	p.lastMu.Lock()
	defer p.lastMu.Unlock()
	now := time.Now()
	if len(p.last) > 512 {
		for k, v := range p.last {
			if now.Sub(v.at) > 10*time.Second {
				delete(p.last, k)
			}
		}
	}
	if !ok {
		delete(p.last, pid)
		return
	}
	e.at = now
	p.last[pid] = e
}

// takeLast liefert den erwarteten Lader und verbraucht ihn (gilt nur einmal).
func (p *ExecPolicy) takeLast(pid int) (lastExec, bool) {
	p.lastMu.Lock()
	defer p.lastMu.Unlock()
	prev, ok := p.last[pid]
	delete(p.last, pid)
	return prev, ok
}

var loaderName = regexp.MustCompile(`^(ld-linux.*\.so(\.[0-9]+)*|ld-musl-.*\.so\.1|ld\.so(\.[0-9]+)*|ld64\.so\.[0-9]+|ld-[0-9.]+\.so)$`)

func isLoader(path string) bool { return loaderName.MatchString(filepath.Base(path)) }

func isWine(path string) bool {
	switch filepath.Base(path) {
	case "wine", "wine64", "wine-preloader", "wine64-preloader", "wineserver":
		return true
	}
	return false
}

func first[A, B any](a A, _ B) A { return a }

// within: liegt path in dir (oder ist es)?
func within(path, dir string) bool {
	return dir != "" && (path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/"))
}

// execContext: Wer hat den Start ausgelöst?
type execContext struct {
	steam    bool     // Steam selbst oder ein echtes Steam-Spiel
	launcher bool     // Steam, Heroic oder Lutris (für Wine)
	dirs     []string // Spiele-Ordner des Starters (Heroic/Lutris)
}

// launcherDirs: Wine-Versionen, die Heroic und Lutris selbst herunterladen
// (relativ zum Home-Ordner). Nicht ~/Games: dort kann das Kind über „Spiel
// hinzufügen“ jedes Programm unterbringen – eigene Linux-Spiele brauchen
// deshalb eine Freigabe; Windows-Spiele laufen über Wine ohnehin.
var launcherDirs = map[string][]string{
	"com.heroicgameslauncher.hgl": {".var/app/com.heroicgameslauncher.hgl/config/heroic/tools"},
	"net.lutris.Lutris":           {".var/app/net.lutris.Lutris/data/lutris/runners", ".var/app/net.lutris.Lutris/data/lutris/runtime"},
}

// steamFlatpak: Steam als Flatpak (außerhalb von Bazzite üblich).
const steamFlatpak = "com.valvesoftware.Steam"

// context geht die Elternprozesse hoch, bis ein bekannter Starter auftaucht.
// Ein Nicht-Steam-Spiel (selbst in Steam eingetragen) zählt nicht als Steam.
func (p *ExecPolicy) context(pid int, steam []string) execContext {
	p.mu.RLock()
	home := p.home
	p.mu.RUnlock()
	dirs := func(app string) []string {
		var out []string
		for _, d := range launcherDirs[app] {
			out = append(out, filepath.Join(home, d))
		}
		return out
	}
	for i, cur := 0, pid; i < 64 && cur > 1; i++ {
		dir := filepath.Join(p.procRoot, strconv.Itoa(cur))
		exe, _ := os.Readlink(filepath.Join(dir, "exe"))
		cmd, _ := os.ReadFile(filepath.Join(dir, "cmdline"))
		args := strings.Split(strings.TrimRight(string(cmd), "\x00"), "\x00")
		base := filepath.Base(exe)
		appID := ""
		if base == "reaper" {
			appID = steamAppID(cmd)
		}
		switch {
		// reaper: Steams Spielstarter (eigene Programme kann das Kind so nicht
		// nennen – sie liefen ja erst nach einer Freigabe)
		case base == "reaper" && appID != "":
			if n, err := strconv.ParseUint(appID, 10, 64); err == nil && n < 1<<31 {
				return execContext{steam: true, launcher: true}
			}
			return execContext{} // Nicht-Steam-Spiel: braucht eine Freigabe
		case base == "steam" && slices.ContainsFunc(steam, func(d string) bool { return within(exe, d) }), steamBootstrap(base, args):
			return execContext{steam: true, launcher: true}
		}
		if ns, _ := os.Readlink(filepath.Join(dir, "ns/mnt")); ns != "" && ns != p.hostNS {
			switch app := systemSandboxApp(p.procRoot, strconv.Itoa(cur)); {
			case app == steamFlatpak:
				return execContext{steam: true, launcher: true}
			case launcherDirs[app] != nil:
				return execContext{launcher: true, dirs: dirs(app)}
			}
		}
		cur = ppid(p.procRoot, cur)
	}
	return execContext{}
}

// steamBootstrap: das Startskript von Steam (root gehörend, unter /usr, z. B.
// /usr/bin/steam oder bazzite-steam), das die Steam-Dateien im Home startet.
func steamBootstrap(base string, args []string) bool {
	if base != "bash" && base != "sh" || len(args) < 2 {
		return false
	}
	real, err := filepath.EvalSymlinks(args[1])
	return err == nil && strings.HasPrefix(real, "/usr/") && strings.Contains(filepath.Base(real), "steam") && rootOwned(real)
}

// rootOwned: Datei gehört root.
func rootOwned(path string) bool {
	var st syscall.Stat_t
	return syscall.Stat(path, &st) == nil && st.Uid == 0
}

// systemSandboxApp: App-ID eines Prozesses in einer systemweit installierten
// Flatpak-Sandbox ("" sonst).
func systemSandboxApp(procRoot, pid string) string {
	if !realFlatpakInfo(procRoot, pid) {
		return ""
	}
	info, err := readWithTimeout(filepath.Join(procRoot, pid, "root", ".flatpak-info"))
	if err != nil {
		return ""
	}
	app, user := userFlatpak(info, systemInstalls(""))
	if user || !sameFile(appPath(info), filepath.Join(procRoot, pid, "root/app")) {
		return "" // gefälschte Hülle: /app ist nicht die echte App
	}
	return app
}

func appPath(info []byte) string {
	for line := range strings.Lines(string(info)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "app-path="); ok {
			return v
		}
	}
	return ""
}

// sameFile: dieselbe Datei bzw. derselbe Ordner (Gerät + Inode)?
func sameFile(a, b string) bool {
	if a == "" {
		return false
	}
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
}

// ppid: Elternprozess (0 = unbekannt).
func ppid(procRoot string, pid int) int {
	b, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0
	}
	// „pid (name) state ppid …“ – der Name kann Leerzeichen und Klammern enthalten
	i := strings.LastIndexByte(string(b), ')')
	if i < 0 {
		return 0
	}
	f := strings.Fields(string(b[i+1:]))
	if len(f) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(f[1])
	return n
}

// hashCache: Prüfsummen je Datei-Stand (Gerät, Inode, Größe, Zeiten) – ein
// zweiter Start derselben Datei muss nicht neu lesen.
type hashCache struct {
	mu sync.Mutex
	m  map[[5]int64]string
}

func (c *hashCache) sum(f *os.File, st *syscall.Stat_t) (string, error) {
	key := [5]int64{int64(st.Dev), int64(st.Ino), st.Size, st.Mtim.Nano(), st.Ctim.Nano()}
	c.mu.Lock()
	if s, ok := c.m[key]; ok {
		c.mu.Unlock()
		return s, nil
	}
	c.mu.Unlock()
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, st.Size)); err != nil {
		return "", err
	}
	var after syscall.Stat_t
	if err := syscall.Fstat(int(f.Fd()), &after); err != nil || after.Size != st.Size ||
		after.Mtim != st.Mtim || after.Ctim != st.Ctim {
		return "", errors.New("Datei wurde während der Prüfung verändert")
	}
	s := hex.EncodeToString(h.Sum(nil))
	c.mu.Lock()
	if c.m == nil || len(c.m) > 1024 {
		c.m = map[[5]int64]string{}
	}
	c.m[key] = s
	c.mu.Unlock()
	return s, nil
}

// uidOf: echtes Konto eines Prozesses.
func uidOf(procRoot string, pid int) (uint32, bool) {
	b, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "status"))
	if err != nil {
		return 0, false
	}
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(line, "Uid:"); ok {
			if f := strings.Fields(v); len(f) > 0 {
				n, err := strconv.ParseUint(f[0], 10, 32)
				return uint32(n), err == nil
			}
		}
	}
	return 0, false
}
