// Package remote manages a PC over plain SSH with an admin account. Nothing is installed
// there: every action is a small shell script that ssh hands to "sh -s" on its standard
// input. The ideas for updates and programs come from FamilyTux by mordu646 (GPL-3.0).
package remote

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

var (
	// ErrPassword: the action needs root, and sudo there wants a password.
	ErrPassword = errors.New(i18n.T("the password of the admin account is needed"))
	// ErrWrongPassword: sudo refused the password.
	ErrWrongPassword = errors.New(i18n.T("sudo refused the password, or the account has no admin rights"))
)

// ErrSystemUpdates: no known package manager; only programs can be updated.
var ErrSystemUpdates = errors.New(i18n.T("The system itself cannot be updated from here (only with rpm-ostree, dnf or apt). Please update it on that PC."))

// ErrOtherPC: the address belongs to a different PC now.
var ErrOtherPC = errors.New(i18n.T("a different device answers at this address – please add it again"))

// exit codes of the scripts, far away from those of the usual programs
const exitNeedPassword, exitWrongPassword, exitOtherPC, exitNoSystemUpdates = 91, 92, 93, 94

// PC is a managed PC. Shell runs a script there (nil = ssh; tests use a local shell).
type PC struct {
	Host, Admin string
	ID          string // expected DeviceID ("" = not checked)
	Shell       func(ctx context.Context, script string) (stdout, stderr string, err error)
}

// asRoot defines as_root for the scripts. The password is a shell variable that is not
// exported: it appears neither in the process list nor in the environment of a program.
// The command itself gets an empty input, so it cannot read the password by accident.
const asRoot = `as_root() {
  if [ "$(id -u)" = 0 ]; then "$@"
  elif [ -n "$pw" ]; then printf '%s\n' "$pw" | sudo -S -p '' sh -c 'exec "$@" </dev/null' sh "$@"
  else sudo -n "$@"; fi
}
if [ "$(id -u)" != 0 ] && ! sudo -n true 2>/dev/null; then
  [ -n "$pw" ] || exit 91
  printf '%s\n' "$pw" | sudo -S -p '' true 2>/dev/null || exit 92
fi
`

// Quote puts s in single quotes for sh.
func Quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// DeviceID: the machine ID is meant to stay on the PC, so only a hash of it is kept.
func DeviceID(machine string) string {
	sum := sha256.Sum256([]byte("hearthguard:" + machine))
	return "ssh-" + base64.RawURLEncoding.EncodeToString(sum[:9])
}

// guard stops a script on every PC but the expected one.
func (p PC) guard() string {
	sum, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(p.ID, "ssh-"))
	if p.ID == "" || err != nil {
		return ""
	}
	return fmt.Sprintf(`[ "$(printf 'hearthguard:%%s' "$(cat /etc/machine-id)" | sha256sum | cut -c1-%d)" = %x ] || exit %d`+"\n", 2*len(sum), sum, exitOtherPC)
}

func (p PC) run(ctx context.Context, body string) (string, error) {
	// as a function with an empty input: otherwise a program that reads its input would
	// swallow the rest of the script. An aborted transfer runs nothing at all.
	script := "LC_ALL=C.UTF-8; export LC_ALL\nPATH=$PATH:/usr/sbin:/sbin\nmain() {\n" + p.guard() + body + "\n}\nmain </dev/null\n"
	shell := p.Shell
	if shell == nil {
		shell = p.ssh
	}
	out, errOut, err := shell(ctx, script)
	if err == nil {
		return out, nil
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", errors.New(i18n.T("the PC took too long to answer"))
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		switch ee.ExitCode() {
		case exitNeedPassword:
			return "", ErrPassword
		case exitWrongPassword:
			return "", ErrWrongPassword
		case exitOtherPC:
			return "", ErrOtherPC
		case exitNoSystemUpdates:
			return "", ErrSystemUpdates
		}
	}
	return "", errors.New(cmp.Or(strings.TrimSpace(errOut), err.Error()))
}

func (p PC) root(ctx context.Context, password, body string) (string, error) {
	if strings.ContainsAny(password, "\n\r") {
		return "", ErrWrongPassword
	}
	if p.ID != "" { // a different PC must not even receive the password
		if _, err := p.run(ctx, "true"); err != nil {
			return "", err
		}
	}
	return p.run(ctx, "pw="+Quote(password)+"\n"+asRoot+body)
}

