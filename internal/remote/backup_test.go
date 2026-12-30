package remote

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestCheckBackupServer(t *testing.T) {
	for _, x := range [][3]string{
		{KindREST, " https://nas:8000/x/ ", "https://nas:8000/x"},
		{KindSFTP, "u1.your-storagebox.de", "sftp://u1.your-storagebox.de:23"},
		{KindSFTP, "sftp://nas:22/", "sftp://nas:22"},
		{KindNextcloud, "cloud.example.org/nc/index.php/apps/files", "https://cloud.example.org/nc"},
		{KindNextcloud, "https://login.example.org/login", "https://login.example.org"},
		{KindNextcloud, "https://apps.example.org/loginx/", "https://apps.example.org/loginx"},
		{KindNextcloud, "http://nas/remote.php/dav/files/me/", "http://nas"},
		{KindS3, "s3.example.org", "https://s3.example.org"},
	} {
		if a, err := CheckBackupServer(x[0], x[1]); a != x[2] || err != nil {
			t.Error(x, a, err)
		}
		if a, err := CheckBackupServer(x[0], x[2]); a != x[2] || err != nil { // stays as it is
			t.Error(x, a, err)
		}
	}
	for _, bad := range [][2]string{{"", ""}, {"", "nas:8000"}, {"", "sftp://nas/x"}, {"", "http://u:p@nas"}, {"", "http://nas/?a"}, {"", "/srv"},
		{KindSFTP, "-oProxyCommand=x"}, {KindSFTP, "a b"}, {KindSFTP, "u@nas"}, {KindSFTP, ""}, {KindNextcloud, ""}, {KindS3, "ftp://x"}} {
		if a, err := CheckBackupServer(bad[0], bad[1]); err == nil {
			t.Error(bad, a)
		}
	}
}

func TestCheckBackupPath(t *testing.T) {
	for _, x := range [][3]string{{KindSFTP, "/srv/b/", "/srv/b"}, {KindNextcloud, "/Meine Dateien/hg", "Meine Dateien/hg"}, {KindS3, "eimer", "eimer"}, {KindREST, "x", ""}} {
		if p, err := CheckBackupPath(x[0], x[1]); p != x[2] || err != nil {
			t.Error(x, p, err)
		}
	}
	for _, bad := range []string{"", "/", "a/../b", "a//b", "a\nb", "a:b"} {
		if p, err := CheckBackupPath(KindNextcloud, bad); err == nil {
			t.Error(bad, p)
		}
	}
}

func TestBackupSettings(t *testing.T) {
	show := func(r Repo, vars string) string {
		t.Helper()
		line, err := r.settings()
		b, _ := base64.StdEncoding.DecodeString(line)
		if err != nil || strings.Contains(line, "\n") {
			t.Fatal(line, err)
		}
		out, err := exec.Command("sh", "-c", string(b)+`printf '%s|' `+vars).Output()
		if err != nil {
			t.Error(err)
		}
		return string(out)
	}
	r := Repo{ID: "abc", Address: "http://nas:8000", User: "me", Password: "p@s/s'$x", Folder: "ssh-1", Key: "k'$(id)"}
	if s := show(r, `"$RESTIC_REPOSITORY" "$RESTIC_PASSWORD"`); s != "rest:http://me:p%40s%2Fs%27$x@nas:8000/me/ssh-1/|k'$(id)|" {
		t.Error(s)
	}
	if r.Location() != "rest:http://me@nas:8000/me/ssh-1/" {
		t.Error(r.Location())
	}
	r.Kind, r.Address, r.Path = KindSFTP, "sftp://box:23", "back ups"
	if s := show(r, `"$RESTIC_REPOSITORY" "$HG_SSH_PASSWORD" "$HG_OPTION"`); !strings.HasPrefix(s, "sftp://me@box:23/back%20ups/ssh-1|p@s/s'$x|sftp.command=ssh ") || !strings.HasSuffix(s, " -l me -p 23 -o PubkeyAuthentication=no box -s sftp|") {
		t.Error(s)
	}
	r.Path, r.SSHKey, r.Password = "/srv", "line 1\nline 2", ""
	if s := show(r, `"$RESTIC_REPOSITORY" "$HG_SSH_KEY" "$HG_SSH_PASSWORD"`); s != "sftp://me@box:23//srv/ssh-1|line 1\nline 2||" {
		t.Error(s)
	}
	r.User = "-oProxyCommand=x"
	if _, err := r.settings(); err == nil {
		t.Error("option as user")
	}
	r.Kind, r.Address, r.Path, r.User, r.Password = KindNextcloud, "https://c/nc", "hg", "a b", "x"
	if s := show(r, `"$RESTIC_REPOSITORY" "$RCLONE_CONFIG_HG_URL" "$HG_REMOTE"`); s != "rclone:HG:hg/ssh-1|https://c/nc/remote.php/dav/files/a%20b/|HG:hg/ssh-1|" {
		t.Error(s)
	}
	r.Kind, r.Path = KindS3, "eimer/x"
	if s := show(r, `"$RESTIC_REPOSITORY" "$AWS_ACCESS_KEY_ID" "$AWS_SECRET_ACCESS_KEY"`); s != "s3:https://c/nc/eimer/x/ssh-1|a b|x|" {
		t.Error(s)
	}
	for _, id := range []string{"", "../x", "a b"} {
		r.ID = id
		if _, err := r.settings(); err == nil {
			t.Error(id)
		}
	}
}

