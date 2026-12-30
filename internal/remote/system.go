package remote

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// Backups of the whole PC: the daily backup saves the system as well, together with a plan of
// the disk. To bring it back, the PC is started from a live system; from there the disk is
// set up again and filled.

// systemTag marks such a backup in the repository.
const systemTag = "hearthguard-system"

// systemPlan defines plan, which describes the disk; it fails on a PC that could not be
// brought back. Lines: os, host, disk BYTES SECTOR, part N FS UUID MOUNT USED LABEL (base64; "-" =
// none), esp N MOUNT, without MOUNT (on another disk), swapfile BYTES PATH, loader PATH, then "table" and what sfdisk says.
const systemPlan = `plan() {
  no() { echo "@sys-$1" >&2; exit 1; }
  [ ! -e /run/ostree-booted ] || no ostree
  [ -d /sys/firmware/efi ] || no efi
  command -v sfdisk >/dev/null || no layout
  dev=$(findmnt -nvo SOURCE / | tail -n 1)
  [ "$(lsblk -dnro TYPE "$dev" 2>/dev/null)" = part ] || no layout
  disk=$(lsblk -dnro PKNAME "$dev"); [ "$(lsblk -dnro PTTYPE "/dev/$disk")" = gpt ] || no layout
  for m in /boot /boot/efi /efi /usr /var /home /opt /srv /root; do # all on this one disk?
    ls "$m/" >/dev/null 2>&1 # may only be mounted when somebody looks
    s=$(findmnt -nvo SOURCE "$m" | tail -n 1)
    [ -z "$s" ] || [ "$(lsblk -dnro PKNAME "$s" 2>/dev/null)" = "$disk" ] || no layout
  done
  # what is on other disks is left out, but nobody should be surprised by that
  findmnt -nrvo TARGET,SOURCE,FSROOT | while read -r m s r; do
    case $s:$r in /dev/*:/) ;; *) continue ;; esac
    case $m in /media/*|/run/*|/snap/*|/var/lib/snapd/*) continue ;; esac
    case $(lsblk -dnro TYPE "$s" 2>/dev/null) in loop|rom|'') continue ;; esac
    [ "$(lsblk -dnro PKNAME "$s")" = "$disk" ] || echo "without $m"
  done
  (. /etc/os-release; echo "os $PRETTY_NAME"); echo "host $(cat /proc/sys/kernel/hostname)"
  echo "disk $(lsblk -dbnro SIZE "/dev/$disk") $(cat "/sys/class/block/$disk/queue/logical_block_size")"
  efi=
  for p in /sys/class/block/"$disk"/"$disk"*/partition; do
    n=$(cat "$p"); p=${p%/partition}; p=/dev/${p##*/}
    fs=$(lsblk -dnro FSTYPE "$p"); label=$(lsblk -dno LABEL "$p" | tr -d '\n' | base64 -w 0); used=0
    m=$(findmnt -nro TARGET,FSROOT -S "$p" | awk '$2 == "/" { print $1; exit }')
    case $m in *[!A-Za-z0-9/._-]*) no layout ;; esac
    case $fs in
    '') [ -z "$m" ] || no layout; continue ;; # nothing in there
    swap) m=- ;;
    ext4|vfat) [ -n "$m" ] || no other; used=$(df -PB1 "$m" | awk 'NR == 2 { print $3 }') ;;
    *) [ -n "$m" ] && no fs; no other ;;
    esac
    case $fs:$m in vfat:/boot/efi|vfat:/efi|vfat:/boot) efi="$n $m" ;; esac
    echo "part $n $fs $(lsblk -dnro UUID "$p") $m $used ${label:--}"
  done
  [ -n "$efi" ] || no efi
  echo "esp $efi"
  awk 'NR > 1 && $2 == "file" { print $1 }' /proc/swaps | while IFS= read -r f; do
    case $f in *[!A-Za-z0-9/._-]*) ;; *) echo "swapfile $(stat -c %s "$f") $f" ;; esac
  done
  if command -v efibootmgr >/dev/null; then
    cur=$(efibootmgr 2>/dev/null | sed -n 's/^BootCurrent: *//p')
    [ -z "$cur" ] || efibootmgr -v 2>/dev/null | grep "^Boot$cur" | grep -io '\\EFI\\[A-Za-z0-9_\\.-]*\.efi' | head -n 1 | sed 's/^/loader /'
  fi
  echo table; sfdisk -d "/dev/$disk" || no layout
}
`

