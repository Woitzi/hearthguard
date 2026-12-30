package remote

import (
	"context"
	"errors"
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

const (
	backupDir   = "/etc/hearthguard-backup"
	backupState = "/var/lib/hearthguard-backup"
)

// backupRun is the daily backup: run ID. What it leaves in backupState is all others see.
const backupRun = `#!/bin/sh
# Hearthguard: backs up the home folders, see /etc/systemd/system/hearthguard-backup@.timer
LC_ALL=C.UTF-8 RESTIC_PROGRESS_FPS=0.5
export LC_ALL RESTIC_PROGRESS_FPS
` + findRestic + unlockOld + savedHomes + systemPlan + `
state=` + backupState + `/$1
set -a; . "` + backupDir + `/$1/env" || exit 1; set +a
HG_CHOICE=$(cat "` + backupDir + `/$1/choice" 2>/dev/null) # may be newer
[ -n "$(people)" ] || : > ` + backupDir + `/with-root
prepare
named=` + backupDir + `/$1/name
mkdir -p ` + backupState + `; chmod 755 ` + backupState + `
progress=/run/hearthguard-progress-$1; frozen=/run/hearthguard-frozen-$1
thaw() {
  [ -e "$frozen" ] || return 0
  while read -r c; do docker unpause "$c" >/dev/null 2>&1; done < "$frozen"
  rm -f "$frozen"
}
clean_up() { thaw; rm -f "$errors" "$errors.2" "$skip" "$log" "$progress" "$progress.new"; }
errors=$(mktemp) && skip=$(mktemp) || exit 1
trap clean_up EXIT; trap 'exit 1' HUP INT TERM
thaw # in case the last one was killed
# what was chosen, see BackupChoice
quoted() { sed 's/[][\\*?]/\\&/g; s/\$/$$/g'; }
chosen() { printf '%s\n' "$HG_CHOICE" | grep -qxF -e "$1"; }
if chosen games; then grep -v '/steamapps/common$' ` + backupDir + `/exclude; else cat ` + backupDir + `/exclude; fi > "$skip"
gone=$(printf '%s\n' "$HG_CHOICE" | sed -n 's/^noaccount //p' | while read -r u; do readlink -e "$(getent passwd "$u" | cut -d: -f6)"; done | grep -vx /)
cut=$gone
[ -z "$gone" ] || printf '%s\n' "$gone" | quoted >> "$skip"
# What lies directly in /home, and every home folder, one by one: restic stays on the file
# systems it is given, and a home folder may be one of its own. Other mounts are left out.
base=$(readlink -f /home); dev=$(stat -c %d "$base"); set --
homes=$(saved | cut -d: -f6 | while IFS= read -r h; do readlink -e "$h"; done | grep -vx / | sort -u)
for x in "$base"/* "$base"/.[!.]*; do
  case $x in */.hearthguard-restore-*) continue ;; esac
  if [ -n "$gone" ] && printf '%s\n' "$gone" | grep -qxF -e "$x"; then continue; fi
  if [ -L "$x" ] || [ -e "$x" ] && [ "$(stat -c %d "$x")" = "$dev" ] || printf '%s\n' "$homes" | grep -qxF -e "$x"; then set -- "$@" "$x"; fi
done
IFS='
'; set -f
for x in $homes; do
  if [ -n "$gone" ] && printf '%s\n' "$gone" | grep -qxF -e "$x"; then continue; fi
  [ "${x%/*}" = "$base" ] || set -- "$@" "$x"
  ! chosen nosettings || printf '%s\n' "$(printf '%s\n' "$x" | quoted)/.*" >> "$skip"
  for k in $(printf '%s\n' "$HG_CHOICE" | sed -n 's/^nofolder //p'); do
    y=$(folder_of "$x" "$k" | cat); [ -z "$y" ] || { cut="$cut
$y"; printf '%s\n' "$y" | quoted >> "$skip"; }
  done
done
# A chosen folder may lie in one that is left out.
left_out() {
  for z in $cut; do case $1/ in "$z"/*) return 0 ;; esac; done
  if chosen nosettings; then for z in $homes; do case $1/ in "$z"/.*) return 0 ;; esac; done; fi
  return 1
}
# Disks in there belong to it. One that is not plugged in any more leaves an empty folder.
missing=0; known=` + backupDir + `/$HG_ID/disks; disks=$(disks); touch "$known"
for x in $(cat "$known"); do printf '%s\n' "$disks" | grep -qxF -e "$x" || missing=$((missing + 1)); done
for x in $(printf '%s\n' "$HG_CHOICE" | sed -n 's/^extra //p'; ! chosen volumes || docker_volumes); do
  if y=$(readlink -e "$x"); then
    set -- "$@" "$y"
    ! left_out "$y" || printf '!%s\n' "$(printf '%s\n' "$y" | quoted)" >> "$skip"
    for m in $disks; do
      case $m/ in "$y"/*) ;; *) continue ;; esac
      [ "$m" = "$y" ] || set -- "$@" "$m"
      grep -qxF -e "$m" "$known" || printf '%s\n' "$m" >> "$known"
    done
  else missing=$((missing + 1)); fi
done
for x in $(printf '%s\n' "$HG_CHOICE" | sed -n 's/^without //p'); do
  { printf '%s\n' "$x"; readlink -e "$x"; } | quoted >> "$skip"
done
unset IFS; set +f
[ $# -gt 0 ] || set -- "$base"
value() { printf '%s\n' "$out" | sed -n 's/.*"'$1'":\([0-9]*\).*/\1/p' | head -n 1; }
save() {
  now=$(date +%s)
  {
    echo "try $now"
    case $rc in
    0|3) echo "ok $now"; echo "size $(value total_bytes_processed)"; echo "files $(value total_files_processed)"
      n=$(value data_added_packed); echo "added $((${n:-$(value data_added)} + ${before:-0}))"
      [ "$part" = system ] || { echo "missing $missing"; [ -z "$loose" ] || echo "loose yes"; } ;;
    *) grep -E '^(ok|size|files|added) ' "$state" 2>/dev/null ;;
    esac
    # everybody can read this, so no names of files; those are in the journal
    [ $rc != 3 ] || echo "unread $(grep -c error "$errors")"
    case $rc in 0|3) ;; *) echo "error $(tail -n 5 "$errors" | sed -E 's#(^|[^:/A-Za-z0-9.])/[^/":][^":]*#\1…#g' | tr '\n\t' '  ' | cut -c1-600)" ;; esac
  } > "$state.new"
  chmod 644 "$state.new" && mv "$state.new" "$state"
}
# follow keeps the last two lines and tells everybody how far it is, without names of files.
follow() {
  a= b=
  while IFS= read -r l; do
    case $l in
    '{"message_type":"status"'*)
      { echo "part $part"; printf '%s\n' "${l%%\"current_files\"*}" | tr '{},' '\n\n\n' | sed -n 's/^"total_bytes":\([0-9]*\)$/total \1/p; s/^"bytes_done":\([0-9]*\)$/done \1/p; s/^"seconds_remaining":\([0-9]*\)$/left \1/p'; } > "$progress.new"
      chmod 644 "$progress.new"; mv "$progress.new" "$progress" ;;
    *) a=$b b=$l ;;
    esac
  done
  rm -f "$progress"
  printf '%s\n%s\n' "$a" "$b"
}
# still: once more while the containers with files in there stand still. It only has to read
# what changed since a moment ago, so they do not stand still for long. Paused, not stopped:
# after a power cut they start again by themselves.
still() {
  chosen freeze && command -v docker >/dev/null || return 0
  if command -v flock >/dev/null; then exec 9>/run/hearthguard-freeze.lock; flock -w 1800 9; fi # there may be a second destination
  for c in $(timeout 60 docker ps -q --filter status=running); do
    docker inspect -f '{{range .Mounts}}{{if .RW}}{{println .Source}}{{end}}{{end}}' "$c" | while IFS= read -r m; do
      m=$(readlink -e "$m") || continue
      for x; do case $m/ in "$x"/*) echo "$c" ;; esac; case $x/ in "$m"/*) echo "$c" ;; esac; done
    done | head -n 1
  done > "$frozen"
  if [ -s "$frozen" ]; then
    while read -r c; do timeout 30 docker pause "$c" >/dev/null 2>&1 || loose=1; done < "$frozen"
    # one of them may be needed for the connection, so not forever
    part=still
    again=$({ timeout 600 "$restic" ${HG_OPTION:+-o "$HG_OPTION"} backup --json --one-file-system --exclude-caches --exclude-file "$skip" ${name:+"--tag=$name"} -- "$@" 2>"$errors.2"; echo $?; } | follow)
    thaw; part=home; rm -f "$log"
    case $(printf '%s\n' "$again" | tail -n 1) in
    0|3) before=$(value data_added_packed); before=${before:-$(value data_added)}
      out=$again; rc=$(printf '%s\n' "$out" | tail -n 1); mv "$errors.2" "$errors" ;;
    *) loose=1; cat "$errors.2" >&2 ;;
    esac
  fi
  rm -f "$frozen"; exec 9>&-
}
attempt() {
  for locked in 1 2 3 4 5 6 7 8 9 10 11 12 13; do # an hour, for the main PC to delete old ones
    out=$({ rs backup --json --one-file-system "$@" 2>"$errors"; echo $?; } | follow)
    rc=$(printf '%s\n' "$out" | tail -n 1)
    grep -q 'already locked' "$errors" && [ $locked != 13 ] || break
    sleep 300; unlock_old >/dev/null 2>&1
  done
}
  name=$(cat "$named" 2>/dev/null)
  part=home loose= before=
  for wait in 60 300 0; do # just woken up, the network may still be missing
    attempt --exclude-caches --exclude-file "$skip" ${name:+"--tag=$name"} -- "$@"
    case $rc in 0|3) still "$@" ;; esac
    cat "$errors" >&2
    save
    case $rc in 0|3) break ;; esac
    sleep $wait
  done
  case $rc in 0|3) # otherwise the next backup gets the name
    last=$name
    [ "$(cat "$named" 2>/dev/null)" != "$name" ] || rm -f "$named"
    # somebody asked for another one in the meantime, maybe with a different choice
    if [ -e "$named" ]; then clean_up; exec /bin/sh "$0" "$HG_ID"; fi ;;
  esac
` + systemRun + `exit 0 # a failure is in the state; a failed service would be reported a second time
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

// installRun defines install_run: every way to set up or start a backup brings the scripts on
// the PC up to date, all together. It needs put from findRestic.
var installRun = `install_run() {
  printf '%s' ` + Quote(backupRun) + ` | put ` + backupDir + `/run 644 &&
  printf '%s' ` + Quote(backupExclude) + ` | put ` + backupDir + `/exclude 644 &&
  printf '%s' ` + Quote(systemExclude) + ` | put ` + backupDir + `/exclude-system 644 || return 1
  ! command -v restorecon >/dev/null || restorecon -R ` + backupDir + `
}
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
	return out, plain(err)
}

