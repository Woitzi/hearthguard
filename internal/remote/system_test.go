package remote

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestParseSystemBackup(t *testing.T) {
	b := parseBackups("id abc\ntry 20\nok 20\nsize 5\nrunning yes\nsystem\nsince 7\nwithout /data\nwithout /mnt/x\ntry 30\nok 10\nerror @sys-other\nid def\ntry 1\n")
	if len(b) != 2 || !b[0].Running || b[0].Size != 5 || b[0].Error != "" || b[1].System != nil {
		t.Fatalf("%+v", b)
	}
	if s := b[0].System; s == nil || !s.OK.Equal(time.Unix(10, 0)) || !s.Tried.Equal(time.Unix(30, 0)) || strings.Contains(s.Error, "@") || s.Since.Unix() != 7 || len(s.Without) != 2 {
		t.Errorf("%+v", s)
	}
}

func TestSystemSnapshotName(t *testing.T) {
	s := Snapshot{Tags: []string{systemTag, "before"}}
	if !s.System() || s.Name() != "before" || len(s.Tags) != 2 || (Snapshot{Tags: []string{"x"}}).System() {
		t.Error(s)
	}
}

// Nothing may be erased outside of a live system, whatever is asked for.
func TestRestoreOnlyLive(t *testing.T) {
	for _, x := range []string{restoreSystem, onlyLive} {
		out, err := exec.Command("sh", "-c", "findmnt() { echo ext4; }\nforget() { :; }\n"+x+"echo reached", "sh", "12345678", "/dev/null", "1").CombinedOutput()
		if err == nil || strings.TrimSpace(string(out)) != "@sys-live" {
			t.Error(string(out), err)
		}
	}
	// an installed atomic system has an overlay as well, but no sign of a live system
	out, err := exec.Command("sh", "-c", "findmnt() { echo overlay; }\ngrep() { return 1; }\n"+onlyLive+"echo reached").CombinedOutput()
	if err == nil || strings.TrimSpace(string(out)) != "@sys-live" {
		t.Error(string(out), err)
	}
	// Ubuntu 26.04.1: neither /run/casper nor boot=casper, but its overlay is /cow
	is, _, _ := strings.Cut(onlyLive, "is_live ||")
	for source, want := range map[string]string{"/cow": "live", "overlay": "no"} {
		// the checks for a container are left out, so that the test also runs in one
		sh := "findmnt() { case $2 in FSTYPE) echo overlay ;; *) echo " + source + " ;; esac; }\ngrep() { return 1; }\n" +
			strings.NewReplacer("/run/.containerenv", "/nonexistent", "/.dockerenv", "/nonexistent", "/run/ostree-booted", "/nonexistent").Replace(is) + "is_live && echo live || echo no"
		if out, err := exec.Command("sh", "-c", sh).CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != want {
			t.Error(source, string(out), err)
		}
	}
	if _, err := (PC{}).RestoreSystem(t.Context(), "", Repo{}, "12345678", LiveDisk{Path: "/dev/sda; true"}); err == nil {
		t.Error("strange disk")
	}
}

func TestLatestFiles(t *testing.T) {
	sys, home := Snapshot{Tags: []string{systemTag}}, Snapshot{}
	if LatestFiles(nil) != -1 || LatestFiles([]Snapshot{sys, home, home}) != 1 || LatestFiles([]Snapshot{sys, sys}) != 0 {
		t.Error("wrong backup")
	}
}

// The PC itself is not the backup server.
func TestPlainConnectError(t *testing.T) {
	e := ConnectError("ssh: connect to host x port 22: No route to host")
	if plain(e) != e || plain(errors.New(string(e))).Error() == string(e) {
		t.Error(plain(e))
	}
}

func TestChangedHostKey(t *testing.T) {
	pc := PC{Shell: func(context.Context, string) (string, string, error) {
		return "", "@@@@\n@ WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! @\nHost key verification failed.", exec.Command("sh", "-c", "exit 255").Run()
	}}
	_, err := pc.run(t.Context(), "true")
	if no := ConnectError(""); !errors.As(err, &no) || strings.Contains(err.Error(), "@@") {
		t.Error(err)
	}
}

func TestResticProgress(t *testing.T) {
	p := NewProgress(0)
	p.Line("@@step 1 1 files")
	if p.Line(`{"message_type":"status","percent_done":5e-07}`); p.Percent != 0 { // of a huge PC
		t.Error(p.Percent)
	}
	if p.Line(`{"message_type":"status","seconds_elapsed":3,"percent_done":0.415,"total_files":9}`) || p.Percent != 41 {
		t.Error(p.Percent)
	}
	if p.Line(`{"message_type":"summary","total_files":9}`) || p.Percent != 41 {
		t.Error(p.Percent)
	}
}
