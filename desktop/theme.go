package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/Woitzi/hearthguard/internal/fsutil"
)

// Light or dark: as chosen in the settings, otherwise like the desktop.

const (
	themeAuto  = ""
	themeLight = "light"
	themeDark  = "dark"
)

func themeFile() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "hearthguard", "theme")
}

func themeSetting() string {
	b, _ := os.ReadFile(themeFile())
	if s := strings.TrimSpace(string(b)); s == themeLight || s == themeDark {
		return s
	}
	return themeAuto
}

func saveTheme(s string) error {
	file := themeFile()
	if s == themeAuto {
		if err := os.Remove(file); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	return fsutil.WriteFile(file, []byte(s+"\n"), 0o600)
}

const (
	portalName     = "org.freedesktop.portal.Desktop"
	portalPath     = "/org/freedesktop/portal/desktop"
	portalSettings = "org.freedesktop.portal.Settings"
	appearance     = "org.freedesktop.appearance"
	colorScheme    = "color-scheme"
)

// portalScheme asks the desktop; "" = it does not say. GNOME tells it nowhere else: the colors
// that Qt gets there are always the light ones.
func portalScheme() string {
	c, err := dbus.SessionBus()
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var v dbus.Variant
	if c.Object(portalName, portalPath).CallWithContext(ctx, portalSettings+".Read", 0, appearance, colorScheme).Store(&v) != nil {
		return ""
	}
	return schemeOf(v)
}

// schemeOf: 1 = dark, 2 = light, 0 = no preference. Read packs the value twice.
func schemeOf(v dbus.Variant) string {
	if inner, ok := v.Value().(dbus.Variant); ok {
		v = inner
	}
	switch v.Value() {
	case uint32(1):
		return themeDark
	case uint32(2):
		return themeLight
	}
	return ""
}

// watchScheme calls changed in the main thread whenever the desktop switches.
func watchScheme(changed func()) {
	c, err := dbus.SessionBus()
	if err != nil {
		return
	}
	if c.AddMatchSignal(dbus.WithMatchObjectPath(portalPath), dbus.WithMatchInterface(portalSettings),
		dbus.WithMatchMember("SettingChanged"), dbus.WithMatchArg(0, appearance), dbus.WithMatchArg(1, colorScheme)) != nil {
		return
	}
	signals := make(chan *dbus.Signal, 8)
	c.Signal(signals)
	go func() {
		for s := range signals {
			if s.Name == portalSettings+".SettingChanged" {
				mainthread.Start(changed)
			}
		}
	}()
}
