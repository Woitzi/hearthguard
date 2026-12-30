package remote

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func fedora(t *testing.T) (PC, func() string) {
	pc, log := local(t, "geheim", map[string]string{
		"dnf": `case "$*" in
*--userinstalled*) printf 'User\thtop\tViewer\n\nuser\tNetworkManager\tNetwork\n\nGroup\tacl\tx\nExternal User\tbash\tx\n' ;;
*--latest-limit*own*) ;;
*--latest-limit*) printf '@@record 3.4-1.fc44\nFirst line\ngoes on.\n\nCan:\n- one\n- two\n\n@@record 3.4-1.fc44\nOther\n' ;;
*summary*) printf 'htop\tProcess viewer\ngcc-c++\tC++ compiler\ngcc-c++\tC++ compiler\nImageMagick\tAn X viewer\n--evil\tviewer\n' ;;
*repoquery*) echo htop ;;
esac`,
		"rpm": `case "$*" in
*-qa*SUMMARY*) printf 'htop\tProcess viewer\nown\tMy own tool\n' ;;
*-qa*) echo htop; echo NetworkManager; echo own ;;
*-q*own) printf '@@record 1-1\nMine\n' ;;
*needed) echo "	needed = 1 is needed by (installed) big-desktop-1.0-2.fc44.x86_64"; exit 1 ;;
*missing) echo "package missing is not installed"; exit 1 ;;
esac`})
	return on(pc, "dnf"), log
}

func TestDnfSearch(t *testing.T) {
	ctx := context.Background()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	pc, log := fedora(t)
	for term, want := range map[string][]Package{
		"VIEWER":     {{"htop", "Process viewer", true}, {"ImageMagick", "An X viewer", false}},
		"viewer pro": {{"htop", "Process viewer", true}},
		"c++":        {{"gcc-c++", "C++ compiler", false}},
		"own tool":   {{"own", "My own tool", true}}, // in no source
		"it's .*":    nil,
	} {
		if got, err := pc.SearchPackages(ctx, term); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %+v %v", term, got, err)
		}
	}
	if n := strings.Count(log(), "%{summary}"); n != 1 {
		t.Errorf("the list was fetched %d times", n)
	}
	if version, text, err := pc.PackageDetails(ctx, "own"); err != nil || version != "1-1" || text != "Mine" {
		t.Errorf("%q %q %v", version, text, err)
	}
	version, text, err := pc.PackageDetails(ctx, "htop")
	if err != nil || version != "3.4-1.fc44" || text != "First line goes on.\n\nCan:\n- one\n- two" {
		t.Errorf("%q %q %v", version, text, err)
	}
	in, err := pc.Installed(ctx)
	if err != nil || !in.Search || !in.Packages["NetworkManager"] ||
		!slices.Equal(in.Chosen, []Package{{"htop", "Viewer", true}, {"NetworkManager", "Network", true}}) {
		t.Errorf("%+v %v", in, err)
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	pc, log = local(t, "", map[string]string{"dnf": `case "$*" in *skip_if_unavailable=0*) exit 1 ;; *) printf 'htop\tViewer\n' ;; esac`})
	pc = on(pc, "dnf")
	for range 2 {
		if got, err := pc.SearchPackages(ctx, "htop"); err != nil || len(got) != 1 {
			t.Errorf("%+v %v", got, err)
		}
	}
	if n := strings.Count(log(), "dnf -q repoquery"); n != 2 {
		t.Errorf("incomplete list kept: %s", log())
	}
	pc, _ = local(t, "", map[string]string{"dnf": "echo no mirrors >&2; exit 1"})
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if in, err := on(pc, "dnf").Installed(ctx); err != nil || !in.NoChosen || !in.Search {
		t.Errorf("%+v %v", in, err)
	}
	if _, err := on(pc, "dnf").SearchPackages(ctx, "x"); err == nil || !strings.Contains(err.Error(), "no mirrors") {
		t.Errorf("failure not reported: %v", err)
	}
}

func TestDnfInstallRemove(t *testing.T) {
	ctx := context.Background()
	pc, log := fedora(t)
	if err := pc.InstallApp(ctx, "geheim", App{Package: "htop"}); err != nil || !strings.Contains(log(), "dnf -y --setopt=localpkg_gpgcheck=1 install htop\n") {
		t.Errorf("%v %s", err, log())
	}
	if err := pc.InstallApp(ctx, "geheim", App{Package: "unknown"}); err == nil || strings.Contains(log(), "install unknown\n") {
		t.Errorf("unknown package accepted: %v", err)
	}
	if err := pc.InstallApp(ctx, "geheim", App{Package: "htop.rpm"}); err == nil || strings.Contains(log(), "htop.rpm") {
		t.Errorf("file accepted: %v", err)
	}
	if err := pc.RemoveApp(ctx, "geheim", App{Package: "htop"}); err != nil ||
		!strings.Contains(log(), "dnf -y --setopt=clean_requirements_on_remove=False remove htop\n") {
		t.Errorf("%v %s", err, log())
	}
	for name, want := range map[string]string{"needed": " big-desktop", "missing": "not installed", "NetworkManager": "NetworkManager", "kernel-core": "kernel-core", "kernel-rt-core": "kernel-rt", "kernel-64k-modules-core": "64k", "iwlwifi-mvm-firmware": "iwlwifi", "wireguard-tools": "wireguard", "grub2-efi-x64": "grub2"} {
		if err := pc.RemoveApp(ctx, "geheim", App{Package: name}); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(log(), "remove "+name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, n := range []string{"kernel-headers", "kernel-tools", "kernel-devel", "kernel-debug-devel", "NetworkManager-tui", "grub2-theme"} {
		if neededPackages.MatchString(n) {
			t.Errorf("%s is protected", n)
		}
	}
	if strings.Contains(log(), "apt") {
		t.Error(log())
	}
}
