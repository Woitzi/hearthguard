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
	"io"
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

// ConnectError: ssh could not connect or log in.
type ConnectError string

func (e ConnectError) Error() string { return string(e) }

// refused: the SSH server answered and did not accept any key.
func (e ConnectError) refused() bool {
	return strings.Contains(string(e), "Permission denied") || strings.Contains(string(e), "Too many authentication failures")
}

// exit codes of the scripts, far away from those of the usual programs
const exitNeedPassword, exitWrongPassword, exitOtherPC, exitNoSystemUpdates, exitNotAllowed, exitNoRule, exitNotRenewed = 91, 92, 93, 94, 95, 96, 97

// PC is a managed PC. Shell runs a script there (nil = ssh; tests use a local shell).
type PC struct {
	Host, Admin string
	ID          string // expected DeviceID ("" = not checked)
	Shell       func(ctx context.Context, script string) (stdout, stderr string, err error)
	Local       bool // the PC on which this program is running: no ssh, see local.go
	// Root: root accepts the key as well (see AllowRoot); RootShell is Shell for root.
	Root      bool
	RootShell func(ctx context.Context, script string) (stdout, stderr string, err error)
	// KnownHosts: a file for the key of the host instead of the usual one; a live system has a
	// different key than the PC that usually answers at this address.
	KnownHosts string
	Options    []string                                                                                  // more options for ssh, see Through
	Stream     func(ctx context.Context, script string, in io.Reader) (stdout, stderr string, err error) // the same for scripts that read something (tests)
	Live       func(line string)                                                                         // receives the output of an update while it runs (may be nil)
	onlyOwnKey bool                                                                                      // log in with Hearthguard's key and no other, to check it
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
	if p.Live != nil && p.Shell != nil {
		for l := range strings.Lines(out) {
			p.Live(strings.TrimRight(l, "\n"))
		}
	}
	if err == nil {
		return out, nil
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", errors.New(i18n.T("the PC took too long to answer"))
	}
	text := cmp.Or(strings.TrimSpace(errOut), err.Error())
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		switch ee.ExitCode() {
		case 255: // of ssh itself
			if strings.Contains(text, "REMOTE HOST IDENTIFICATION HAS CHANGED") { // its long warning in capitals only frightens
				text = i18n.T("This PC has a different SSH key than the last time. If it was set up again, connect it once more with a code. Otherwise something else may be answering at its address.")
			}
			return "", ConnectError(text)
		case exitNeedPassword:
			return "", ErrPassword
		case exitWrongPassword:
			return "", ErrWrongPassword
		case exitOtherPC:
			return "", ErrOtherPC
		case exitNoSystemUpdates:
			return "", ErrSystemUpdates
		case exitNotAllowed:
			return "", errNotAllowed
		case exitNoRule:
			return "", errNoRule
		case exitNotRenewed:
			return "", ErrNotRenewed
		}
	}
	return "", errors.New(text)
}

func (p PC) root(ctx context.Context, password, body string) (string, error) {
	if strings.ContainsAny(password, "\n\r") {
		return "", ErrWrongPassword
	}
	if open, err := p.rootOpen(ctx, password); err != nil {
		return "", err
	} else if open {
		return p.asRootUser().run(ctx, asRoot+body)
	}
	if p.ID != "" { // a different PC must not even receive the password
		if _, err := p.run(ctx, "true"); err != nil {
			return "", err
		}
	}
	return p.run(ctx, "pw="+Quote(password)+"\n"+asRoot+body)
}

// elevate does something that needs root, in the way that is open there: root's key, the
// helper (helper = its arguments), a sudo rule somebody added by hand (rule = script for it),
// or script with the password. helper and rule may be "" if they cannot do it.
func (p PC) elevate(ctx context.Context, password, helper, rule, script string) error {
	if open, err := p.rootOpen(ctx, password); err != nil {
		return err
	} else if open {
		_, err := p.asRootUser().run(ctx, asRoot+script)
		return err
	}
	p.Root = false
	if helper != "" {
		_, err := p.run(ctx, allowed+"allowed || exit "+strconv.Itoa(exitNotAllowed)+"\nupdater "+helper)
		if !errors.Is(err, errNotAllowed) {
			return err
		}
	}
	if rule != "" && password == "" {
		if err := p.byRule(ctx, rule); !errors.Is(err, errNoRule) {
			return err
		}
	}
	_, err := p.root(ctx, password, script)
	return err
}

