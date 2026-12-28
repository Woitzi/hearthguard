package remote

import (
	"context"
	"errors"
	"fmt"
	"strconv"
)

// A sudo rule that an administrator added by hand, the way Kleeblatt does it, so that no
// password is ever typed into Hearthguard:
//
//	USER ALL=(root) NOPASSWD:SETENV: /usr/bin/apt-get, /usr/bin/systemctl reboot
//
// It covers updates and packages of Debian and Ubuntu and restarting; with "systemctl
// poweroff" and /usr/sbin/shutdown in the list switching off and appointments, too. Whatever
// it does not cover goes the usual way. Nothing is stored on that PC. (apt-get can run any
// command, so such an account is as good as root.)

// SudoRule is that line for the account, for /etc/sudoers.d/hearthguard.
func SudoRule(admin string) string {
	return admin + " ALL=(root) NOPASSWD:SETENV: /usr/bin/apt-get, /usr/bin/systemctl reboot"
}

var errNoRule = errors.New("no sudo rule for this")

// ruleUsed: line of the output that confirms it.
const ruleUsed = "@@rule"

// ruleTried: from here on a lost connection means that the PC is going down.
const ruleTried = "@@going"

// byRule runs a script that needs such a rule; done = false: there is none, nothing happened.
func (p PC) byRule(ctx context.Context, script string) (done bool, err error) {
	if p.Root { // its key does everything
		return false, nil
	}
	live, tried := p.Live, false
	p.Live = func(l string) {
		if l == ruleUsed {
			done = true
		} else if l == ruleTried {
			tried = true
		} else if live != nil {
			live(l)
		}
	}
	// whoever may do everything without a password does not need this
	_, err = p.run(ctx, `if [ "$(id -u)" = 0 ] || sudo -n true 2>/dev/null; then exit `+strconv.Itoa(exitNoRule)+"; fi\n"+script)
	if errors.Is(err, errNoRule) {
		return false, nil
	}
	if lost := ConnectError(""); tried && errors.As(err, &lost) {
		err, done = nil, true // it was faster than its answer
	}
	return done || err != nil, err
}

// ruleRun runs a single command. There is no harmless way to ask before: "sudo -l" says yes
// even if it wants a password.
func ruleRun(cmd string) string {
	return `out=$(LC_ALL=C sudo -n ` + cmd + ` 2>&1) && { echo ` + ruleUsed + `; exit 0; }
printf '%s\n' "$out" | grep -v 'resolve host' | grep -qiE '^sudo(-rs)?: |sorry' && exit ` + strconv.Itoa(exitNoRule) + `
printf '%s\n' "$out" >&2; exit 1`
}

func powerByRule(verb string, minutes int, text string) string {
	if minutes == 0 {
		return "echo " + ruleTried + "\n" + ruleRun("systemctl "+verb)
	}
	flag := map[string]string{"reboot": "-r", "poweroff": "-h"}[verb]
	// The rule can warn nobody but the account itself; if others are there, only root will do.
	return `for d in /run/user/*/; do
  u=${d%/}; u=${u##*/}
  [ "$u" -lt 1000 ] 2>/dev/null || [ "$u" = "$(id -u)" ] || [ ! -e "$d" ] || exit ` + strconv.Itoa(exitNoRule) + `
done
( ` + ruleRun(fmt.Sprintf("shutdown %s +%d", flag, minutes)) + ` ) || exit
XDG_RUNTIME_DIR="/run/user/$(id -u)" DBUS_SESSION_BUS_ADDRESS="unix:path=/run/user/$(id -u)/bus" timeout 5 notify-send -u critical -- Hearthguard ` + text + ` >/dev/null 2>&1
true`
}

const aptRuleCheck = `as_apt() { sudo -n DEBIAN_FRONTEND=noninteractive LC_ALL=C.UTF-8 ` + apt + `"$@"; }
apt_rule() { command -v apt-get >/dev/null && as_apt --version >/dev/null 2>&1; }
`

var aptRule = aptRuleCheck + "apt_rule || exit " + strconv.Itoa(exitNoRule) + "\necho " + ruleUsed + "\n"

// detached: if the connection breaks, dpkg does not stop halfway. If it fails, the end of
// the log is the error.
func detached(cmds string) string {
	return `dir=$(mktemp -d) || exit 1
( trap '' HUP PIPE; ` + cmds + `; echo $? > "$dir/rc" ) > "$dir/log" 2>&1 </dev/null &
tail -n +1 -f --pid=$! "$dir/log"
rc=$(cat "$dir/rc"); [ "$rc" = 0 ] || grep -v -e ^@@ -e '^[dp][lm]status:' "$dir/log" | tail -n 15 >&2
rm -rf "$dir"
[ "$rc" = 0 ] || exit 1
`
}

// updateByRule: Flatpaks and Snaps are not covered; if any are left, the password is needed.
var updateByRule = detect + "[ $pm = apt ] || exit " + strconv.Itoa(exitNoRule) + "\n" + aptRule +
	detached(`echo "@@step 1 1 system"; as_apt update && as_apt -o APT::Status-Fd=1 -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold upgrade --with-new-pkgs`) + `
left() { [ $1 != 0 ] || [ -n "$2" ]; }
if command -v flatpak >/dev/null; then
  l=$(timeout 60 flatpak remote-ls --updates --system --columns=name 2>/dev/null); left $? "$l" && exit ` + strconv.Itoa(exitNeedPassword) + `
fi
if ` + snapReady + `; then
  l=$(timeout 60 snap refresh --list 2>/dev/null); left $? "$l" && exit ` + strconv.Itoa(exitNeedPassword) + `
fi
true`

// installByRule: name is checked by the caller; apt would take an unknown one for a pattern.
func installByRule(name string) string {
	return aptRule + detached(`as_apt update && { apt-cache pkgnames `+name+` | grep -qxF -e `+name+` || { echo "`+name+`: unknown package"; false; }; } && as_apt --no-remove install `+name)
}

// renewUpdater: an older helper cannot restart or switch off. As the password is there now,
// that is caught up on.
var renewUpdater = allowed + `if [ "$(id -u)" != 0 ] && [ -e ` + Updater + ` ] && ! current; then ( ` + allowUpdater + ` ) >/dev/null 2>&1; fi
`
