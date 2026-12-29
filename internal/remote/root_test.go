package remote

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rootLogin lets root in as long as the key is stored; home stands in for ~root.
func rootLogin(pc PC, home string) PC {
	sudo := pc.Shell
	fix := strings.NewReplacer("~root", home)
	pc.Shell = func(ctx context.Context, s string) (string, string, error) { return sudo(ctx, fix.Replace(s)) }
	pc.RootShell = func(ctx context.Context, s string) (string, string, error) {
		if b, _ := os.ReadFile(filepath.Join(home, ".ssh/authorized_keys")); !strings.Contains(string(b), "\nrestrict ssh-ed25519 AAAA hearthguard-root\n") {
			return "", "", errors.New("Permission denied")
		}
		return sudo(ctx, strings.Replace(s, "main() {\n", "main() {\nid() { echo 0; }\n", 1))
	}
	return pc
}

func TestRootKey(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	keys := filepath.Join(home, ".ssh/authorized_keys")
	os.Mkdir(filepath.Dir(keys), 0o700)
	os.WriteFile(keys, []byte("ssh-rsa other"), 0o600) // without a newline at the end
	pc, log := local(t, "secret", map[string]string{"apt-cache": "echo nano", "apt-get": `[ "$2" != remove ] || echo "Remv $3"`})
	pc = rootLogin(pc, home)
	if err := pc.AllowRoot(ctx, "wrong", "ssh-ed25519 AAAA me"); !errors.Is(err, ErrWrongPassword) {
		t.Fatal(err)
	}
	for range 2 {
		if err := pc.AllowRoot(ctx, "secret", "ssh-ed25519 AAAA me@home"); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(keys); string(b) != "ssh-rsa other\nrestrict ssh-ed25519 AAAA hearthguard-root\n" {
		t.Errorf("%q", b)
	}
	pc.Root = true
	if err := errors.Join(pc.InstallApp(ctx, "", App{Package: "nano"}), pc.RemoveApp(ctx, "", App{Package: "nano"}), pc.CancelPower(ctx, "")); err != nil {
		t.Errorf("%v %s", err, log())
	}
	os.Remove(keys) // taken back on that PC
	if err := pc.CancelPower(ctx, ""); !errors.Is(err, ErrPassword) {
		t.Error(err)
	}
}

func TestRootLoginOff(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	pc, _ := local(t, "secret", nil)
	pc = rootLogin(pc, home)
	pc.RootShell = func(context.Context, string) (string, string, error) { return "", "", errors.New("Permission denied") }
	if err := pc.AllowRoot(ctx, "secret", "ssh-ed25519 AAAA me"); !errors.Is(err, ErrNoRootLogin) {
		t.Error(err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".ssh/authorized_keys")); strings.Contains(string(b), "AAAA") {
		t.Error("useless key left behind")
	}
}

// Left behind by the service: root may only run its commands.
func TestRootAfterService(t *testing.T) {
	const forced = `command="/usr/local/bin/hearthguard-agent ssh",restrict ssh-ed25519 AAAA parent` + "\n"
	for _, active := range []bool{false, true} {
		home := t.TempDir()
		keys, drop := filepath.Join(home, ".ssh/authorized_keys"), filepath.Join(home, "00.conf")
		os.Mkdir(filepath.Dir(keys), 0o700)
		os.WriteFile(keys, []byte("ssh-rsa other\n"+forced), 0o600)
		os.WriteFile(drop, []byte("PermitRootLogin forced-commands-only\n"), 0o600)
		state := `[ "$2" != is-active ] && [ "$2" != is-enabled ]`
		if active {
			state = "true"
		}
		pc, _ := local(t, "secret", map[string]string{"systemctl": state})
		pc = rootLogin(pc, home)
		shell := pc.Shell
		pc.Shell = func(ctx context.Context, s string) (string, string, error) {
			return shell(ctx, strings.ReplaceAll(s, "/etc/ssh/sshd_config.d/00-hearthguard.conf", drop))
		}
		err := pc.AllowRoot(context.Background(), "secret", "ssh-ed25519 AAAA me")
		b, _ := os.ReadFile(keys)
		_, gone := os.Stat(drop)
		if active && (err == nil || string(b) != "ssh-rsa other\n"+forced || gone != nil) {
			t.Errorf("service in use: %v %q %v", err, b, gone)
		}
		if !active && (err != nil || string(b) != "ssh-rsa other\nrestrict ssh-ed25519 AAAA hearthguard-root\n" || gone == nil) {
			t.Errorf("service off: %v %q", err, b)
		}
	}
}