func (p PC) ssh(ctx context.Context, script string) (string, string, error) {
	return p.sshWith(ctx, "sh -s", strings.NewReader(script))
}

// sshWith runs a command there that reads in.
func (p PC) sshWith(ctx context.Context, command string, in io.Reader) (string, string, error) {
	args := []string{"-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "-o", "ServerAliveInterval=15", "-l", p.Admin}
	args = append(args, p.identity()...)
	if p.KnownHosts != "" { // its key was confirmed
		args = append(args, append(KnownHostsOptions(p.KnownHosts), "-o", "StrictHostKeyChecking=yes", "-o", "ControlPath=none")...)
	} else {
		args = append(args, "-o", "StrictHostKeyChecking=accept-new")
	}
	if path := controlPath(); p.KnownHosts == "" && path != "" { // reuse the connection for 2 minutes
		args = append(args, "-o", "ControlMaster=auto", "-o", "ControlPersist=120", "-o", "ControlPath="+path)
	}
	args = append(args, p.Options...)
	cmd := exec.CommandContext(ctx, "ssh", append(args, "--", p.Host, command)...)
	if p.Local {
		cmd = localCommand(ctx, command)
	}
	cmd.Stdin = in
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if p.Live != nil {
		cmd.Stdout = &lineWriter{line: p.Live}
	}
	// the shared connection in the background keeps stderr open
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	return out.String(), errb.String(), err
}

// KnownHostsOptions makes ssh use only this file for the keys of hosts.
func KnownHostsOptions(file string) []string {
	return []string{"-o", "UserKnownHostsFile=" + file, "-o", "GlobalKnownHostsFile=/dev/null"}
}

func controlPath() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	if dir = filepath.Join(dir, "hearthguard"); os.MkdirAll(dir, 0o700) != nil {
		return ""
	}
	return filepath.Join(dir, "ssh-%C")
}

// hangUp ends the shared connection: it keeps the rights the key had when it was opened.
func (p PC) hangUp(ctx context.Context) {
	if path := controlPath(); p.Shell == nil && !p.Local && path != "" {
		_ = exec.CommandContext(ctx, "ssh", append([]string{"-O", "exit", "-o", "ControlPath=" + path, "-l", p.Admin}, append(slices.Clone(p.Options), "--", p.Host)...)...).Run() // there may be none
	}
}

// lineWriter passes on complete lines.
type lineWriter struct {
	rest []byte
	line func(string)
}

func (w *lineWriter) Write(b []byte) (int, error) {
	w.rest = append(w.rest, b...)
	for {
		i := bytes.IndexByte(w.rest, '\n')
		if i < 0 {
			return len(b), nil
		}
		w.line(strings.TrimRight(string(w.rest[:i]), "\r"))
		w.rest = w.rest[i+1:]
	}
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
	return complete(out)
}

