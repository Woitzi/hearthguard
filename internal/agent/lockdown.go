package agent

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Woitzi/hearthguard/internal/fsutil"
)

// Abriegeln (Stufe 2): Was ein normales Konto unter Linux trotzdem darf,
// wird für das Kinderkonto gesperrt – Installieren, Systemdienste, Uhrzeit,
// Firewall, Programme mit Admin-Rechten (pkexec) usw. Erlaubt bleibt
// Alltägliches: WLAN, Ausschalten, USB-Sticks, Ton, Energieprofile.

const (
	// 00-: polkit wertet Regeln nach Dateinamen sortiert aus, die erste
	// Entscheidung gilt – so kommt keine andere Regel davor.
	polkitRule  = "/etc/polkit-1/rules.d/00-hearthguard.rules"
	grubUserCfg = "/boot/grub2/user.cfg"
)

// polkitAllowed: Aktionen, die für das Kind normal bleiben – genaue Namen,
// mit „*“ am Ende als Anfang eines Namens. Genau statt großzügig: z. B. darf
// „filesystem-mount“ (USB-Stick) nicht auch „filesystem-mount-system“
// (interne Platten, Bootpartition) erlauben.
var polkitAllowed = []string{
	// ausschalten, neu starten, Ruhezustand – aber NICHT „set-reboot-to-…“
	// (Neustart direkt ins BIOS oder in einen älteren Systemstand)
	"org.freedesktop.login1.power-off*", "org.freedesktop.login1.reboot*",
	"org.freedesktop.login1.suspend*", "org.freedesktop.login1.hibernate*",
	"org.freedesktop.login1.inhibit-*",
	// WLAN: an/aus, verbinden, eigene Zugänge (nicht: systemweite ändern –
	// darüber ließe sich z. B. die Firewall-Zone verstellen)
	"org.freedesktop.NetworkManager.network-control",
	"org.freedesktop.NetworkManager.enable-disable-*",
	"org.freedesktop.NetworkManager.wifi.*",
	"org.freedesktop.NetworkManager.settings.modify.own",
	"org.freedesktop.NetworkManager.checkpoint-rollback",
	// USB-Sticks (nur am eigenen Platz, keine internen Laufwerke)
	"org.freedesktop.udisks2.filesystem-mount",
	"org.freedesktop.udisks2.eject-media",
	"org.freedesktop.udisks2.power-off-drive",
	// Energie, Ton, Fingerabdruck, Zubehör
	"org.freedesktop.upower.*", "org.freedesktop.UPower.PowerProfiles.*",
	"net.hadess.PowerProfiles.*", "org.kde.powerdevil.backlighthelper.*",
	"org.freedesktop.RealtimeKit1.*",
	"net.reactivated.fprint.*",
	"org.freedesktop.bolt.*", "org.freedesktop.color-manager.*",
	"org.freedesktop.ModemManager1.*",
	"org.a11y.brlapi.*", "org.debian.pcsc-lite.*",
}

var safeUser = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*\$?$`)

// PolkitRules: Regeldatei für das Kinderkonto.
func PolkitRules(user string) (string, error) {
	if !safeUser.MatchString(user) {
		return "", fmt.Errorf("ungültiger Kontoname %q", user)
	}
	// JSON ist gültiges JavaScript – sicher gequotet
	name, _ := json.Marshal(user)
	list, _ := json.MarshalIndent(polkitAllowed, "  ", "  ")
	return fmt.Sprintf(`// Hearthguard: Das Kinderkonto darf nur Alltägliches (WLAN, Ausschalten,
