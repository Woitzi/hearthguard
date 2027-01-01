package parent

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Woitzi/hearthguard/internal/fsutil"
	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// The SSH key with which this PC logs in to the managed ones. Hearthguard has one of its own:
// keys that the user already has may be used elsewhere, or by somebody else, and are never
// handed out.

var errNoKey = errors.New(i18n.T("Hearthguard has no SSH key yet. It can be created in the settings, or with \"hearthguard key\"."))

func readKey(file string) string {
	b, _ := os.ReadFile(file)
	return strings.TrimSpace(string(b))
}

// OwnKey returns the public key of Hearthguard, "" = there is none yet.
func OwnKey() string {
	file := remote.KeyFile()
	if _, err := os.Stat(file); err != nil { // of no use without its private part
		return ""
	}
	return readKey(file + ".pub")
}

// publicKeys: Hearthguard's key and the ones it used before it had one, the best known first.
func publicKeys() (keys []string) {
	if remote.KeyFile() == "" {
		return nil
	}
	if k := OwnKey(); k != "" {
		keys = append(keys, k)
	}
	for _, name := range remote.UsualKeys {
		if k := readKey(filepath.Join(filepath.Dir(remote.KeyFile()), name+".pub")); len(strings.Fields(k)) > 1 {
			keys = append(keys, k)
		}
	}
	return keys
}

var creating sync.Mutex

// CreateKey returns the public key of Hearthguard and creates it the first time. It has no
// passphrase, because Hearthguard also works in the background. Other keys are not touched.
func CreateKey(ctx context.Context) (string, error) {
	creating.Lock()
	defer creating.Unlock()
	if key := OwnKey(); key != "" {
		return key, nil
	}
	file := remote.KeyFile()
	if file == "" {
		return "", errors.New("no home folder")
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return "", err
	}
	if _, err := os.Stat(file); err == nil { // only the public part is missing
		out, err := exec.CommandContext(ctx, "ssh-keygen", "-y", "-P", "", "-f", file).Output()
		if err != nil {
			return "", fmt.Errorf("ssh-keygen: %s: %w", file, err)
		}
		if err := fsutil.WriteFile(file+".pub", out, 0o644); err != nil {
			return "", err
		}
	} else if err := generateKey(ctx, file, "hearthguard"); err != nil {
		return "", err
	}
	if key := OwnKey(); key != "" {
		return key, nil
	}
	return "", errNoKey
}

// AskForKey: whether to offer the key now. That happens once: a PC that is to be managed itself
// needs none, and connecting a PC creates it anyway.
func AskForKey() bool {
	dir, err := os.UserConfigDir()
	if err != nil || OwnKey() != "" {
		return false
	}
	asked := filepath.Join(dir, "hearthguard", "key-asked")
	if _, err := os.Stat(asked); err == nil {
		return false
	}
	return fsutil.WriteFile(asked, nil, 0o600) == nil
}

// generateKey writes a new key without a passphrase to file and file.pub.
func generateKey(ctx context.Context, file, comment string) error {
	out, err := exec.CommandContext(ctx, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", comment, "-f", file).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ssh-keygen: %s", cmp.Or(strings.TrimSpace(string(out)), err.Error()))
	}
	return nil
}

// KeyFingerprint is the short form of a public key, as ssh-keygen shows it.
func KeyFingerprint(key string) string {
	f := strings.Fields(key)
	if len(f) < 2 {
		return ""
	}
	s, _ := fingerprint(f[1])
	return s
}

// ShareKey stores Hearthguard's key on a PC, for the admin account and for root: only then
// nothing there needs a password. Made for ForEach.
func (h *Household) ShareKey(ctx context.Context, id string) (string, error) {
	if !h.isSSH(id) {
		return "", errors.New(i18n.T("This PC has the Hearthguard service. Please set it up once more instead."))
	}
	if h.isLocal(id) {
		return "", remote.ErrLocal
	}
	key, err := CreateKey(ctx)
	if err != nil {
		return "", err
	}
	h.mu.Lock()
	if h.rootTried == nil {
		h.rootTried = map[string]bool{}
	}
	h.rootTried[id] = true // it is done here, and somebody wants to know if it fails
	h.mu.Unlock()
	return i18n.T("knows the key"), h.on(id, func(pc remote.PC, pw string) error {
		open, err := h.noticeRoot(&pc)
		if err != nil {
			return err
		}
		if err := pc.ShareKey(ctx, pw, key); err != nil || open {
			return err
		}
		return h.storeRoot(&pc, id, pw, key) // says so if sudo wants a password
	})
}