func complete(out string) (map[string]string, error) {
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
if [ -e /proc/driver/nvidia ] && command -v nvidia-smi >/dev/null; then
  awake= asleep=
  for d in /sys/bus/pci/devices/*; do # nvidia-smi would wake a sleeping card
    read -r v < "$d/vendor" && [ "$v" = 0x10de ] && read -r v < "$d/class" || continue
    case $v in 0x03*) read -r v < "$d/power/runtime_status"; [ "$v" = suspended ] && asleep=1 || awake=1 ;; esac
  done
  if [ -n "$asleep" ] && [ -z "$awake" ]; then echo 0, 0, 0
  else timeout 2 nvidia-smi --query-gpu=utilization.gpu,memory.used,memory.total --format=csv,noheader,nounits; fi
fi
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
echo @@services; command -v systemctl >/dev/null && systemctl list-units --type=service --state=running --no-legend --plain 2>/dev/null | wc -l
echo @@docker # not Podman, which can pretend to be Docker
if command -v dockerd >/dev/null || { [ -S /run/docker.sock ] && [ ! -L /run/docker.sock ]; }; then echo yes; pgrep -c containerd-shim; fi
echo @@kind; cat /sys/class/dmi/id/chassis_type 2>/dev/null
echo @@target; systemctl get-default 2>/dev/null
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
	info.Kind = machineKind(line("kind"), line("target"))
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
	st.Services = int(num(line("services")))
	if f := strings.Fields(s["docker"]); len(f) > 0 {
		st.Docker = true
		if len(f) > 1 {
			st.Containers = int(num(f[1]))
		}
	}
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

// machineKind: chassis is a number of the SMBIOS standard. Without a desktop it is a server,
// whatever its case looks like.
func machineKind(chassis, target string) string {
	switch chassis {
	case "8", "9", "10", "11", "14", "30", "31", "32": // portable, laptop, …, convertible, detachable
		return protocol.KindLaptop
	case "17", "23", "28", "29": // main server, rack, blade, its enclosure
		return protocol.KindServer
	}
	if target == "multi-user.target" {
		return protocol.KindServer
	}
	return ""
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
	verb, flag, text := "poweroff", "-h", i18n.T("The PC will shut down in %d minutes – please save!")
	if restart {
		verb, flag, text = "reboot", "-r", i18n.T("The PC will restart in %d minutes – please save!")
	}
	minutes = max(minutes, 0)
	text = Quote(fmt.Sprintf(text, minutes))
	return p.power(ctx, password, fmt.Sprintf("%s %d %s", verb, minutes, text), powerByRule(verb, flag, minutes, text))
}

// CancelPower cancels a planned shutdown or restart.
func (p PC) CancelPower(ctx context.Context, password string) error {
	return p.power(ctx, password, "cancel", ruleRun("shutdown -c"))
}

func (p PC) power(ctx context.Context, password, args, rule string) error {
	return p.elevate(ctx, password, "power "+args, rule, renewUpdater+powerFunc+"power "+args)
}

// powerFunc defines power: reboot|poweroff MINUTES TEXT, or cancel.
const powerFunc = `power() {
  case $1 in
  cancel) as_root shutdown -c; return ;;
  reboot) flag=-r ;;
  poweroff) flag=-h ;;
  *) return 2 ;;
  esac
  case $2 in ''|*[!0-9]*) return 2 ;; esac
  if [ "$2" = 0 ]; then # two seconds later, so that the answer still gets out
    as_root systemd-run --quiet --collect --on-active=2 --timer-property=AccuracySec=100ms systemctl "$1"; return
  fi
  as_root shutdown $flag "+$2" || return 1
  # a notice for everybody at the screen; it does not matter if that fails
  for d in /run/user/*/; do
    u=${d%/}; u=${u##*/}; n=$(id -nu "$u" 2>/dev/null) || continue
    as_root runuser -u "$n" -- env XDG_RUNTIME_DIR="/run/user/$u" DBUS_SESSION_BUS_ADDRESS="unix:path=/run/user/$u/bus" \
      timeout 5 notify-send -u critical -- Hearthguard "$3" >/dev/null 2>&1
  done
  true
}
`

// job runs a long command as a unit of its own: if the connection breaks, it still
// finishes instead of stopping halfway. If it fails, the end of its log is the error.
func job(cmd string) string {
	return `unit=hearthguard-job-$(date +%s)-$$
if as_root systemd-run --quiet --wait --collect --unit="$unit" ` + cmd + ` >/dev/null 2>&1; then exit 0; fi
as_root journalctl -u "$unit" -o cat --no-pager -n 15 >&2
exit 1`
}

// ── Programs (for all accounts of the PC) ──

// App is a program: a Flatpak (ID and Remote), a package of the system (Package) or
// a snap (Snap).
type App struct {
	ID, Name, Description, Remote, Package, Snap string
	Classic                                      bool // snap without confinement; has to be confirmed
}

// Installed programs of a PC.
type Installed struct {
	Flatpaks []App
	Flathub  bool            // is set up as a source
	Packages map[string]bool // all packages (deb or rpm), not only programs
	SnapDebs map[string]bool // those of them that are empty and only fetched a snap (Ubuntu)
	Chosen   []Package       // packages that somebody installed on purpose, without the base system
	Search   bool            // SearchPackages finds more
	Snaps    []Snap
	NoSnaps  bool // snapd did not answer
	NoChosen bool // dnf could not tell them
}

var (
	// SafeName: app IDs and names of sources; no leading dash, that would be an option.
	SafeName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
	// PackageName as Debian and Fedora allow it
	PackageName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+._-]*$`)
)

