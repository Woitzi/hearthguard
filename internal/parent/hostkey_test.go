package parent

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Woitzi/hearthguard/internal/remote"
)

const testHostKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIB4n1oM8s0m6zQFZr6u2YwJ7mXr2p2x0M0p5m0bq5m0b"

// fakeSSH knows no host until its key is in ~/.ssh/known_hosts or in the file it is given.
func fakeSSH(t *testing.T) (log string) {
	home, bin := t.TempDir(), t.TempDir()
	log = filepath.Join(bin, "log")
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	os.Mkdir(filepath.Join(home, ".ssh"), 0o700)
	os.WriteFile(filepath.Join(home, ".ssh/id_ed25519.pub"), []byte("ssh-ed25519 AAAA me\n"), 0o600)
	script := `#!/bin/sh
[ "$1" != -G ] || { cat "$HOME/settings" 2>/dev/null; exit; }
known=$HOME/.ssh/known_hosts
for a; do case $a in UserKnownHostsFile=*) known=${a#*=} ;; esac; done
case "$*" in
*StrictHostKeyChecking=accept-new*) echo "[kid]:22 ` + testHostKey + `" > "$known"; echo "Permission denied (publickey)." >&2; exit 255 ;;
*StrictHostKeyChecking=yes*) ;;
*) echo "not strict" >&2; exit 1 ;;
esac
if [ -e "$HOME/changed" ] && [ -s "$known" ]; then rm "$HOME/changed"; echo "WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!" >&2; exit 255; fi
grep -q AAAAC3 "$known" 2>/dev/null || { echo "No ED25519 host key is known for kid and you have requested strict checking." >&2; exit 255; }
echo in >> ` + log + "\nfor a; do last=$a; done; echo \"$last\" >> " + log + ".cmd\n"
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return log
}

func TestFirstContact(t *testing.T) {
	log := fakeSSH(t)
	ctx := t.Context()
	agent := filepath.Join(t.TempDir(), "agent")
	os.WriteFile(agent, []byte("x"), 0o600)
	setUp := func() error {
		_, err := Install(ctx, InstallOptions{Host: "kid", Admin: "boss", ChildUser: "mia", Password: "secret", Agent: agent})
		return err
	}
	var host *HostKeyError
	if err := setUp(); !errors.As(err, &host) {
		t.Fatal(err)
	}
	if err := EnsureAccess(ctx, "kid", "boss"); !errors.As(err, &host) {
		t.Fatal(err)
	}
	if _, err := os.Stat(log); err == nil {
		t.Fatal("logged in before the key was confirmed")
	}
	if host.Host != "kid" || !strings.HasPrefix(host.Fingerprint, "SHA256:") || host.Command != "ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub" {
		t.Errorf("%+v", host)
	}
	defer pinned.Clear()
	home, _ := os.UserHomeDir()
	old := sshHome
	sshHome = func() string { return home }
	defer func() { sshHome = old }()
	os.WriteFile(filepath.Join(home, "settings"), []byte("port 22\nuserknownhostsfile ~/.ssh/other ~/.ssh/more\n"), 0o600)
	if err := host.Trust(ctx); err != nil {
		t.Fatal(err)
	}
	if err := host.Trust(ctx); err == nil { // this ssh does not look there: do not ask forever
		t.Error("no end")
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".ssh/other")); string(b) != "[kid]:22 "+testHostKey+"\n" {
		t.Errorf("%q", b)
	}
	os.Rename(filepath.Join(home, ".ssh/other"), filepath.Join(home, ".ssh/known_hosts"))
	if err := EnsureAccess(ctx, "kid", "boss"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(log + ".cmd"); !strings.Contains(string(b), remoteCommand("("+remote.StoreKeyScript(OwnKey())+"\n); true")) { // the other key let it in
		t.Errorf("own key not stored: %s", b)
	}
	if err := setUp(); err != nil {
		t.Error(err)
	}
}

func TestFirstContactLive(t *testing.T) {
	fakeSSH(t)
	defer liveKeys.Clear()
	ctx := t.Context()
	connect := func() error {
		l, err := ConnectLive(ctx, "kid", "ubuntu", "", "")
		if err == nil {
			l.Close()
		}
		return err
	}
	var host *HostKeyError
	if err := connect(); !errors.As(err, &host) {
		t.Fatal(err)
	}
	if err := host.Trust(ctx); err != nil {
		t.Fatal(err)
	}
	if err := connect(); err != nil {
		t.Error(err)
	}
	home, _ := os.UserHomeDir()
	if _, err := os.Stat(filepath.Join(home, ".ssh/known_hosts")); err == nil {
		t.Error("a live system is not remembered for good")
	}
	os.WriteFile(filepath.Join(home, "changed"), nil, 0o600) // the stick was started again
	if err := connect(); !errors.As(err, &host) {
		t.Error(err)
	}
}

// Hearthguard never wants the password of a new PC: it says how to store the key there.
func TestEnsureAccessRefused(t *testing.T) {
	log := fakeSSH(t)
	script := "#!/bin/sh\necho x >> " + log + "\necho 'boss@kid: Permission denied (publickey,password).' >&2\nexit 255\n"
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ssh, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	err = EnsureAccess(t.Context(), "kid", "boss")
	want, cmdErr := StoreKeyCommand(t.Context(), "kid", "boss")
	if cmdErr != nil || !strings.HasPrefix(want, "ssh-copy-id -i ") || !strings.HasSuffix(want, "hearthguard_ed25519.pub' 'boss@kid'") {
		t.Errorf("%q %v", want, cmdErr)
	}
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("%v", err)
	}
	if b, _ := os.ReadFile(log); string(b) != "x\n" {
		t.Errorf("tried more than once: %q", b)
	}
	if _, err := StoreKeyCommand(t.Context(), "-oProxyCommand=x", "boss"); err == nil {
		t.Error("bad address")
	}
}
