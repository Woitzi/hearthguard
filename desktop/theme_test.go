package main

import (
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestThemeSetting(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, s := range []string{themeAuto, themeDark, themeLight, themeAuto, themeAuto} {
		if err := saveTheme(s); err != nil || themeSetting() != s {
			t.Errorf("%q: %q %v", s, themeSetting(), err)
		}
	}
	saveTheme("pink")
	if themeSetting() != themeAuto {
		t.Error("unknown setting was used")
	}
}

func TestSchemeOf(t *testing.T) {
	v := dbus.MakeVariant
	for _, c := range []struct {
		v    dbus.Variant
		want string
	}{{v(v(uint32(1))), themeDark}, {v(uint32(1)), themeDark}, {v(v(uint32(2))), themeLight}, {v(uint32(0)), ""}, {v("dark"), ""}} {
		if got := schemeOf(c.v); got != c.want {
			t.Errorf("%v: %q", c.v, got)
		}
	}
}
