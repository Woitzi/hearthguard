package remote

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// What a backup contains, see also backupRun.

// BackupChoice changes what is saved. The zero value is the default: all home folders, also
// those of accounts that are added later.
type BackupChoice struct {
	NoAccounts []string `json:"no_accounts,omitempty"`
	NoFolders  []string `json:"no_folders,omitempty"`  // of BackupFolders, in every home folder
	NoSettings bool     `json:"no_settings,omitempty"` // what is hidden there: settings of programs, saved games
	Games      bool     `json:"games,omitempty"`       // installed Steam games, they could be downloaded again
	Extra      []string `json:"extra,omitempty"`       // more folders, e.g. /etc
	Without    []string `json:"without,omitempty"`     // left out in any case
	Volumes    bool     `json:"volumes,omitempty"`     // of Docker
	Freeze     bool     `json:"freeze,omitempty"`      // containers stand still for a moment, for their databases
}

// BackupFolders: the usual folders in a home folder.
var BackupFolders = []string{"documents", "pictures", "videos", "music", "downloads", "desktop"}

// CheckBackupFolder returns a folder that is chosen by hand in the form BackupChoice needs.
func CheckBackupFolder(folder string) (string, error) {
	folder = strings.TrimSpace(folder)
	if !strings.HasPrefix(folder, "/") || strings.ContainsFunc(folder, unicode.IsControl) || len(folder) > 1000 {
		return "", errors.New(i18n.T("Please enter the whole path of the folder, e.g. /srv/data"))
	}
	folder = path.Clean(folder)
	top, _, _ := strings.Cut(folder[1:], "/")
	if slices.Contains([]string{"", "proc", "sys", "dev"}, top) || top == "run" && !strings.HasPrefix(folder, "/run/media/") {
		return "", errors.New(i18n.T("This folder cannot be chosen. For everything, there is \"Save the whole PC as well …\"."))
	}
	return folder, nil
}

// settings for the script on the PC, "" = the default.
func (c BackupChoice) settings() (string, error) {
	var b strings.Builder
	for _, x := range c.NoAccounts {
		if !existingName.MatchString(x) {
			return "", errors.New("invalid account")
		}
		b.WriteString("noaccount " + x + "\n")
	}
	for _, x := range c.NoFolders {
		if !slices.Contains(BackupFolders, x) {
			return "", errors.New("invalid folder")
		}
		b.WriteString("nofolder " + x + "\n")
	}
	for _, l := range []struct {
		name string
		list []string
	}{{"extra ", c.Extra}, {"without ", c.Without}} {
		for _, x := range l.list {
			x, err := CheckBackupFolder(x)
			if err != nil {
				return "", err
			}
			b.WriteString(l.name + x + "\n")
		}
	}
	for name, on := range map[string]bool{"nosettings": c.NoSettings, "games": c.Games, "volumes": c.Volumes, "freeze": c.Freeze} {
		if on {
			b.WriteString(name + "\n")
		}
	}
	return b.String(), nil
}

// savedHomes defines saved: the accounts whose home folders are saved, like people. A server
// often has none but root, who then stays in even if others are added later. folder_of HOME
// KEY prints where a folder of BackupFolders is, disks the mounted ones.
const savedHomes = people + `saved() { { [ -n "$(people)" ] && [ ! -e ` + backupDir + `/with-root ] || grep '^root:' /etc/passwd; people; }; }
disks() { findmnt -nlo TARGET -t ext4,ext3,xfs,btrfs,ntfs3,fuseblk,exfat,vfat,f2fs 2>/dev/null; }
folder_of() { # in a pipe only, it changes IFS
  IFS=' '
  case $2 in
  documents) k=DOCUMENTS names='Documents Dokumente' ;;
  pictures) k=PICTURES names='Pictures Bilder' ;;
  videos) k=VIDEOS names=Videos ;;
  music) k=MUSIC names='Music Musik' ;;
  downloads) k=DOWNLOAD names=Downloads ;;
  desktop) k=DESKTOP names='Desktop Schreibtisch' ;;
  *) return ;;
  esac
  f=$1/.config/user-dirs.dirs; v=
  [ ! -f "$f" ] || v=$(timeout 5 sed -n 's/^XDG_'$k'_DIR="\(.*\)"$/\1/p' "$f" 2>/dev/null | tail -n 1)
  case $v in
  '') for v in $names; do printf '%s\n' "$1/$v"; done ;;
  # the account must not decide about others; restic cuts off spaces at the end
  */..*|*//*|*/.|*/./*|*[[:space:]]) ;;
  '$HOME/'?*) v=${v#??????}; printf '%s\n' "$1/${v%/}" ;;
  esac # the home folder itself = there is none
}
docker_volumes() {
  if r=$(timeout 20 docker info -f '{{.DockerRootDir}}' 2>/dev/null) && [ -n "$r" ]; then echo "$r/volumes"
  elif r=$(timeout 20 podman info -f '{{.Store.VolumePath}}' 2>/dev/null) && [ -n "$r" ]; then echo "$r" # it can pose as docker
  else echo /var/lib/docker/volumes; fi
}
`