// StartBackup sets up the daily backup and starts the first one, which goes on by itself.
func (p PC) StartBackup(ctx context.Context, password string, repo Repo) error {
	_, err := p.backup(ctx, password, repo, useRestic+installRun+`# look first whether it is there: a new one must not cover up a wrong key
why=$(timeout 45 "$restic" ${HG_OPTION:+-o "$HG_OPTION"} --no-lock cat config 2>&1 >/dev/null); rc=$?
[ $rc != 124 ] || { printf '%s\n@timeout\n' "$why" >&2; exit 1; } # it tried again and again, the reason is in there
[ $rc = 0 ] || soon init >/dev/null || exit 1
# Whoever syncs this Nextcloud folder to a PC must not back it up again: restic leaves out
# folders with this file. Only in the folder of this PC, others may contain documents.
[ -z "$HG_REMOTE" ] || printf 'Signature: 8a477f597d28d172789f06886806bc55\n' | timeout 45 "$rclone" rcat "$HG_REMOTE/CACHEDIR.TAG"
d=`+backupDir+`; s=/etc/systemd/system/hearthguard-backup@
mkdir -p $d/"$1" && chmod 755 $d || exit 1 # which destinations there are is no secret, the settings are
printf '%s' "$conf" | base64 -d > $d/"$1"/env &&
install_run && { `+storeChoice+`; } && printf '%s' "$2" > ${s}.service && printf '%s' "$3" > ${s}.timer && chmod 644 ${s}.service ${s}.timer || exit 1
! command -v restorecon >/dev/null || restorecon -R $d ${s}.service ${s}.timer
systemctl daemon-reload && systemctl -q enable --now "hearthguard-backup@$1.timer" && systemctl start --no-block "hearthguard-backup@$1.service"`,
		repo.ID, backupService, backupTimer)
	return err
}

