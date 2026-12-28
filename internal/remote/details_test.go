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
	if _, err := pc.Catalog(ctx, "flathub"); err == nil || strings.Contains(err.Error(), "@@") {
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
	quiet["flatpak"] = "exit 1" // Flathub not reachable
	pc, _ = local(t, "", quiet)
	if _, err := pc.Updates(ctx, ""); err == nil {
		t.Error("a failed check counts as up to date")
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
