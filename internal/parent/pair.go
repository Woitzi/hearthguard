package parent

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/pair"
)

// Pair connects the PC that shows this code (package pair) and adds it to a group. address
// "" = look for it in the own network. No password is needed: that PC stores the key itself,
// for the admin account and for root.
func (h *Household) Pair(ctx context.Context, code, address, childID string) (string, error) {
	code, ok := pair.ParseCode(code)
	if !ok {
		return "", errors.New(i18n.T("A code has 8 characters, e.g. ABCD-EFGH. The letters I and O and the digits 0 and 1 do not occur."))
	}
	h.mu.Lock()
	h.refresh()
	known := h.child(childID) != nil
	h.mu.Unlock()
	if !known { // before anything is changed on the other PC
		return "", ErrNotFound
	}
	key, err := ensureKey(ctx)
	if err != nil {
		return "", err
	}
	if address = strings.TrimSpace(address); address == "" {
		switch found := pair.Find(ctx); len(found) {
		case 0:
			return "", errors.New(i18n.T("No PC in this network is showing a code. If it is, please enter the address that it shows as well."))
		case 1:
			address = found[0]
		default:
			return "", fmt.Errorf(i18n.T("Several PCs are showing a code. Please enter the address as well: %s"), strings.Join(found, ", "))
		}
	} else if strings.HasPrefix(address, "-") || strings.ContainsAny(address, " @\t\n") {
		return "", errors.New(i18n.T("address missing or invalid (host name or IP only)"))
	}
	own, _ := os.Hostname()
	ans, err := pair.Connect(ctx, address, code, key, own)
	if err != nil {
		return "", err
	}
	host := address
	if _, err := netip.ParseAddr(address); err == nil {
		host = lastingName(ctx, ans.Hostname, ans.Address)
	}
	if err := pinHostKeys(ctx, host, ans.HostKeys); err != nil {
		return "", err
	}
	id, err := h.AddSSHDevice(ctx, host, ans.Account, childID)
	if err != nil {
		return "", fmt.Errorf(i18n.T("The code was right and %s accepts this PC's key now, but the first login failed: %w"), ans.Hostname, err)
	}
	return id, nil
}

func ensureKey(ctx context.Context) (string, error) {
	if key, err := PublicKey(); err == nil {
		return key, nil
	}
	return createKey(ctx)
}

// lastingName: the name in the home network (NAME.local), if it leads to this IP. It stays
// valid when the router hands out another IP. Should it lead to a different PC one day,
// the check of the device ID notices.
func lastingName(ctx context.Context, hostname, ip string) string {
	name, _, _ := strings.Cut(hostname, ".")
	if name == "" || strings.HasPrefix(name, "-") || strings.Trim(strings.ToLower(name), "abcdefghijklmnopqrstuvwxyz0123456789-") != "" || name == "localhost" {
		return ip
	}
	name = strings.ToLower(name) + ".local"
	// getent asks the same services as ssh does
	out, _ := exec.CommandContext(ctx, "getent", "ahostsv4", name).Output()
	if slices.Contains(strings.Fields(string(out)), ip) {
		return name
	}
	return ip
}

// pinHostKeys records the host keys that came with the pairing, so ssh does not have to trust
// the first contact. Older ones for this address are replaced: the code vouches for the new ones.
func pinHostKeys(ctx context.Context, host string, keys []string) error {
	return pinNamed(ctx, host, host, keys)
}

// sshHome is a variable for tests only.
var sshHome = func() string {
	if u, err := user.Current(); err == nil {
		return u.HomeDir
	}
	return ""
}

// knownHostsFile: where ssh looks for the key of this host; the settings of ssh may name another file.
func knownHostsFile(ctx context.Context, host, home string) string {
	// ssh takes the home folder from the user database. With another $HOME (tests), its answer
	// would lead to the real file.
	if home != sshHome() {
		return filepath.Join(home, ".ssh", "known_hosts")
	}
	out, _ := exec.CommandContext(ctx, "ssh", "-G", "--", host).Output()
	for l := range strings.Lines(string(out)) {
		if f := strings.Fields(l); len(f) > 1 && f[0] == "userknownhostsfile" {
			file := f[1]
			if rest, ok := strings.CutPrefix(file, "~/"); ok {
				file = filepath.Join(home, rest)
			}
			if filepath.IsAbs(file) && file != os.DevNull && !strings.Contains(file, "%") {
				return file
			}
		}
	}
	return filepath.Join(home, ".ssh", "known_hosts")
}

// name: what the host is called in known_hosts, e.g. with a port.
func pinNamed(ctx context.Context, host, name string, keys []string) error {
	for _, k := range keys {
		if !pair.IsHostKey(k) {
			return errors.New("invalid host key")
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	file := knownHostsFile(ctx, host, home)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	old, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(old) > 0 { // ssh-keygen also finds names that are stored as a hash
		if out, err := exec.CommandContext(ctx, "ssh-keygen", "-R", name, "-f", file).CombinedOutput(); err != nil {
			return fmt.Errorf("ssh-keygen: %s", strings.TrimSpace(string(out)))
		}
		if old, err = os.ReadFile(file); err != nil {
			return err
		}
	}
	var b strings.Builder
	if len(old) > 0 && old[len(old)-1] != '\n' {
		b.WriteByte('\n')
	}
	for _, k := range keys {
		b.WriteString(name + " " + k + "\n")
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(b.String())
	return errors.Join(err, f.Close())
}
