package remote

import (
	"cmp"
	"context"
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// The services of a PC (systemd).

// Service is a program that runs in the background.
type Service struct {
	Name, Description string // Name without ".service"
	Running, Failed   bool
	Active            bool // switched on, although nothing has to run for it any more
	Restarting        bool // it failed and is started again and again
	OnDemand          bool // not running, but starts as soon as somebody needs it
	Enabled           bool // starts with the PC
	CanEnable         bool // it can be switched on and off for good; others are started by something else
	System            bool // part of the system itself, or not meant to run all the time
	Protected         bool // without it nobody would get to the PC any more
}

// protectedServices: SSH, the network, logging in, and Hearthguard itself. As patterns for the
// shell, which checks them once more under the real name of the service.
var protectedServices = []string{"ssh", "sshd", "ssh@*", "sshd@*", "dropbear", "NetworkManager*", "systemd-*", "networking", "network", "netplan-*", "ifup@*",
	"wpa_supplicant", "wpa_supplicant@*", "iwd", "wicked*", "dhcpcd", "dhcpcd@*", "connman", "wg-quick@*", "tailscaled", "openvpn*", "strongswan*", "ipsec", "zerotier-one", "netbird", "nebula*", "sssd*", "winbind", "nslcd", "nscd", "dbus", "dbus-broker", "polkit", "user@*", "user-runtime-dir@*",
	"display-manager", "gdm", "gdm3", "sddm", "lightdm", "plasmalogin", "greetd", "lxdm", "xdm", "ly", "ly@*", "slim", "hearthguard*"}

// systemServices: what else belongs to the system and is of no interest most of the time.
var systemServices = []string{"getty@*", "kmsconvt@*", "serial-getty@*", "console-getty", "rtkit-daemon", "udisks2", "upower", "colord", "accounts-daemon", "ModemManager", "bluetooth",
	"power-profiles-daemon", "tuned*", "switcheroo-control", "packagekit", "geoclue", "irqbalance", "haveged", "rngd", "low-memory-monitor", "uresourced", "auditd", "abrt*",
	"bolt", "fwupd", "gssproxy", "chronyd", "chrony", "mcelog", "smartd", "smartmontools", "lvm2-*", "dm-event", "multipathd", "snapd.seeded", "qemu-guest-agent", "spice-vdagentd"}

func matches(patterns []string, name string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool { ok, _ := path.Match(p, name); return ok })
}

// Services lists the services, the crashed ones first. Needs no root.
func (p PC) Services(ctx context.Context) ([]Service, error) {
	s, err := p.read(ctx, `command -v systemctl >/dev/null || { echo @@end; exit 0; }
echo @@services
{ systemctl list-units --all --type=service --no-legend --plain; systemctl list-unit-files --type=service --no-legend; } 2>/dev/null | awk '$1 !~ /@\.service$/ && $1 ~ /\.service$/ { print $1 }' | sort -u |
  xargs -d '\n' systemctl show -p Id -p Description -p LoadState -p ActiveState -p SubState -p UnitFileState -p Type -p ConditionResult -p TriggeredBy -p FragmentPath -- 2>/dev/null
echo @@enabled; systemctl list-unit-files --type=socket,path --state=enabled --no-legend 2>/dev/null | awk '{ print $1 }'
echo @@disabled; systemctl list-unit-files --type=socket,path --state=disabled --no-legend 2>/dev/null | awk '{ print $1 }'
echo @@waiting; systemctl list-units --type=socket,path --state=active --no-legend --plain 2>/dev/null | awk '{ print $1 }'
echo @@end`)
	if err != nil {
		return nil, err
	}
	return parseServices(s), nil
}

