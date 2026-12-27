package parent

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Woitzi/hearthguard/internal/fsutil"
)

// Autostart: entry in ~/.config/autostart that starts the parent app in the background at
// login (the same one desktop/install.sh creates).

func autostartFile() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "autostart", "hearthguard.desktop"), err
}

// appPath: the file to run to start the app. In an AppImage that is the AppImage file
// itself – the running program only lives in a folder that disappears on exit. APPDIR
// is checked because a different AppImage (e.g. a terminal) from which the app was
// started passes on both variables.
func appPath(exe string, getenv func(string) string) string {
	img, dir := getenv("APPIMAGE"), getenv("APPDIR")
	if img != "" && dir != "" && strings.HasPrefix(exe, strings.TrimSuffix(dir, "/")+"/") {
		return img
	}
	return exe
}

// Autostart: does the app start at login?
func Autostart() bool {
	file, err := autostartFile()
	if err != nil {
		return false
	}
	b, err := os.ReadFile(file)
	return err == nil && !strings.Contains(string(b), "\nHidden=true") // this is how the desktop switches entries off
}

// SetAutostart switches autostart on or off.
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
	// Desktop entry: inside quotes, " ` $ \ must be escaped, the backslash doubled
	// (string + Exec rule), % as %%.
	quoted := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, `%`, `%%`).Replace(path)
	return "[Desktop Entry]\nType=Application\nName=Hearthguard\nIcon=hearthguard\n" +
		`Exec="` + quoted + `" --hidden` + "\n"
}
