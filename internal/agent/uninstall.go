package agent

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Woitzi/hearthguard/internal/fsutil"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

const stateDir = "/var/lib/hearthguard"

// Uninstall macht rückgängig, was Setup angelegt hat (als root). Fehler
// beim Beenden des Dienstes oder Entsperren des Kontos brechen ab, solange noch
// alles für einen zweiten Versuch da ist; spätere halten den Rest nicht auf. Der SSH-Dienst bleibt an, entzogene Admin-Rechte bleiben entzogen.
// root/run wie in SetupOptions (Tests).
func Uninstall(root string, run func(string, ...string) error, out io.Writer) error {
	path := func(p string) string { return filepath.Join(root, p) }
	var errs []error
	try := func(err error) {
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	var cfg Config
	if err := fsutil.ReadJSON(path(ConfigPath), &cfg); err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintf(out, "Hinweis: Einstellungen nicht lesbar: %v\n", err) // beschädigt: trotzdem entfernen
	}

	// Zuerst den Dienst beenden: Damit endet die Programmstart-Sperre, und er
	// kann das Konto nicht erneut sperren.
	if _, err := os.Stat(path(unitPath)); err == nil {
		try(run("systemctl", "stop", "hearthguard-agent.service"))
	}
	var unknown user.UnknownUserError
	if _, err := user.Lookup(cfg.User); errors.As(err, &unknown) && cfg.User != "" {
		fmt.Fprintf(out, "Hinweis: Konto %s gibt es nicht mehr.\n", cfg.User)
	} else if cfg.User != "" {
		try(run("usermod", "--expiredate", "", cfg.User))
	} else {
		fmt.Fprintln(out, `HINWEIS: Kinderkonto unbekannt – ggf. selbst entsperren: usermod --expiredate "" KONTO`)
	}
	if len(errs) > 0 {
		return errors.Join(append(errs, errors.New("abgebrochen – bitte erneut versuchen"))...)
	}
	try(os.Remove(path(polkitRule)))
	if cfg.GrubPassword {
		try(removeGrubPassword(root))
	} else if b, _ := os.ReadFile(path(grubUserCfg)); strings.Contains(string(b), "GRUB2_PASSWORD=") {
		fmt.Fprintf(out, "HINWEIS: Das Startmenü-Passwort bleibt gesetzt. Entfernen: sudo rm %s\n", grubUserCfg)
	}
	if _, err := os.Stat(path(unitPath)); err == nil {
		try(run("systemctl", "disable", "hearthguard-agent.service"))
	}
	try(os.Remove(path(unitPath)))
	try(run("systemctl", "daemon-reload"))
	if _, err := exec.LookPath("firewall-cmd"); err == nil {
		// nur Hinweis: Die Firewall kann aus sein
		if err := errors.Join(run("firewall-cmd", "--permanent", fmt.Sprintf("--remove-port=%d/udp", protocol.PeerPort)),
			run("firewall-cmd", "--reload")); err != nil {
			fmt.Fprintf(out, "Hinweis: %v\n", err)
		}
	}
	rootHome := "/root"
	if ru, err := user.Lookup("root"); err == nil {
		rootHome = ru.HomeDir
	}
	keys := filepath.Join(rootHome, ".ssh", "authorized_keys")
	try(removeAuthorizedKeys(path(keys)))
	if _, err := exec.LookPath("restorecon"); err == nil {
		run("restorecon", path(keys)) // neu geschriebene Datei: SELinux-Kennung
	}
	if err := os.Remove(path(sshdDropIn)); err == nil {
		try(run("systemctl", "try-reload-or-restart", sshdUnit()))
	} else {
		try(err)
	}
	try(os.RemoveAll(path(stateDir)))
	try(os.Remove(path(ConfigPath)))
	os.Remove(path(filepath.Dir(ConfigPath))) // nur wenn leer
	try(os.Remove(path(BinPath)))
	return errors.Join(errs...)
}

// removeAuthorizedKeys entfernt nur die Zeilen, die Setup angelegt hat.
func removeAuthorizedKeys(file string) error {
	old, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var keep strings.Builder
	for line := range strings.Lines(string(old)) {
		if !strings.HasPrefix(line, forcedPrefix) {
			keep.WriteString(line)
		}
	}
	if keep.Len() == len(old) {
		return nil
	}
	return fsutil.WriteFile(file, []byte(keep.String()), 0o600)
}

var grubCfgLine = regexp.MustCompile(`^GRUB2_PASSWORD=\S+\s*$`)

// removeGrubPassword löscht user.cfg – nur wenn darin nichts anderes steht.
func removeGrubPassword(root string) error {
	file := filepath.Join(root, grubUserCfg)
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if !grubCfgLine.Match(b) {
		return fmt.Errorf("%s enthält eigene Einträge – Startmenü-Passwort bitte von Hand entfernen", grubUserCfg)
	}
	return os.Remove(file)
}
