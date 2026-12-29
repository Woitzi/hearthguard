package remote

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// Backups of the home folders with restic (encrypted, only changes are transferred). The PC
// does them by itself every day; this PC only sets that up and reads how it went.

// Repo is where one PC keeps its backups: a folder on a rest-server.
type Repo struct {
	ID             string // of the destination, also the name of the settings on the PC
	Address        string // http(s)://host:port
	User, Password string // of the server
	Folder         string // of the PC
	Key            string // encrypts the backups; without it they are lost
}

var backupID = regexp.MustCompile(`^[a-z0-9]{1,32}$`)

// CheckBackupServer returns the address in the form Repo needs.
func CheckBackupServer(address string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New(i18n.T("The address must look like http://192.168.1.10:8000"))
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// settings for restic as shell variables, base64 in one line.
func (r Repo) settings() (string, error) {
	u, err := url.Parse(r.Address)
	if err != nil {
		return "", err
	}
	if !backupID.MatchString(r.ID) || r.Folder == "" || r.Key == "" || strings.ContainsFunc(r.Key, unicode.IsControl) {
		return "", errors.New("invalid backup settings")
	}
	if r.User != "" {
		u.User = url.UserPassword(r.User, r.Password)
	}
	u = u.JoinPath(r.User, r.Folder) // a user may only write below a folder with their name
	return base64.StdEncoding.EncodeToString([]byte("RESTIC_REPOSITORY=" + Quote("rest:"+u.String()+"/") + "\nRESTIC_PASSWORD=" + Quote(r.Key) + "\n")), nil
}

const (
	backupDir   = "/etc/hearthguard-backup"
	backupState = "/var/lib/hearthguard-backup"
	resticOwn   = "/usr/local/bin/hearthguard-restic"
	// for PCs whose system has no package of it, e.g. Bazzite
	resticURL = "https://github.com/restic/restic/releases/download/v0.20.0/restic_0.20.0_linux_"
)

// findRestic sets restic. Versions before 0.14 cannot read what newer ones write.
const findRestic = `PATH=/usr/sbin:/usr/bin:/sbin:/bin:/usr/local/bin; export PATH
find_restic() {
  restic=$(command -v restic) && "$restic" version 2>/dev/null | grep -qE '^restic (0\.(1[4-9]|[2-9][0-9])|[1-9])' || restic=` + resticOwn + `
}
find_restic
`

// useRestic: every script below gets the settings as the first line of its input.
const useRestic = findRestic + `umask 077
IFS= read -r conf
XDG_CACHE_HOME=/var/cache/hearthguard-backup; export XDG_CACHE_HOME; mkdir -p $XDG_CACHE_HOME
# newer versions of restic keep trying for a quarter of an hour, but somebody is waiting here
exec 3>&2
soon() { timeout 45 "$@"; r=$?; [ $r != 124 ] || { echo @timeout >&3; exit 1; }; return $r; }
load() { set -a; eval "$(printf '%s' "$conf" | base64 -d)"; set +a; }
`

// installRestic ends with an error that backupError knows. The package comes from a unit of
// its own, so that it is not installed halfway if the connection breaks.
var installRestic = detect + `as_root() { "$@"; }
if ! [ -x "$restic" ]; then
  case $pm in
  apt) ( ` + job("sh -c "+Quote("export DEBIAN_FRONTEND=noninteractive; "+apt+"update; "+apt+"--no-remove install restic")) + ` ) ;;
  dnf) ( ` + job("dnf -y install restic") + ` ) ;;
  esac
  find_restic
fi
if ! [ -x "$restic" ]; then
  case $(uname -m) in
  x86_64) arch=amd64 sum=0ccd9fa7885074a24603b051e01bf9bd8b5e45d6a1791e9d9887e9e9372107f7 ;;
  aarch64) arch=arm64 sum=1188daded239bccb5952a01d2ad33e77a0d3dc34f9d9fc1e7fdda618d44938ef ;;
  esac
  tmp=$(mktemp -d) || exit 1
  curl -fsSL --max-time 300 -o "$tmp/r.bz2" ` + resticURL + `$arch.bz2 &&
    [ "$(sha256sum < "$tmp/r.bz2" | cut -d' ' -f1)" = "$sum" ] && bunzip2 "$tmp/r.bz2" && chmod 755 "$tmp/r" && mkdir -p /usr/local/bin && mv "$tmp/r" "$restic"; rc=$?
  rm -rf "$tmp"
  [ $rc = 0 ] || { echo @no-restic >&2; exit 1; }
  ! command -v restorecon >/dev/null || restorecon "$restic"
fi
`

// backupRun is the daily backup: run ID. What it leaves in backupState is all others see.
const backupRun = `#!/bin/sh
# Hearthguard: backs up the home folders, see /etc/systemd/system/hearthguard-backup@.timer
LC_ALL=C.UTF-8 XDG_CACHE_HOME=/var/cache/hearthguard-backup RESTIC_PROGRESS_FPS=0.02
export LC_ALL XDG_CACHE_HOME RESTIC_PROGRESS_FPS
` + findRestic + people + `
state=` + backupState + `/$1
set -a; . "` + backupDir + `/$1/env" || exit 1; set +a
mkdir -p "$XDG_CACHE_HOME" ` + backupState + `; chmod 755 ` + backupState + `
errors=$(mktemp) || exit 1
trap 'rm -f "$errors"' EXIT
# What lies directly in /home, and every home folder, one by one: restic stays on the file
# systems it is given, and a home folder may be one of its own. Other mounts are left out.
base=$(readlink -f /home); dev=$(stat -c %d "$base"); set --
homes=$(people | cut -d: -f6 | while IFS= read -r h; do readlink -e "$h"; done | grep -vx / | sort -u)
for x in "$base"/* "$base"/.[!.]*; do
  case $x in */.hearthguard-restore-*) continue ;; esac
  if [ -L "$x" ] || [ -e "$x" ] && [ "$(stat -c %d "$x")" = "$dev" ] || printf '%s\n' "$homes" | grep -qxF -e "$x"; then set -- "$@" "$x"; fi
done
IFS='
'; set -f
for x in $homes; do [ "${x%/*}" = "$base" ] || set -- "$@" "$x"; done
unset IFS; set +f
[ $# -gt 0 ] || set -- "$base"
value() { printf '%s\n' "$out" | sed -n 's/.*"'$1'":\([0-9]*\).*/\1/p' | head -n 1; }
save() {
  now=$(date +%s)
  {
    echo "try $now"
    case $rc in
    0|3) echo "ok $now"; echo "size $(value total_bytes_processed)"; echo "files $(value total_files_processed)" ;;
    *) grep -E '^(ok|size|files) ' "$state" 2>/dev/null ;;
    esac
    # everybody can read this, so no names of files; those are in the journal
    [ $rc != 3 ] || echo "unread $(grep -c error "$errors")"
    case $rc in 0|3) ;; *) echo "error $(tail -n 5 "$errors" | sed -E 's#(/var)?/home/[^":]*#…#g' | tr '\n\t' '  ' | cut -c1-600)" ;; esac
  } > "$state.new"
  chmod 644 "$state.new" && mv "$state.new" "$state"
}
for wait in 60 300 0; do # just woken up, the network may still be missing
  out=$({ "$restic" backup --json --one-file-system --exclude-caches --exclude-file ` + backupDir + `/exclude -- "$@" 2>"$errors"; echo $?; } | tail -n 2)
  rc=$(printf '%s\n' "$out" | tail -n 1)
  cat "$errors" >&2
  save
  case $rc in 0|3) break ;; esac
  sleep $wait
done
exit 0 # a failure is in the state; a failed service would be reported a second time
`

// can be downloaded again, or was thrown away
const backupExclude = `/**/.cache
/**/.local/share/Trash
/**/.local/share/containers/storage/overlay*
/**/.local/share/baloo
/**/.var/app/*/cache
/**/steamapps/common
/**/steamapps/downloading
/**/steamapps/shadercache
/**/node_modules
`

const backupService = `[Unit]
Description=Hearthguard backup of the home folders (%i)
Wants=network-online.target
After=network-online.target

[Service]
Type=oneshot
Nice=15
IOSchedulingClass=idle
ExecStart=/bin/sh ` + backupDir + `/run %i
`

// Persistent: a PC that is off at that time catches up on it once it runs again.
const backupTimer = `[Unit]
Description=Daily Hearthguard backup (%i)

[Timer]
OnCalendar=daily
RandomizedDelaySec=15min
Persistent=true

[Install]
WantedBy=timers.target
`

// backup runs a root script with the settings of repo; args are $1 and so on.
func (p PC) backup(ctx context.Context, password string, repo Repo, script string, args ...string) (string, error) {
	conf, err := repo.settings()
	if err != nil {
		return "", err
	}
	out, err := p.rootInput(ctx, password, conf, script, args...)
	if err != nil {
		if text := plainError(err.Error()); text != err.Error() {
			err = errors.New(text)
		}
	}
	return out, err
}

// StartBackup sets up the daily backup and starts the first one, which goes on by itself.
func (p PC) StartBackup(ctx context.Context, password string, repo Repo) error {
	_, err := p.backup(ctx, password, repo, useRestic+installRestic+`load
# look first whether it is there: a new one must not cover up a wrong key
if ! soon "$restic" --no-lock cat config >/dev/null 2>&1; then soon "$restic" init >/dev/null || exit 1; fi
d=`+backupDir+`; s=/etc/systemd/system/hearthguard-backup@
mkdir -p $d/"$1" && chmod 755 $d || exit 1 # which destinations there are is no secret, the settings are
printf '%s' "$conf" | base64 -d > $d/"$1"/env &&
printf '%s' "$2" > $d/run && printf '%s' "$3" > $d/exclude &&
printf '%s' "$4" > ${s}.service && printf '%s' "$5" > ${s}.timer && chmod 644 ${s}.service ${s}.timer || exit 1
! command -v restorecon >/dev/null || restorecon -R $d ${s}.service ${s}.timer
systemctl daemon-reload && systemctl -q enable --now "hearthguard-backup@$1.timer" && systemctl start --no-block "hearthguard-backup@$1.service"`,
		repo.ID, backupRun, backupExclude, backupService, backupTimer)
	return err
}

// plainError says in plain words what restic means, if it is one of the usual reasons.
func plainError(text string) string {
	for _, x := range [][2]string{
		{"@no-restic", i18n.T("restic, the program for the backup, could not be downloaded")},
		{"401 Unauthorized", i18n.T("The backup server refused the user or the password.")},
		{"config file already exists", i18n.T("There are backups of this PC on the server already, made with a different key.")},
		{"@timeout", i18n.T("The backup server does not answer at this address.")},
		{"connection refused", i18n.T("The backup server does not answer at this address.")},
		{"no such host", i18n.T("The backup server does not answer at this address.")},
	} {
		if strings.Contains(text, x[0]) {
			return x[1]
		}
	}
	return text
}

// StopBackup ends the daily backup. What has been saved stays on the server.
func (p PC) StopBackup(ctx context.Context, password, id string) error {
	if !backupID.MatchString(id) {
		return errors.New("invalid backup settings")
	}
	_, err := p.root(ctx, password, `as_root sh -c 'd=`+backupDir+`; s=/etc/systemd/system/hearthguard-backup@
if [ -e $s.timer ]; then systemctl -q disable --now "hearthguard-backup@$1.timer"; systemctl stop "hearthguard-backup@$1.service"; fi
rm -rf "$d/$1" "`+backupState+`/$1"
for x in $d/*/env; do [ ! -e "$x" ] || exit 0; done # there is another destination
rm -rf $d `+backupState+` /var/cache/hearthguard-backup; rm -f $s.service $s.timer `+resticOwn+`
systemctl daemon-reload' sh `+id)
	return err
}

// BackupNow starts a backup; its result is in the state later.
func (p PC) BackupNow(ctx context.Context, password, id string) error {
	if !backupID.MatchString(id) {
		return errors.New("invalid backup settings")
	}
	_, err := p.root(ctx, password, "as_root systemctl start --no-block hearthguard-backup@"+id+".service")
	return err
}

// BackupState: how the backups to a destination (ID) are going.
type BackupState struct {
	ID        string
	Tried, OK time.Time // the last attempt, the last success
	Size      uint64    // of all files
	Files     int
	Unread    int // files that could not be read
	Error     string
	Running   bool
}

const backupsScript = `for f in ` + backupDir + `/*/; do [ -e "$f" ] || continue
  f=${f%/}; f=${f##*/}; echo "id $f"; cat ` + backupState + `/"$f" 2>/dev/null
  [ "$(systemctl show -p ActiveState --value "hearthguard-backup@$f.service" 2>/dev/null)" != activating ] || echo "running yes"
done
`

// Backups reads the state; it needs no root.
func (p PC) Backups(ctx context.Context) ([]BackupState, error) {
	s, err := p.read(ctx, "echo @@backups\n"+backupsScript+"echo @@end")
	if err != nil {
		return nil, err
	}
	return parseBackups(s["backups"]), nil
}

func parseBackups(text string) (out []BackupState) {
	at := func(v string) time.Time {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return time.Unix(n, 0)
		}
		return time.Time{}
	}
	for l := range strings.Lines(text) {
		k, v, _ := strings.Cut(strings.TrimSpace(l), " ")
		if k == "id" {
			out = append(out, BackupState{ID: v})
		}
		if len(out) == 0 {
			continue
		}
		switch b := &out[len(out)-1]; k {
		case "try":
			b.Tried = at(v)
		case "ok":
			b.OK = at(v)
		case "size":
			b.Size = number(v)
		case "files":
			b.Files = int(number(v))
		case "unread":
			b.Unread = int(number(v))
		case "error":
			b.Error = plainError(v)
		case "running":
			b.Running = true
		}
	}
	return out
}