func (p PC) Installed(ctx context.Context) (in Installed, err error) {
	s, err := p.read(ctx, detect+`echo @@flatpak
if command -v flatpak >/dev/null; then flatpak list --system --app --columns=application,name,description,origin || exit 1; echo @@sources; flatpak remotes --system --columns=name; fi
echo @@packages
if command -v dpkg-query >/dev/null; then `+installedPackages+` || exit 1; fi
if [ $pm = dnf ]; then echo @@chosen; `+dnfChosen+`
elif command -v apt-cache >/dev/null; then echo @@manual; apt-mark showmanual; fi
if command -v rpm >/dev/null; then echo @@rpm; rpm -qa --qf '%{NAME}\n'; fi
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
	in.Packages, in.SnapDebs = map[string]bool{}, map[string]bool{}
	manual := map[string]bool{}
	for l := range strings.Lines(s["manual"]) {
		manual[strings.TrimSpace(l)] = true
	}
	parsePackages(s["packages"], func(p Package, base bool) {
		if manual[p.Name] && !base && !in.Packages[p.Name] {
			in.Chosen = append(in.Chosen, p)
		}
		in.Packages[p.Name] = true
		if strings.HasPrefix(p.Summary, "Transitional package") && strings.HasSuffix(p.Summary, " snap") {
			in.SnapDebs[p.Name] = true
		}
	})
	for l := range strings.Lines(s["rpm"]) {
		in.Packages[strings.TrimSpace(l)] = true
	}
	in.Chosen = append(in.Chosen, parseDnfList(s["chosen"], in.Packages)...)
	in.Flathub = slices.Contains(strings.Fields(s["sources"]), "flathub")
	_, apt := s["manual"]
	_, dnf := s["chosen"]
	in.Search = apt || dnf
	_, in.NoChosen = s["chosenfailed"]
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

const (
	apt        = "apt-get -y -o DPkg::Lock::Timeout=60 "
	aptUpgrade = "-o APT::Status-Fd=1 -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold upgrade --with-new-pkgs"
	// logTail: the end of a log, as an error message
	logTail = "grep -v -e ^@@ -e '^[dp][lm]status:' | tail -n 15 >&2"
)

// knownPackage: apt would take an unknown name for a pattern.
func knownPackage(name, otherwise string) string {
	return `apt-cache pkgnames "` + name + `" | grep -qxF -e "` + name + `" || { echo "` + name + `: unknown package" >&2; ` + otherwise + `; }`
}

func (p PC) InstallApp(ctx context.Context, password string, a App) error {
	var args, rule string
	switch {
	case strings.HasSuffix(strings.ToLower(a.Package), ".rpm"): // a file for dnf
		return errors.New(i18n.T("invalid program name"))
	case PackageName.MatchString(a.Package):
		args, rule = "package "+a.Package, installByRule(a.Package)
	case SnapName.MatchString(a.Snap):
		if a.Classic { // as good as root: not for the helper, which everybody in the account may call
			_, err := p.root(ctx, password, job("snap install "+a.Snap+" --classic"))
			return err
		}
		args = "snap " + a.Snap
	case a.Package+a.Snap == "" && SafeName.MatchString(a.ID) && SafeName.MatchString(a.Remote):
		args = "flatpak " + a.ID + " " + a.Remote
	default:
		return errors.New(i18n.T("invalid program name"))
	}
	return p.updater(ctx, password, "get "+args, rule)
}

func neededByOthers() string {
	return i18n.T("Not removed, because these packages need it and would be removed as well:")
}

func (p PC) RemoveApp(ctx context.Context, password string, a App) error {
	var script, rule string
	switch {
	case neededPackages.MatchString(a.Package):
		return fmt.Errorf(i18n.T("%s stays: without it this PC might no longer start or be reachable."), a.Package)
	case PackageName.MatchString(a.Package):
		// if other packages need it, they would vanish as well – up to the whole desktop
		check := `sim=$(apt-get -s remove ` + a.Package + `) || exit 1
others=$(printf '%s\n' "$sim" | sed -n 's/^Remv \([^ ]*\).*/\1/p' | grep -vxF ` + a.Package + ` | head -n 10 | tr '\n' ' ')
if [ -n "$others" ]; then echo ` + Quote(neededByOthers()) + ` "$others" >&2; exit 1; fi
`
		rule = aptRule + check + detached("as_apt remove "+a.Package)
		script = detect + "if [ $pm = dnf ]; then\n" + dnfRemoveCheck(a.Package) + `cmd="` + dnfRemove + "\"\nelse\n" + check +
			`cmd="env DEBIAN_FRONTEND=noninteractive ` + apt + "remove\"\nfi\n" + job("$cmd "+a.Package)
	case SnapName.MatchString(a.Snap):
		script = job("snap remove " + a.Snap)
	case a.Package+a.Snap == "" && SafeName.MatchString(a.ID):
		script = job("flatpak uninstall -y --system --noninteractive " + a.ID)
	default:
		return errors.New(i18n.T("invalid program name"))
	}
	return p.elevate(ctx, password, "", rule, script)
}