func (p PC) ssh(ctx context.Context, script string) (string, string, error) {
	args := []string{"-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "-o", "ServerAliveInterval=15",
		"-o", "StrictHostKeyChecking=accept-new", "-l", p.Admin}
	if dir, err := os.UserCacheDir(); err == nil { // reuse the connection for 2 minutes
		if dir = filepath.Join(dir, "hearthguard"); os.MkdirAll(dir, 0o700) == nil {
			args = append(args, "-o", "ControlMaster=auto", "-o", "ControlPersist=120", "-o", "ControlPath="+filepath.Join(dir, "ssh-%C"))
		}
	}
	cmd := exec.CommandContext(ctx, "ssh", append(args, "--", p.Host, "sh -s")...)
	cmd.Stdin = strings.NewReader(script)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	// the shared connection in the background keeps stderr open
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	return out.String(), errb.String(), err
}

// sections splits the output at lines "@@name".
func sections(out string) map[string]string {
	m, name := map[string]string{}, ""
	for line := range strings.Lines(out) {
		if n, ok := strings.CutPrefix(strings.TrimRight(line, "\n"), "@@"); ok {
			name, m[n] = n, m[n] // an empty section exists, too
			continue
		}
		m[name] += line
	}
	return m
}

// read runs a script whose output consists of sections and ends with "@@end".
func (p PC) read(ctx context.Context, script string) (map[string]string, error) {
	out, err := p.run(ctx, script)
	if err != nil {
		return nil, err
	}
	s := sections(out)
	if _, ok := s["end"]; !ok {
		return nil, errors.New(i18n.T("the PC answered incompletely"))
	}
	return s, nil
}

// ── Overview ──

const gpuScript = `echo @@amd
for f in /sys/class/drm/card[0-9]*/device/gpu_busy_percent; do
  [ -r "$f" ] && echo "$(cat "$f") $(cat "${f%/*}/mem_info_vram_used") $(cat "${f%/*}/mem_info_vram_total")"
done
echo @@nvidia
[ -e /proc/driver/nvidia ] && command -v nvidia-smi >/dev/null &&
  timeout 2 nvidia-smi --query-gpu=utilization.gpu,memory.used,memory.total --format=csv,noheader,nounits
`

const probeScript = `echo @@machine; cat /etc/machine-id
echo @@host; cat /proc/sys/kernel/hostname
echo @@os; . /etc/os-release; echo "$PRETTY_NAME"
echo @@uptime; cat /proc/uptime
echo @@disk; df -PB1 /var | tail -n 1
echo @@reboot
[ -e /run/ostree/staged-deployment ] || [ -e /run/reboot-required ] && echo yes
if [ ! -e /run/ostree-booted ]; then
  for k in /usr/lib/modules/*/vmlinuz; do
    [ -e "$k" ] || continue
    v=${k%/vmlinuz}; v=${v##*/}
    up=$(cut -d. -f1 /proc/uptime)
    [ "$v" != "$(uname -r)" ] && [ "$(stat -c %Z "$k")" -gt $(( $(date +%s) - up )) ] && echo yes
  done
fi
echo @@users
for i in $(loginctl list-sessions --no-legend 2>/dev/null | awk '{ print $1 }'); do
  s=$(loginctl show-session "$i" -p Name -p Class -p Type -p State 2>/dev/null)
  case $s in *Class=user*) ;; *) continue ;; esac
  case $s in *Type=wayland*|*Type=x11*) ;; *) continue ;; esac
  case $s in *State=closing*) continue ;; esac
  printf '%s\n' "$s" | sed -n 's/^Name=//p'
done | sort -u
echo @@shutdown; cat /run/systemd/shutdown/scheduled 2>/dev/null
echo @@cpu1; head -n 1 /proc/stat
echo @@mem; grep -E '^(MemTotal|MemAvailable):' /proc/meminfo
` + gpuScript + `sleep 0.3
echo @@cpu2; head -n 1 /proc/stat
echo @@end`

// Probe reads the overview and the load; it needs no root. MachineID identifies the PC.
func (p PC) Probe(ctx context.Context) (st protocol.Status, machineID string, err error) {
	s, err := p.read(ctx, probeScript)
	if err != nil {
		return st, "", err
	}
	return parseProbe(s), strings.TrimSpace(s["machine"]), nil
}