// Snapshot is one backup on the server.
type Snapshot struct {
	ID   string    `json:"id"`
	Time time.Time `json:"time"`
}

// Snapshots lists the backups in a repository, the newest first. It may belong to another PC.
func (p PC) Snapshots(ctx context.Context, password string, repo Repo) ([]Snapshot, error) {
	out, err := p.backup(ctx, password, repo, useRestic+installRestic+`load; soon "$restic" snapshots --no-lock --json`)
	if err != nil {
		return nil, err
	}
	var list []Snapshot
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return nil, err
	}
	slices.SortFunc(list, func(a, b Snapshot) int { return b.Time.Compare(a.Time) })
	return list, nil
}

var snapshotID = regexp.MustCompile(`^[0-9a-f]{8,64}$`)

// Restore puts the files of an account into a new folder in its home and returns that
// folder; nothing there is overwritten. file is a file or folder in the home folder, "" =
// everything.
func (p PC) Restore(ctx context.Context, password string, repo Repo, snapshot, account, file string) (string, error) {
	if !snapshotID.MatchString(snapshot) || !existingName.MatchString(account) {
		return "", errors.New("invalid backup or account")
	}
	file = strings.TrimSuffix(path.Clean("/"+strings.TrimSpace(file)), "/") // no way out of the home folder
	if strings.ContainsFunc(file, unicode.IsControl) {
		return "", errors.New(i18n.T("the path contains invalid characters"))
	}
	pattern := regexp.MustCompile(`[\\*?\[]`).ReplaceAllString(file, `\$0`)
	// First into a folder only root can enter: the user could redirect one in their home
	// while root writes to it.
	out, err := p.backup(ctx, password, repo, useRestic+installRestic+`load
home=$(getent passwd "$2" | cut -d: -f6); home=$(readlink -f "$home") && [ -d "$home" ] && [ "$home" != / ] || { echo "$2: no home folder" >&2; exit 1; }
stage=$(mktemp -d "${home%/*}/.hearthguard-restore-XXXXXX") || exit 1
trap 'rm -rf "$stage"' EXIT
trap 'exit 1' HUP INT TERM
in= # where the account was in the backup: atomic systems have /var/home
there=$("$restic" ls --no-lock "$1" "$home" "/home/$2" "/var/home/$2" 2>/dev/null | grep -xF -e "$home" -e "/home/$2" -e "/var/home/$2")
for h in "$home" "/home/$2" "/var/home/$2"; do
  if printf '%s\n' "$there" | grep -qxF -e "$h"; then in=$h; break; fi
done
[ -n "$in" ] || { echo "$6" >&2; exit 1; }
why=$("$restic" restore --no-lock "$1" --target "$stage" --include "$in$4" 2>&1); rc=$?
[ $rc = 0 ] || [ -e "$stage$in$3" ] || { printf '%s\n' "$why" | tail -n 15 >&2; exit 1; }
[ -e "$stage$in$3" ] || [ -L "$stage$in$3" ] || { echo "$7" >&2; exit 1; }
new="$home/$5 $(date '+%Y-%m-%d %H-%M-%S')"
if [ -n "$3" ]; then mkdir "$stage/new" && mv "$stage$in$3" "$stage/new/" && from=$stage/new || exit 1; else from=$stage$in; fi
chown -hR "$2:" "$from" && chmod u+rwx "$from" && [ ! -e "$new" ] && [ ! -L "$new" ] || exit 1
if [ "$(stat -c %d "$from")" = "$(stat -c %d "$home")" ] && ! mountpoint -q "$home"; then
  mv -T "$from" "$new" || exit 1 # only renames, which follows no link
else
  # Another file system, so it has to be copied: with the rights of the account, because it
  # could redirect what root writes there.
  runuser -u "$2" -- mkdir -m 700 "$new" || exit 1
  { tar -C "$from" -cf - . || echo failed > "$stage/failed"; } | runuser -u "$2" -- tar -C "$new" -xpf - && [ ! -e "$stage/failed" ] || exit 1
fi
echo "$new"
[ $rc = 0 ] || printf '%s\n' "$why" | tail -n 5`, snapshot, account, file, pattern, i18n.T("Restored"),
		i18n.T("This backup contains nothing of this account."), i18n.T("This file or folder is not in the backup."))
	if err != nil {
		return "", err
	}
	folder, why, _ := strings.Cut(strings.TrimSpace(out), "\n")
	if why != "" {
		return "", errors.New(i18n.T("Not everything could be restored! What came back is here:") + "\n" + folder + "\n\n" + why)
	}
	return folder, nil
}
