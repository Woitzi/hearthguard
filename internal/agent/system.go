package agent

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/user"
	"slices"
	"strconv"
	"strings"
	"time"
)

// System kapselt alle Eingriffe ins Betriebssystem (in Tests und im Probelauf ersetzbar).
type System interface {
	SessionActive(uid uint32) bool
	// RunningGame liefert AppID und Prozessnummer; hint = Prozessnummer vom letzten Mal.
	RunningGame(uid uint32, hint int) (string, int)
	Notify(u *user.User, title, body string)
	Logout(username string) error
	SetLocked(username string, locked bool) error
	Poweroff() error
	// BootClock: Kennung des aktuellen Systemlaufs und Zeit seit dem Start
	// (inklusive Ruhezustand) – unabhängig von der verstellbaren PC-Uhr.
	BootClock() (bootID string, uptime time.Duration)
	// KillUserFlatpaks beendet Programme von uid aus selbst angelegten
	// Flatpak-Installationen und liefert ihre App-IDs.
	KillUserFlatpaks(uid uint32) []string
	// SetLockdown legt die polkit-Regel für das Kinderkonto an (on) oder
	// entfernt sie.
	SetLockdown(user string, on bool) error
	// Uninstall startet die Deinstallation in wenigen Sekunden (die Antwort an
	// die Eltern-App muss vorher noch hinaus).
	Uninstall() error
}

// LinuxSystem nutzt systemd/logind-Befehle, die auf praktisch allen Distributionen gleich sind.
type LinuxSystem struct {
	// DryRun: nur protokollieren, nichts abmelden, sperren oder ausschalten.
	DryRun bool
}

// RunCommand führt ein Systemprogramm aus (höchstens eine Minute); der Fehler
// enthält dessen Ausgabe.
func RunCommand(name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %v: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// SessionActive: Das Konto hat eine Sitzung im Vordergrund (logind-Zustand „active“).
// Schnellweg: die Zustandsdatei von logind lesen – genau das tut auch die
// öffentliche systemd-Funktion sd_uid_get_state(), aber ohne alle 15 Sekunden
// ein Programm zu starten. Fehlt die Zeile (Format geändert), fragen wir loginctl.
func (LinuxSystem) SessionActive(uid uint32) bool {
	id := strconv.FormatUint(uint64(uid), 10)
	b, err := os.ReadFile("/run/systemd/users/" + id)
	if errors.Is(err, os.ErrNotExist) {
		return false // nicht angemeldet
	}
	if err == nil {
		for line := range strings.Lines(string(b)) {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "STATE="); ok {
				return v == "active"
			}
		}
	}
	out, err := exec.Command("loginctl", "show-user", id, "--property=State", "--value").Output()
	return err == nil && strings.TrimSpace(string(out)) == "active"
}

func (LinuxSystem) RunningGame(uid uint32, hint int) (string, int) {
	return RunningSteamGame("/proc", uid, hint)
}

// Notify zeigt eine Desktop-Benachrichtigung in der Sitzung des Kindes.
// Läuft der Agent als root, wird notify-send als Kind mit dessen Sitzungs-Bus gestartet.
func (LinuxSystem) Notify(u *user.User, title, body string) {
	args := []string{"-a", "Hearthguard", "-u", "critical", title, body}
	var cmd *exec.Cmd
	if strconv.Itoa(os.Getuid()) == u.Uid {
		cmd = exec.Command("notify-send", args...)
	} else {
		cmd = exec.Command("runuser", append([]string{"-u", u.Username, "--", "env",
			"DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/" + u.Uid + "/bus", "notify-send"}, args...)...)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		log.Printf("Benachrichtigung fehlgeschlagen: %v %s", err, strings.TrimSpace(string(out)))
	}
}

func (s LinuxSystem) Logout(username string) error {
	if s.DryRun {
		log.Printf("[Probelauf] würde %s abmelden", username)
		return nil
	}
	return RunCommand("loginctl", "terminate-user", username)
}

// SetLocked sperrt das Konto über das Ablaufdatum. Dadurch scheitert auch die
// automatische Anmeldung (Gaming Mode) – sonst wäre das Kind sofort wieder angemeldet.
func (s LinuxSystem) SetLocked(username string, locked bool) error {
	exp := ""
	if locked {
		exp = "1" // 02.01.1970 = abgelaufen
	}
	if s.DryRun {
		log.Printf("[Probelauf] würde Konto %s %s", username, map[bool]string{true: "sperren", false: "entsperren"}[locked])
		return nil
	}
	return RunCommand("usermod", "--expiredate", exp, username)
}

func (LinuxSystem) BootClock() (string, time.Duration) {
	id, err1 := os.ReadFile("/proc/sys/kernel/random/boot_id")
	up, err2 := os.ReadFile("/proc/uptime") // „Sekunden.Hundertstel Leerlauf“, zählt Ruhezustand mit
	if err1 != nil || err2 != nil {
		return "", 0
	}
	first, _, _ := strings.Cut(string(up), " ")
	sec, err := strconv.ParseFloat(first, 64)
	if err != nil {
		return "", 0
	}
	return strings.TrimSpace(string(id)), time.Duration(sec * float64(time.Second))
}

func (s LinuxSystem) Poweroff() error {
	if s.DryRun {
		log.Printf("[Probelauf] würde den PC ausschalten")
		return nil
	}
	return RunCommand("systemctl", "poweroff")
}

// IsAdmin prüft, ob das Konto Administrator ist (Gruppe wheel/sudo/admin).
// Ein Kinderkonto mit Admin-Rechten könnte Hearthguard einfach abschalten.
func IsAdmin(u *user.User) bool {
	if u.Uid == "0" {
		return true
	}
	gids, err := u.GroupIds()
	if err != nil {
		return false
	}
	for _, gid := range gids {
		if g, err := user.LookupGroupId(gid); err == nil && slices.Contains(adminGroups, g.Name) {
			return true
		}
	}
	return false
}

func (l LinuxSystem) KillUserFlatpaks(uid uint32) []string {
	return KillUserFlatpaks("/proc", uid, l.DryRun)
}

// Uninstall läuft als eigene systemd-Einheit: Es beendet den Dienst, in dem
// der Agent steckt, und würde sonst mit ihm beendet.
func (l LinuxSystem) Uninstall() error {
	if l.DryRun {
		log.Printf("[Probelauf] würde Hearthguard entfernen")
		return nil
	}
	if RunCommand("systemctl", "is-active", "--quiet", "hearthguard-entfernen.timer", "hearthguard-entfernen.service") == nil {
		return nil // läuft schon
	}
	return RunCommand("systemd-run", "--collect", "--unit=hearthguard-entfernen", "--on-active=3s",
		"--timer-property=AccuracySec=100ms", BinPath, "entfernen")
}

func (l LinuxSystem) SetLockdown(user string, on bool) error {
	if l.DryRun {
		return nil
	}
	return writeLockdown("", user, on)
}
