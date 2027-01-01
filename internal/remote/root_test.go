package remote

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Woitzi/hearthguard/internal/protocol"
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
		return sudo(ctx, strings.Replace(fix.Replace(s), "main() {\n", "main() {\nid() { echo 0; }\n", 1))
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

func TestTakeBack(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	keys := filepath.Join(home, ".ssh/authorized_keys")
	os.Mkdir(filepath.Dir(keys), 0o700)
	const others = "ssh-ed25519 AAAA by hand\nrestrict ssh-ed25519 BBBB hearthguard-root\n"
	const mine = "restrict ssh-ed25519 AAAA hearthguard-root\n"
	for _, root := range []bool{true, false} {
		os.WriteFile(keys, []byte(others+mine), 0o600)
		pc, _ := local(t, "secret", nil)
		pc = rootLogin(pc, home)
		pc.Root = root
		file := func(name string) string {
			out, _ := pc.run(ctx, name)
			return strings.TrimSpace(out)
		}
		if _, err := pc.run(ctx, "echo x > "+protocol.Updater+"; echo x > "+protocol.UpdaterRule+"1000; echo x > "+protocol.UpdaterRule+"1001"); err != nil {
			t.Fatal(err)
		}
		pw, open := "", pc.RootShell
		if !root {
			pc.RootShell = func(context.Context, string) (string, string, error) { return "", "", errors.New("Permission denied") }
			if err := pc.TakeBack(ctx, "", "ssh-ed25519 AAAA me"); !errors.Is(err, ErrPassword) {
				t.Error(err)
			}
			pw = "secret"
		}
		if err := pc.TakeBack(ctx, pw, "ssh-ed25519 AAAA me"); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(keys); string(b) != others {
			t.Errorf("%q", b)
		}
		left := "ls " + protocol.Updater + " " + protocol.UpdaterRule + "* 2>/dev/null | wc -l"
		if n := file(left); n != "2" { // another administrator still uses the helper
			t.Error(n)
		}
		file("rm " + protocol.UpdaterRule + "1001; echo x > " + protocol.UpdaterRule + "1000")
		pc.Root = false
		if err := pc.TakeBack(ctx, "secret", "ssh-ed25519 AAAA me"); err != nil || file(left) != "0" {
			t.Error(err, file(left))
		}
		if err := pc.TakeBack(ctx, "", "ssh-ed25519 AAAA me"); err != nil { // nothing left: no password
			t.Error(err)
		}
		pc.RootShell = open
		os.WriteFile(keys, []byte(others+mine), 0o600) // forgotten that root was open
		if err := pc.TakeBack(ctx, "", "ssh-ed25519 AAAA me"); err != nil {
			t.Error(err)
		}
		if b, _ := os.ReadFile(keys); string(b) != others {
			t.Errorf("%q", b)
		}
		pc.RootShell = func(context.Context, string) (string, string, error) { return "root:0\n", "", nil } // by hand
		if err := pc.TakeBack(ctx, "", "ssh-ed25519 AAAA me"); !errors.Is(err, ErrStillRoot) {
			t.Error(err)
		}
	}
}

// A key that was there before is never removed, and a new one only if root refuses it.
func TestAllowRootRemovesOnlyItsOwn(t *testing.T) {
	const line = "restrict ssh-ed25519 AAAA hearthguard-root\n"
	refused := func(context.Context, string) (string, string, error) {
		return "", "Permission denied (publickey).", exec.Command("sh", "-c", "exit 255").Run()
	}
	down := func(context.Context, string) (string, string, error) {
		return "", "Connection timed out", exec.Command("sh", "-c", "exit 255").Run()
	}
	for _, x := range []struct {
		before, after string
		login         func(context.Context, string) (string, string, error)
		blocked       bool
	}{
		{"x\n" + line, "x\n" + line, refused, true},
		{"x\n" + line, "x\n" + line, down, false},
		{"x\n", "x\n", refused, true},
		{"x\n", "x\n" + line, down, false},
	} {
		home := t.TempDir()
		keys := filepath.Join(home, ".ssh/authorized_keys")
		os.Mkdir(filepath.Dir(keys), 0o700)
		os.WriteFile(keys, []byte(x.before), 0o600)
		pc, _ := local(t, "secret", nil)
		pc = rootLogin(pc, home)
		pc.RootShell = x.login
		if err := pc.AllowRoot(t.Context(), "secret", "ssh-ed25519 AAAA me"); err == nil || errors.Is(err, ErrNoRootLogin) != x.blocked {
			t.Errorf("%q: %v", x.before, err)
		}
		if b, _ := os.ReadFile(keys); string(b) != x.after {
			t.Errorf("%q", b)
		}
	}
}

// The command to paste does the same as Hearthguard with the password.
func TestRootCommand(t *testing.T) {
	home := t.TempDir()
	cmd, err := RootCommand("ssh-ed25519 AAAA me")
	if err != nil || strings.Contains(cmd, "\n") {
		t.Fatalf("%q %v", cmd, err)
	}
	pc, _ := local(t, "", nil)
	for range 2 {
		if _, err := pc.run(t.Context(), strings.NewReplacer("sudo ", "", "~root", home).Replace(cmd)); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".ssh/authorized_keys")); string(b) != "restrict ssh-ed25519 AAAA hearthguard-root\n" {
		t.Errorf("%q", b)
	}
}

// If nobody can tell whether the key still opens root's account, the PC must not simply be forgotten.
func TestTakeBackDuringDisturbance(t *testing.T) {
	pc, _ := local(t, "secret", nil)
	pc.RootShell = func(context.Context, string) (string, string, error) {
		return "", "Connection timed out", exec.Command("sh", "-c", "exit 255").Run()
	}
	if err := pc.TakeBack(t.Context(), "", "ssh-ed25519 AAAA me"); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Errorf("%v", err)
	}
}