// systemRun is the second part of the daily backup: the whole system, if that is switched on.
const systemRun = `if [ -e ` + backupDir + `/"$HG_ID".system ]; then
  state=$state.system part=system before=; echo > "/run/hearthguard-system-$HG_ID"; plan=` + backupDir + `/plan
  # restic does not find this one by itself; without it, all home folders are read again
  parent=; grep -q '^ok ' $state 2>/dev/null || parent=$(printf '%s\n' "$out" | sed -n 's/.*"snapshot_id":"\([0-9a-f]*\)".*/\1/p')
  case $rc in 0|3) good=1 ;; *) good= ;; esac
  if [ -z "$good" ]; then : # the server does not answer or refuses, that is in $errors
  elif (plan) > $plan.$$ 2>"$errors"; then
    chmod 644 $plan.$$; mv $plan.$$ $plan
    set -- $(awk '$1 == "table" { exit } $1 == "swapfile" { print "--exclude=" $3 }' $plan) -- $(awk '$1 == "table" { exit } $1 == "part" && $5 != "-" { print $5 }' $plan | sort)
    attempt ${parent:+--parent "$parent"} --exclude-file ` + backupDir + `/exclude-system --tag ` + systemTag + ` ${last:+"--tag=$last"} "$@"
  else rc=1; rm -f $plan.$$; fi
  cat "$errors" >&2
  save
  case $rc in 0|3) sed '/^table$/,$d' $plan | grep '^without ' >> $state ;; esac
  rm -f "/run/hearthguard-system-$HG_ID"
  # somebody asked for another backup in the meantime
  if [ -n "$good" ] && [ -e "$named" ]; then clean_up; exec /bin/sh "$0" "$HG_ID"; fi
fi
`

// What is made anew or can be downloaded again. Everything else has to come back.
const systemExclude = `/proc/*
/sys/*
/dev/*
/run/*
/tmp/*
/var/tmp/*
/lost+found
/var/cache/apt/archives/*.deb
` + backupCache + `
/var/lib/systemd/coredump/*
/home/*/.cache
/root/.cache
/home/*/.local/share/Trash
/home/**/steamapps/common
/home/**/steamapps/downloading
/home/**/steamapps/shadercache
`

func systemErrors() [][2]string {
	return [][2]string{
		{"@sys-ostree", i18n.T("Bazzite and other atomic systems cannot be backed up as a whole yet. Their home folders can.")},
		{"@sys-efi", i18n.T("This PC does not start with UEFI. Only those can be backed up as a whole.")},
		{"@sys-layout", i18n.T("The disk of this PC is set up in a way that cannot be backed up as a whole yet, e.g. encrypted, with LVM or RAID, or spread over several disks.")},
		{"@sys-fs", i18n.T("Only PCs with the file system ext4 can be backed up as a whole. This PC uses a different one.")},
		{"@sys-other", i18n.T("There is something else on the disk of this PC, e.g. a second system. It would get lost when bringing the PC back, so the whole PC is not backed up.")},
		{"@sys-live-efi", i18n.T("The live system was not started with UEFI. Please start the PC from the stick again and choose the entry with \"UEFI\" there.")},
		{"@sys-live", i18n.T("No live system is running at this address. So that nothing gets lost, a PC can only be brought back from a live system, e.g. a USB stick with Ubuntu.")},
		{"@sys-busy", i18n.T("This disk is in use, e.g. by the live system itself. Nothing was changed.")},
		{"@sys-small", i18n.T("This disk is too small for the backup. Nothing was changed.")},
		{"@sys-sector", i18n.T("This disk works with a different sector size than the old one. Nothing was changed.")},
		{"@sys-broken", i18n.T("Bringing the PC back broke off, e.g. because the connection to the backups was lost. The disk is incomplete and does not start. The backups are not affected, please try again.")},
		{"@sys-plan", i18n.T("This backup does not contain a whole PC.")},
	}
}

