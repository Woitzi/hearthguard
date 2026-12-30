package remote

import (
	"encoding/base64"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// The kinds of places for backups. On a rest-server with --append-only the PCs can only add
// backups; on the others whoever has root on a PC can also delete them.
const (
	KindREST      = ""     // rest-server, the server of restic
	KindSFTP      = "sftp" // any SSH server, e.g. a Hetzner Storage Box
	KindNextcloud = "nextcloud"
	KindS3        = "s3" // cloud storage like Amazon S3
)

var Kinds = []string{KindREST, KindSFTP, KindNextcloud, KindS3}

// Repo is where one PC keeps its backups.
type Repo struct {
	ID             string // of the destination, also the name of the settings on the PC
	Kind           string
	Address        string // as CheckBackupServer returns it
	Path           string // folder on the server; S3: bucket, may be followed by a folder
	User, Password string // of the server; S3: the two parts of the access key
	SSHKey         string // SFTP without a password: the private key
	Folder         string // of the PC
	Key            string // encrypts the backups; without it they are lost
	Choice         BackupChoice
}

var (
	backupID   = regexp.MustCompile(`^[a-z0-9]{1,32}$`)
	sftpServer = regexp.MustCompile(`^(?:sftp://)?([A-Za-z0-9][A-Za-z0-9._-]*)(:[0-9]{1,5})?/?$`)
	// they become part of the command that restic starts
	sftpUser   = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._@+-]*$`)
	backupPath = regexp.MustCompile(`^/?[\pL\pN._ -]+(/[\pL\pN._ -]+)*$`)
)

// CheckBackupServer returns the address in the form Repo needs.
func CheckBackupServer(kind, address string) (string, error) {
	address = strings.TrimSpace(address)
	example := "http://192.168.1.10:8000"
	switch kind {
	case KindSFTP:
		if m := sftpServer.FindStringSubmatch(address); m != nil {
			if m[2] == "" && strings.HasSuffix(m[1], ".your-storagebox.de") {
				m[2] = ":23" // on port 22 a Storage Box only knows other key formats
			}
			return "sftp://" + m[1] + m[2], nil
		}
		return "", errors.New(i18n.T("The address must look like this:") + " u12345.your-storagebox.de")
	case KindNextcloud:
		example = "https://cloud.example.org"
	case KindS3:
		example = "https://fsn1.your-objectstorage.com"
	}
	if kind != KindREST && !strings.Contains(address, "://") {
		address = "https://" + address
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New(i18n.T("The address must look like this:") + " " + example)
	}
	if kind == KindNextcloud { // may be copied from the browser
		parts := strings.Split(u.Path, "/")
		if i := slices.IndexFunc(parts, func(p string) bool { return slices.Contains([]string{"remote.php", "index.php", "apps", "login"}, p) }); i >= 0 {
			u.Path, u.RawPath = strings.Join(parts[:i], "/"), ""
		}
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// CheckBackupPath returns the folder on the server in the form Repo needs.
func CheckBackupPath(kind, path string) (string, error) {
	path = strings.TrimSpace(path)
	if kind != KindSFTP { // only there it matters where it starts
		path = strings.TrimLeft(path, "/")
	}
	path = strings.TrimRight(path, "/")
	switch {
	case kind == KindREST:
		return "", nil // always the one with the name of the user
	case !backupPath.MatchString(path) || slices.ContainsFunc(strings.Split(path, "/"), func(s string) bool { return s == "." || s == ".." }):
		return "", errors.New(i18n.T("The folder may only contain letters, digits, spaces and . _ - /"))
	}
	return path, nil
}

// CheckBackupUser: what is needed to log in.
func CheckBackupUser(kind, user string) error {
	if user == "" || strings.ContainsFunc(user, unicode.IsControl) || kind == KindREST && strings.ContainsAny(user, "/:") || kind == KindSFTP && !sftpUser.MatchString(user) {
		return errors.New(i18n.T("The user is missing or contains invalid characters."))
	}
	return nil
}

const (
	backupCache = "/var/cache/hearthguard-backup"
	// restic starts ssh for SFTP. The first connection stores the key of the server.
	sftpCommand = "ssh -F /dev/null -o ConnectTimeout=20 -o ServerAliveInterval=30 -o StrictHostKeyChecking=accept-new" +
		" -o UserKnownHostsFile=" + backupCache + "/known_hosts -o NumberOfPasswordPrompts=1"
)

// Location is the repository as restic wants it, without a password.
func (r Repo) Location() string {
	folder := strings.TrimPrefix(r.Path+"/"+r.Folder, "/")
	switch r.Kind {
	case KindSFTP:
		if strings.HasPrefix(r.Path, "/") {
			folder = "/" + folder // without it, the path starts in the home folder of the user
		}
		return "sftp://" + r.User + "@" + strings.TrimPrefix(r.Address, "sftp://") + "/" + (&url.URL{Path: folder}).EscapedPath()
	case KindNextcloud:
		return "rclone:HG:" + folder
	case KindS3:
		return "s3:" + r.Address + "/" + folder
	}
	return r.rest(url.User(r.User))
}

// login is Location with the password, for a rest-server.
func (r Repo) login() string { return r.rest(url.UserPassword(r.User, r.Password)) }

func (r Repo) rest(login *url.Userinfo) string {
	u, err := url.Parse(r.Address)
	if err != nil {
		return ""
	}
	if r.User != "" {
		u.User = login
	}
	return "rest:" + u.JoinPath(r.User, r.Folder).String() + "/" // a user may only write below a folder with their name
}

// settings for restic as shell variables, base64 in one line. HG_… are for the scripts.
func (r Repo) settings() (string, error) {
	if !backupID.MatchString(r.ID) || r.Folder == "" || r.Key == "" || strings.ContainsFunc(r.Key+r.User+r.Password, unicode.IsControl) {
		return "", errors.New("invalid backup settings")
	}
	if _, err := CheckBackupServer(r.Kind, r.Address); err != nil {
		return "", err
	}
	if r.Kind != KindREST {
		if _, err := CheckBackupPath(r.Kind, r.Path); err != nil {
			return "", err
		}
	}
	vars := [][2]string{{"HG_ID", r.ID}, {"RESTIC_PASSWORD", r.Key}, {"RESTIC_REPOSITORY", r.Location()}}
	set := func(name, value string) { vars = append(vars, [2]string{name, value}) }
	switch r.Kind {
	case KindREST:
		set("RESTIC_REPOSITORY", r.login())
	case KindSFTP:
		if err := CheckBackupUser(r.Kind, r.User); err != nil {
			return "", err
		}
		host, port, _ := strings.Cut(strings.TrimPrefix(r.Address, "sftp://"), ":")
		cmd := sftpCommand + " -l " + r.User
		if port != "" {
			cmd += " -p " + port
		}
		if r.SSHKey != "" {
			cmd += " -o IdentitiesOnly=yes -o BatchMode=yes -i " + backupCache + "/key-" + r.ID
			set("HG_SSH_KEY", r.SSHKey)
		} else {
			cmd += " -o PubkeyAuthentication=no"
			set("HG_SSH_PASSWORD", r.Password)
			set("SSH_ASKPASS", backupCache+"/askpass")
			set("SSH_ASKPASS_REQUIRE", "force")
			set("DISPLAY", ":0") // before OpenSSH 8.4 it asks the program only with this
		}
		set("HG_TOOL", "ssh")
		set("HG_OPTION", "sftp.command="+cmd+" "+host+" -s sftp")
	case KindNextcloud:
		u, err := url.Parse(r.Address)
		if err != nil {
			return "", err
		}
		set("HG_TOOL", "rclone")
		set("HG_REMOTE", "HG:"+r.Path+"/"+r.Folder)
		set("HG_PASS", r.Password)
		set("RCLONE_CONFIG", "/dev/null")
		set("RCLONE_CONFIG_HG_TYPE", "webdav")
		set("RCLONE_CONFIG_HG_VENDOR", "nextcloud")
		set("RCLONE_CONFIG_HG_URL", u.JoinPath("remote.php/dav/files", url.PathEscape(r.User)).String()+"/")
		set("RCLONE_CONFIG_HG_USER", r.User)
	case KindS3:
		set("AWS_ACCESS_KEY_ID", r.User)
		set("AWS_SECRET_ACCESS_KEY", r.Password)
	default:
		return "", errors.New("unknown kind of backup destination")
	}
	choice, err := r.Choice.settings()
	if err != nil {
		return "", err
	}
	if choice != "" {
		set("HG_CHOICE", choice) // the last one, see SetBackupChoice
	}
	var b strings.Builder
	for _, v := range vars {
		b.WriteString(v[0] + "=" + Quote(v[1]) + "\n")
	}
	return base64.StdEncoding.EncodeToString([]byte(b.String())), nil
}

const (
	resticOwn = "/usr/local/bin/hearthguard-restic"
	rcloneOwn = "/usr/local/bin/hearthguard-rclone"
	// for PCs whose system has no package of them, e.g. Bazzite
	resticURL = "https://github.com/restic/restic/releases/download/v0.20.0/restic_0.20.0_linux_"
	rcloneURL = "https://downloads.rclone.org/v1.76.1/rclone-v1.76.1-linux-"
)

// findRestic sets restic and rclone, prepare what they need for the kind of destination, and
// rs runs restic. Versions of restic before 0.14 cannot read what newer ones write; HG_NEEDS
// asks for a newer one.
const findRestic = `PATH=/usr/sbin:/usr/bin:/sbin:/bin:/usr/local/bin; export PATH
umask 077
XDG_CACHE_HOME=` + backupCache + `; export XDG_CACHE_HOME; mkdir -p $XDG_CACHE_HOME && chmod 700 $XDG_CACHE_HOME
find_tools() {
  restic=$(command -v restic) && v=$("$restic" version 2>/dev/null | sed -nE 's/^restic 0\.([0-9]+).*/\1/p; s/^restic [1-9].*/99/p') && [ "${v:-0}" -ge "${HG_NEEDS:-14}" ] || restic=` + resticOwn + `
  rclone=$(command -v rclone) || rclone=` + rcloneOwn + `
}
find_tools
log=$XDG_CACHE_HOME/ssh-$$
put() { cat > "$1.$$" && chmod "$2" "$1.$$" && mv "$1.$$" "$1"; }
prepare() {
  case $HG_TOOL in
  ssh) # restic sometimes loses what ssh says, so ssh writes it to a file
    HG_OPTION="sftp.command=ssh -E $log ${HG_OPTION#sftp.command=ssh }"
    if [ -n "$HG_SSH_KEY" ]; then printf '%s\n' "$HG_SSH_KEY" | put "$XDG_CACHE_HOME/key-$HG_ID" 600; else rm -f "$XDG_CACHE_HOME/key-$HG_ID"; fi
    [ -z "$SSH_ASKPASS" ] || printf '#!/bin/sh\nprintf "%%s\\n" "$HG_SSH_PASSWORD"\n' | put "$SSH_ASKPASS" 700 ;;
  rclone)
    HG_OPTION=rclone.program=$rclone
    RCLONE_CONFIG_HG_PASS=$(printf %s "$HG_PASS" | "$rclone" obscure -); export RCLONE_CONFIG_HG_PASS ;;
  esac
}
said() { r=$?; [ $r = 0 ] || [ ! -s "$log" ] || cat "$log" >&2; rm -f "$log"; return $r; }
rs() { "$restic" ${HG_OPTION:+-o "$HG_OPTION"} "$@"; said; }
`

// unlockOld removes the locks that a power cut left behind. restic renews those of a running
// program every few minutes. "restic unlock" alone goes by the name of the PC and the process,
// so it would also remove the lock of another PC with the same name.
const unlockOld = `unlock_old() {
  old=
  for l in $(rs list locks --no-lock -q 2>/dev/null | grep -xE '[0-9a-f]{64}'); do
    t=$(rs cat lock "$l" --no-lock 2>/dev/null | sed -n 's/.*"time": *"\([^"]*\)".*/\1/p')
    [ -n "$t" ] && t=$(date -d "$t" +%s) && [ $(($(date +%s) - t)) -gt 2400 ] || return 0
    old=1
  done
  [ -z "$old" ] || rs unlock
}
`

// useRestic: every script below gets the settings as the first line of its input.
var useRestic = findRestic + `IFS= read -r conf
set -a; eval "$(printf '%s' "$conf" | base64 -d)"; set +a
# newer versions of restic keep trying for a quarter of an hour, but somebody is waiting here
exec 3>&2
soon() { timeout 45 "$restic" ${HG_OPTION:+-o "$HG_OPTION"} "$@"; said; r=$?; [ $r != 124 ] || { echo @timeout >&3; exit 1; }; return $r; }
# a PC that only looks at the backups of another one does not keep the key for the server
forget() { rm -f "$log"; [ -e "` + backupDir + `/$HG_ID/env" ] || rm -f "$XDG_CACHE_HOME/key-$HG_ID"; }
trap forget EXIT
trap 'exit 1' HUP INT TERM PIPE
` + installTools + `prepare
`

// packages installs with the package manager, without one it does nothing. In a unit of its
// own, so that it is not installed halfway if the connection breaks.
func packages(deb, rpm string) string {
	return `case $pm in
