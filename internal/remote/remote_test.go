package remote

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/protocol"
)

// local: a "managed PC" that is a local shell with fake system programs. Every call of
// those is recorded in the returned file. sudo accepts only the given password ("" = none
// needed).
func local(t *testing.T, password string, tools map[string]string) (PC, func() string) {
	t.Helper()
	dir := t.TempDir()
	logFile := filepath.Join(dir, "log")
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("id", `case $1 in -u) echo 1000 ;; *) exit 1 ;; esac`)
	os.WriteFile(filepath.Join(dir, "password"), []byte(password), 0o600)
	write("sudo", `d=${0%/*}; want=$(cat "$d/password")
if [ "$1" = -n ]; then shift
  if [ -n "$want" ]; then # only what the rule allows
    env=; while case $1 in *=*) true ;; *) false ;; esac; do env="$env $1"; shift; done
    grep -qxF -e "$*" -e "$1 *" "$d/rule" 2>/dev/null || { echo "sudo: a password is required" >&2; exit 1; }
    exec env $env "$@"
  fi
  exec "$@"
fi
[ "$1" = -S ] && shift; [ "$1" = -p ] && shift 2
IFS= read -r got; [ "$got" = "$want" ] || exit 1
exec "$@"`)
	for _, n := range []string{"shutdown", "systemctl", "journalctl", "flatpak", "rpm-ostree", "dnf", "apt-get", "apt-cache", "apt-mark", "dpkg-query", "snap", "skopeo", "visudo", "rpm", "dpkg-deb", "docker"} {
		write(n, `printf '%s\n' "${0##*/} $*" >> "${0%/*}/log"`+"\n"+tools[n])
	}
	write("systemd-run", `printf '%s\n' "systemd-run $*" >> "${0%/*}/log"
while [ $# -gt 0 ]; do case $1 in -*) shift ;; *) break ;; esac; done
exec "$@"`)
	pc := PC{Host: "pc", Admin: "boss", Shell: func(ctx context.Context, script string) (string, string, error) {
		cmd := exec.CommandContext(ctx, "sh", "-s")
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
		cmd.Stdin = strings.NewReader(strings.NewReplacer(Updater, dir+"/updater", UpdaterRule, dir+"/rule-",
			"PATH=/usr/sbin:", "PATH="+dir+":/usr/sbin:").Replace(script))
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		return out.String(), errb.String(), err
	}}
	pc.Stream = func(ctx context.Context, script string, in io.Reader) (string, string, error) {
		cmd := exec.CommandContext(ctx, "sh", "-c", script)
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
		cmd.Stdin = in
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		return out.String(), errb.String(), err
	}
	return pc, func() string { b, _ := os.ReadFile(logFile); return string(b) }
}