// SystemBackup switches the backup of the whole PC on or off for a destination that the home
// folders are already saved to. Switched on, it starts right away.
func (p PC) SystemBackup(ctx context.Context, password, id string, on bool) error {
	if !backupID.MatchString(id) {
		return errors.New("invalid backup settings")
	}
	if !on {
		_, err := p.root(ctx, password, "as_root sh -c "+Quote(`rm -f "`+backupDir+`/$1.system"
if [ -e "/run/hearthguard-system-$1" ]; then systemctl stop "hearthguard-backup@$1.service"; systemctl -q reset-failed "hearthguard-backup@$1.service" 2>/dev/null; fi # it may take hours
rm -f "`+backupState+`/$1.system" "/run/hearthguard-system-$1"`)+" sh "+id)
		return plain(err)
	}
	_, err := p.root(ctx, password, "as_root sh -c "+Quote(findRestic+installRun+`d=`+backupDir+`; [ -e "$d/$1/env" ] || exit 1
`+detect+`as_root() { "$@"; }
command -v sfdisk >/dev/null || {
`+packages("fdisk", "util-linux")+`}
`+systemPlan+`(plan) >/dev/null || exit 1
install_run || exit 1
[ -e "$d/$1.system" ] || { : > "$d/$1.system" && chmod 644 "$d/$1.system"; } || exit 1 # its age tells since when
systemctl start --no-block "hearthguard-backup@$1.service"`)+" sh "+id)
	return plain(err)
}

func plain(err error) error {
	var no ConnectError // to the PC itself, that says enough
	if err != nil && !errors.As(err, &no) {
		if text := plainError(err.Error()); text != err.Error() {
			return errors.New(text)
		}
	}
	return err
}

// LiveDisk is one that a PC can be brought back to.
type LiveDisk struct {
	Path, Model string
	Size        uint64
}

// onlyLive: everything that erases a disk runs in a live system only. Its root is an overlay
// in memory, but that alone is not enough: installed atomic systems have one as well.
const onlyLive = `is_live() {
  [ "$(findmnt -nro FSTYPE / | tail -n 1)" = overlay ] && [ ! -e /run/ostree-booted ] && [ ! -e /run/.containerenv ] && [ ! -e /.dockerenv ] || return 1
  # Ubuntu, Debian, Fedora; Ubuntu 26.04.1 only shows it by the name of its overlay
  [ "$(findmnt -nro SOURCE / | tail -n 1)" = /cow ] || [ -d /run/casper ] || [ -d /run/live ] || [ -d /run/initramfs/live ] || grep -qE '(^| )(boot=(casper|live)|rd\.live\.image)( |$)' /proc/cmdline
}
is_live || { echo @sys-live >&2; exit 1; }
[ -d /sys/firmware/efi ] || { echo @sys-live-efi >&2; exit 1; }
in_use() { lsblk -nro TYPE,MOUNTPOINT "$1" | awk '$2 != "" && $2 != "[SWAP]" || $1 != "disk" && $1 != "part" { r = 1 } END { exit !r }'; }
`

// LiveDisks lists the disks of a PC that runs a live system, without the one it runs from.
func (p PC) LiveDisks(ctx context.Context, password string) ([]LiveDisk, error) {
	out, err := p.root(ctx, password, "as_root sh -c "+Quote(onlyLive+`for d in $(lsblk -dnrpo NAME,TYPE,RO | awk '$2 == "disk" && $3 == 0 && $1 !~ /zram/ { print $1 }'); do
  in_use "$d" || echo "$d $(lsblk -dbnro SIZE "$d") $(lsblk -dno MODEL "$d")"
done`))
	if err != nil {
		return nil, plain(err)
	}
	var list []LiveDisk
	for l := range strings.Lines(out) {
		if f := strings.Fields(l); len(f) >= 2 && number(f[1]) > 0 {
			list = append(list, LiveDisk{Path: f[0], Size: number(f[1]), Model: strings.Join(f[2:], " ")})
		}
	}
	return list, nil
}

var diskPath = regexp.MustCompile(`^/dev/[a-z][a-z0-9]*$`)