func parseProbe(s map[string]string) protocol.Status {
	line, num := func(k string) string { return firstLine(s[k]) }, number
	info := &protocol.SysInfo{OS: line("os"), RebootNeeded: strings.Contains(s["reboot"], "yes")}
	up, _, _ := strings.Cut(line("uptime"), ".")
	info.UptimeSeconds = int64(num(up))
	if f := strings.Fields(line("disk")); len(f) >= 4 {
		info.DiskTotal, info.DiskFree = num(f[1]), num(f[3])
	}
	load := &protocol.Load{CPU: -1, GPU: -1}
	idle1, total1 := cpuTicks(line("cpu1"))
	idle2, total2 := cpuTicks(line("cpu2"))
	if total2 > total1 && idle2 >= idle1 {
		load.CPU = min(max(100*(1-float64(idle2-idle1)/float64(total2-total1)), 0), 100)
	}
	for l := range strings.Lines(s["mem"]) {
		if f := strings.Fields(l); len(f) >= 2 {
			if f[0] == "MemTotal:" {
				load.MemTotal = num(f[1]) * 1024
			} else if v := num(f[1]) * 1024; v <= load.MemTotal { // MemAvailable comes second
				load.MemUsed = load.MemTotal - v
			}
		}
	}
	parseGPU(s, load)
	st := protocol.Status{Hostname: line("host"), Info: info, Load: load, Users: strings.Fields(s["users"])}
	st.Active = len(st.Users) > 0
	for l := range strings.Lines(s["shutdown"]) {
		k, v, _ := strings.Cut(strings.TrimSpace(l), "=")
		switch k {
		case "USEC":
			if us := num(v); us > 0 {
				at := time.UnixMicro(int64(us))
				st.ShutdownAt = &at
			}
		case "MODE":
			st.Restart = v == "reboot"
		}
	}
	return st
}

func number(v string) uint64 { n, _ := strconv.ParseUint(strings.TrimSpace(v), 10, 64); return n }

func parseGPU(s map[string]string, load *protocol.Load) {
	// the card with the most video memory counts, not the integrated one
	gpu := func(busy, used, total uint64) {
		if total > load.VRAMTotal || load.GPU < 0 {
			load.GPU, load.VRAMUsed, load.VRAMTotal = float64(min(busy, 100)), used, total
		}
	}
	for l := range strings.Lines(s["amd"]) {
		if f := strings.Fields(l); len(f) == 3 {
			gpu(number(f[0]), number(f[1]), number(f[2]))
		}
	}
	if f := strings.Split(firstLine(s["nvidia"]), ","); len(f) == 3 {
		gpu(number(f[0]), number(f[1])<<20, number(f[2])<<20)
	}
}

func firstLine(s string) string { l, _, _ := strings.Cut(s, "\n"); return strings.TrimSpace(l) }

func cpuTicks(line string) (idle, total uint64) {
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0
	}
	for i, v := range f[1:min(len(f), 9)] {
		n, _ := strconv.ParseUint(v, 10, 64)
		total += n
		if i == 3 || i == 4 {
			idle += n
		}
	}
	return idle, total
}

// ── Shutting down ──

// Power shuts the PC down or restarts it in the given number of minutes (0 = now). The PC
// keeps the appointment itself, so it also works if this PC is switched off by then.
func (p PC) Power(ctx context.Context, password string, minutes int, restart bool) error {
	verb, flag, text := "poweroff", "-h", fmt.Sprintf(i18n.T("The PC will shut down in %d minutes – please save!"), minutes)
	if restart {
		verb, flag, text = "reboot", "-r", fmt.Sprintf(i18n.T("The PC will restart in %d minutes – please save!"), minutes)
	}
	if minutes <= 0 {
		// two seconds later, so that the answer still gets out
		_, err := p.root(ctx, password, "as_root systemd-run --quiet --collect --on-active=2 --timer-property=AccuracySec=100ms systemctl "+verb)
		return err
	}
	_, err := p.root(ctx, password, fmt.Sprintf(`as_root shutdown %s +%d || exit 1
# a notice for everybody at the screen; it does not matter if that fails
for d in /run/user/*/; do
  u=${d%%/}; u=${u##*/}; n=$(id -nu "$u" 2>/dev/null) || continue
  as_root runuser -u "$n" -- env XDG_RUNTIME_DIR="/run/user/$u" DBUS_SESSION_BUS_ADDRESS="unix:path=/run/user/$u/bus" \
    timeout 5 notify-send -u critical Hearthguard %s >/dev/null 2>&1
done
true`, flag, minutes, Quote(text)))
	return err
}

// CancelPower cancels a planned shutdown or restart.
func (p PC) CancelPower(ctx context.Context, password string) error {
	_, err := p.root(ctx, password, "as_root shutdown -c")
	return err
}

