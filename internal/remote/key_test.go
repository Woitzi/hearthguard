package remote

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
		if want := old + "\nssh-ed25519 AAAA hearthguard\n"; string(b) != want { // root's file has the key already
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
