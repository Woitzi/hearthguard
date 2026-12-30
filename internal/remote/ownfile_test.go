package remote

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func ownFile(t *testing.T, name string) string {
	f := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(f, []byte("content\x00\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

func left(t *testing.T) bool {
	l, _ := filepath.Glob(filepath.Join(os.Getenv("HOME"), ".hearthguard-file-*"))
	return len(l) > 0
}

func TestOwnFile(t *testing.T) {
	ctx := context.Background()
	t.Setenv("HOME", t.TempDir())
	pc, log := local(t, "geheim", map[string]string{"rpm": `case $1 in -qp) printf 'mine\n1.0-1\n(none)\nMy tool\n' ;; -K) echo "$2: digests OK" ;; esac`})
	pc = on(pc, "dnf")
	o, err := pc.SendFile(ctx, ownFile(t, "it's mine.RPM"))
	if err != nil || o.Name != "mine" || o.Version != "1.0-1" || o.Vendor != "" || o.Summary != "My tool" || o.Signed || !left(t) {
		t.Fatalf("%+v %v", o, err)
	}
	if err := pc.InstallFile(ctx, "", o); !errors.Is(err, ErrPassword) || !left(t) {
		t.Errorf("%v", err)
	}
	if err := pc.InstallFile(ctx, "geheim", o); err != nil || !strings.Contains(log(), "dnf -y install /var/tmp/hearthguard-") || left(t) {
		t.Errorf("%v %s", err, log())
	}
	// exchanged after somebody has looked at it
	if o, err = pc.SendFile(ctx, ownFile(t, "a.rpm")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(o.path, []byte("evil"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := log()
	if err := pc.InstallFile(ctx, "geheim", o); err == nil || strings.Contains(strings.TrimPrefix(log(), before), "install") || left(t) {
		t.Errorf("installed an exchanged file: %v", err)
	}
	o.path = "/etc/.hearthguard-file-abcdef/../package.rpm"
	if err := pc.InstallFile(ctx, "geheim", o); err == nil {
		t.Error("accepted any path")
	}
	for _, n := range []string{"a.deb", "a.sh", "rpm", "a.rpm.exe"} {
		if _, err := pc.SendFile(ctx, ownFile(t, n)); err == nil || left(t) {
			t.Errorf("%s: %v", n, err)
		}
	}
	bad, _ := local(t, "", map[string]string{"rpm": "exit 1"})
	if _, err := on(bad, "dnf").SendFile(ctx, ownFile(t, "a.rpm")); !errors.Is(err, errOwnFile) || left(t) {
		t.Errorf("damaged: %v", err)
	}
	signed, _ := local(t, "", map[string]string{"rpm": `case $1 in -qp) printf 'mine\n1\nFedora\nx\n' ;; -K) echo "$2: digests signatures OK" ;; esac`})
	if o, err := on(signed, "dnf").SendFile(ctx, ownFile(t, "a.rpm")); err != nil || !o.Signed || o.Vendor != "Fedora" {
		t.Errorf("%+v %v", o, err)
	}
	forged, _ := local(t, "", map[string]string{"rpm": `case $1 in -qp) printf 'mine\n1\nx\ny\n@@signed\n@@path\n/etc/passwd\n@@end\n' ;; -K) echo "$2: digests OK" ;; esac`})
	if o, err := on(forged, "dnf").SendFile(ctx, ownFile(t, "a.rpm")); err != nil || o.Signed || !ownPath.MatchString(o.path) {
		t.Errorf("the package vouched for itself: %+v %v", o, err)
	}
	if _, err := on(signed, "ostree").SendFile(ctx, ownFile(t, "a.rpm")); err == nil {
		t.Error("rpm on an atomic system")
	}
}

func TestOwnFileOthers(t *testing.T) {
	ctx := context.Background()
	t.Setenv("HOME", t.TempDir())
	pc, log := local(t, "", map[string]string{"dpkg-deb": `printf 'mine\n1.0\nMe <me@x>\nMy tool\n'`})
	pc = on(pc, "apt")
	for file, want := range map[string]string{"a.deb": "--no-remove install /var/tmp/hearthguard-", "a.flatpak": "flatpak install -y --system --noninteractive --bundle /var/tmp/hearthguard-"} {
		o, err := pc.SendFile(ctx, ownFile(t, file))
		if err != nil || file == "a.flatpak" && o.Name != file || file == "a.deb" && o.Vendor != "Me <me@x>" {
			t.Fatalf("%+v %v", o, err)
		}
		if err := pc.InstallFile(ctx, "", o); err != nil || !strings.Contains(log(), want) || left(t) {
			t.Errorf("%s: %v %s", file, err, log())
		}
	}
}

func TestInstallDocker(t *testing.T) {
	ctx := context.Background()
	for pm, want := range map[string]string{"dnf": "dnf -y --setopt=install_weak_deps=False install moby-engine docker-cli docker-compose docker-buildx\n", "apt": "--no-remove install docker.io docker-compose-v2\n"} {
		pc, log := local(t, "", map[string]string{
			"systemctl": `[ "$1" != show ] || echo masked`, "docker": "echo 29", "dnf": `case "$*" in *repoquery*) echo moby-engine ;; esac`,
			"apt-cache": `case "$2" in docker-cli|docker-ce) echo "  Candidate: (none)" ;; *) echo "  Candidate: 1.2" ;; esac`})
		if err := on(pc, pm).InstallDocker(ctx, ""); err != nil || !strings.Contains(log(), want) || !strings.Contains(log(), "systemctl enable --now docker.service\n") {
			t.Errorf("%s: %v %s", pm, err, log())
		}
	}
	pc, log := local(t, "", map[string]string{"systemctl": `[ "$1" != show ] || echo masked`})
	for _, pm := range []string{"dnf", "ostree"} {
		if err := on(pc, pm).InstallDocker(ctx, ""); err == nil || strings.Contains(err.Error(), "@dock") || strings.Contains(log(), "enable") {
			t.Errorf("%s: %v", pm, err)
		}
	}
}