// job runs a long command as a unit of its own: if the connection breaks, it still
// finishes instead of stopping halfway. If it fails, the end of its log is the error.
func job(cmd string) string {
	return `unit=hearthguard-job-$$
if as_root systemd-run --quiet --wait --collect --unit="$unit" ` + cmd + ` >/dev/null 2>&1; then exit 0; fi
as_root journalctl -u "$unit" -o cat --no-pager -n 15 >&2
exit 1`
}

// ── Programs (for all accounts of the PC) ──

// App is a program: a Flatpak (ID and Remote), a package of Debian or Ubuntu (Package) or
// a snap (Snap).
type App struct {
	ID, Name, Description, Remote, Package, Snap string
	Classic                                      bool // snap without confinement; has to be confirmed
}

// Installed programs of a PC.
type Installed struct {
	Flatpaks []App
	Packages map[string]bool // all packages, not only programs
	Snaps    []Snap
	NoSnaps  bool // snapd did not answer
}

var (
	// SafeName: app IDs and names of sources; no leading dash, that would be an option.
	SafeName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
	// PackageName as Debian allows it
	PackageName = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]+$`)
)

func (p PC) Installed(ctx context.Context) (in Installed, err error) {
	s, err := p.read(ctx, `echo @@flatpak
if command -v flatpak >/dev/null; then flatpak list --system --app --columns=application,name,description,origin || exit 1; fi
echo @@packages
if command -v dpkg-query >/dev/null; then dpkg-query -W -f '${db:Status-Status} ${Package}\n' || exit 1; fi
echo @@snaps
if `+hasSnap+`; then `+snapCommand("/v2/snaps")+` || echo @@snapsfailed; fi
echo @@end`)
	if err != nil {
		return in, err
	}
	for l := range strings.Lines(s["flatpak"]) {
		f := strings.Split(strings.TrimRight(l, "\n"), "\t")
		if len(f) >= 4 && SafeName.MatchString(f[0]) {
			in.Flatpaks = append(in.Flatpaks, App{ID: f[0], Name: f[1], Description: f[2], Remote: f[3]})
		}
	}
	in.Packages = map[string]bool{}
	for l := range strings.Lines(s["packages"]) {
		if name, ok := strings.CutPrefix(strings.TrimSpace(l), "installed "); ok {
			in.Packages[name] = true
		}
	}
	_, in.NoSnaps = s["snapsfailed"]
	snaps, err := parseSnaps(s["snaps"])
	in.NoSnaps = in.NoSnaps || err != nil
	for _, a := range snaps {
		if len(a.Apps) > 0 { // the others only serve them
			in.Snaps = append(in.Snaps, a)
		}
	}
	return in, nil
}

const apt = "apt-get -y -o DPkg::Lock::Timeout=60 "

func (p PC) InstallApp(ctx context.Context, password string, a App) error {
	var cmd string
	switch {
	case a.Package != "" && PackageName.MatchString(a.Package):
		// --no-remove: never in exchange for something else
		cmd = "sh -c 'export DEBIAN_FRONTEND=noninteractive; " + apt + "update; exec " + apt + "--no-remove install " + a.Package + "'"
	case a.Snap != "" && SnapName.MatchString(a.Snap):
		cmd = "snap install " + a.Snap
		if a.Classic {
			cmd += " --classic"
		}
	case a.Package+a.Snap == "" && SafeName.MatchString(a.ID) && SafeName.MatchString(a.Remote):
		cmd = "flatpak install -y --system --noninteractive " + a.Remote + " " + a.ID
	default:
		return errors.New(i18n.T("invalid program name"))
	}
	_, err := p.root(ctx, password, job(cmd))
	return err
}

func (p PC) RemoveApp(ctx context.Context, password string, a App) error {
	switch {
	case a.Package != "" && PackageName.MatchString(a.Package):
		// if other packages need it, they would vanish as well – up to the whole desktop
		_, err := p.root(ctx, password, `sim=$(apt-get -s remove `+a.Package+`) || exit 1