// storeChoice writes $HG_CHOICE for the destination $1, after everything else. The disks that
// were there with the old one do not matter any more.
const storeChoice = `rm -f "` + backupDir + `/$1/disks"; printf '%s' "$HG_CHOICE" | put "` + backupDir + `/$1/choice" 600`

// SetBackupChoice changes what the next backups to a destination contain (repo.Choice). It
// returns the folders that are not there. The login stays as it is: a new one is only checked
// by StartBackup.
func (p PC) SetBackupChoice(ctx context.Context, password string, repo Repo) (missing []string, err error) {
	conf, err := repo.settings()
	if err != nil {
		return nil, err
	}
	out, err := p.rootInput(ctx, password, conf, findRestic+installRun+`IFS= read -r conf
d=`+backupDir+`; [ -e "$d/$1/env" ] || { echo "$2" >&2; exit 1; }
unset HG_CHOICE; eval "$(printf '%s' "$conf" | base64 -d | sed -n '/^HG_CHOICE=/,$p')"
install_run && `+storeChoice+` || exit 1
printf '%s\n' "$HG_CHOICE" | sed -n 's/^extra //p' | while IFS= read -r x; do [ -e "$x" ] || printf '%s\n' "$x"; done`,
		repo.ID, i18n.T("The backup is no longer set up on this PC. Please switch it on again."))
	return strings.FieldsFunc(out, func(r rune) bool { return r == '\n' }), plain(err)
}

// BackupSources is what a PC has to save.
type BackupSources struct {
	Accounts []string
	Paths    []string // folders outside of the home folders that are worth it
	Docker   bool
	// by "account NAME", "folder KEY", "path PATH", "settings", "games" and "volumes"; what
	// takes too long to count is missing
	Sizes map[string]uint64
}

