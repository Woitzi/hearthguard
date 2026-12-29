package remote

import (
	"context"
	"slices"
	"strings"
)

// Health: what the warnings are made of.
type Health struct {
	Disks    []Disk
	Security int      // updates that close security holes
	ListsOld bool     // the PC has not looked for updates for over a week
	System   string   // newer image of an atomic system, if the one there is over two weeks old
	Failed   []string // services that crashed
	// Unknown: parts nobody could tell just now ("disks", "security", "system", "services").
	// Nothing there does not mean that everything is fine.
	Unknown []string
	Backups []BackupState
}

// healthScript needs no root and only looks at what the PC already knows; the image of an
// atomic system is the exception. Those do not say which updates concern security.
const healthScript = detect + ostreeNewer + aptFresh + `echo @@ostree; [ $pm = ostree ] && echo yes
echo @@disks; ` + dfScript + `
unknown() { echo @@unknown; echo "$1"; }
echo @@security
case $pm in
ostree)
  at=$(field base-timestamp) # with packages of its own the other one is the day of the last change
  [ -n "$at" ] || at=$(field timestamp)
  if [ "${at:-0}" -gt 0 ] && [ $(( $(date +%s) - at )) -gt 1209600 ]; then
    echo @@system; newer || unknown system
  fi ;;
dnf)
  out=$(timeout 60 dnf -q check-upgrade --security 2>/dev/null); rc=$?
  if [ $rc = 0 ] || [ $rc = 100 ]; then printf '%s\n' "$out" | awk '/^Obsoleting/ { exit } NF == 3 && $1 ~ /\./ { print $1 }'
  else unknown security; fi ;;
apt)
  fresh 7 || { echo @@old; echo yes; }
  echo @@security
  if sim=$(LC_ALL=C timeout 60 apt-get -s upgrade --with-new-pkgs 2>/dev/null); then
    printf '%s\n' "$sim" | sed -n 's/^Inst \([^ ]*\) .*([^)]*-[Ss]ecurity[^)]*).*/\1/p'
  else unknown security; fi ;;
esac
if ! command -v systemctl >/dev/null; then :
elif out=$(timeout 10 systemctl list-units --state=failed --type=service --no-legend --plain 2>/dev/null); then echo @@failed; printf '%s\n' "$out" | awk '{ print $1 }'
else unknown services; fi
echo @@backups
` + backupsScript + `echo @@end`

// Health looks for what an administrator should take care of.
func (p PC) Health(ctx context.Context) (Health, error) {
	s, err := p.read(ctx, healthScript)
	if err != nil {
		return Health{}, err
	}
	return parseHealth(s), nil
}

func parseHealth(s map[string]string) Health {
	h := Health{
		Security: len(strings.Fields(s["security"])), ListsOld: firstLine(s["old"]) != "",
		System: firstLine(s["system"]), Unknown: strings.Fields(s["unknown"]), Backups: parseBackups(s["backups"]),
	}
	disks := parseDisks(s)
	if len(disks) == 0 {
		h.Unknown = append(h.Unknown, "disks")
	}
	for _, d := range disks {
		// drives of the user, e.g. a full USB stick, do not concern the PC
		if !strings.HasPrefix(d.Mount, "/run/media/") && !strings.HasPrefix(d.Mount, "/media/") {
			h.Disks = append(h.Disks, d)
		}
	}
	for _, u := range strings.Fields(s["failed"]) {
		if u = strings.TrimSuffix(u, ".service"); !slices.Contains(h.Failed, u) {
			h.Failed = append(h.Failed, u)
		}
	}
	return h
}