func TestPassword(t *testing.T) {
	ctx := context.Background()
	const pw = `a'b"$(touch x) \ ü`
	pc, log := local(t, pw, nil)
	if err := pc.CancelPower(ctx, ""); !errors.Is(err, ErrPassword) {
		t.Errorf("without password: %v", err)
	}
	for _, bad := range []string{"wrong", pw + "\n"} {
		if err := pc.CancelPower(ctx, bad); !errors.Is(err, ErrWrongPassword) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if log() != "" {
		t.Fatalf("ran without permission: %s", log())
	}
	if err := pc.CancelPower(ctx, pw); err != nil || log() != "shutdown -c\n" {
		t.Errorf("%v %q", err, log())
	}
}

func TestPower(t *testing.T) {
	ctx := context.Background()
	pc, log := local(t, "", nil)
	for _, c := range []struct {
		min     int
		restart bool
		want    string
	}{
		{15, true, "shutdown -r +15\n"},
		{5, false, "shutdown -h +5\n"},
		{0, true, "systemd-run --quiet --collect --on-active=2 --timer-property=AccuracySec=100ms systemctl reboot\nsystemctl reboot\n"},
		{0, false, "systemd-run --quiet --collect --on-active=2 --timer-property=AccuracySec=100ms systemctl poweroff\nsystemctl poweroff\n"},
	} {
		before := log()
		if err := pc.Power(ctx, "", c.min, c.restart); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimPrefix(log(), before); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
	pc, _ = local(t, "", map[string]string{"shutdown": "echo refused >&2; exit 1"})
	if err := pc.Power(ctx, "", 5, true); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("failed shutdown not reported: %v", err)
	}
}

func TestApps(t *testing.T) {
	ctx := context.Background()
	pc, log := local(t, "geheim", map[string]string{"flatpak": `case $1 in
list) printf 'org.kde.gcompris\tGCompris\tLearning\tflathub\n' ;;
install) echo "no space left"; exit 1 ;;
esac`, "journalctl": "echo no space left", "dpkg-query": "printf 'installed\\tnano\\timportant\\tEditor\\ninstalled\\thtop\\toptional\\tViewer\\ninstalled\\tlibx\\toptional\\tX\\nconfig-files\\told\\toptional\\tOld\\n'",
		"apt-cache": "echo nano; echo nano-tiny", "apt-mark": "echo nano; echo htop; echo old",
		"apt-get": `case "$*" in "-s remove needed") echo "Remv desktop [1]"; echo "Remv needed [1]" ;; "-s remove "*) echo "Remv $3 [1]" ;; esac`})
	pc = on(pc, "apt")
	in, err := pc.Installed(ctx)
	apps, packages := in.Flatpaks, in.Packages
	if err != nil || len(apps) != 1 || apps[0] != (App{ID: "org.kde.gcompris", Name: "GCompris", Description: "Learning", Remote: "flathub"}) ||
		!packages["nano"] || packages["old"] || !in.Search || len(in.Chosen) != 1 || in.Chosen[0] != (Package{"htop", "Viewer", true}) {
		t.Errorf("%+v %v", in, err)
	}
	if err := pc.RemoveApp(ctx, "geheim", App{ID: "org.x.Y"}); err != nil || !strings.Contains(log(), "flatpak uninstall -y --system --noninteractive org.x.Y\n") {
		t.Errorf("%v %s", err, log())
	}
	if err := pc.InstallApp(ctx, "geheim", App{ID: "org.x.Y", Remote: "flathub"}); err == nil || !strings.Contains(err.Error(), "no space left") {
		t.Errorf("failure not reported: %v", err)
	}
	if err := pc.InstallApp(ctx, "geheim", App{Package: "nano"}); err != nil || !strings.Contains(log(), "--no-remove install nano\n") {
		t.Errorf("%v %s", err, log())
	}
	if err := pc.InstallApp(ctx, "geheim", App{Package: "nano.+"}); err == nil || strings.Contains(log(), "install nano.+") {
		t.Errorf("pattern accepted: %v", err)
	}
	if err := pc.RemoveApp(ctx, "geheim", App{Package: "g++"}); err != nil || !strings.Contains(log(), "Timeout=60 remove g++\n") {
		t.Errorf("%v %s", err, log())
	}
	if err := pc.RemoveApp(ctx, "geheim", App{Package: "needed"}); err == nil || !strings.Contains(err.Error(), "desktop") || strings.Contains(log(), "Timeout=60 remove needed") {
		t.Errorf("removed a package that others need: %v", err)
	}
	if err := pc.InstallApp(ctx, "geheim", App{Snap: "code", Classic: true}); err != nil || !strings.Contains(log(), "snap install code --classic\n") {
		t.Errorf("%v %s", err, log())
	}
	if err := pc.RemoveApp(ctx, "geheim", App{Snap: "code"}); err != nil || !strings.Contains(log(), "snap remove code\n") {
		t.Errorf("%v %s", err, log())
	}
	for _, a := range []App{{Snap: "--x"}, {Snap: "a b"}, {ID: "--all", Remote: "flathub"}, {ID: "a;b", Remote: "flathub"}, {ID: "a", Remote: "-x"}, {ID: "a"}, {Package: "-y"}, {Package: "a'b"}} {
		if err := pc.InstallApp(ctx, "geheim", a); err == nil {
			t.Errorf("accepted %+v", a)
		}
	}
	if strings.Contains(log(), "geheim") {
		t.Error("password on a command line")
	}
}

func TestParseProbe(t *testing.T) {
	s := sections("@@host\nlaptop\n@@os\nBazzite\n@@uptime\n3586.50 1.0\n@@disk\n/dev/x 1000 600 400 60% /var\n" +
		"@@reboot\nyes\n@@users\nmia\nboss\n@@shutdown\nUSEC=1798416000000000\nWARN_WALL=1\nMODE=reboot\n" +
		"@@cpu1\ncpu 100 0 0 900 0 0 0 0\n@@mem\nMemTotal: 1000 kB\nMemAvailable: 400 kB\n@@amd\n10 1 2\n@@nvidia\n50, 36, 4096\n" +
		"@@cpu2\ncpu 150 0 0 950 0 0 0 0\n@@end\n")
	if _, ok := s["end"]; !ok {
		t.Fatal("empty section lost")
	}
	st := parseProbe(s)
	if st.Hostname != "laptop" || !st.Active || len(st.Users) != 2 || !st.Restart || !st.ShutdownAt.Equal(time.Unix(1798416000, 0)) {
		t.Errorf("%+v", st)
	}
	if i := st.Info; !i.RebootNeeded || i.UptimeSeconds != 3586 || i.DiskFree != 400 || i.DiskTotal != 1000 {
		t.Errorf("%+v", i)
	}
	if l := st.Load; l.CPU != 50 || l.GPU != 50 || l.MemUsed != 600*1024 || l.VRAMTotal != 4096<<20 {
		t.Errorf("%+v", l)
	}
}

// The real script must run in a plain sh and end completely on this PC, too.
func TestProbeHere(t *testing.T) {
	pc := PC{Shell: func(ctx context.Context, script string) (string, string, error) {
		cmd := exec.CommandContext(ctx, "sh", "-s")
		cmd.Stdin = strings.NewReader(script)
		out, err := cmd.Output()
		return string(out), "", err
	}}
	st, _, err := pc.Probe(context.Background())
	if err != nil || st.Hostname == "" || st.Load.MemTotal == 0 {
		t.Errorf("%+v %v", st, err)
	}
}

func TestMachineKind(t *testing.T) {
	for _, c := range [][3]string{
		{"10", "graphical.target", protocol.KindLaptop}, {"10", "multi-user.target", protocol.KindLaptop}, {"3", "graphical.target", ""},
		{"3", "multi-user.target", protocol.KindServer}, {"23", "graphical.target", protocol.KindServer}, {"", "", ""},
	} {
		if got := machineKind(c[0], c[1]); got != c[2] {
			t.Errorf("chassis %q, %q: %q, not %q", c[0], c[1], got, c[2])
		}
	}
}
