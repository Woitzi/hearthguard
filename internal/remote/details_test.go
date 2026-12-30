package remote

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDisks(t *testing.T) {
	s := map[string]string{"battery": "63 Discharging\n", "temp": "41500\n", "disks": `/dev/a 100 50 50 50% /etc
/dev/a 100 50 50 50% /var
/dev/b 200 20 180 10% /var/mnt/my games
/dev/c 9 1 8 1% /boot
Hearthguard-x86_64.AppImage 9 9 0 100% /tmp/.mount_HearthAMoEhO
`}
	names := func() string {
		var n []string
		for _, d := range parseDetails(s).Disks {
			n = append(n, d.Mount)
		}
		return strings.Join(n, "|")
	}
	if got := names(); got != "/etc|/var/mnt/my games" {
		t.Error(got)
	}
	s["ostree"] = "yes\n"
	if got := names(); got != "/|/var/mnt/my games" {
		t.Error(got)
	}
	if d := parseDetails(s); d.Battery != 63 || d.Charging {
		t.Errorf("%+v", d)
	}
}

func TestTimeout(t *testing.T) {
	pc := PC{Shell: func(ctx context.Context, _ string) (string, string, error) {
		<-ctx.Done()
		return "@@cpu binary", "", ctx.Err()
	}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if _, err := pc.Catalog(ctx, CatalogFile{Remote: "flathub"}); err == nil || strings.Contains(err.Error(), "@@") {
		t.Error(err)
	}
}

// on pretends that the PC has this package manager (ostree, dnf, apt or none).
func on(pc PC, pm string) PC {
	inner := pc.Shell
	pc.Shell = func(ctx context.Context, script string) (string, string, error) {
		return inner(ctx, strings.ReplaceAll(strings.ReplaceAll(script, detect, "pm="+pm+"\n"), "[ -S /run/snapd.socket ]", "true"))
	}
	return pc
}

func TestAppUpdates(t *testing.T) {
	ctx := context.Background()
	tools := map[string]string{"flatpak": `case "$*" in *--app*) ;; *) echo Platform; echo Platform ;; esac`,
		"snap": `echo "Name Version"; echo "vlc 3"`}
	pc, _ := local(t, "secret", tools) // looking needs no password
	if u, err := on(pc, "dnf").Updates(ctx); err != nil || strings.Join(u.Apps, "|") != "Platform|vlc (Snap)" || u.Failed != "" || u.Allowed {
		t.Errorf("%+v %v", u, err)
	}
	tools["flatpak"] = "exit 1" // Flathub not reachable
	pc, _ = local(t, "", tools)
	if u, err := on(pc, "dnf").Updates(ctx); err != nil || u.Failed != "Flatpak" || u.Note() == "" {
		t.Errorf("a failed check counts as up to date: %+v %v", u, err)
	}
}

func TestImageUpdates(t *testing.T) {
	ctx := context.Background()
	status := `case "$*" in *digest*) echo '["sha256:a"]' ;; *reference*) echo '[
  "ostree-image-signed:docker://ghcr.io/x/bazzite:stable"
]' ;; esac`
	for _, x := range []struct{ skopeo, system, failed string }{
		{`[ "$5" = docker://ghcr.io/x/bazzite:stable ] && echo "sha256:a 45.1"`, "", ""},
		{`echo "sha256:b 45.2"`, "bazzite:stable 45.2", ""},
		{"exit 1", "", "rpm-ostree"},
	} {
		pc, _ := local(t, "secret", map[string]string{"rpm-ostree": status, "skopeo": x.skopeo})
		if u, err := on(pc, "ostree").Updates(ctx); err != nil || u.System != x.system || u.Failed != x.failed {
			t.Errorf("%+v %v", u, err)
		}
	}
}

// The packages that apt would really install.
func TestAptUpdates(t *testing.T) {
	pc, _ := local(t, "secret", map[string]string{
		"apt-get": `case "$*" in *"-s upgrade"*) echo "Inst nano [1.0] (2.0 Ubuntu:x [amd64])"; echo "Inst new (3.0 Ubuntu:x [amd64])"; echo "Conf nano (2.0)" ;; esac`})
	if u, err := on(pc, "apt").Updates(context.Background()); err != nil || u.System != "nano 2.0\nnew 3.0" {
		t.Errorf("%+v %v", u, err)
	}
}

// The password is needed once; afterwards exactly this one program runs without it.
func TestUpdateWithoutPassword(t *testing.T) {
	ctx := context.Background()
	pc, log := local(t, "secret", map[string]string{"dnf": `case "$*" in *repoquery*) echo nano ;; esac`})
	pc = on(pc, "dnf")
	if err := pc.Update(ctx, ""); !errors.Is(err, ErrPassword) {
		t.Fatal(err)
	}
	if err := pc.Update(ctx, "wrong"); !errors.Is(err, ErrWrongPassword) || strings.Contains(log(), "dnf -y") {
		t.Fatal(err)
	}
	var live []string
	pc.Live = func(l string) { live = append(live, l) }
	if err := pc.Update(ctx, "secret"); err != nil || !strings.Contains(log(), "dnf -y --refresh upgrade") {
		t.Fatalf("%v %s", err, log())
	}
	if _, err := pc.run(ctx, `[ "$(stat -c %a "`+Updater+`")" = 755 ] && [ "$(stat -c %a "`+UpdaterRule+`$(id -u)")" = 440 ] &&
 [ "$(cat "`+UpdaterRule+`$(id -u)")" = "#1000 ALL=(root) NOPASSWD: `+Updater+`" ]`); err != nil {
		t.Errorf("files: %v", err)
	}
	// sudo with this rule
	if _, err := pc.run(ctx, `d=$(dirname "$(command -v sudo)"); mv "$d/sudo" "$d/sudo.real"
printf '#!/bin/sh\nif [ "$1 $2" = "-n %s" ]; then shift; exec "$@"; fi\nexec "%s" "$@"\n' "`+Updater+`" "$d/sudo.real" > "$d/sudo"; chmod 755 "$d/sudo"`); err != nil {
		t.Fatal(err)
	}
	if u, err := pc.Updates(ctx); err != nil || !u.Allowed {
		t.Errorf("%+v %v", u, err)
	}
	if err := pc.Update(ctx, ""); err != nil || strings.Count(log(), "dnf -y --refresh upgrade") < 2 {
		t.Errorf("%v %s", err, log())
	}
	if err := pc.InstallApp(ctx, "", App{Package: "nano"}); err != nil || !strings.Contains(log(), "dnf -y --setopt=localpkg_gpgcheck=1 install nano\n") {
		t.Errorf("%v %s", err, log())
	}
	before := log()
	for _, args := range []string{"package -oX=y", "package /tmp/x.deb", "package evil.rpm", "package evil.RPM", "package 'a b'", "package ''", "flatpak org.x.Y --from", "flatpak org.x.Y https://x", "snap --dangerous", "pip x"} {
		if _, err := pc.run(ctx, "sudo -n "+Updater+" install "+args); err == nil {
			t.Errorf("accepted %s", args)
		}
	}
	if l := strings.TrimPrefix(log(), before); strings.Contains(l, "\ndnf") || strings.Contains(l, "\nflatpak") || strings.Contains(l, "\nsnap") {
		t.Error(l)
	}
	if err := pc.RemoveApp(ctx, "", App{Package: "nano"}); !errors.Is(err, ErrPassword) {
		t.Errorf("removing still needs it: %v", err)
	}
	if err := pc.CancelPower(ctx, ""); err != nil || !strings.HasSuffix(log(), "shutdown -c\n") {
		t.Errorf("%v %s", err, log())
	}
	if err := pc.Power(ctx, "", 5, true); err != nil || !strings.Contains(log(), "shutdown -r +5\n") {
		t.Errorf("%v %s", err, log())
	}
	for _, args := range []string{"halt 0 x", "reboot 5;id x", "reboot -1 x", "reboot"} {
		if _, err := pc.run(ctx, "sudo -n "+Updater+" power '"+args+"'"); err == nil {
			t.Errorf("accepted %s", args)
		}
	}
}

// A system without a known package manager must not count as up to date.
func TestUnknownSystem(t *testing.T) {
	ctx := context.Background()
	pc, _ := local(t, "", nil)
	pc = on(pc, "none")
	if u, err := pc.Updates(ctx); err != nil || !u.NoSystem || u.System != "" {
		t.Errorf("%+v %v", u, err)
	}
	if err := pc.Update(ctx, ""); err != ErrSystemUpdates {
		t.Error(err)
	}
}

func TestChipName(t *testing.T) {
	for in, want := range map[string]string{
		"12th Gen Intel(R) Core(TM) i5-1235U":                             "Intel Core i5-1235U",
		"AMD Ryzen 7 5800X 8-Core Processor":                              "AMD Ryzen 7 5800X",
		"Intel(R) Core(TM) i7-8700K CPU @ 3.70GHz":                        "Intel Core i7-8700K",
		"NVIDIA Corporation GA107M [GeForce RTX 2050]":                    "NVIDIA GeForce RTX 2050",
		"Red Hat, Inc. QXL paravirtual graphic card":                      "Red Hat, Inc. QXL paravirtual graphic card",
		"Advanced Micro Devices, Inc. [AMD/ATI] Navi 21 [Radeon RX 6800]": "AMD Radeon RX 6800",
	} {
		if got := ChipName(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	if m := model([]string{"System manufacturer", "System Product Name", "ASUSTeK", "B550"}); m != "ASUSTeK B550" {
		t.Error(m)
	}
}

// Neither the password nor a command may reach a PC that has got another one's address.
func TestOtherPC(t *testing.T) {
	ctx := context.Background()
	machine, err := os.ReadFile("/etc/machine-id")
	if err != nil {
		t.Skip("no machine ID here")
	}
	pc, log := local(t, "secret", nil)
	inner, sent := pc.Shell, ""
	pc.Shell = func(ctx context.Context, script string) (string, string, error) {
		sent += script
		return inner(ctx, script)
	}
	pc.ID = DeviceID("another")
	if err := pc.CancelPower(ctx, "secret"); err != ErrOtherPC || log() != "" || strings.Contains(sent, "secret") {
		t.Errorf("%v %q", err, log())
	}
	pc.ID = DeviceID(strings.TrimSpace(string(machine)))
	if err := pc.CancelPower(ctx, "secret"); err != nil || !strings.Contains(log(), "shutdown -c") {
		t.Errorf("%v %q", err, log())
	}
}

func TestSample(t *testing.T) {
	at := func(uptime, busy, idle, sectors, bytes string) Sample {
		return parseSample(map[string]string{"uptime": uptime + " 1\n", "cpu": "cpu " + busy + " 0 0 " + idle + " 0 0 0 0\n",
			"mem": "MemTotal: 1000 kB\nMemAvailable: 400 kB\nSwapTotal: 10 kB\nSwapFree: 4 kB\n", "mhz": "1000\n3000\n",
			"disk": "1 0 " + sectors + " 0 1 0 8 0\n1 0 0 0 1 0 0 0\n", "net": bytes + " 5\n", "zram": "4096 64 2048 0\n", "procs": "7\n"})
	}
	a, b := at("10.0", "100", "900", "0", "0"), at("12.0", "150", "950", "4", "1000")
	r, ok := b.Since(a)
	if !ok || r.CPU != 50 || r.DiskRead != 1024 || r.DiskWritten != 0 || r.Received != 500 || r.Sent != 0 {
		t.Errorf("%+v %v", r, ok)
	}
	if b.MemTotal != 1000<<10 || b.SwapFree != 4<<10 || b.MHz != 2000 || b.ZramStored != 4096 || b.ZramUsed != 2048 || b.Processes != 7 || b.GPU != -1 {
		t.Errorf("%+v", b)
	}
	if _, ok := a.Since(b); ok { // restarted
		t.Error("rates across a restart")
	}
}

func TestParseSnaps(t *testing.T) {
	snaps, err := parseSnaps(`[{"name":"vlc","type":"app"},{"name":"core24","type":"base"},{"name":"--x","type":"app"}]`)
	if err != nil || len(snaps) != 1 || snaps[0].Name != "vlc" {
		t.Errorf("%+v %v", snaps, err)
	}
	if snaps, err := parseSnaps("\n"); err != nil || snaps != nil { // no snapd
		t.Errorf("%+v %v", snaps, err)
	}
	if strings.Contains(snapScript, "'") {
		t.Error("the script ends at its own quote")
	}
}

func TestChips(t *testing.T) {
	pc, _ := local(t, "", nil)
	if strings.Contains(probeScript+detailsScript+sampleScript, "lspci") {
		t.Error("lspci wakes a sleeping graphics card, so it must not run regularly")
	}
	if _, err := pc.Chips(context.Background()); err != nil {
		t.Error(err)
	}
}