// restoreSystem: $1 = backup, $2 = disk, $3 = its size, as it was chosen.
const restoreSystem = onlyLive + `[ -b "$2" ] && [ "$(lsblk -dnro TYPE "$2")" = disk ] && [ "$(blockdev --getsize64 "$2")" = "$3" ] && ! in_use "$2" || { echo @sys-busy >&2; exit 1; }
for x in mkfs.ext4 mkfs.vfat mkswap sfdisk wipefs udevadm; do command -v $x >/dev/null || { echo "$x: not found" >&2; exit 1; }; done
work=$(mktemp -d) || exit 1; t=$work/root; mkdir "$t"
trap 'umount -R "$t" 2>/dev/null; rm -rf --one-file-system "$work"; forget' EXIT
rs dump --no-lock "$1" ` + backupDir + `/plan > "$work/plan" 2>"$work/why" || { cat "$work/why" >&2; exit 1; }
grep -qx table "$work/plan" || { echo @sys-plan >&2; exit 1; }
sed '/^table$/,$d' "$work/plan" > "$work/facts"
sed '1,/^table$/d' "$work/plan" | sed -E 's#^/dev/[^ ]*[^0-9 ]([0-9]+) *:#\1 :#; /^device:/d' > "$work/table"
read -r _ old sector <<X
$(grep '^disk ' "$work/facts")
X
[ "$(blockdev --getss "$2")" = "$sector" ] || { echo @sys-sector >&2; exit 1; }
if [ "$old" != "$3" ]; then # the system partition gets what the others leave
  root=$(awk '$1 == "part" && $5 == "/" { print $2 }' "$work/facts"); used=$(awk '$1 == "part" && $5 == "/" { print $6 }' "$work/facts")
  mib=$((1048576 / sector)); left=$(($3 / sector - 2 * mib))
  while IFS= read -r l; do
    case $l in *' : '*) left=$((left - mib)); [ "${l%% :*}" = "$root" ] || left=$((left - $(printf '%s' "$l" | sed -E 's/.*size= *([0-9]+).*/\1/'))) ;; esac
  done < "$work/table"
  left=$((left / mib * mib))
  [ $((left * sector)) -gt $((used + used / 10 + 536870912)) ] || { echo @sys-small >&2; exit 1; }
  { grep -v ' : ' "$work/table" | grep -vE '^(first|last)-lba:'
    # in the order they had on the disk
    grep ' : ' "$work/table" | sed -E 's/^(.*start= *([0-9]+).*)$/\2 \1/' | sort -n | cut -d' ' -f2- | sed -E 's/start= *[0-9]+, *//; /^'"$root"' :/s/size= *[0-9]+/size='$left'/'
  } > "$work/table.new" && mv "$work/table.new" "$work/table"
fi
sfdisk -q --no-act "$2" < "$work/table" >/dev/null || exit 1 # nothing has been changed so far
for x in $(lsblk -nrpo NAME,MOUNTPOINT "$2" | awk '$2 == "[SWAP]" { print $1 }'); do swapoff "$x" || exit 1; done
echo "The disk $2 is set up again"
for x in $(lsblk -nrpo NAME,TYPE "$2" | awk '$2 == "part" { print $1 }'); do wipefs -qa "$x"; done
wipefs -qa "$2"; sfdisk -q --wipe always --wipe-partitions always "$2" < "$work/table" || exit 1
udevadm settle
part() { for x in /sys/class/block/"${2##*/}"/*/partition; do [ "$(cat "$x")" != "$1" ] || { x=${x%/partition}; echo "/dev/${x##*/}"; }; done; }
while read -r _ n fs uuid m _ label; do
  if [ "$label" = - ]; then label=; else label=$(printf %s "$label" | base64 -d); fi
  dev=$(part "$n" "$2"); [ -b "$dev" ] || { echo "partition $n is missing" >&2; exit 1; }
  case $fs in
  ext4) # an older boot loader does not know the newest features
    mkfs.ext4 -q -F -U "$uuid" -L "$label" -O ^orphan_file,^metadata_csum_seed "$dev" 2>/dev/null || mkfs.ext4 -q -F -U "$uuid" -L "$label" "$dev" ;;
  vfat) mkfs.vfat -i "$(printf %s "$uuid" | tr -d -)" ${label:+-n "$label"} "$dev" >/dev/null ;;
  swap) mkswap -U "$uuid" ${label:+-L "$label"} "$dev" >/dev/null ;;
  esac || exit 1
done <<X
$(grep '^part ' "$work/facts")
X
udevadm settle
while read -r m n; do
  mkdir -p "$t$m" && mount "$(part "$n" "$2")" "$t$m" || exit 1
done <<X
$(awk '$1 == "part" && $5 != "-" { print $5, $2 }' "$work/facts" | sort)
X
echo "@@step 1 1 files" # nearly all of the time goes into this
RESTIC_PROGRESS_FPS=1; export RESTIC_PROGRESS_FPS
{ rs restore --no-lock --json --sparse "$1" --target "$t" 2>"$work/why"; echo $? > "$work/rc"; } | tee "$work/said"
rc=$(cat "$work/rc")
if [ "$rc" != 0 ]; then # single files may fail, but not the connection
  count() { tail -n 1 "$work/said" | grep '"message_type":"summary"' | sed -n 's/.*"'$1'":\([0-9]*\).*/\1/p'; }
  all=$(count total_files); got=$(count files_restored)
  [ $((${got:-0} * 1000)) -ge $((${all:-1} * 999)) ] && [ -e "$t/etc/fstab" ] && [ -d "$t/usr" ] || { echo @sys-broken >&2; tail -n 5 "$work/why" >&2; exit 1; }
fi
for d in proc sys dev run mnt media; do [ -d "$t/$d" ] || install -d -m 755 "$t/$d"; done
for d in tmp var/tmp; do install -d -m 1777 "$t/$d"; done
while read -r _ size f; do
  [ -n "$f" ] || continue
  rm -f "$t$f"; fallocate -l "$size" "$t$f" && chmod 600 "$t$f" && mkswap "$t$f" >/dev/null || echo "$f: no swap file" >&2
done <<X
$(grep '^swapfile ' "$work/facts")
X
# A disk that is no longer there must not keep the PC from starting.
lsblk -nro UUID > "$work/uuids"
awk -v f="$work/uuids" 'BEGIN { while ((getline u < f) > 0) have[u] = 1 }
  /^[^#]/ && NF >= 4 && $1 ~ /^(UUID=|\/dev\/disk\/by-uuid\/)/ && $3 != "swap" { u = $1; gsub(/"|^UUID=|.*\//, "", u); if (!(u in have) && $4 !~ /nofail/) $4 = $4 ",nofail,x-systemd.device-timeout=15s" }
  { print }' "$t/etc/fstab" > "$work/fstab" && cat "$work/fstab" > "$t/etc/fstab"
# A new board knows nothing of this system: it then starts what lies in EFI/BOOT.
read -r _ n m <<X
$(grep '^esp ' "$work/facts")
X
loader=$(sed -n 's/^loader //p' "$work/facts"); e=$t$m/EFI
case $(uname -m) in aarch64) boot=BOOTAA64.EFI ;; *) boot=BOOTX64.EFI ;; esac
if [ -n "$loader" ]; then
  f=$t$m$(printf %s "$loader" | tr '\\' /)
  if [ -f "$f" ] && [ -z "$(find "$e" -ipath "*/boot/$boot" 2>/dev/null)" ]; then
    mkdir -p "$e/BOOT" && cp "$f" "$e/BOOT/$boot"
    for x in "${f%/*}"/grub*.efi "${f%/*}"/mm*.efi; do [ ! -f "$x" ] || cp "$x" "$e/BOOT/"; done
  fi
  id=$(sfdisk --part-uuid "$2" "$n")
  if command -v efibootmgr >/dev/null && ! efibootmgr -v 2>/dev/null | grep -iF -e "$id" | grep -qiF -e "$loader"; then
    efibootmgr -q -c -d "$2" -p "$n" -L "$(sed -n 's/^os //p' "$work/facts")" -l "$loader" 2>/dev/null
  fi
fi
# From now on this PC answers with these keys, so nobody has to trust them blindly.
for k in "$t"/etc/ssh/ssh_host_*_key.pub; do [ ! -f "$k" ] || awk '{ print "@@hostkey", $1, $2; exit }' "$k"; done
sync; umount -R "$t" || exit 1
[ $rc = 0 ] || { echo @sys-partly; tail -n 10 "$work/why"; }
`