const backupSources = savedHomes + `t=$(mktemp -d) || exit 1; trap 'rm -rf "$t"' EXIT
count() { timeout 40 du -x -B1 --apparent-size --exclude='*/.cache' --exclude='*/node_modules' --exclude='*/.local/share/Trash' "$@" 2>/dev/null; }
size() { n=$(count -s "$2" | cut -f1); [ -z "$n" ] || echo "size $n $1"; }
homes() { saved | while IFS=: read -r name _ _ _ _ home _; do
  home=$(readlink -e "$home") && [ "$home" != / ] && printf '%s:%s\n' "$name" "$home"; done; }
homes > "$t/homes"
while IFS=: read -r name home; do
  echo "account $name"
  count -d 1 --exclude='*/steamapps/common' --exclude='*/.var/app/*/cache' "$home" > "$t/home-$name" &
  timeout 40 find "$home" -xdev -maxdepth 9 -type d -path '*/steamapps/common' -prune -print 2>/dev/null > "$t/games-$name" &
done < "$t/homes"
saved | grep -q '^root:' || root=/root
i=0
{ for x in $root /etc /srv /opt /var/www /usr/local; do [ -z "$(ls -A "$x/" 2>/dev/null)" ] || echo "$x"; done
  disks | grep -E '^(/mnt|/media|/run/media|/var/mnt)/'; } | awk '!seen[$0]++' > "$t/paths"
while IFS= read -r x; do
  i=$((i + 1)); echo "path $x"
  size "path $x" "$(readlink -e "$x")" > "$t/path-$i" &
done < "$t/paths"
if command -v docker >/dev/null && timeout 20 docker info >/dev/null 2>&1 && v=$(docker_volumes) && [ -d "$v" ]; then
  echo docker; size volumes "$v" > "$t/path-docker" &
fi
wait
while IFS=: read -r name home; do
  all=$(H=$home awk -F'\t' '$2 == ENVIRON["H"] { print $1 }' "$t/home-$name")
  if [ -n "$all" ]; then
    echo "size $all account $name"
    H=$home/ awk -F'\t' 'index($2, ENVIRON["H"]) == 1 && substr($2, length(ENVIRON["H"]) + 1, 1) == "." { s += $1 } END { printf "size %.0f settings\n", s }' "$t/home-$name"
  fi
  for k in documents pictures videos music downloads desktop; do
    folder_of "$home" $k | while IFS= read -r x; do H=$x awk -F'\t' -v k=$k '$2 == ENVIRON["H"] { print "size", $1, "folder", k }' "$t/home-$name"; done
  done
  while IFS= read -r x; do size games "$x"; done < "$t/games-$name"
done < "$t/homes"
cat "$t"/path-* 2>/dev/null
true`

// BackupSources looks what there is to save, and how much. That may take most of a minute.
func (p PC) BackupSources(ctx context.Context, password string) (BackupSources, error) {
	out, err := p.root(ctx, password, "as_root sh -c "+Quote(backupSources))
	s := BackupSources{Sizes: map[string]uint64{}}
	if err != nil {
		return s, err
	}
	for l := range strings.Lines(out) {
		k, v, _ := strings.Cut(strings.TrimRight(l, "\n"), " ")
		switch k {
		case "account":
			if existingName.MatchString(v) {
				s.Accounts = append(s.Accounts, v)
			}
		case "path":
			if v, err := CheckBackupFolder(v); err == nil {
				s.Paths = append(s.Paths, v)
			}
		case "docker":
			s.Docker = true
		case "size":
			n, of, _ := strings.Cut(v, " ")
			s.Sizes[of] += number(n)
		}
	}
	return s, nil
}

// RestoreFolder puts a file or folder from outside of the home folders into a new folder in
// the home folder of root and returns that. Owners and rights stay as they were.
func (p PC) RestoreFolder(ctx context.Context, password string, repo Repo, snapshot, folder string) (string, error) {
	folder, err := CheckBackupFolder(folder)
	if err != nil {
		return "", err
	}
	if !snapshotID.MatchString(snapshot) {
		return "", errors.New("invalid backup")
	}
	out, err := p.backup(ctx, password, repo, useRestic+`home=$(readlink -e "$(getent passwd root | cut -d: -f6)") && [ "$home" != / ] || exit 1
stage=$(mktemp -d "$home/.hearthguard-restore-XXXXXX") || exit 1
trap 'rm -rf "$stage"; forget' EXIT
real=$(readlink -f "$2"); [ -n "$real" ] || real=$2 # atomic systems have /var/srv
quoted() { printf '%s\n' "$1" | sed 's/[][\\*?]/\\&/g'; }
why=$(rs restore --no-lock "$1" --target "$stage" --include "$(quoted "$2")" --include "$(quoted "$real")" 2>&1); rc=$?
from=$stage$real; [ -e "$from" ] || [ -L "$from" ] || from=$stage$2
[ -e "$from" ] || [ -L "$from" ] || { [ $rc = 0 ] && echo "$4" >&2 || printf '%s\n' "$why" | tail -n 15 >&2; exit 1; }
new="$home/$3 $(date '+%Y-%m-%d %H-%M-%S')"
mkdir -m 700 "$new" && mv "$from" "$new/" || exit 1
echo "$new"
[ $rc = 0 ] || printf '%s\n' "$why" | tail -n 5`, snapshot, folder, i18n.T("Restored"), i18n.T("This file or folder is not in the backup."))
	return restored(out, err)
}