func TestBackupName(t *testing.T) {
	if n, err := CheckBackupName("  before, the  move "); n != "before the move" || err != nil {
		t.Error(n, err)
	}
	if _, err := CheckBackupName("a\x00b"); err == nil {
		t.Error("control character")
	}
}

func TestParseBackups(t *testing.T) {
	b := parseBackups("id abc\ntry 200\nok 100\nsize 5\nfiles 2\nerror no route to host\nunread 3\nid x\nrunning yes\n")
	if len(b) != 2 || b[0].Tried.Unix() != 200 || b[0].OK.Unix() != 100 || b[0].Size != 5 || b[0].Files != 2 || b[0].Unread != 3 || b[0].Error != "no route to host" || b[0].Running || !b[1].Running || !b[1].OK.IsZero() {
		t.Errorf("%+v", b)
	}
}

func TestRestoreRefuses(t *testing.T) {
	pc, log := local(t, "", nil)
	r := Repo{ID: "abc", Address: "http://nas", User: "me", Folder: "x", Key: "k"}
	for _, x := range [][3]string{{"latest; id", "mia", ""}, {"0123abcd", "-x", ""}, {"0123abcd", "mia", "a\nb"}} {
		if _, err := pc.Restore(context.Background(), "", r, x[0], x[1], x[2]); err == nil {
			t.Error(x)
		}
	}
	if log() != "" {
		t.Error(log())
	}
}

// Only locks that nobody renews any more may go, whatever the name of the PC is.
func TestUnlockOld(t *testing.T) {
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, x := range []struct{ locks, a, b, want string }{
		{"", "", "", ""},
		{a, "1 minute ago", "", ""},
		{a, "2 hours ago", "", "unlock"},
		{a + " " + b, "2 hours ago", "1 minute ago", ""},
		{a, "", "", ""}, // gone meanwhile
	} {
		out, err := exec.Command("sh", "-c", unlockOld+`rs() {
  case "$1 $2 $3" in
  "list locks "*) printf '%s\n' `+x.locks+` ;;
  "cat lock `+a+`") at='`+x.a+`' ;;
  "cat lock `+b+`") at='`+x.b+`' ;;
  *) echo "$1" ;;
  esac
  [ "$1" != cat ] || [ -z "$at" ] || printf '{\n  "time": "%s",\n  "exclusive": true\n}\n' "$(date -d "$at" +%Y-%m-%dT%H:%M:%S.%N%:z)"
}
unlock_old`).CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != x.want {
			t.Errorf("%+v: %s %v", x, out, err)
		}
	}
}

func TestParseBackupProgress(t *testing.T) {
	b := parseBackups("id abc\nadded 7\nmissing 2\nloose yes\nrunning yes\npart still\ntotal 1000\ndone 400\nleft 90\nid x\ntotal 5\n")
	if len(b) != 2 || b[0].Progress == nil || *b[0].Progress != (BackupProgress{"still", 1000, 400, 90}) || b[0].Added != 7 || b[0].Missing != 2 || !b[0].Loose || b[1].Progress != nil {
		t.Errorf("%+v", b)
	}
}

func TestBackupChoice(t *testing.T) {
	if s, err := (BackupChoice{}).settings(); s != "" || err != nil {
		t.Error(s, err)
	}
	s, err := BackupChoice{NoAccounts: []string{"mia"}, NoFolders: []string{"videos"}, Extra: []string{"/srv/a b/"}, Games: true}.settings()
	if err != nil || s != "noaccount mia\nnofolder videos\nextra /srv/a b\ngames\n" {
		t.Errorf("%q %v", s, err)
	}
	for _, c := range []BackupChoice{{NoAccounts: []string{"a b"}}, {NoFolders: []string{"x"}}, {Extra: []string{"/x\ngames"}}, {Without: []string{"/"}}, {Extra: []string{"/srv/../proc/1"}}, {Extra: []string{"srv"}}, {Extra: []string{"/run/x"}}} {
		if _, err := c.settings(); err == nil {
			t.Error(c)
		}
	}
}

// What an account writes into its own settings must not leave out files of others.
func TestFolderOf(t *testing.T) {
	home := t.TempDir()
	os.Mkdir(home+"/.config", 0o700)
	for _, x := range [][2]string{
		{"", home + "/Documents\n" + home + "/Dokumente\n"},
		{`XDG_DOCUMENTS_DIR="$HOME/Meine Texte/"`, home + "/Meine Texte\n"},
		{`XDG_DOCUMENTS_DIR="$HOME/"`, ""},
		{`XDG_DOCUMENTS_DIR="$HOME/../tom"`, ""},
		{`XDG_DOCUMENTS_DIR="$HOME/.. "`, ""},
		{"XDG_DOCUMENTS_DIR=\"$HOME/..\u00a0\"", ""},
		{`XDG_DOCUMENTS_DIR="$HOME/ "`, ""},
		{`XDG_DOCUMENTS_DIR="$HOME/."`, ""},
		{`XDG_DOCUMENTS_DIR="$HOME//"`, ""},
		{`XDG_DOCUMENTS_DIR="/home/tom"`, ""},
		{`XDG_DOCUMENTS_DIR="$HOME/$(id)"`, home + "/$(id)\n"},
	} {
		os.WriteFile(home+"/.config/user-dirs.dirs", []byte(x[0]+"\n"), 0o600)
		out, err := exec.Command("sh", "-c", savedHomes+`folder_of "$1" documents | cat`, "sh", home).CombinedOutput()
		if err != nil || string(out) != x[1] {
			t.Errorf("%s: %q %v", x[0], out, err)
		}
	}
}
