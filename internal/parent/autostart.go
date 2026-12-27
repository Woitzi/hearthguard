package parent

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Woitzi/hearthguard/internal/fsutil"
)

// Autostart: Eintrag in ~/.config/autostart, mit dem die Eltern-App bei der
// Anmeldung im Hintergrund startet (derselbe wie von desktop/installieren.sh).

func autostartFile() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "autostart", "hearthguard.desktop"), err
}

// appPath: Datei, die man zum Starten der App aufruft. Im AppImage ist das
// die AppImage-Datei selbst – das laufende Programm liegt dort nur in einem
// Ordner, der beim Beenden verschwindet. APPDIR wird geprüft, weil ein anderes
// AppImage (z. B. ein Terminal), aus dem die App gestartet wurde, beide
// Variablen vererbt.
func appPath(exe string, getenv func(string) string) string {
	img, dir := getenv("APPIMAGE"), getenv("APPDIR")
	if img != "" && dir != "" && strings.HasPrefix(exe, strings.TrimSuffix(dir, "/")+"/") {
		return img
	}
	return exe
}

// Autostart: Startet die App bei der Anmeldung?
func Autostart() bool {
	file, err := autostartFile()
	if err != nil {
		return false
	}
	b, err := os.ReadFile(file)
	return err == nil && !strings.Contains(string(b), "\nHidden=true") // so schaltet der Desktop Einträge ab
}

// SetAutostart schaltet den Autostart ein oder aus.
func SetAutostart(on bool) error {
	file, err := autostartFile()
	if err != nil {
		return err
	}
	if !on {
		if err := os.Remove(file); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return fsutil.WriteFile(file, []byte(autostartEntry(appPath(exe, os.Getenv))), 0o644)
}

func autostartEntry(path string) string {
	// Desktop-Eintrag: in Anführungszeichen sind " ` $ \ zu maskieren, der
	// Rückstrich doppelt (Zeichenkette + Exec-Regel), % als %%.
	quoted := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, `%`, `%%`).Replace(path)
	return "[Desktop Entry]\nType=Application\nName=Hearthguard\nIcon=hearthguard\n" +
		`Exec="` + quoted + `" --versteckt` + "\n"
}
