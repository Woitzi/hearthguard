package parent

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/pair"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// HostKeyError: this PC has never talked to that one, so somebody has to compare the
// fingerprint of its SSH key before a password goes there. Otherwise another device in the
// network could pretend to be it and get the password.
type HostKeyError struct {
	Host        string
	Fingerprint string // as ssh-keygen shows it
	Command     string // shows it on the other PC

	trust func(ctx context.Context) error
}

func (e *HostKeyError) Error() string {
	return fmt.Sprintf(i18n.T("The SSH key of %s has not been confirmed. No password was sent."), e.Host)
}

// Question asks for the comparison.
func (e *HostKeyError) Question() string {
	return fmt.Sprintf(i18n.T("This is the first contact with %s. So that no other device can pretend to be that PC and get the password, please compare the fingerprint of its SSH key:\n\n%s\n\nThis command in a terminal there shows the right one:\n\n%s\n\nAre both the same?"),
		e.Host, e.Fingerprint, e.Command)
}

// Trust remembers the key. The next attempt then only accepts this one.
func (e *HostKeyError) Trust(ctx context.Context) error { return e.trust(ctx) }

// strictHost makes ssh refuse hosts it does not know, before it logs in there.
var strictHost = []string{"-o", "StrictHostKeyChecking=yes"}

// isUnknownHost: did ssh refuse for that reason? A key that has changed is something else.
func isUnknownHost(output string) bool {
	return strings.Contains(output, "host key is known for") && !isChangedHost(output)
}

func isChangedHost(output string) bool {
	return strings.Contains(output, "HOST IDENTIFICATION HAS CHANGED")
}

// unknownHost fetches the key of the host without logging in. ssh does that itself, so its
// settings (port, alias …) apply. save stores the confirmed key: name as in known_hosts.
func unknownHost(ctx context.Context, host, admin string, save func(ctx context.Context, host, name, key string) error) error {
	dir, err := os.MkdirTemp("", "hearthguard-host-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "known_hosts")
	args := append([]string{"-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "-o", "ControlPath=none", "-o", "StrictHostKeyChecking=accept-new",
		"-o", "HashKnownHosts=no", "-o", "CheckHostIP=no", "-o", "PreferredAuthentications=none", "-l", admin}, remote.KnownHostsOptions(file)...)
	out, err := exec.CommandContext(ctx, "ssh", append(args, "--", host, "true")...).CombinedOutput() // is refused after the key was exchanged
	b, _ := os.ReadFile(file)
	f := strings.Fields(string(b))
	if len(f) < 3 || !pair.IsHostKey(f[1]+" "+f[2]) {
		if err == nil {
			err = errors.New("no host key")
		}
		return errors.New(cmp.Or(strings.TrimSpace(string(out)), err.Error()))
	}
	print, err := fingerprint(f[2])
	if err != nil {
		return err
	}
	kind := strings.TrimPrefix(f[1], "ssh-")
	if strings.HasPrefix(kind, "ecdsa-") {
		kind = "ecdsa"
	}
	return &HostKeyError{Host: host, Fingerprint: print, Command: "ssh-keygen -lf /etc/ssh/ssh_host_" + kind + "_key.pub",
		trust: func(ctx context.Context) error { return save(ctx, host, f[0], f[1]+" "+f[2]) }}
}

func fingerprint(key string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:]), nil
}

// pinned: keys that pinHost has just stored, by host and key: asked for once more, ssh does not find them.
var pinned sync.Map

// pinHost remembers a confirmed key for good.
func pinHost(ctx context.Context, host, name, key string) error {
	if _, again := pinned.LoadAndDelete(host + " " + key); again { // the next attempt writes again
		return fmt.Errorf(i18n.T("The key of %s was confirmed, but ssh does not find it. Please check the setting UserKnownHostsFile in ~/.ssh/config."), host)
	}
	err := pinNamed(ctx, host, name, []string{key})
	if err == nil {
		pinned.Store(host+" "+key, true)
	}
	return err
}

// liveKeys: confirmed keys of live systems, by address. They are new after every start of the
// stick, so they do not belong into known_hosts.
var liveKeys sync.Map
