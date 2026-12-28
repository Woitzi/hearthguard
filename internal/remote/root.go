package remote

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

// With the main PC's key accepted for root, no action needs a password. The rights then
// belong to that key: whoever only gets into the admin account there gains nothing.

// ErrNoRootLogin: the key was stored for root, but the SSH server does not let root in.
var ErrNoRootLogin = errors.New(i18n.T("the SSH server there does not allow root to log in with a key"))

// ErrKeyLeft: root access could not be confirmed, and the key could not be removed either.
var ErrKeyLeft = errors.New(i18n.T("This PC's key may have stayed in root's account there, although logging in with it did not work. To remove it, run this on that PC:"))

// asRootUser is the same PC with root's login.
func (p PC) asRootUser() PC {
	p.Admin, p.Shell = "root", p.RootShell
	return p
}

// rootWorks: does the key open root's account? The answer is checked exactly, because a key
// may be tied to a fixed command there (Hearthguard service).
func (p PC) rootWorks(ctx context.Context) bool {
	p.Live = nil
	out, err := p.asRootUser().run(ctx, "echo root:$(id -u)")
	return err == nil && out == "root:0\n"
}

// RootWorks: does root there accept this PC's key already?
func (p PC) RootWorks(ctx context.Context) bool {
	return (p.Shell == nil || p.RootShell != nil) && p.rootWorks(ctx)
}

// AllowRoot stores the public key for root. If root cannot log in with it nevertheless, it
// is removed again.
func (p PC) AllowRoot(ctx context.Context, password, key string) error {
	f := strings.Fields(key)
	if len(f) < 2 {
		return errors.New(i18n.T("this PC's SSH key is not readable"))
	}
	p.Root = false // sudo has to do this
	// restrict: commands only, no forwarding of ports or agents
	line := "restrict " + f[0] + " " + f[1] + " " + protocol.RootKeyMark
	_, err := p.root(ctx, password, `as_root sh -c 'umask 077; d=~root/.ssh; f=$d/authorized_keys; mkdir -p "$d" && touch "$f" || exit 1
grep -qF -e "$2" "$f" && exit 0 # already there, perhaps tied to a command: stays as it is
[ -z "$(tail -c1 "$f")" ] || echo >> "$f"
printf "%s\n" "$1" >> "$f" || exit 1
! command -v restorecon >/dev/null || restorecon -R "$d"; true' sh `+Quote(line)+" "+Quote(f[1]))
	if errors.Is(err, ErrPassword) || errors.Is(err, ErrWrongPassword) || errors.Is(err, ErrOtherPC) {
		return err // nothing was changed
	}
	if err == nil {
		if p.rootWorks(ctx) {
			return nil
		}
		err = ErrNoRootLogin
	}
	// with time of its own: running out of it may be the reason for being here
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	_, left := p.root(ctx, password, `as_root sh -c 'f=~root/.ssh/authorized_keys; [ -e "$f" ] || exit 0
rest=$(grep -vxF -e "$1" "$f"); printf "%s\n" "$rest" > "$f"' sh `+Quote(line))
	if left != nil {
		return fmt.Errorf("%w\n%s\n%w", ErrKeyLeft, protocol.RemoveUpdater, left)
	}
	return err
}
