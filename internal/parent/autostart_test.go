package parent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppPath(t *testing.T) {
	env := func(img, dir string) func(string) string {
		return func(k string) string { return map[string]string{"APPIMAGE": img, "APPDIR": dir}[k] }
	}
	for _, c := range []struct{ exe, img, dir, want string }{
		{"/home/a/.local/bin/hearthguard-app", "", "", "/home/a/.local/bin/hearthguard-app"},
		{"/tmp/.mount_x/usr/bin/hearthguard-app", "/home/a/H.AppImage", "/tmp/.mount_x", "/home/a/H.AppImage"},
		// aus einem fremden AppImage heraus gestartet
		{"/home/a/.local/bin/hearthguard-app", "/home/a/Terminal.AppImage", "/tmp/.mount_y", "/home/a/.local/bin/hearthguard-app"},
	} {
		if got := appPath(c.exe, env(c.img, c.dir)); got != c.want {
			t.Errorf("appPath(%q, %q) = %q, erwartet %q", c.exe, c.img, got, c.want)
		}
	}
}

func TestAutostart(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if Autostart() {
		t.Fatal("ohne Eintrag an")
	}
	if err := SetAutostart(false); err != nil {
		t.Fatalf("Ausschalten ohne Eintrag: %v", err)
	}
	if err := SetAutostart(true); err != nil || !Autostart() {
		t.Fatalf("Einschalten: %v", err)
	}
	file := filepath.Join(dir, "autostart", "hearthguard.desktop")
	b, _ := os.ReadFile(file)
	if !strings.Contains(string(b), `" --versteckt`) {
		t.Errorf("Eintrag: %s", b)
	}
	os.WriteFile(file, append(b, "Hidden=true\n"...), 0o644)
	if Autostart() {
		t.Error("vom Desktop abgeschaltet, gilt aber als an")
	}
	if err := SetAutostart(false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("Eintrag nicht gelöscht")
	}
}

func TestAutostartEntryQuoting(t *testing.T) {
	got := autostartEntry("/a b/100%$x.AppImage")
	if !strings.Contains(got, `Exec="/a b/100%%\\$x.AppImage" --versteckt`+"\n") {
		t.Errorf("Eintrag: %s", got)
	}
}
