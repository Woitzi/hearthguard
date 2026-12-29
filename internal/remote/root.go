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

// RootWorks: does the key open root's account? The answer is checked exactly, because a key
// may be tied to a fixed command there (Hearthguard service).
func (p PC) RootWorks(ctx context.Context) bool {
	if p.Shell != nil && p.RootShell == nil {
		return false
	}
	p.Live = nil
	out, err := p.asRootUser().run(ctx, "echo root:$(id -u)")
	return err == nil && out == "root:0\n"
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
	out, err := p.root(ctx, password, `as_root sh -c 'umask 077; d=~root/.ssh; f=$d/authorized_keys; mkdir -p "$d" && touch "$f" || exit 1
old=/etc/ssh/sshd_config.d/00-hearthguard.conf
if [ -e $old ] && ! systemctl -q is-active hearthguard-agent.service && ! systemctl -q is-enabled hearthguard-agent.service 2>/dev/null; then
  # left behind by the service, which is switched off here: root could only talk to that
  sed -i "/^command=\"[^\"]*hearthguard-agent ssh\",restrict /d" "$f"
  rm -f $old
  systemctl try-reload-or-restart ssh.service 2>/dev/null || systemctl try-reload-or-restart sshd.service
  echo reloaded
fi
grep -qF -e "$2" "$f" && exit 0 # already there, perhaps tied to a command: stays as it is
[ -z "$(tail -c1 "$f")" ] || echo >> "$f"
printf "%s\n" "$1" >> "$f" || exit 1
! command -v restorecon >/dev/null || restorecon -R "$d"; true' sh `+Quote(line)+" "+Quote(f[1]))
	if errors.Is(err, ErrPassword) || errors.Is(err, ErrWrongPassword) || errors.Is(err, ErrOtherPC) {
		return err // nothing was changed
	}
	if err == nil {
		p.asRootUser().hangUp(ctx)
		tries := 1
		if strings.Contains(out, "reloaded") { // for a moment nobody may be listening there
			tries = 5
		}
		for i := range tries {
			if i > 0 {
				time.Sleep(time.Second)
			}
			if p.RootWorks(ctx) {
				return nil
			}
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

// ErrStillRoot: root's account there still accepts this PC's key.
var ErrStillRoot = errors.New(i18n.T("root there still accepts this PC's key, because of an entry that Hearthguard did not make. To end that, delete the line with this key on that PC in /root/.ssh/authorized_keys."))

// TakeBack undoes AllowRoot and AllowUpdater for this admin account: after that, key (this
// PC's) no longer opens root's account there, and the helper is gone. Lines somebody wrote by
// hand stay (ErrStillRoot if one of them lets root in), and so does the login to the admin account.
func (p PC) TakeBack(ctx context.Context, password, key string) error {
	f := strings.Fields(key)
	if len(f) < 2 {
		return errors.New(i18n.T("this PC's SSH key is not readable"))
	}
	helper, err := p.run(ctx, "[ ! -e "+protocol.Updater+" ] || echo helper")
	if err != nil {
		return err
	}
	// what is remembered may be wrong, e.g. after a login that took too long
	opened := p.Root
	p.Root = p.RootWorks(ctx) || p.RootWorks(ctx)
	if !p.Root && !opened && helper == "" && password == "" {
		return nil // nothing that would be worth asking for a password
	}
	_, err = p.root(ctx, password, `as_root sh -c 'u=$(id -u "$1") && rm -f "`+protocol.UpdaterRule+`$u" || exit 1
ls `+protocol.UpdaterRule+`* >/dev/null 2>&1 || rm -f `+protocol.Updater+` || exit 1
f=~root/.ssh/authorized_keys; [ ! -e "$f" ] || sed -i --follow-symlinks "\| $2 `+protocol.RootKeyMark+`\$|d" "$f"' sh `+Quote(p.Admin)+" "+Quote(f[1]))
	if err != nil {
		return err
	}
	p.asRootUser().hangUp(context.WithoutCancel(ctx)) // the open connection would still work
	if p.RootWorks(ctx) {
		return ErrStillRoot
	}
	return nil
}
