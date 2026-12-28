package remote

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestSearchPackages(t *testing.T) {
	ctx := context.Background()
	pc, log := local(t, "", map[string]string{
		"apt-cache":  `case "$*" in *search*) echo "g++ - GNU C++ compiler"; echo "g++-12 - GNU C++ - version 12"; echo "--evil - x" ;; esac`,
		"dpkg-query": `printf 'installed\tg++\toptional\tGNU\nconfig-files\tg++-12\toptional\tGNU\n'`})
	got, err := pc.SearchPackages(ctx, " g++  it's")
	want := []Package{{"g++", "GNU C++ compiler", true}, {"g++-12", "GNU C++ - version 12", false}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%+v %v", got, err)
	}
	if !strings.Contains(log(), `search -- g\+\+ it's`+"\n") {
		t.Errorf("words not passed on literally: %s", log())
	}
	pc, _ = local(t, "", map[string]string{"apt-cache": "echo broken lists >&2; exit 100"})
	if _, err := pc.SearchPackages(ctx, "x"); err == nil || !strings.Contains(err.Error(), "broken lists") {
		t.Errorf("failure not reported: %v", err)
	}
	if _, _, err := pc.PackageDetails(ctx, "-x"); err == nil || strings.Contains(err.Error(), "broken") {
		t.Errorf("option accepted as a name: %v", err)
	}
}

func TestParsePackage(t *testing.T) {
	version, text := parsePackage(`Package: htop
Version: 3.2
Depends: a,
 b
Description-de: Kurz
 Erste Zeile
 geht weiter.
 .
 Kann:
  * eins
  * zwei
Description-md5: 8eb5
Tag: x,
 y

Package: htop
Version: 3.1
`)
	if version != "3.2" || text != "Erste Zeile geht weiter.\n\nKann:\n * eins\n * zwei" {
		t.Errorf("%q %q", version, text)
	}
}

func TestKeepsAccess(t *testing.T) {
	pc, log := local(t, "", nil)
	for _, n := range []string{"openssh-server", "sudo", "network-manager", "ifupdown", "netplan.io", "linux-image-amd64", "grub-efi-amd64", "cryptsetup-initramfs", "lvm2", "sudo-rs"} {
		if err := pc.RemoveApp(context.Background(), "", App{Package: n}); err == nil {
			t.Errorf("removed %s", n)
		}
	}
	if log() != "" {
		t.Error(log())
	}
	for _, n := range []string{"network-manager-gnome", "sudoku", "linux-show-player", "linux-perf", "grub-customizer"} {
		if neededPackages.MatchString(n) {
			t.Errorf("%s is protected", n)
		}
	}
}