func parseServices(out map[string]string) (list []Service) {
	enabled, disabled, waiting := strings.Fields(out["enabled"]), strings.Fields(out["disabled"]), strings.Fields(out["waiting"])
	seen := map[string]bool{} // several names can lead to the same service
	for _, block := range strings.Split(out["services"], "\n\n") {
		v := map[string]string{}
		for l := range strings.Lines(block) {
			k, val, _ := strings.Cut(strings.TrimRight(l, "\n"), "=")
			v[k] = val
		}
		name, ok := strings.CutSuffix(v["Id"], ".service")
		if !ok || seen[name] || v["LoadState"] != "loaded" {
			continue
		}
		seen[name] = true
		// a socket can start it as soon as somebody asks for it; then that one counts.
		// systemd forgets a socket that is switched off, so it is also looked for by its name
		triggers := append(strings.Fields(v["TriggeredBy"]), name+".socket", name+".path")
		trigger := func(list []string) bool {
			return slices.ContainsFunc(triggers, func(t string) bool { return slices.Contains(list, t) })
		}
		s := Service{Name: name, Description: v["Description"], Restarting: v["SubState"] == "auto-restart",
			Running: slices.Contains([]string{"running", "reload", "start"}, v["SubState"]),
			Enabled: v["UnitFileState"] == "enabled" || trigger(enabled), Protected: matches(protectedServices, name)}
		s.Failed = v["ActiveState"] == "failed" || s.Restarting
		s.Active = v["ActiveState"] == "active" && !s.Running
		s.OnDemand = !s.Running && !s.Active && !s.Failed && trigger(waiting)
		s.CanEnable = !s.Protected && (s.Enabled || v["UnitFileState"] == "disabled" || trigger(disabled))
		once := v["Type"] == "oneshot" && !strings.HasPrefix(v["FragmentPath"], "/etc/systemd/system/") // those there were added by somebody
		off := !s.Running && !s.Active && (!s.Enabled || v["ConditionResult"] == "no")                  // no: it is of no use on this PC
		s.System = !s.Failed && (s.Protected || matches(systemServices, name) || once || off)
		list = append(list, s)
	}
	rank := func(s Service) int {
		switch {
		case s.Failed:
			return 0
		case s.Running || s.Active:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(list, func(a, b Service) int {
		return cmp.Or(rank(a)-rank(b), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	return list
}

// What can be done with a service.
const (
	ServiceStart   = "start"
	ServiceStop    = "stop" // until the PC starts again
	ServiceRestart = "restart"
	ServiceOn      = "enable"  // now and whenever the PC starts
	ServiceOff     = "disable" // for good
)

var serviceName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9:_.\\@-]*$`)

// A service can also have a socket that starts it again as soon as somebody asks for it, e.g.
// Docker; it is switched off together with the service.
func serviceScript() string {
	return `PATH=/usr/sbin:/usr/bin:/sbin:/bin; export PATH
no() { echo "@svc-$1" >&2; exit 1; }
get() { systemctl show -p "$1" --value -- "$unit"; }
what=$1 unit=$2.service
id=$(get Id); [ -n "$id" ] && [ "$(get LoadState)" = loaded ] || no gone
case ${id%.service} in ` + strings.Join(protectedServices, "|") + `) no protected ;; esac
unit=$id sockets=
for x in $(printf '%s\n' $(get TriggeredBy) "${unit%.service}.socket" "${unit%.service}.path" | sort -u); do
  case $x in *.socket|*.path) ;; *) continue ;; esac
  case " $(systemctl show -p Triggers --value -- "$x" 2>/dev/null) " in *" $unit "*) sockets="$sockets $x" ;; esac
done
fail() { printf '%s\n' "$out" >&2; no "$1"; }
case $what in
stop|disable)
  [ $what = stop ] || out=$(systemctl disable -- "$unit" $sockets 2>&1) || fail failed
  out=$(systemctl stop -- $sockets "$unit" 2>&1) || fail failed
  systemctl -q is-failed -- "$unit" && systemctl reset-failed -- "$unit"
  exit 0 ;;
enable)
  for x in "$unit" $sockets; do
    [ "$(systemctl show -p UnitFileState --value -- "$x")" != disabled ] || out=$(systemctl enable -- "$x" 2>&1) || fail failed
  done
  what=start ;;
start|restart) ;;
*) exit 1 ;;
esac
systemctl reset-failed -- "$unit" 2>/dev/null # otherwise it may refuse after too many attempts
[ $what = restart ] || for x in $sockets; do
  systemctl -q is-active -- "$unit" || { [ "$(systemctl show -p UnitFileState --value -- "$x")" = disabled ] || systemctl start -- "$x" 2>/dev/null; }
done
out=$(systemctl $what -- "$unit" 2>&1) || fail failed
sleep 2 # many programs only give up after a moment
case $(get ActiveState)/$(get SubState) in failed/*|*/auto-restart) no crashed ;; esac`
}

func serviceError(err error) error {
	if err == nil {
		return nil
	}
	for _, x := range [][2]string{
		{"@svc-gone", i18n.T("This service does not exist on the PC any more.")},
		{"@svc-protected", i18n.T("This service cannot be changed from here: without it, nobody might get to the PC any more.")},
		{"@svc-crashed", i18n.T("The service starts, but crashes right away. Its log shows the reason.")},
	} {
		if strings.Contains(err.Error(), x[0]) {
			return errors.New(x[1])
		}
	}
	if text, ok := strings.CutSuffix(strings.TrimSpace(err.Error()), "@svc-failed"); ok {
		return errors.New(strings.TrimSpace(text))
	}
	return err
}

// rootScript runs a script of its own as root; args are $1 and so on.
func (p PC) rootScript(ctx context.Context, password, script string, args ...string) (string, error) {
	call := "as_root sh -c " + Quote(script) + " sh"
	for _, a := range args {
		call += " " + Quote(a)
	}
	return p.root(ctx, password, call)
}

// ChangeService starts, stops … a service, see the constants.
func (p PC) ChangeService(ctx context.Context, password, name, what string) error {
	if !serviceName.MatchString(name) || !slices.Contains([]string{ServiceStart, ServiceStop, ServiceRestart, ServiceOn, ServiceOff}, what) {
		return serviceError(errors.New("@svc-gone"))
	}
	_, err := p.rootScript(ctx, password, serviceScript(), what, name)
	return serviceError(err)
}

// ServiceLog returns the last lines a service has written.
func (p PC) ServiceLog(ctx context.Context, password, name string) (string, error) {
	if !serviceName.MatchString(name) {
		return "", serviceError(errors.New("@svc-gone"))
	}
	return p.rootScript(ctx, password, `journalctl --no-pager -q -n 300 -o short-iso -u "$1.service"`, name)
}
