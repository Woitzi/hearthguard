package remote

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// Snapshots of the system of a PC with btrfs, e.g. before an update. They lie next to the
// running system in the same file system, where nobody sees them; the home folders are not
// in them.

// SystemSnapshot is a state of the system that the PC can go back to.
type SystemSnapshot struct {
	ID   string // the time in UTC
	Time time.Time
	Kind string // SnapshotAuto, SnapshotBefore or "" = made by hand
	Name string
}

const (
	SnapshotAuto   = "auto"   // before an update; only the last ones are kept
	SnapshotBefore = "before" // what was running when somebody went back to another one
	snapshotTime   = "20060102-150405"
	keepAuto       = "5"
)

var systemSnapshotID = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}$`)

// snapshotCheck sets sub, the subvolume with the system, or ends with the reason why there
// can be no snapshots here. Changing the system later relies on its name being used at boot.
const snapshotCheck = `PATH=/usr/sbin:/usr/bin:/sbin:/bin; export PATH
no() { echo "@snap-$1" >&2; exit 1; }
[ ! -e /run/ostree-booted ] || no ostree
[ "$(stat -f -c %T / 2>/dev/null)" = btrfs ] || no fs
command -v btrfs >/dev/null || no tool
sub=$(findmnt -no FSROOT /); sub=${sub#/}
case $sub in
hearthguard-snapshots/*) no restart ;;
''|*/*|*[!A-Za-z0-9@._-]*) no layout ;;
esac
grep -qE "(^|[ ,=])subvol=/?$sub([ ,]|\$)" /proc/cmdline && ! grep -q subvolid= /proc/cmdline || no layout
! awk '$1 !~ /^#/ && $2 == "/"' /etc/fstab | grep -q subvolid= || no layout
[ "$(findmnt -no SOURCE -T /home)" != "$(findmnt -no SOURCE /)" ] || no home
# programs, settings and the list of installed packages have to go back together
for x in /usr /etc /var/lib/dpkg /var/lib/rpm /usr/lib/sysimage/rpm; do
  [ ! -e "$x" ] || [ "$(findmnt -no SOURCE -T "$(readlink -f "$x")")" = "$(findmnt -no SOURCE /)" ] || no layout
done
`

// snapshotTop mounts the whole file system, with the system and the snapshots as folders.
const snapshotTop = snapshotCheck + `umask 077
dev=$(findmnt -no SOURCE /); dev=${dev%%\[*}
exec 9>/run/hearthguard-snapshots.lock; flock -w 60 9 || exit 1 # not on $top, it could not be unmounted
# The mount hides the mode of its own folder, so it needs a private one around it: nobody else
# may get at old programs or change something in the middle of the work.
priv=$(mktemp -d /run/hearthguard-top-XXXXXX) || exit 1
top=$priv/top
trap 'umount "$top"; rmdir "$top" "$priv"' EXIT
trap 'exit 1' HUP INT TERM
mkdir "$top" && mount -t btrfs -o subvolid=5 "$dev" "$top" || exit 1
[ -d "$top/$sub/etc" ] || no layout
dir=$top/hearthguard-snapshots; mkdir -p "$dir" || exit 1
note() { printf '%s\n%s\n' "$2" "$3" > "$dir/$1.txt"; }
# Users can make subvolumes with any name, also with line breaks: find passes them on safely.
# 256 is the inode of the top folder of every subvolume.
drop() {
  find "$dir/$1" -mindepth 1 -depth -type d -inum 256 -exec btrfs subvolume delete {} \; >/dev/null
  btrfs subvolume delete "$dir/$1" >/dev/null && rm -f "$dir/$1.txt"
}
`

// NoSnapshots is the reason why a PC cannot have any, as opposed to e.g. a lost connection.
type NoSnapshots string

func (e NoSnapshots) Error() string { return string(e) }

func snapshotError(err error) error {
	if err == nil {
		return nil
	}
	for _, x := range [][2]string{
		{"@snap-ostree", i18n.T("This PC keeps the previous version of its system by itself. To go back to it, enter \"rpm-ostree rollback\" in the console and restart.")},
		{"@snap-fs", i18n.T("Snapshots need the file system btrfs. This PC uses a different one.")},
		{"@snap-tool", i18n.T("The package btrfs-progs is missing on this PC.")},
		{"@snap-layout", i18n.T("The disk of this PC is set up in a way that Hearthguard does not support, e.g. with snapshots of its own (snapper).")},
		{"@snap-home", i18n.T("On this PC the home folders belong to the system. Going back would also undo all documents, so there are no snapshots here.")},
		{"@snap-restart", i18n.T("The PC has gone back to a snapshot. Please restart it first.")},
		{"@snap-kernel", i18n.T("There is no kernel left that fits this snapshot, the PC would not start properly. Nothing was changed.")},
		{"@snap-nested", i18n.T("Some data of this PC is stored in a way that going back would lose it, e.g. of Docker or virtual machines. Nothing was changed.")},
		{"@snap-again", i18n.T("Going back failed, e.g. because the disk is full. The system was not changed.")},
		{"@snap-busy", i18n.T("Updates or programs are being installed on this PC. Please wait until that is finished.")},
		{"@snap-vpn", i18n.T("When this snapshot was made, WireGuard was not installed yet, so the PC would lose its VPN. Please switch \"Home office\" or the VPN off first. Nothing was changed.")},
		{"@snap-gone", i18n.T("This snapshot no longer exists.")},
	} {
		if strings.Contains(err.Error(), x[0]) {
			return NoSnapshots(x[1])
		}
	}
	return err
}

// CheckSystemSnapshots says why this PC can have no snapshots, nil = it can. Needs no root.
func (p PC) CheckSystemSnapshots(ctx context.Context) error {
	_, err := p.run(ctx, snapshotCheck)
	return snapshotError(err)
}

func (p PC) snapshot(ctx context.Context, password, script string, args ...string) (string, error) {
	call := "as_root sh -c " + Quote(snapshotTop+script) + " sh"
	for _, a := range args {
		call += " " + Quote(a)
	}
	out, err := p.root(ctx, password, call)
	return out, snapshotError(err)
}

// SystemSnapshots lists them, the newest first.
func (p PC) SystemSnapshots(ctx context.Context, password string) ([]SystemSnapshot, error) {
	out, err := p.snapshot(ctx, password, `for x in "$dir"/*/; do [ -d "$x/etc" ] || continue
  x=${x%/}; echo "id ${x##*/}"; sed 's/^/=/' "$x.txt" 2>/dev/null | head -n 2