// ── Updates ──

var errNotAllowed = errors.New("updates still need the password")

// Updates: what an update would change.
type Updates struct {
	System   string // the system, as its package manager says it
	Apps     []string
	NoSystem bool   // unknown package manager: the system was not checked (see ErrSystemUpdates)
	Failed   string // sources that did not answer
	Allowed  bool   // installing them needs no password
}

// Note says what could not be checked ("" = everything was).
func (u Updates) Note() string {
	var notes []string
	if u.NoSystem {
		notes = append(notes, ErrSystemUpdates.Error())
	}
	if u.Failed != "" {
		notes = append(notes, fmt.Sprintf(i18n.T("Could not be checked: %s. \"Install updates\" looks there again and installs what it finds."), u.Failed))
	}
	return strings.Join(notes, "\n")
}

// Flatpaks: how many of the programs are Flatpaks.
func (u Updates) Flatpaks() (n int) {
	for _, a := range u.Apps {
		if !strings.HasSuffix(a, snapMark) {
			n++
		}
	}
	return n
}

const snapMark = " (Snap)"

// snapReady: the command alone is not enough, snapd may be switched off.
const snapReady = `[ -S /run/snapd.socket ] && command -v snap >/dev/null`

// detect finds the package manager. It is also used inside of single quotes.
const detect = `if [ -e /run/ostree-booted ]; then pm=ostree
elif command -v dnf >/dev/null && [ ! -e /etc/debian_version ]; then pm=dnf
elif command -v apt-get >/dev/null; then pm=apt
else pm=none; fi
`

// ostreeNewer: rpm-ostree itself only lets administrators look for updates; the digest of
// the image tells the same.
const ostreeNewer = `field() { rpm-ostree status --jsonpath "\$.deployments[0].$1" 2>/dev/null | tr -d '][" \n'; }
newer() { # prints the newer image; fails if nobody could tell
  img=$(field container-image-reference)
  case $img in
  *docker://*) img=${img##*docker://} ;;
  ostree-unverified-registry:*) img=${img#*:} ;;
  ostree-remote-registry:*) img=${img#*:}; img=${img#*:} ;;
  *) return 1 ;;
  esac
  new=$(timeout 60 skopeo inspect --no-tags --format '{{.Digest}} {{index .Labels "org.opencontainers.image.version"}}' "docker://$img" 2>/dev/null)
  [ -n "$new" ] || return 1
  [ "${new%% *}" = "$(field container-image-reference-digest)" ] || echo "${img##*/} ${new#* }"
}
`

// aptFresh DAYS: were the package lists refreshed since then?
const aptFresh = `fresh() { [ -n "$(find /var/lib/apt/lists /var/lib/apt/periodic/update-success-stamp -maxdepth 0 -mtime -$1 2>/dev/null)" ]; }
`