// plainError says in plain words what restic means, if it is one of the usual reasons.
func plainError(text string) string {
	for _, x := range append(systemErrors(), [][2]string{
		{"@no-restic", i18n.T("restic, the program for the backup, could not be downloaded")},
		{"@no-rclone", i18n.T("rclone, the program for the connection to Nextcloud, could not be downloaded")},
		{"@no-ssh", i18n.T("the program ssh is missing on this PC and could not be installed")},
		{"Host key verification failed", i18n.T("The backup server has a different key than before. If that is intended, delete /var/cache/hearthguard-backup/known_hosts on the PC.")},
		{"Permission denied (", i18n.T("The backup server refused the user or the password.")}, // of ssh
		{"NoSuchBucket", i18n.T("This bucket does not exist.")},
		{"InvalidAccessKeyId", i18n.T("The backup server refused the user or the password.")},
		{"SignatureDoesNotMatch", i18n.T("The backup server refused the user or the password.")},
		{"does not match the signature you provided", i18n.T("The backup server refused the user or the password.")},
		{"The specified key does not exist", i18n.T("There is no backup yet.")},
		{"401 Unauthorized", i18n.T("The backup server refused the user or the password.")},
		{"already locked", i18n.T("Something else is working with these backups right now. Please try again later.")},
		{"config file already exists", i18n.T("There are backups of this PC on the server already, made with a different key.")},
		{"@timeout", i18n.T("The backup server does not answer at this address.")},
		{"connection refused", i18n.T("The backup server does not answer at this address.")},
		{"Could not resolve hostname", i18n.T("The backup server does not answer at this address.")},
		{"no such host", i18n.T("The backup server does not answer at this address.")},
		{"Connection refused", i18n.T("The backup server does not answer at this address.")},
		{"Connection timed out", i18n.T("The backup server does not answer at this address.")},
		{"No route to host", i18n.T("The backup server does not answer at this address.")},
		{"unable to start the sftp session", i18n.T("The backup server refused the connection. Please check the user, the password or key, and whether SFTP is allowed there.")},
	}...) {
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
if [ -e $s.timer ]; then systemctl -q disable --now "hearthguard-backup@$1.timer"; systemctl stop "hearthguard-backup@$1.service"; systemctl -q reset-failed "hearthguard-backup@$1.service" 2>/dev/null; fi
rm -rf "$d/$1" "$d/$1.system" "/run/hearthguard-system-$1" "/run/hearthguard-progress-$1" "`+backupState+`/$1" "`+backupState+`/$1.system" "`+backupCache+`/key-$1"
for x in $d/*/env; do [ ! -e "$x" ] || exit 0; done # there is another destination
rm -rf $d `+backupState+` `+backupCache+`; rm -f $s.service $s.timer `+resticOwn+` `+rcloneOwn+`
systemctl daemon-reload' sh `+id)
	return err
}

// CheckBackupName: a name for a backup, "" = none.
func CheckBackupName(name string) (string, error) {
	name = strings.Join(strings.Fields(strings.ReplaceAll(name, ",", " ")), " ") // restic takes a comma for the next name
	if strings.ContainsFunc(name, unicode.IsControl) || len(name) > 100 {
		return "", errors.New(i18n.T("the name is too long or contains invalid characters"))
	}
	return name, nil
}

// BackupNow starts a backup, with a name to find it again if there is one; its result is in
// the state later. A PC that was set up by an older version gets the current script.
func (p PC) BackupNow(ctx context.Context, password, id, name string) error {
	name, err := CheckBackupName(name)
	if err != nil {
		return err
	}
	if !backupID.MatchString(id) {
		return errors.New("invalid backup settings")
	}
	_, err = p.root(ctx, password, "as_root sh -c "+Quote(findRestic+installRun+`d=`+backupDir+`; [ -e "$d/$1/env" ] && install_run || exit 1
[ -z "$2" ] || printf '%s\n' "$2" > "$d/$1/name" || exit 1
systemctl start --no-block "hearthguard-backup@$1.service"`)+" sh "+id+" "+Quote(name))
	return err
}

// BackupState: how the backups to a destination (ID) are going.
type BackupState struct {
	ID        string
	Tried, OK time.Time // the last attempt, the last success
	Size      uint64    // of all files
	Files     int
	Added     uint64 // of that, new on the server
	Unread    int    // files that could not be read
	Missing   int    // chosen folders that are not there
	Loose     bool   // the containers could not be paused
	Error     string
	Running   bool
	Progress  *BackupProgress // while it is running, but not all the time
	// only for the whole PC
	Since   time.Time // switched on
	Without []string  // folders on other disks, they are not saved

	System *BackupState // the same for the whole PC, nil = switched off
}

// BackupProgress: how far a running backup is.
type BackupProgress struct {
	Part        string // "home", "still" = once more with paused containers, "system"
	Total, Done uint64 // bytes, also of what is on the server already
	Left        int    // seconds, 0 = still counting what there is
}

const backupsScript = `for f in ` + backupDir + `/*/; do [ -e "$f" ] || continue
  f=${f%/}; f=${f##*/}; echo "id $f"; cat ` + backupState + `/"$f" 2>/dev/null
  [ "$(systemctl show -p ActiveState --value "hearthguard-backup@$f.service" 2>/dev/null)" != activating ] || { echo "running yes"; cat "/run/hearthguard-progress-$f" 2>/dev/null; }
  # everything after that belongs to it
  [ ! -e ` + backupDir + `/"$f".system ] || { echo system; echo "since $(stat -c %Y ` + backupDir + `/"$f".system)"; cat ` + backupState + `/"$f.system" 2>/dev/null; }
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
		b := &out[len(out)-1]
		if b.System != nil {
			b = b.System
		}
		switch k {
		case "system":
			b.System = &BackupState{ID: b.ID}
		case "try":
			b.Tried = at(v)
		case "ok":
			b.OK = at(v)
		case "size":
			b.Size = number(v)
		case "files":
			b.Files = int(number(v))
		case "added":
			b.Added = number(v)
		case "missing":
			b.Missing = int(number(v))
		case "loose":
			b.Loose = true
		case "part":
			b.Progress = &BackupProgress{Part: v}
		case "total", "done", "left":
			if p := b.Progress; p == nil {
			} else if k == "total" {
				p.Total = number(v)
			} else if k == "done" {
				p.Done = number(v)
			} else {
				p.Left = int(number(v))
			}
		case "unread":
			b.Unread = int(number(v))
		case "error":
			b.Error = plainError(v)
		case "since":
			b.Since = at(v)
		case "without":
			b.Without = append(b.Without, v)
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
	Tags []string  `json:"tags"`
}

// LatestFiles returns the newest backup of the home folders: the one of the whole PC may
// lack those on other disks. If there is only that, it is the newest of them; -1 = none.
func LatestFiles(list []Snapshot) int {
	if i := slices.IndexFunc(list, func(s Snapshot) bool { return !s.System() }); i >= 0 || len(list) == 0 {
		return i
	}
	return 0
}

// Name is the one from BackupNow, or "".
func (s Snapshot) Name() string {
	return strings.Join(slices.DeleteFunc(slices.Clone(s.Tags), func(t string) bool { return t == systemTag }), ", ")
}

// Snapshots lists the backups in a repository, the newest first. It may belong to another PC.
func (p PC) Snapshots(ctx context.Context, password string, repo Repo) ([]Snapshot, error) {
	out, err := p.backup(ctx, password, repo, useRestic+`soon snapshots --no-lock --json`)
	if err != nil {
		return nil, err
	}
	return parseSnapshots(out)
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
	out, err := p.backup(ctx, password, repo, useRestic+`home=$(getent passwd "$2" | cut -d: -f6); home=$(readlink -f "$home") && [ -d "$home" ] && [ "$home" != / ] || { echo "$2: no home folder" >&2; exit 1; }
stage=$(mktemp -d "${home%/*}/.hearthguard-restore-XXXXXX") || exit 1
trap 'rm -rf "$stage"; forget' EXIT
in= # where the account was in the backup: atomic systems have /var/home
there=$(rs ls --no-lock "$1" "$home" "/home/$2" "/var/home/$2" 2>/dev/null | grep -xF -e "$home" -e "/home/$2" -e "/var/home/$2")
for h in "$home" "/home/$2" "/var/home/$2"; do
  if printf '%s\n' "$there" | grep -qxF -e "$h"; then in=$h; break; fi
done
[ -n "$in" ] || { echo "$6" >&2; exit 1; }
why=$(rs restore --no-lock "$1" --target "$stage" --include "$in$4" 2>&1); rc=$?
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
	return restored(out, err)
}

// restored: the new folder is the first line, what follows are errors.
func restored(out string, err error) (string, error) {
	if err != nil {
		return "", err
	}
	folder, why, _ := strings.Cut(strings.TrimSpace(out), "\n")
	if why != "" {
		return "", errors.New(i18n.T("Not everything could be restored! What came back is here:") + "\n" + folder + "\n\n" + why)
	}
	return folder, nil
}
