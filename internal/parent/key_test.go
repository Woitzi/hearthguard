package parent

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Woitzi/hearthguard/internal/remote"
)

func TestCreateKey(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if len(publicKeys()) != 0 {
		t.Error("a key out of nothing")
	}
	os.Mkdir(filepath.Join(home, ".ssh"), 0o700)
	const other = "ssh-ed25519 AAAA somebody"
	os.WriteFile(filepath.Join(home, ".ssh/id_rsa.pub"), []byte("broken\n"), 0o600) // is left out
	mine := filepath.Join(home, ".ssh/id_ed25519.pub")
	os.WriteFile(mine, []byte(other+"\n"), 0o600)
	if keys := publicKeys(); len(keys) != 1 || keys[0] != other || OwnKey() != "" { // as before
		t.Error(keys)
	}
	if !AskForKey() || AskForKey() {
		t.Error("the key is offered exactly once")
	}
	key, err := CreateKey(t.Context())
	if err != nil || !strings.HasPrefix(key, "ssh-ed25519 ") || strings.Contains(key, "AAAA somebody") {
		t.Fatal(key, err)
	}
	if st, err := os.Stat(remote.KeyFile()); err != nil || st.Mode().Perm() != 0o600 {
		t.Error(st, err)
	}
	if b, _ := os.ReadFile(mine); string(b) != other+"\n" {
		t.Errorf("%q", b)
	}
	if keys := publicKeys(); len(keys) != 2 || keys[0] != key {
		t.Error(keys)
	}
	if !strings.HasPrefix(KeyFingerprint(key), "SHA256:") {
		t.Error(KeyFingerprint(key))
	}
	os.Remove(remote.KeyFile() + ".pub") // the same key, not a new one
	if again, err := CreateKey(t.Context()); err != nil || strings.Fields(again)[1] != strings.Fields(key)[1] {
		t.Error(again, err)
	}
	os.Remove(remote.KeyFile()) // the public part alone is of no use
	if again, err := CreateKey(t.Context()); err != nil || strings.Fields(again)[1] == strings.Fields(key)[1] {
		t.Error(again, err)
	}
}