// USB-Sticks, Ton, Energie). Alles andere – Installieren, Systemdienste,
// Uhrzeit, Firewall, Admin-Programme – wird abgelehnt.
// Legt der Hearthguard-Agent an (abgeriegelt + eingerichtet), beim Entfernen gelöscht.
polkit.addRule(function(action, subject) {
  if (subject.user != %s) {
    return polkit.Result.NOT_HANDLED;
  }
  var allowed = %s;
  for (var i = 0; i < allowed.length; i++) {
    var a = allowed[i];
    if (a.charAt(a.length - 1) == "*" ? action.id.indexOf(a.slice(0, -1)) == 0 : action.id == a) {
      return polkit.Result.NOT_HANDLED;
    }
  }
  return polkit.Result.NO;
});
`, name, list), nil
}

// adminGroups: Gruppen, die unter Fedora/Debian/Arch Admin-Rechte geben.
var adminGroups = []string{"wheel", "sudo", "admin"}

// colonField: Feld n des Eintrags name in Dateien wie passwd, group, shadow
// (Felder durch „:“ getrennt; erste Datei mit dem Eintrag gilt).
func colonField(root, name string, n int, files ...string) (string, bool) {
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			continue
		}
		for line := range strings.Lines(string(b)) {
			parts := strings.Split(strings.TrimRight(line, "\n"), ":")
			if len(parts) > n && parts[0] == name {
				return parts[n], true
			}
		}
	}
	return "", false
}

// groupMembers: Mitglieder einer Gruppe in /etc/group (nur dort ändert
// gpasswd etwas).
func groupMembers(root, group string) []string {
	if m, _ := colonField(root, group, 3, "/etc/group"); m != "" {
		return strings.Split(m, ",")
	}
	return nil
}

// canLogin: Gibt es das Konto wirklich, und kann man sich damit anmelden
// (Anmelde-Shell, nicht gesperrt, mit Passwort)? Ein gelöschtes oder
// gesperrtes Konto in der Gruppenliste darf nicht als „anderer Admin“ zählen.
func canLogin(root, name string) bool {
	shell, ok := colonField(root, name, 6, "/etc/passwd", "/usr/lib/passwd")
	if !ok || strings.HasSuffix(shell, "nologin") || strings.HasSuffix(shell, "/false") {
		return false
	}
	if pw, ok := colonField(root, name, 1, "/etc/shadow"); ok && (pw == "" || pw[0] == '!' || pw[0] == '*') {
		return false
	}
	return true
}

// RemoveAdmin nimmt dem Kinderkonto die Admin-Gruppen – aber nur, wenn
// danach noch ein anderes nutzbares Konto Admin ist (sonst sperrt man sich aus).
func RemoveAdmin(root, user string, run func(string, ...string) error) (removed []string, err error) {
	// Ein anderes Konto muss in einer DER Gruppen sein, aus denen das Kind
	// fliegt – eine Gruppe, die hier gar keine Rechte gibt, zählt nicht.
	var others bool
	var mine []string
	for _, g := range adminGroups {
		m := groupMembers(root, g)
		if slices.Contains(m, user) {
			mine = append(mine, g)
			others = others || slices.ContainsFunc(m, func(x string) bool { return x != user && x != "root" && canLogin(root, x) })
		}
	}
	if len(mine) == 0 {
		return nil, nil
	}
	if !others {
		return nil, errors.New("kein anderes nutzbares Admin-Konto – bitte erst ein eigenes Eltern-Konto mit Admin-Rechten anlegen")
	}
	for _, g := range mine {
		if err := run("gpasswd", "-d", user, g); err != nil {
			return removed, err
		}
		removed = append(removed, g)
	}
	return removed, nil
}

// grubHash: ein Passwort-Hash im Format von grub2-mkpasswd-pbkdf2.
var grubHash = regexp.MustCompile(`^grub\.pbkdf2\.sha512\.[0-9]+\.[0-9A-F]+\.[0-9A-F]+$`)

// ReadGrubHash sucht in r den ersten GRUB-Hash – auch mitten in einer Zeile,
// so passt direkt die Ausgabe von grub2-mkpasswd-pbkdf2 („PBKDF2 hash of
// your password is grub.pbkdf2…“).
func ReadGrubHash(r io.Reader) (string, error) {
	sc := bufio.NewScanner(io.LimitReader(r, 8<<10))
	for sc.Scan() {
		for _, w := range strings.Fields(sc.Text()) {
			if grubHash.MatchString(w) {
				return w, nil
			}
		}
	}
	return "", errors.New("kein GRUB-Passwort-Hash gefunden")
}

// grubSupportsUserCfg: Wertet der Bootloader /boot/grub2/user.cfg aus?
// (Fedora und Fedora Atomic/Bazzite: ja; Debian/Ubuntu nutzen anderes.)
func grubSupportsUserCfg(root string) bool {
	for _, p := range []string{"/usr/lib/bootupd/grub2-static/configs.d/01_users.cfg", "/etc/grub.d/01_users"} {
		if b, err := os.ReadFile(filepath.Join(root, p)); err == nil && bytes.Contains(b, []byte("user.cfg")) {
			return true
		}
	}
	return false
}

// SetGrubPassword schreibt den Hash dorthin, wo grub2-setpassword ihn ablegt:
// Starten bleibt ohne Passwort möglich, Einträge ändern nicht mehr.
func SetGrubPassword(root, hash string) error {
	if !grubHash.MatchString(hash) {
		return errors.New("ungültiger GRUB-Passwort-Hash")
	}
	if !grubSupportsUserCfg(root) {
		return errors.New("dieser Bootloader liest /boot/grub2/user.cfg nicht – GRUB-Passwort bitte von Hand setzen")
	}
	return fsutil.WriteFile(filepath.Join(root, grubUserCfg), []byte("GRUB2_PASSWORD="+hash+"\n"), 0o600)
}

// systemInstalls: Pfade systemweiter Flatpak-Installationen (nur root kann
// dort installieren) – Standard plus zusätzliche aus installations.d.
func systemInstalls(root string) []string {
	paths := []string{"/var/lib/flatpak/", "/usr/"}
	files, _ := filepath.Glob(filepath.Join(root, "/etc/flatpak/installations.d/*.conf"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for line := range strings.Lines(string(b)) {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "Path="); ok && strings.HasPrefix(v, "/") {
				paths = append(paths, strings.TrimSuffix(v, "/")+"/")
			}
		}
	}
	return paths
}

// userFlatpak: Stammt ein Flatpak-Prozess (Programm ODER Laufzeit) aus einer
// Installation, die das Kind selbst angelegt hat (flatpak --user, ohne Admin
// möglich – also alles außerhalb der systemweiten Installationen)?
func userFlatpak(info []byte, system []string) (app string, user bool) {
	var paths []string // Programm und Laufzeit (beides kann selbst installiert sein)
	for line := range strings.Lines(string(info)) {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "name="); ok && app == "" {
			app = v
		}
		for _, key := range []string{"app-path=", "runtime-path="} {
			if v, ok := strings.CutPrefix(line, key); ok && v != "" {
				paths = append(paths, v)
			}
		}
	}
	trusted := func(p string) bool {
		return slices.ContainsFunc(system, func(s string) bool { return strings.HasPrefix(p, s) })
	}
	return app, slices.ContainsFunc(paths, func(p string) bool { return !trusted(p) })
}

// realFlatpakInfo: Echte Flatpaks binden .flatpak-info aus dem Laufzeitordner
// ein (tmpfs). Liegt sie auf FUSE (vom Kind gebaut), könnte schon das Öffnen
// ewig hängen – dann gar nicht erst anfassen. mountinfo erzeugt der Kernel
// selbst, das Lesen hängt nie.
func realFlatpakInfo(procRoot, pid string) bool {
	b, err := os.ReadFile(filepath.Join(procRoot, pid, "mountinfo"))
	if err != nil {
		return false
	}
	// Gar kein FUSE im Dateibaum des Prozesses (auch nicht darunter, etwa
	// als Wurzel mit eingebundener Datei obendrauf) – echte Flatpaks nutzen
	// dort keins.
	ok := false
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		sep := slices.Index(f, "-")
		if len(f) < 5 || sep < 0 || sep+1 >= len(f) || strings.HasPrefix(f[sep+1], "fuse") {
			return false
		}
		ok = ok || f[4] == "/.flatpak-info"
	}
	return ok
}

// readWithTimeout liest .flatpak-info mit Zeitgrenze: Hängt es trotz aller
// Vorsicht, geht die Suche bei den anderen Prozessen weiter.
func readWithTimeout(path string) ([]byte, error) {
	type result struct {
		b   []byte
		err error
	}
	ch := make(chan result, 1)
	go func() { b, err := readFlatpakInfo(path); ch <- result{b, err} }()
	t := time.NewTimer(2 * time.Second)
	defer t.Stop()
	select {
	case r := <-ch:
		return r.b, r.err
	case <-t.C:
		return nil, errors.New("Zeitüberschreitung")
	}
}

// readFlatpakInfo liest die Datei vorsichtig: Sie liegt im Dateibaum eines
// Kinderprozesses, das Kind könnte also eine Verknüpfung, eine Pipe oder
// Riesenmengen unterschieben. Nur echte Dateien, ohne Verknüpfung, höchstens
// 64 KB, nichts, was beim Öffnen hängt.
func readFlatpakInfo(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New(".flatpak-info ist keine normale Datei")
	}
	return io.ReadAll(io.LimitReader(f, 64<<10))
}

// ownedBy: Läuft der Prozess als uid? Aus /proc/PID/status (echte und
// wirksame UID) – der Besitzer des Ordners /proc/PID wird bei „nicht
// dumpbaren“ Prozessen zu root und taugt daher nicht.
func ownedBy(procRoot, pid string, uid uint32) bool {
	b, err := os.ReadFile(filepath.Join(procRoot, pid, "status"))
	if err != nil {
		return false
	}
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(line, "Uid:"); ok {
			f := strings.Fields(v)
			want := strconv.FormatUint(uint64(uid), 10)
			return len(f) >= 2 && (f[0] == want || f[1] == want)
		}
	}
	return false
}

// nsVerdict: Ergebnis je Prozess-Namensraum (alle Prozesse einer
// Flatpak-Sandbox teilen ihn) – .flatpak-info wird so je Sandbox nur einmal
// gelesen. hung merkt sich Namensräume, deren Datei schon einmal hing.
type nsVerdict struct {
	app  string
	user bool
}

var (
	hungMu sync.Mutex
	hungNS = map[string]bool{}
)

// userFlatpaks: laufende Prozesse von uid aus Benutzer-Flatpaks (PID → App).
// Prozesse im Namensraum des Systems (fast alle) sind nie Flatpaks und
// werden ohne weiteres Lesen übersprungen.
func userFlatpaks(procRoot string, uid uint32) map[int]string {
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return nil
	}
	ns := func(pid string) string { l, _ := os.Readlink(filepath.Join(procRoot, pid, "ns/mnt")); return l }
	hostNS := ns("1")
	system := systemInstalls("")
	seen := map[string]*nsVerdict{}
	out := map[int]string{}
	hungMu.Lock()
	defer hungMu.Unlock()
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		n := ns(e.Name())
		if n == "" || n == hostNS || !ownedBy(procRoot, e.Name(), uid) {
			continue
		}
		if hungNS[n] {
			seen[n] = nil // läuft noch: weiter merken
			continue
		}
		v, ok := seen[n]
		if !ok {
			seen[n] = nil
			if !realFlatpakInfo(procRoot, e.Name()) {
				continue
			}
			info, err := readWithTimeout(filepath.Join(procRoot, e.Name(), "root", ".flatpak-info"))
			if err != nil {
				if err.Error() == "Zeitüberschreitung" {
					hungNS[n] = true
					log.Printf("Prozess %d: .flatpak-info hängt – Sandbox wird übersprungen", pid)
				}
				continue
			}
			app, user := userFlatpak(info, system)
			v = &nsVerdict{app, user}
			seen[n] = v
		}
		if v != nil && v.user {
			out[pid] = v.app
		}
	}
	for n := range hungNS { // beendete Sandboxen vergessen
		if _, ok := seen[n]; !ok {
			delete(hungNS, n)
		}
	}
	return out
}

// KillUserFlatpaks beendet die Benutzer-Flatpaks von uid und liefert ihre
// App-IDs. Jeder Prozess wird über ein Prozess-Handle (pidfd) beendet, das
// vor dem letzten Besitzer-Check geöffnet wurde – eine inzwischen neu
// vergebene Prozessnummer trifft so nie einen fremden Prozess.
func KillUserFlatpaks(procRoot string, uid uint32, dryRun bool) []string {
	var apps []string
	for pid, app := range userFlatpaks(procRoot, uid) {
		p, err := os.FindProcess(pid) // Linux: hält ein pidfd
		if err != nil {
			continue
		}
		if ownedBy(procRoot, strconv.Itoa(pid), uid) { // gehört (noch) dem Kind
			if dryRun {
				log.Printf("PROBELAUF: würde %s (Prozess %d) beenden", app, pid)
			} else if err := p.Kill(); err != nil {
				log.Printf("%s beenden: %v", app, err)
				p.Release()
				continue
			}
			if !slices.Contains(apps, app) {
				apps = append(apps, app)
			}
		}
		p.Release()
	}
	return apps
}

// writeLockdown schreibt die polkit-Regel (nur wenn sie sich ändert) oder
// entfernt sie.
func writeLockdown(root, user string, on bool) error {
	path := filepath.Join(root, polkitRule)
	if !on {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	rules, err := PolkitRules(user)
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(path); err == nil && string(old) == rules {
		return nil
	}
	return fsutil.WriteFile(path, []byte(rules), 0o644)
}