// RestoreSystem erases a disk of the PC, which has to run a live system, and brings back
// the system of a backup there. Live hears how it goes.
func (p PC) RestoreSystem(ctx context.Context, password string, repo Repo, snapshot string, disk LiveDisk) (hostKeys []string, err error) {
	if !snapshotID.MatchString(snapshot) || !diskPath.MatchString(disk.Path) {
		return nil, errors.New("invalid backup or disk")
	}
	live, partly := p.Live, false
	var rest []string
	p.Live = func(l string) {
		key, isKey := strings.CutPrefix(l, "@@hostkey ")
		switch {
		case isKey:
			hostKeys = append(hostKeys, key)
		case l == "@sys-partly":
			partly = true
		case partly:
			rest = append(rest, l)
		case live != nil:
			live(l)
		}
	}
	_, err = p.backup(ctx, password, repo, "HG_NEEDS=16\n"+useRestic+restoreSystem, snapshot, disk.Path, strconv.FormatUint(disk.Size, 10))
	if err == nil && partly {
		return hostKeys, errors.New(i18n.T("The PC is back, but not everything could be restored:") + "\n" + strings.Join(rest, "\n"))
	}
	return hostKeys, err
}

// System: is it a backup of the whole PC?
func (s Snapshot) System() bool { return slices.Contains(s.Tags, systemTag) }
