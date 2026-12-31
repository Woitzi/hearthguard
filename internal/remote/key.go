package remote

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

// Hearthguard has an SSH key of its own. ssh does not try it by itself, so every call names it.

// KeyFile is the private key of Hearthguard ("" = no home folder); it may not exist yet.
func KeyFile() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".ssh", "hearthguard_ed25519")
}

// UsualKeys: what ssh tries without being told. PCs that were connected before Hearthguard had
// a key of its own only accept one of these.
var UsualKeys = []string{"id_ed25519", "id_ecdsa", "id_rsa", "id_ed25519_sk", "id_ecdsa_sk"}

// Identity returns the options that make ssh use Hearthguard's key, then the usual ones: with
// -i, ssh leaves those out. Without a key of its own, ssh decides alone.
func Identity() []string {
	own := KeyFile()
	if !isFile(own) {
		return nil
	}
	args := []string{"-i", own}
	for _, name := range UsualKeys {
		if file := filepath.Join(filepath.Dir(own), name); isFile(file) {
			args = append(args, "-i", file)
		}
	}
	if agentKeys() >= maxTries {
		args = append(args, "-o", "IdentitiesOnly=yes")
	}
	return args
}

// maxTries: so many keys a server usually accepts per login (MaxAuthTries). ssh offers all keys
// of the agent before one that is only a file. If they use up the attempts, only the keys named
// here and in ~/.ssh/config may be offered.
const maxTries = 6

func agentKeys() int {
	if os.Getenv("SSH_AUTH_SOCK") == "" {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "ssh-add", "-L").Output() // fails without an agent
	return strings.Count(string(out), "\n")
}

func isFile(name string) bool {
	st, err := os.Stat(name)
	return err == nil && st.Mode().IsRegular()
}

func (p PC) identity() []string {
	if p.onlyOwnKey {
		return []string{"-i", KeyFile(), "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "-o", "ControlPath=none"} // an open connection would say nothing about the key
	}
	return Identity()
}

// StoreKeyScript lets the account that runs it accept the public key.
func StoreKeyScript(key string) string {
	return "k=" + Quote(key) + `
umask 077; mkdir -p ~/.ssh && cd ~/.ssh && touch authorized_keys || exit 1
grep -qxF -e "$k" authorized_keys && exit 0
[ -z "$(tail -c1 authorized_keys)" ] || echo >> authorized_keys
printf "%s\n" "$k" >> authorized_keys || exit 1
command -v restorecon >/dev/null && restorecon -R ~/.ssh; true`
}

// allowRootKey adds the line $1 for root unless the key $2 is there already, perhaps tied to a
// command: then it stays as it is. It is used inside of single quotes.
const allowRootKey = `umask 077; d=~root/.ssh; f=$d/authorized_keys; mkdir -p "$d" && touch "$f" || exit 1
grep -qF -e "$2" "$f" && exit 0
[ -z "$(tail -c1 "$f")" ] || echo >> "$f"
printf "%s\n" "$1" >> "$f" || exit 1
! command -v restorecon >/dev/null || restorecon -R "$d"; true`

// rootLine is the line for root's authorized_keys, blob the key itself in it.
func rootLine(key string) (line, blob string, err error) {
	f := strings.Fields(key)
	if len(f) < 2 {
		return "", "", errors.New(i18n.T("this PC's SSH key is not readable"))
	}
	// restrict: commands only, no forwarding of ports or agents
	return "restrict " + f[0] + " " + f[1] + " " + protocol.RootKeyMark, f[1], nil
}

// ShareKey stores Hearthguard's key on a PC that still knows this one by another key: for the
// admin account and, if root's account is open, there as well. The other key stays.
func (p PC) ShareKey(ctx context.Context, password, key string) error {
	line, blob, err := rootLine(key)
	if err != nil {
		return err
	}
	if _, err := p.run(ctx, StoreKeyScript(key)); err != nil {
		return err
	}
	root := p.Root && p.Admin != "root"
	if root {
		if _, err := p.root(ctx, password, "as_root sh -c '"+allowRootKey+"' sh "+Quote(line)+" "+Quote(blob)); err != nil {
			return err
		}
	}
	p.onlyOwnKey = true
	_, err = p.run(ctx, "true")
	if err == nil && root && !p.RootWorks(ctx) {
		err = ErrNoRootLogin
	}
	if err != nil {
		return fmt.Errorf(i18n.T("the key was stored, but the login still fails: %s"), err)
	}
	return nil
}
