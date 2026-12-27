package agent

import (
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"

	"github.com/Woitzi/hearthguard/internal/fsutil"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

//go:embed hearthguard-agent.service
var unitFile []byte

const (
	BinPath    = "/usr/local/bin/hearthguard-agent"
	ConfigPath = "/etc/hearthguard/agent.json"
	unitPath   = "/etc/systemd/system/hearthguard-agent.service"
	// 00-: sshd nimmt den ZUERST gelesenen Wert, Einstellungsdateien werden
	// nach Namen sortiert gelesen (Fedora legt z. B. 01-permitrootlogin.conf an).
	sshdDropIn = "/etc/ssh/sshd_config.d/00-hearthguard.conf"
	// Der Schlüssel der Eltern darf NUR diesen Befehl ausführen – keine Shell,
	// keine Weiterleitungen, kein Terminal (restrict).
	forcedPrefix = `command="` + BinPath + ` ssh",restrict `
)

// SetupOptions: was „hearthguard-agent setup“ einrichtet.
type SetupOptions struct {
	User string // Linux-Konto des Kindes
	Key  string // öffentlicher SSH-Schlüssel des Eltern-PCs
	// Root: Präfix für alle Pfade (nur Tests); leer = echtes System.
	Root string
	// Run führt Systembefehle aus; nil = gar nicht (Tests).
	Run func(name string, args ...string) error
	Out io.Writer
	// Abriegeln (Stufe 2): Lockdown = polkit-Regel + Benutzer-Flatpaks
	// beenden (nil = wie bisher; erneutes Einrichten hebt sie nie still auf);
	// RemoveAdmin = Kinderkonto aus den Admin-Gruppen nehmen; GrubHash =
	// GRUB-Passwort setzen ("" = nicht ändern).
	Lockdown    *bool
	RemoveAdmin bool
	GrubHash    string
}

// Setup richtet den Kinder-PC ein (als root). Mehrfach ausführen ist harmlos:
// Geräte-ID und vorhandene Schlüssel bleiben erhalten.
func Setup(o SetupOptions) error {
	path := func(p string) string { return filepath.Join(o.Root, p) }
	run := func(name string, args ...string) error {
		if o.Run == nil {
			return nil
		}
		return o.Run(name, args...)
	}
	out := o.Out
	if out == nil {
		out = io.Discard
	}
	key, err := parseKey(o.Key)
	if err != nil {
		return err
	}
	if o.Root == "" {
		if _, err := exec.LookPath("sshd"); err != nil {
			return errors.New("SSH-Server fehlt – bitte zuerst das Paket openssh-server installieren")
		}
	}
	u, err := user.Lookup(o.User)
	if err != nil {
		return fmt.Errorf("Kinderkonto %q gibt es nicht: %w", o.User, err)
	}
	if o.RemoveAdmin {
		removed, err := RemoveAdmin(o.Root, o.User, run)
		switch {
		case err != nil:
			fmt.Fprintf(out, "WARNUNG: Admin-Rechte nicht entfernt: %v\n", err)
		case len(removed) > 0:
			fmt.Fprintf(out, "Admin-Rechte von %s entfernt (Gruppen: %s) – gilt ab der nächsten Anmeldung.\n",
				o.User, strings.Join(removed, ", "))
		}
		if o.Root == "" && IsAdmin(u) { // liest die Gruppen neu
			// z. B. Hauptgruppe wheel oder Gruppe nur in /usr/lib/group
			fmt.Fprintf(out, "WARNUNG: %s hat weiterhin Admin-Rechte – bitte von Hand prüfen (Einstellungen → Benutzer).\n", o.User)
		}
	} else if IsAdmin(u) {
		fmt.Fprintf(out, "WARNUNG: %s ist Administrator (wheel/sudo) – das Kind könnte Hearthguard\n"+
			"abschalten. Für echten Schutz ein Konto ohne Admin-Rechte verwenden.\n", o.User)
	}

	// 1. Programm nach /usr/local/bin (auf Bazzite/Fedora Atomic beschreibbar)
	if err := installBinary(path(BinPath)); err != nil {
		return fmt.Errorf("Programm kopieren: %w", err)
	}
	// 2. Konfiguration (Geräte-ID bleibt bei erneutem Einrichten gleich)
	var cfg Config
	if err := fsutil.ReadJSON(path(ConfigPath), &cfg); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if cfg.User != "" && cfg.User != o.User {
		// anderes Kinderkonto: altes Konto entsperren, und als neues Gerät
		// anmelden (neue ID → der Agent beginnt mit leerem Zustand)
		if err := run("usermod", "--expiredate", "", cfg.User); err != nil {
			fmt.Fprintf(out, "Hinweis: altes Konto %s entsperren: %v\n", cfg.User, err)
		}
		fmt.Fprintf(out, "Konto gewechselt (%s → %s): bitte das Gerät in der Eltern-App neu hinzufügen.\n", cfg.User, o.User)
		cfg.DeviceID = ""
	}
	if cfg.DeviceID == "" {
		cfg.DeviceID = protocol.NewID(9)
	}
	cfg.User = o.User
	if o.Lockdown != nil {
		cfg.Lockdown = *o.Lockdown
	}
	// Die polkit-Regel legt der Agent selbst an, sobald die Eltern-App das
	// Gerät eingerichtet hat (und entfernt sie beim Entfernen wieder).
	if cfg.Lockdown {
		if _, err := PolkitRules(o.User); err != nil {
			return err
		}
		fmt.Fprintf(out, "Abgeriegelt für %s: Installieren, Systemdienste, Uhrzeit, Firewall, Admin-Programme\n"+
			"(gilt, sobald das Gerät in der Eltern-App eingetragen ist).\n", o.User)
	} else {
		fmt.Fprintln(out, "Nicht abgeriegelt (mit -sperren einschalten).")
	}
	if o.GrubHash != "" {
		if err := SetGrubPassword(o.Root, o.GrubHash); err != nil {
			fmt.Fprintf(out, "WARNUNG: %v\n", err)
		} else {
			cfg.GrubPassword = true
			fmt.Fprintln(out, "Startmenü-Passwort (GRUB) gesetzt – Starten geht weiter ohne, Ändern nur mit Passwort.")
		}
	}
	if err := fsutil.WriteJSON(path(ConfigPath), &cfg); err != nil {
		return err
	}
	// Blieb eine Deinstallation stecken, gilt das neue Einrichten: sonst würde
	// der Dienst sie beim Start fortsetzen.
	var old State
	if fsutil.ReadJSON(path(stateDir+"/state.json"), &old) == nil && old.Removing {
		// sonst schriebe der noch laufende Dienst die Datei gleich wieder
		if err := run("systemctl", "stop", "hearthguard-agent.service"); err != nil {
			fmt.Fprintf(out, "Hinweis: %v\n", err)
		}
		if err := os.Remove(path(stateDir + "/state.json")); err != nil {
			return err
		}
	}
	// 3. Dienst
	if err := fsutil.WriteFile(path(unitPath), unitFile, 0o644); err != nil {
		return err
	}
	// 4. Schlüssel der Eltern mit erzwungenem Befehl bei root eintragen
	rootHome := "/root"
	if ru, err := user.Lookup("root"); err == nil {
		rootHome = ru.HomeDir
	}
	if err := addAuthorizedKey(path(filepath.Join(rootHome, ".ssh", "authorized_keys")), key); err != nil {
		return fmt.Errorf("Schlüssel eintragen: %w", err)
	}
	// 5. sshd: root nur mit erzwungenem Befehl (sonst gar nicht)
	if err := fsutil.WriteFile(path(sshdDropIn), []byte("# Hearthguard: root darf sich nur mit erzwungenem Befehl anmelden\n"+
		"PermitRootLogin forced-commands-only\n"), 0o644); err != nil {
		return err
	}
	if b, err := os.ReadFile(path("/etc/ssh/sshd_config")); err == nil && !strings.Contains(string(b), "sshd_config.d") {
		fmt.Fprintf(out, "HINWEIS: /etc/ssh/sshd_config bindet sshd_config.d nicht ein – bitte dort\n"+
			"„PermitRootLogin forced-commands-only“ selbst eintragen.\n")
	}

	// 6. Systemdienste (Fehler bei Firewall/SELinux sind nur Hinweise)
	type step struct {
		must bool
		cmd  []string
	}
	sshd := sshdUnit()
	steps := []step{
		{false, []string{"restorecon", "-R", filepath.Join(rootHome, ".ssh"), BinPath}},
		{true, []string{"systemctl", "daemon-reload"}},
		{true, []string{"systemctl", "enable", "--now", sshd}},   // legt u. a. /run/sshd an
		{true, []string{"sshd", "-t"}},                           // neue Einstellung prüfen …
		{true, []string{"systemctl", "reload-or-restart", sshd}}, // … und übernehmen
		{true, []string{"systemctl", "enable", "hearthguard-agent.service"}},
		{true, []string{"systemctl", "restart", "hearthguard-agent.service"}},
	}
	if _, err := exec.LookPath("firewall-cmd"); err == nil {
		steps = append(steps, step{false, []string{"firewall-cmd", "--permanent", "--add-service=ssh"}},
			step{false, []string{"firewall-cmd", "--permanent", fmt.Sprintf("--add-port=%d/udp", protocol.PeerPort)}},
			step{false, []string{"firewall-cmd", "--reload"}})
	}
	for _, s := range steps {
		if err := run(s.cmd[0], s.cmd[1:]...); err != nil {
			if s.must {
				return err
			}
			fmt.Fprintf(out, "Hinweis: %v\n", err)
		}
	}

	host, _ := os.Hostname()
	fmt.Fprintf(out, "\nFertig. Hearthguard schützt jetzt das Konto %s.\n"+
		"In der Eltern-App dieses Gerät hinzufügen:\n  Adresse: %s%s\n  Geräte-ID: %s\n",
		o.User, host, ipList(), cfg.DeviceID)
	return nil
}

// parseKey prüft einen öffentlichen SSH-Schlüssel („typ base64 [kommentar]“)
// und gibt „typ base64“ zurück – der Kommentar wird verworfen, damit nichts
// Fremdes in die authorized_keys-Zeile gelangt.
func parseKey(k string) (string, error) {
	f := strings.Fields(k)
	if len(f) < 2 || strings.ContainsAny(k, "\n\r\"") {
		return "", errors.New("kein öffentlicher SSH-Schlüssel (erwartet z. B. „ssh-ed25519 AAAA…“)")
	}
	switch f[0] {
	case "ssh-ed25519", "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521",
		"ssh-rsa", "sk-ssh-ed25519@openssh.com", "sk-ecdsa-sha2-nistp256@openssh.com":
	default:
		return "", fmt.Errorf("unbekannter Schlüsseltyp %q", f[0])
	}
	if _, err := base64.StdEncoding.DecodeString(f[1]); err != nil {
		return "", fmt.Errorf("Schlüssel beschädigt: %w", err)
	}
	return f[0] + " " + f[1], nil
}

// addAuthorizedKey trägt den Schlüssel mit erzwungenem Befehl ein. Steht er
// schon drin (auch ohne Einschränkung), wird die Zeile ersetzt.
func addAuthorizedKey(file, key string) error {
	old, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var lines []string
	for line := range strings.Lines(string(old)) {
		line = strings.TrimRight(line, "\n")
		if line != "" && !strings.Contains(line, key) {
			lines = append(lines, line)
		}
	}
	lines = append(lines, forcedPrefix+key+" hearthguard-eltern")
	return fsutil.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
}

func installBinary(dst string) error {
	src, err := os.Executable()
	if err != nil {
		return err
	}
	if same, _ := filepath.EvalSymlinks(src); same == dst {
		return nil
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return fsutil.WriteFile(dst, b, 0o755)
}

// sshdUnit: Fedora/Arch nennen den Dienst sshd, Debian/Ubuntu ssh
// (dort ist sshd nur ein Alias, den „systemctl enable“ ablehnt).
func sshdUnit() string {
	for _, dir := range []string{"/usr/lib/systemd/system", "/lib/systemd/system"} {
		if _, err := os.Stat(dir + "/sshd.service"); err == nil {
			return "sshd.service"
		}
		if _, err := os.Stat(dir + "/ssh.service"); err == nil {
			return "ssh.service"
		}
	}
	return "sshd.service"
}

func ipList() string {
	addrs, _ := net.InterfaceAddrs()
	var ips []string
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() {
			ips = append(ips, n.IP.String())
		}
	}
	if len(ips) == 0 {
		return ""
	}
	return " (IP: " + strings.Join(ips, ", ") + ")"
}