apt) ( ` + job("sh -c "+Quote("export DEBIAN_FRONTEND=noninteractive; "+apt+"update; "+apt+"--no-remove install "+deb)) + ` ) ;;
dnf) ( ` + job("dnf -y install "+rpm) + ` ) ;;
esac
find_tools
`
}

const (
	fetchTool = `fetch() { # URL, file, amd64 sum, arm64 sum, name; leaves the file in $tmp
  case $(uname -m) in x86_64) arch=amd64 sum=$3 ;; aarch64) arch=arm64 sum=$4 ;; esac
  tmp=$(mktemp -d) || exit 1
  curl -fsSL --max-time 300 -o "$tmp/f" "$1$arch$2" && [ "$(sha256sum < "$tmp/f" | cut -d' ' -f1)" = "$sum" ]
}
`
	// leaves the program in $tmp/p
	fetchRestic = `  fetch ` + resticURL + ` .bz2 0ccd9fa7885074a24603b051e01bf9bd8b5e45d6a1791e9d9887e9e9372107f7 1188daded239bccb5952a01d2ad33e77a0d3dc34f9d9fc1e7fdda618d44938ef &&
    bunzip2 -c "$tmp/f" > "$tmp/p"
`
)

// installTools ends with an error that plainError knows.
var installTools = detect + `as_root() { "$@"; }
` + fetchTool + `own() { # program in $tmp, where it goes
  [ -s "$1" ] && mkdir -p /usr/local/bin && chmod 755 "$1" && mv "$1" "$2" && { ! command -v restorecon >/dev/null || restorecon "$2"; }; r=$?
  rm -rf "$tmp"; return $r
}
if ! [ -x "$restic" ]; then
` + packages("restic", "restic") + `fi
if ! [ -x "$restic" ]; then
  command -v curl >/dev/null || {
` + packages("curl", "curl") + `  }
` + fetchRestic + `  own "$tmp/p" "$restic" || { echo @no-restic >&2; exit 1; }
fi
if [ "$HG_TOOL" = ssh ] && ! command -v ssh >/dev/null; then
` + packages("openssh-client", "openssh-clients") + `  command -v ssh >/dev/null || { echo @no-ssh >&2; exit 1; }
fi
if [ "$HG_TOOL" = rclone ] && ! [ -x "$rclone" ]; then
` + packages("rclone", "rclone") + `fi
if [ "$HG_TOOL" = rclone ] && ! [ -x "$rclone" ]; then
  if fetch ` + rcloneURL + ` .zip 76e009a1d5d9325eeec3f9e0f6140c48f7b06a8cc66cec4d8ce8f1024ffa6c31 3eef4b7ed3f71f9d8c37ab63939caafb35f61441819bb91c53b4ce5c1181c698; then
    if command -v unzip >/dev/null; then unzip -q "$tmp/f" -d "$tmp/x"
    elif command -v bsdtar >/dev/null; then mkdir "$tmp/x" && bsdtar -xf "$tmp/f" -C "$tmp/x"
    else python3 -I -m zipfile -e "$tmp/f" "$tmp/x"; fi
    mv "$tmp"/x/*/rclone "$tmp/p"
  fi
  own "$tmp/p" "$rclone" || { echo @no-rclone >&2; exit 1; }
fi
`
