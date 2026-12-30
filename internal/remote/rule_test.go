package remote

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// kleeblatt sets up the rule that Kleeblatt describes; more are further commands.
func kleeblatt(t *testing.T, pc PC, more string) {
	t.Helper()
	out, _, err := pc.Shell(context.Background(), `d=$(command -v sudo); echo "${d%/*}"`)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(strings.TrimSpace(out), "rule"), []byte("apt-get *\nsystemctl reboot\n"+more), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRule(t *testing.T) {
	ctx := context.Background()
	tools := map[string]string{"flatpak": "exit 0", "snap": "exit 0", "apt-cache": "echo htop; echo htop-extra; echo broken", "systemctl": "exit 0",
		"apt-get": `case "$*" in *"install broken"*) echo "E: no space left"; exit 100 ;; *upgrade*) echo "Unpacking openssl" ;; "-s remove needed") echo "Remv desktop [1]" ;; esac`}
	pc, log := local(t, "secret", tools)
	kleeblatt(t, pc, "")
	if err := on(pc, "dnf").InstallApp(ctx, "", App{Package: "htop"}); !errors.Is(err, ErrPassword) || strings.Contains(log(), "apt-get") {
		t.Errorf("used apt on a PC with dnf: %v %s", err, log())
	}
	pc = on(pc, "apt")
	var live []string
	pc.Live = func(l string) { live = append(live, l) }
	err := pc.Update(ctx, "")
	if got := strings.Join(live, "|"); err != nil || !strings.Contains(got, "@@step 1 1 system") || !strings.Contains(got, "Unpacking openssl") {
		t.Errorf("%v %q", err, got)
	}
	pc.Live = nil
	if err := pc.Power(ctx, "", 0, true); err != nil || !strings.HasSuffix(log(), "systemctl reboot\n") || strings.Contains(log(), "systemd-run") {
		t.Errorf("%v %s", err, log())
	}
	if err := pc.Power(ctx, "", 0, false); !errors.Is(err, ErrPassword) {
		t.Errorf("not covered: %v", err)
	}
	if err := pc.Power(ctx, "", 5, true); !errors.Is(err, ErrPassword) {
		t.Errorf("not covered: %v", err)
	}
	if err := pc.InstallApp(ctx, "", App{Package: "htop"}); err != nil || !strings.Contains(log(), "--no-remove install htop\n") {
		t.Errorf("%v %s", err, log())
	}
	if err := pc.InstallApp(ctx, "", App{Package: "hto"}); err == nil || !strings.Contains(err.Error(), "unknown package") {
		t.Error(err)
	}
	if err := pc.InstallApp(ctx, "", App{Package: "broken"}); err == nil || !strings.Contains(err.Error(), "no space left") {
		t.Error(err)
	}
	if err := pc.RemoveApp(ctx, "", App{Package: "htop"}); err != nil || !strings.Contains(log(), "Timeout=60 remove htop\n") {
		t.Errorf("%v %s", err, log())
	}
	if err := pc.RemoveApp(ctx, "", App{Package: "needed"}); err == nil || !strings.Contains(err.Error(), "desktop") {
		t.Error(err)
	}
	if err := pc.InstallApp(ctx, "", App{ID: "org.x.Y", Remote: "flathub"}); !errors.Is(err, ErrPassword) {
		t.Errorf("not covered: %v", err)
	}
	kleeblatt(t, pc, "shutdown *\nsystemctl poweroff\n")
	for _, err := range []error{pc.Power(ctx, "", 5, true), pc.CancelPower(ctx, ""), pc.Power(ctx, "", 0, false)} {
		if err != nil {
			t.Error(err)
		}
	}
	if !strings.HasSuffix(log(), "shutdown -r +5\nshutdown -c\nsystemctl poweroff\n") {
		t.Error(log())
	}
}

// Only a connection that is lost after the attempt counts as a restart.
func TestRuleLostConnection(t *testing.T) {
	for out, ok := range map[string]bool{ruleTried + "\n": true, "": false} {
		pc := PC{Shell: func(_ context.Context, s string) (string, string, error) {
			if strings.Contains(s, "updater power") {
				return "", "", exec.Command("sh", "-c", "exit 95").Run()
			}
			return out, "Connection closed by remote host", exec.Command("sh", "-c", "exit 255").Run()
		}}
		if err := pc.Power(context.Background(), "", 0, true); (err == nil) != ok {
			t.Errorf("%q: %v", out, err)
		}
	}
}

func TestRuleFlatpaksLeft(t *testing.T) {
	ctx := context.Background()
	pc, log := local(t, "secret", map[string]string{"flatpak": `[ "$1" != remote-ls ] || echo Viewer`})
	kleeblatt(t, pc, "")
	pc = on(pc, "apt")
	if err := pc.Update(ctx, ""); !errors.Is(err, ErrPassword) || !strings.Contains(log(), "upgrade --with-new-pkgs") {
		t.Errorf("%v %s", err, log())
	}
	if err := pc.Update(ctx, "secret"); err != nil || !strings.Contains(log(), "flatpak update") {
		t.Errorf("%v %s", err, log())
	}
}
