package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Woitzi/hearthguard/internal/protocol"
)

// With the service, a main PC only gets its commands: the full rights it had before end.
func TestAddAuthorizedKey(t *testing.T) {
	file := filepath.Join(t.TempDir(), "authorized_keys")
	os.WriteFile(file, []byte("ssh-rsa BBBB by hand\nrestrict ssh-ed25519 OLD "+protocol.RootKeyMark+"\nssh-ed25519 AAAA me"), 0o600)
	for range 2 {
		if err := addAuthorizedKey(file, "ssh-ed25519 AAAA"); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(file); string(b) != "ssh-rsa BBBB by hand\n"+forcedPrefix+"ssh-ed25519 AAAA hearthguard-parent\n" {
		t.Errorf("%q", b)
	}
}