done`)
	if err != nil {
		return nil, err
	}
	return parseSystemSnapshots(out), nil
}

func parseSystemSnapshots(text string) (list []SystemSnapshot) {
	lines := 0
	for l := range strings.Lines(text) {
		l = strings.TrimRight(l, "\n")
		if id, ok := strings.CutPrefix(l, "id "); ok {
			lines = 0
			if t, err := time.Parse(snapshotTime, id); err == nil {
				list = append(list, SystemSnapshot{ID: id, Time: t})
			} else {
				lines = 9 // not one of ours
			}
		} else if v, ok := strings.CutPrefix(l, "="); ok && len(list) > 0 {
			switch lines++; lines {
			case 1:
				list[len(list)-1].Kind = v
			case 2:
				list[len(list)-1].Name = v
			}
		}
	}
	slices.SortFunc(list, func(a, b SystemSnapshot) int { return b.Time.Compare(a.Time) })
	return list
}

// CreateSystemSnapshot keeps the system as it is now. kind is "" or SnapshotAuto.
func (p PC) CreateSystemSnapshot(ctx context.Context, password, kind, name string) error {
	name, err := CheckBackupName(name)
	if err != nil {
		return err
	}
	_, err = p.snapshot(ctx, password, `id=$(date -u +%Y%m%d-%H%M%S); [ ! -e "$dir/$id" ] || { sleep 1; id=$(date -u +%Y%m%d-%H%M%S); }
note "$id" "$1" "$2" && btrfs subvolume snapshot -r "$top/$sub" "$dir/$id" >/dev/null || { rm -f "$dir/$id.txt"; exit 1; }
for x in "$dir"/*.txt; do if [ "$(head -n 1 "$x")" = auto ]; then echo "$x"; fi; done | sort -r | tail -n +$(($3 + 1)) | while IFS= read -r x; do x=${x##*/}; drop "${x%.txt}"; done
exit 0`, kind, name, keepAuto)
	return err
}

func (p PC) DeleteSystemSnapshot(ctx context.Context, password, id string) error {
	if !systemSnapshotID.MatchString(id) {
		return errors.New("invalid snapshot")
	}
	_, err := p.snapshot(ctx, password, `[ -d "$dir/$1" ] || no gone
drop "$1"`, id)
	return err
}

// RollBack makes the PC start with the state of a snapshot from now on, and restarts it.
// What was running until now becomes a snapshot itself (called name).
func (p PC) RollBack(ctx context.Context, password, id, name string) error {
	if !systemSnapshotID.MatchString(id) {
		return errors.New("invalid snapshot")
	}
	name, err := CheckBackupName(name)
	if err != nil {
		return err
	}
	_, err = p.snapshot(ctx, password, `[ -d "$dir/$1/etc" ] || no gone