others=$(printf '%s\n' "$sim" | sed -n 's/^Remv \([^ ]*\).*/\1/p' | grep -vxF `+a.Package+` | head -n 10 | tr '\n' ' ')
if [ -n "$others" ]; then echo `+Quote(i18n.T("Not removed, because these packages need it and would be removed as well:"))+` "$others" >&2; exit 1; fi
`+job("env DEBIAN_FRONTEND=noninteractive "+apt+"remove "+a.Package))
		return err
	case a.Snap != "" && SnapName.MatchString(a.Snap):
		_, err := p.root(ctx, password, job("snap remove "+a.Snap))
		return err
	case a.Package+a.Snap == "" && SafeName.MatchString(a.ID):
		_, err := p.root(ctx, password, job("flatpak uninstall -y --system --noninteractive "+a.ID))
		return err
	}
	return errors.New(i18n.T("invalid program name"))
}

// ── Updates ──

// Updates: what an update would change.
type Updates struct {
	System   string // the system, as its package manager says it
	Apps     []string
	NoSystem bool   // unknown package manager: the system was not checked (see ErrSystemUpdates)
	Failed   string // sources that did not answer
}

// Note says what could not be checked ("" = everything was).
func (u Updates) Note() string {
	var notes []string
	if u.NoSystem {
		notes = append(notes, ErrSystemUpdates.Error())
	}
	if u.Failed != "" {
		notes = append(notes, fmt.Sprintf(i18n.T("Could not be checked, please try again later: %s"), u.Failed))
	}
	return strings.Join(notes, "\n")
}

// snapReady: the command alone is not enough, snapd may be switched off.
const snapReady = `[ -S /run/snapd.socket ] && command -v snap >/dev/null`

// detect finds the package manager. It is also used inside of single quotes.
const detect = `if [ -e /run/ostree-booted ]; then pm=ostree
elif command -v dnf >/dev/null; then pm=dnf
elif command -v apt-get >/dev/null; then pm=apt
else pm=none; fi
`

func (p PC) Updates(ctx context.Context, password string) (Updates, error) {
	out, err := p.root(ctx, password, detect+`failed=
echo @@system
case $pm in
ostree)
  out=$(as_root rpm-ostree upgrade --check 2>&1); rc=$?
  case $rc in
  0) printf '%s\n' "$out" ;;
  77) ;; # nothing new
  *) printf '%s\n' "$out" >&2; exit 1 ;;
  esac ;;
dnf)
  as_root dnf -q --refresh check-upgrade; rc=$?
  [ $rc = 0 ] || [ $rc = 100 ] || exit 1 ;;
apt)
  as_root apt-get -qq -o DPkg::Lock::Timeout=60 update || exit 1
  # what Update would really install, without held back and phased packages
  sim=$(apt-get -s upgrade --with-new-pkgs) || exit 1
  printf '%s\n' "$sim" | sed -n 's/^Inst \([^ ]*\) \(\[[^]]*\] \)\{0,1\}(\([^ ]*\).*/\1 \3/p' ;;
none) echo @@unknown; echo yes ;;
esac
echo @@apps
if command -v flatpak >/dev/null; then # with the runtimes, which Update installs as well
  if out=$(timeout 90 flatpak remote-ls --updates --system --columns=name); then printf '%s\n' "$out"; else failed=Flatpak; fi
fi
if `+snapReady+`; then # the first line is a heading or "up to date"
  if out=$(timeout 90 snap refresh --list 2>&1); then printf '%s\n' "$out" | awk 'NR > 1 { print $1 " (Snap)" }'
  else failed="${failed:+$failed, }Snap"; fi
fi
echo @@failed; echo "$failed"`)
	if err != nil {
		return Updates{}, err
	}
	s := sections(out)
	u := Updates{System: strings.TrimSpace(s["system"]), NoSystem: s["unknown"] != "", Failed: firstLine(s["failed"])}
	for l := range strings.Lines(s["apps"]) {
		if l = strings.TrimSpace(l); l != "" && !slices.Contains(u.Apps, l) {
			u.Apps = append(u.Apps, l)
		}
	}
	return u, nil
}

// Update installs all updates. On atomic systems the new version waits for a restart.
// ErrSystemUpdates = only the programs were updated.
func (p PC) Update(ctx context.Context, password string) error {
	_, err := p.root(ctx, password, "( "+job(`sh -c 'set -e
`+detect+`case $pm in
ostree) rpm-ostree upgrade ;;
dnf) dnf -y --refresh upgrade ;;
apt)
  export DEBIAN_FRONTEND=noninteractive
  apt-get -o DPkg::Lock::Timeout=60 update
  apt-get -y -o DPkg::Lock::Timeout=60 -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold upgrade --with-new-pkgs ;;
esac
if command -v flatpak >/dev/null; then flatpak update -y --system --noninteractive; fi
if `+snapReady+`; then snap refresh; fi'`)+` ) || exit 1
`+detect+`[ $pm != none ] || exit `+strconv.Itoa(exitNoSystemUpdates))
	return err
}
