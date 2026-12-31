package remote

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestIdentity(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SSH_AUTH_SOCK", "")
	dir := filepath.Join(home, ".ssh")
	os.Mkdir(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "id_rsa"), nil, 0o600)
	if got := Identity(); got != nil { // ssh finds its own ones
		t.Error(got)
	}
	os.WriteFile(KeyFile(), nil, 0o600)
	// PCs that were connected earlier only know the other key
	if got := Identity(); !slices.Equal(got, []string{"-i", KeyFile(), "-i", filepath.Join(dir, "id_rsa")}) {
		t.Error(got)
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("SSH_AUTH_SOCK", "x")
	for n, only := range map[string]bool{"5": false, "6": true} { // with six, the server would never see ours
		os.WriteFile(filepath.Join(bin, "ssh-add"), []byte("#!/bin/sh\nseq "+n+"\n"), 0o755)
		if got := Identity(); slices.Contains(got, "IdentitiesOnly=yes") != only {
			t.Error(n, got)
		}
	}
	if got := Through("hub", "boss", "laptop", "10.70.1.2"); !strings.Contains(got[len(got)-1], "'-i' '"+KeyFile()+"'") {
		t.Error(got)
	}
}

func TestShareKey(t *testing.T) {
	home := t.TempDir()
	keys := filepath.Join(home, ".ssh/authorized_keys")
	os.Mkdir(filepath.Dir(keys), 0o700)
	const old = "ssh-ed25519 OLD me\nrestrict ssh-ed25519 OLD hearthguard-root"
	const root = "restrict ssh-ed25519 AAAA hearthguard-root\n"
	for _, open := range []bool{true, false} {
		os.WriteFile(keys, []byte(old), 0o600) // without a newline at the end
		pc, _ := local(t, "secret", nil)
		pc = rootLogin(pc, home)
		pc.RootShell, pc.Root = pc.Shell, open
		// the scripts of both accounts write to the same file here
		shell := pc.Shell
		pc.Shell = func(ctx context.Context, s string) (string, string, error) {
			return shell(ctx, strings.ReplaceAll(s, "~/.ssh", home+"/.ssh"))
		}
		pc.RootShell = func(ctx context.Context, s string) (string, string, error) {
			return pc.Shell(ctx, strings.Replace(s, "main() {\n", "main() {\nid() { echo 0; }\n", 1))
		}
		for range 2 {
			if err := pc.ShareKey(t.Context(), "", "ssh-ed25519 AAAA hearthguard"); err != nil {
				t.Fatal(err)
			}
		}
		b, _ := os.ReadFile(keys)
		want := old + "\n"
		if open { // first, so that a PC that gets in at all has everything
			want += root
		}
		if want += "ssh-ed25519 AAAA hearthguard\n"; string(b) != want {
			t.Errorf("%v %q", open, b)
		}
		os.WriteFile(keys, []byte(old+"\n"+root), 0o600)
		if err := pc.TakeBack(t.Context(), "secret", "ssh-ed25519 AAAA hearthguard", "ssh-ed25519 OLD me"); err != nil && !errors.Is(err, ErrStillRoot) {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(keys); string(b) != "ssh-ed25519 OLD me\n" {
			t.Errorf("%q", b)
		}
	}
}

func TestOtherMainPC(t *testing.T) {
	home := t.TempDir()
	keys := filepath.Join(home, ".ssh/authorized_keys")
	const old, key = "ssh-ed25519 OLD me\n", "ssh-ed25519 A+/b hearthguard"
	sleep, err := os.ReadFile("/usr/bin/sleep")
	if err != nil {
		t.Skip(err)
	}
	bin := filepath.Join(home, "sshd-test")
	os.WriteFile(bin, sleep, 0o755)
	for _, open := range []bool{true, false} {
		// a connection with this key and one with another
		theirs, other := exec.Command(bin, "60"), exec.Command(bin, "60")
		if theirs.Start() != nil || other.Start() != nil {
			t.Skip("does not run here")
		}
		defer other.Process.Kill()
		defer theirs.Process.Kill()
		sum := sha256.Sum256([]byte{0x03, 0xef, 0xdb})
		line := "echo 'Dec 29 16:00 pc sshd-session[%d]: Accepted publickey for root from 10.0.0.1 port 1 ssh2: ED25519 SHA256:%s'\n"
		os.RemoveAll(filepath.Dir(keys))
		pc, _ := local(t, "secret", map[string]string{"journalctl": fmt.Sprintf(line, theirs.Process.Pid, base64.RawStdEncoding.EncodeToString(sum[:])) +
			fmt.Sprintf(line, other.Process.Pid, "abc")})
		pc = rootLogin(pc, home)
		shell := pc.Shell
		pc.Shell = func(ctx context.Context, s string) (string, string, error) {
			return shell(ctx, strings.ReplaceAll(s, "~/.ssh", home+"/admin"))
		}
		pc.RootShell, pc.Root = func(ctx context.Context, s string) (string, string, error) {
			return shell(ctx, strings.Replace(s, "main() {\n", "main() {\nid() { echo 0; }\n", 1))
		}, open
		admin := filepath.Join(home, "admin/authorized_keys")
		os.RemoveAll(filepath.Dir(admin))
		if err := pc.DropKey(t.Context(), "secret", key); err != nil { // no files yet
			t.Fatal(err)
		}
		ended := make(chan error, 1)
		go func() { ended <- theirs.Wait() }()
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Error("its connection goes on")
		}
		if err := other.Process.Signal(syscall.Signal(0)); err != nil {
			t.Error("another connection was ended", err)
		}
		os.Mkdir(filepath.Dir(admin), 0o700)
		os.WriteFile(admin, []byte(old), 0o600)
		for range 2 {
			if err := pc.AllowKey(t.Context(), "", key); err != nil {
				t.Fatal(err)
			}
		}
		if b, _ := os.ReadFile(admin); string(b) != old+key+"\n" {
			t.Errorf("%q", b)
		}
		want := ""
		if open {
			want = "restrict ssh-ed25519 A+/b hearthguard-root\n"
		}
		if b, _ := os.ReadFile(keys); string(b) != want {
			t.Errorf("%v %q", open, b)
		}
		if err := pc.DropKey(t.Context(), "secret", key); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(admin); string(b) != old {
			t.Errorf("%q", b)
		}
		if b, _ := os.ReadFile(keys); len(b) > 0 {
			t.Errorf("%q", b)
		}
	}
}