! pgrep -x 'dnf|dnf5|yum|rpm|apt|apt-get|dpkg' >/dev/null || no busy
# subvolumes inside the system are not in the snapshot; empty ones are no loss
find "$top/$sub" -mindepth 1 -type d -inum 256 ! -empty -print -quit | grep -q . && no nested
new=$top/$sub.hearthguard-new
[ ! -e "$new" ] || btrfs subvolume delete "$new" >/dev/null || exit 1
btrfs subvolume snapshot "$dir/$1" "$new" >/dev/null || exit 1
kernel=
give_up() { [ -z "$kernel" ] || grubby --set-default "$kernel" >/dev/null; btrfs subvolume delete "$new" >/dev/null; no "$1"; }
# In place of a subvolume a snapshot has a folder that nobody can write to.
find "$new" -xdev -type d -inum 2 -exec sh -c 'new=$1 cur=$2; shift 2
for x; do
  old=$cur${x#"$new"}
  rmdir "$x" && mkdir -m 755 "$x" || exit 1
  if [ -d "$old" ] && [ ! -L "$old" ]; then
    chown --reference="$old" "$x" && chmod --reference="$old" "$x" || exit 1
    chcon --reference="$old" "$x" 2>/dev/null
  fi
done; exit 0' sh "$new" "$top/$sub" {} + || give_up again
# The accounts stay as they are now: otherwise one that was locked since then, or an old
# password, would work again. Accounts of programs that only the snapshot has are added.
merge() { # FILE AWK-CONDITION for lines that are only in the snapshot
  [ -s "/etc/$1" ] && [ -f "$new/etc/$1" ] || return 0
  awk -F: 'NR == FNR { name[$1]; id[$3]; print; next } !($1 in name) && '"$2" "/etc/$1" "$new/etc/$1" > "$top/hearthguard-snapshots/merge" &&
    [ -s "$dir/merge" ] && cat "$dir/merge" > "$new/etc/$1"
}
merge passwd '$3 < 1000 && !($3 in id)' && merge group '$3 < 1000 && !($3 in id)' || { rm -f "$dir/merge"; give_up again; }
users=$(cut -d: -f1 "$new/etc/passwd" | tr '\n' ' ') groups=$(cut -d: -f1 "$new/etc/group" | tr '\n' ' ')
merge shadow "index(\" $users\", \" \" \$1 \" \")" && merge gshadow "index(\" $groups\", \" \" \$1 \" \")" &&
  merge subuid 0 && merge subgid 0 || { rm -f "$dir/merge"; give_up again; }
rm -f "$dir/merge"
# likewise the keys that may log in as root, and what Hearthguard remembers of locked accounts
for x in root/.ssh var/lib/hearthguard-accounts; do
  [ -d "$new/${x%/*}" ] || continue
  rm -rf "$new/$x"; [ ! -d "/$x" ] || cp -a "/$x" "$new/$x" || give_up again
done
# and the VPN: otherwise the PC could no longer be reached, or a PC that was locked out gets in again
vpn="etc/wireguard/hearthguard.key etc/wireguard/hearthguard.conf etc/wireguard/hearthguard.endpoint etc/hearthguard-vpn.nft etc/hearthguard-vpn-renew"
for x in hearthguard-vpn-guard.service hearthguard-vpn-renew.service hearthguard-vpn-renew.timer wg-quick@hearthguard.service.d \
  multi-user.target.wants/wg-quick@hearthguard.service multi-user.target.wants/hearthguard-vpn-guard.service timers.target.wants/hearthguard-vpn-renew.timer; do
  vpn="$vpn etc/systemd/system/$x"
done
if [ -e /etc/wireguard/hearthguard.conf ]; then # programs do not come along
  [ -e "$new/usr/bin/wg-quick" ] && { [ ! -e /etc/hearthguard-vpn.nft ] || [ -e "$new/usr/sbin/nft" ]; } || give_up vpn
fi
for x in $vpn; do
  rm -rf "$new/$x"
  [ ! -e "/$x" ] || { mkdir -p "$new/${x%/*}" && cp -a "/$x" "$new/$x"; } || give_up again
done
# The kernels are not in the snapshot if /boot is separate: one that is there has to fit.
fits() { [ -s "$new/usr/lib/modules/$1/modules.dep" ] || [ -s "$new/lib/modules/$1/modules.dep" ]; }
for x in /efi /boot /boot/efi; do # systemd-boot and unified kernels cannot be checked
  for y in "$x"/EFI/Linux/*.efi "$x"/*/*/linux; do [ ! -e "$y" ] || give_up kernel; done
done
if mountpoint -q /boot; then
  default=
  if command -v grubby >/dev/null; then default=$(grubby --default-kernel 2>/dev/null); fi
  [ -n "$default" ] || default=$(ls /boot/vmlinuz-* 2>/dev/null | sort -V | tail -n 1)
  if ! fits "${default##*/vmlinuz-}"; then
    command -v grubby >/dev/null || give_up kernel
    other=$(ls /boot/vmlinuz-* | grep -v rescue | sort -Vr | while IFS= read -r k; do if fits "${k##*/vmlinuz-}"; then echo "$k"; break; fi; done)
    [ -n "$other" ] && kernel=$default && grubby --set-default "$other" >/dev/null || give_up kernel
  fi
fi
id=$(date -u +%Y%m%d-%H%M%S)
[ ! -e "$dir/$id" ] && note "$id" before "$2" && sync || give_up again
# Only two renames from here on; the running system does not notice, it uses the subvolume itself.
mv -T "$top/$sub" "$dir/$id" || { rm -f "$dir/$id.txt"; give_up again; }
mv -T "$new" "$top/$sub" || { mv -T "$dir/$id" "$top/$sub"; rm -f "$dir/$id.txt"; give_up again; }
sync
# a moment later, so that the answer still gets through
systemd-run --quiet --collect --on-active=3 --timer-property=AccuracySec=100ms systemctl reboot || systemctl reboot --no-block`, id, name)
	return err
}
