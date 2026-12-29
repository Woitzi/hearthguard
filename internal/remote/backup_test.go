package remote

import (
	"context"
	"encoding/base64"
	"os/exec"
	"strings"
	"testing"
)

func TestCheckBackupServer(t *testing.T) {
	if a, err := CheckBackupServer(" https://nas:8000/x/ "); a != "https://nas:8000/x" || err != nil {
		t.Error(a, err)
	}
	for _, bad := range []string{"", "nas:8000", "sftp://nas/x", "http://u:p@nas", "http://nas/?a", "/srv"} {
		if _, err := CheckBackupServer(bad); err == nil {
			t.Error(bad)
		}
	}
}

func TestBackupSettings(t *testing.T) {
	r := Repo{ID: "abc", Address: "http://nas:8000", User: "me", Password: "p@s/s'$x", Folder: "ssh-1", Key: "k'$(id)"}
	line, err := r.settings()
	b, _ := base64.StdEncoding.DecodeString(line)
	if err != nil || strings.Contains(line, "\n") {
		t.Fatal(line, err)
	}
	out, err := exec.Command("sh", "-c", string(b)+`printf '%s|%s' "$RESTIC_REPOSITORY" "$RESTIC_PASSWORD"`).Output()
	if string(out) != "rest:http://me:p%40s%2Fs%27$x@nas:8000/me/ssh-1/|k'$(id)" || err != nil {
		t.Error(string(out), err)
	}
	for _, id := range []string{"", "../x", "a b"} {
		r.ID = id
		if _, err := r.settings(); err == nil {
			t.Error(id)
		}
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
