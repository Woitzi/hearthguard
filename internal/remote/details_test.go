package remote

import (
	"context"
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
	if d := parseDetails(s); d.Battery != 63 || d.Charging || d.Temperature != 41.5 {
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

func TestFlatpakUpdates(t *testing.T) {
	ctx := context.Background()
	quiet := map[string]string{"dnf": "exit 0", "rpm-ostree": "exit 77"}
	quiet["flatpak"] = `case "$*" in *--app*) ;; *) echo Platform; echo Platform ;; esac`
	pc, _ := local(t, "", quiet)
	if u, err := pc.Updates(ctx, ""); err != nil || len(u.Apps) != 1 || u.Apps[0] != "Platform" {
		t.Errorf("%+v %v", u, err)
	}
	quiet["snap"] = `echo "Name Version"; echo "vlc 3"`
	pc, _ = local(t, "", quiet)
	inner := pc.Shell
	pc.Shell = func(ctx context.Context, script string) (string, string, error) {
		return inner(ctx, strings.ReplaceAll(script, "[ -S /run/snapd.socket ]", "true"))
	}
	if u, err := pc.Updates(ctx, ""); err != nil || len(u.Apps) != 2 || u.Apps[1] != "vlc (Snap)" {
		t.Errorf("%+v %v", u, err)
	}
	quiet["flatpak"] = "exit 1" // Flathub not reachable
	pc, _ = local(t, "", quiet)
	if u, err := pc.Updates(ctx, ""); err != nil || u.Failed != "Flatpak" || u.Note() == "" {
		t.Error("a failed check counts as up to date")
	}
}

// The packages that apt would really install, even if another source fails.
func TestAptUpdates(t *testing.T) {
	ctx := context.Background()
	pc, _ := local(t, "", map[string]string{"flatpak": "exit 1",
		"apt-get": `case "$*" in *"-s upgrade"*) echo "Inst nano [1.0] (2.0 Ubuntu:x [amd64])"; echo "Inst new (3.0 Ubuntu:x [amd64])"; echo "Conf nano (2.0)" ;; esac`})
	inner := pc.Shell
	pc.Shell = func(ctx context.Context, script string) (string, string, error) {
		return inner(ctx, strings.NewReplacer("/run/ostree-booted", "/nonexistent", "command -v dnf", "command -v no-dnf").Replace(script))
	}
	if u, err := pc.Updates(ctx, ""); err != nil || u.System != "nano 2.0\nnew 3.0" || u.Failed != "Flatpak" {
		t.Errorf("%+v %v", u, err)
	}
}

// A system without a known package manager must not count as up to date.
func TestUnknownSystem(t *testing.T) {
	ctx := context.Background()
	pc, _ := local(t, "", nil)
	inner := pc.Shell
	pc.Shell = func(ctx context.Context, script string) (string, string, error) {
		return inner(ctx, strings.NewReplacer("/run/ostree-booted", "/nonexistent", "command -v dnf", "command -v no-dnf",
			"command -v apt-get", "command -v no-apt").Replace(script))
	}
	if u, err := pc.Updates(ctx, ""); err != nil || !u.NoSystem || u.System != "" {
		t.Errorf("%+v %v", u, err)
	}
	if err := pc.Update(ctx, ""); err != ErrSystemUpdates {
		t.Error(err)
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