// updatesScript needs no root, so looking never asks for a password.
const updatesScript = detect + ostreeNewer + aptFresh + `failed=
fail() { failed="${failed:+$failed, }$1"; }
echo @@system
case $pm in
ostree) newer || fail rpm-ostree ;;
dnf)
  out=$(dnf -q --refresh check-upgrade 2>/dev/null); rc=$?
  if [ $rc = 1 ] && state=$(mktemp -d); then # only root can read the state of dnf 5 (see packages in vpn.go); it is not needed here
    out=$(dnf -q --refresh --setopt=system_state_dir="$state" check-upgrade 2>/dev/null); rc=$?
    rm -rf "$state"
  fi
  if [ $rc = 0 ] || [ $rc = 100 ]; then printf '%s\n' "$out"; else fail dnf; fi ;;
apt)
  # The system refreshes its lists daily; Update does so as well. A failed check is one of old lists, too.
  fresh 2 || fail apt
  # what Update would really install, without held back and phased packages
  if sim=$(apt-get -s upgrade --with-new-pkgs 2>/dev/null); then
    printf '%s\n' "$sim" | sed -n 's/^Inst \([^ ]*\) \(\[[^]]*\] \)\{0,1\}(\([^ ]*\).*/\1 \3/p'
  else fail apt-get; fi ;;
none) echo @@unknown; echo yes ;;
esac
echo @@apps
if command -v flatpak >/dev/null; then # with the runtimes, which Update installs as well
  if out=$(timeout 90 flatpak remote-ls --updates --system --columns=name); then printf '%s\n' "$out"; else fail Flatpak; fi
fi
if ` + snapReady + `; then # the first line is a heading or "up to date"
  if out=$(timeout 90 snap refresh --list 2>&1); then printf '%s\n' "$out" | awk 'NR > 1 { print $1 "` + snapMark + `" }'
  else fail Snap; fi
fi
echo @@failed; echo "$failed"
`

// Updates looks for updates.
func (p PC) Updates(ctx context.Context) (Updates, error) {
	s, err := p.read(ctx, updatesScript+allowed+aptRuleCheck+"echo @@allowed; if allowed || { [ $pm = apt ] && apt_rule; }; then echo yes; fi\necho @@end")
	if err != nil {
		return Updates{}, err
	}
	u := Updates{System: strings.TrimSpace(s["system"]), NoSystem: s["unknown"] != "", Failed: firstLine(s["failed"]),
		Allowed: firstLine(s["allowed"]) != ""}
	for l := range strings.Lines(s["apps"]) {
		if l = strings.TrimSpace(l); l != "" && !slices.Contains(u.Apps, l) {
			u.Apps = append(u.Apps, l)
		}
	}
	return u, nil
}

const (
	Updater     = protocol.Updater
	UpdaterRule = protocol.UpdaterRule
)

// The updater starts itself as a unit of its own, so that it finishes even if the
// connection breaks, and passes on the log of that unit.
var updaterScript = `#!/bin/sh
# Hearthguard: installs updates and programs, restarts and switches off. Administrators may run it without a password, see
# ` + UpdaterRule + `*; delete those files to end that.
PATH=/usr/sbin:/usr/bin:/sbin:/bin; export PATH
` + detect + `
flatpaks() { command -v flatpak >/dev/null; }
snaps() { ` + snapReady + `; }
as_root() { "$@"; }
` + powerFunc + `
n=0 steps=0
step() { n=$((n+1)); echo "@@step $n $steps $1"; }
case $1 in
check) exit 0 ;;
power) shift; power "$@"; exit ;;
run)
  set -e
  LC_ALL=C.UTF-8 DEBIAN_FRONTEND=noninteractive; export LC_ALL DEBIAN_FRONTEND
  if [ $pm != none ]; then steps=1; fi
  if flatpaks; then steps=$((steps+1)); fi
  if snaps; then steps=$((steps+1)); fi
  if [ $pm != none ]; then step system; fi
  case $pm in
  ostree) rpm-ostree upgrade ;;
  dnf) dnf -y --refresh upgrade ;;
  apt)
    ` + apt + `update
    ` + apt + aptUpgrade + ` ;;
  esac
  if flatpaks; then step flatpak; flatpak update -y --system --noninteractive; fi
  if snaps; then step snap; snap refresh; fi
  exit 0 ;;
install) # KIND NAME [SOURCE], only from the sources that are set up on this PC
  LC_ALL=C DEBIAN_FRONTEND=noninteractive; export LC_ALL DEBIAN_FRONTEND
  for x in "$3" "${4:-none}"; do # no options, paths, addresses or patterns
    case $x in ''|[!A-Za-z0-9_]*|*[!A-Za-z0-9_.+-]*) echo "invalid name" >&2; exit 2 ;; esac
  done
  case $2 in
  package)
    if [ $pm = dnf ]; then
      # dnf would take such a name for a file of the caller, who could install anything that way
      case $3 in *.[rR][pP][mM]) echo "invalid name" >&2; exit 2 ;; esac
      cd / || exit 1
      ` + knownRPM + `
      exec dnf -y --setopt=localpkg_gpgcheck=1 install "$3"
    fi
    ` + apt + `update
    ` + knownPackage("$3", "exit 1") + `
    exec ` + apt + `--no-remove install "$3" ;; # never in exchange for something else
  flatpak) exec flatpak install -y --system --noninteractive "$4" "$3" ;;
  snap) exec snap install "$3" ;;
  esac
  exit 2 ;;
esac
if [ "$1" = get ]; then shift; set -- install "$@"; else set -- run; fi
unit=hearthguard-job-$(date +%s)-$$
journalctl -f --no-tail -o cat "_SYSTEMD_UNIT=$unit.service" 2>/dev/null &
log=$!
systemd-run --quiet --wait --collect --unit="$unit" /bin/sh ` + Updater + ` "$@" >/dev/null 2>&1; rc=$?
[ "$1" != run ] || sleep 1 # the last lines
kill $log 2>/dev/null
if [ $rc != 0 ]; then
  journalctl -u "$unit" -o cat --no-pager -n 30 | ` + logTail + `
  exit 1
fi
[ "$1" != run ] || [ $pm != none ] || exit ` + strconv.Itoa(exitNoSystemUpdates) + `
`

// allowed defines the functions updater and allowed (= the updater is there, current and
// needs no password).
var allowed = `updater() { if [ "$(id -u)" = 0 ]; then ` + Updater + ` "$@"; else sudo -n ` + Updater + ` "$@"; fi; }
current() { [ "$(cat ` + Updater + ` 2>/dev/null)" = ` + Quote(strings.TrimSpace(updaterScript)) + ` ]; }
allowed() { current && updater check 2>/dev/null; }
`

// allowUpdater sets that up. sudo skips files with a dot in their name, so the rule only
// counts once it is complete.
var allowUpdater = `put() { as_root sh -c 'umask 077; printf "%s\n" "$1" > "$2" && chmod "$3" "$2"' sh "$1" "$2$new" "$3" || exit 1; }
new=.new$$ # two of these may run at the same time
if ! current; then
  put ` + Quote(strings.TrimSpace(updaterScript)) + ` ` + Updater + ` 755
  as_root mv -f ` + Updater + `$new ` + Updater + ` || exit 1
fi
if [ "$(id -u)" != 0 ]; then
  rule=` + UpdaterRule + `$(id -u)
  put "#$(id -u) ALL=(root) NOPASSWD: ` + Updater + `" "$rule" 440
  as_root visudo -cqf "$rule$new" >&2 || { as_root rm -f "$rule$new"; exit 1; }
  as_root mv -f "$rule$new" "$rule" || exit 1
fi
`

// renewUpdater: an older helper cannot restart or switch off. As the password is there now,
// that is caught up on.
var renewUpdater = allowed + `if [ "$(id -u)" != 0 ] && [ -e ` + Updater + ` ] && ! current; then ( ` + allowUpdater + ` ) >/dev/null 2>&1; fi
`

// Update installs all updates. On atomic systems the new version waits for a restart. The
// password is only needed the first time; from then on the PC allows it without one.
// ErrSystemUpdates = only the programs were updated.
func (p PC) Update(ctx context.Context, password string) error {
	return p.updater(ctx, password, "update", updateByRule)
}

func (p PC) updater(ctx context.Context, password, args, rule string) error {
	return p.elevate(ctx, password, args, rule, allowed+allowUpdater+"as_root "+Updater+" "+args)
}

// AllowUpdater makes the PC install updates and programs without a password from now on.
func (p PC) AllowUpdater(ctx context.Context, password string) error {
	_, err := p.root(ctx, password, allowed+allowUpdater)
	return err
}
