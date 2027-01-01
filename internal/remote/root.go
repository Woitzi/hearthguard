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

// RootLogin: does the key open root's account? An error means that this cannot be told now, e.g.
// because the connection is disturbed; that is no reason to believe that the key is gone. The
// answer is checked exactly, because a key may be tied to a fixed command there (Hearthguard
// service).
func (p PC) RootLogin(ctx context.Context) (open bool, err error) {
	if p.Local || p.Shell != nil && p.RootShell == nil {
		return false, nil
	}
	p.Live = nil
	for again := false; ; again = true {
		out, err := p.asRootUser().run(ctx, "echo root:$(id -u)")
		if err == nil {
			return out == "root:0\n", nil
		}
		if lost := ConnectError(""); ctx.Err() == nil && !errors.Is(err, ErrOtherPC) && (!errors.As(err, &lost) || lost.refused()) {
			return false, nil
		}
		if again || ctx.Err() != nil {
			return false, err
		}
		select {
		case <-ctx.Done():
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// RootWorks is RootLogin for those who only need a yes.
func (p PC) RootWorks(ctx context.Context) bool {
	open, _ := p.RootLogin(ctx)
	return open
}

// rootOpen: whether to log in as root. If that cannot be told, only a password helps.
func (p PC) rootOpen(ctx context.Context, password string) (bool, error) {
	if !p.Root {
		return false, nil
	}
	open, err := p.RootLogin(ctx)
	if password != "" {
		err = nil
	}
	return open, err
}

// RootCommand does the same as AllowRoot, for somebody who enters it on the PC itself.
func RootCommand(key string) (string, error) {
	line, blob, err := rootLine(key)
	if err != nil {
		return "", err
	}
	return "sudo sh -c '" + strings.ReplaceAll(allowRootKey, "\n", "; ") + "' sh " + Quote(line) + " " + Quote(blob), nil
}

// AllowRoot stores the public key for root. If root is refused with it nevertheless, it is
// removed again, unless it was there before.
func (p PC) AllowRoot(ctx context.Context, password, key string) error {
	line, blob, err := rootLine(key)
	if err != nil {
		return err
	}
	p.Root = false // sudo has to do this
	out, err := p.root(ctx, password, `as_root sh -c 'f=~root/.ssh/authorized_keys
old=/etc/ssh/sshd_config.d/00-hearthguard.conf
if [ -e $old ] && ! systemctl -q is-active hearthguard-agent.service && ! systemctl -q is-enabled hearthguard-agent.service 2>/dev/null; then
  # left behind by the service, which is switched off here: root could only talk to that
  [ ! -e "$f" ] || sed -i "/^command=\"[^\"]*hearthguard-agent ssh\",restrict /d" "$f"
  rm -f $old
  systemctl try-reload-or-restart ssh.service 2>/dev/null || systemctl try-reload-or-restart sshd.service
  echo reloaded
fi
`+allowRootKey+`' sh `+Quote(line)+" "+Quote(blob))
	if err != nil {
		return err
	}
	p.asRootUser().hangUp(ctx)
	tries := 1
	if strings.Contains(out, "reloaded") { // for a moment nobody may be listening there
		tries = 5
	}
	for i := range tries {
		if i > 0 {
			time.Sleep(time.Second)
		}
		var open bool
		if open, err = p.RootLogin(ctx); open {
			return nil
		}
	}
	if err != nil {
		return err // the key stays: it is noticed as soon as root can log in
	}
	if !strings.Contains(out, keyAdded) {
		return ErrNoRootLogin
	}
	// with time of its own: running out of it may be the reason for being here
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	_, left := p.root(ctx, password, `as_root sh -c 'f=~root/.ssh/authorized_keys; [ -e "$f" ] || exit 0
rest=$(grep -vxF -e "$1" "$f"); printf "%s\n" "$rest" > "$f"' sh `+Quote(line))
	if left != nil {
		return fmt.Errorf("%w\n%s\n%w", ErrKeyLeft, protocol.RemoveUpdater, left)
	}
	return ErrNoRootLogin
}

// ErrStillRoot: root's account there still accepts this PC's key.
var ErrStillRoot = errors.New(i18n.T("root there still accepts this PC's key, because of an entry that Hearthguard did not make. To end that, delete the line with this key on that PC in /root/.ssh/authorized_keys."))

// TakeBack undoes AllowRoot and AllowUpdater for this admin account: after that, keys (all of
// this PC) no longer open root's account there, and the helper is gone. Lines somebody wrote by
// hand stay (ErrStillRoot if one of them lets root in), and so does the login to the admin account.
func (p PC) TakeBack(ctx context.Context, password string, keys ...string) error {
	blobs := ""
	for _, key := range keys {
		_, blob, err := rootLine(key)
		if err != nil {
			return err
		}
		blobs += " " + Quote(blob)
	}
	helper, err := p.run(ctx, "[ ! -e "+protocol.Updater+" ] || echo helper")
	if err != nil {
		return err
	}
	// what is remembered may be wrong, e.g. after a login that took too long
	opened := p.Root
	var lost error
	p.Root, lost = p.RootLogin(ctx)
	if !p.Root && !opened && helper == "" && password == "" {
		return lost // nil: nothing that would be worth asking for a password
	}
	_, err = p.root(ctx, password, `as_root sh -c 'u=$(id -u "$1") && rm -f "`+protocol.UpdaterRule+`$u" || exit 1
ls `+protocol.UpdaterRule+`* >/dev/null 2>&1 || rm -f `+protocol.Updater+` || exit 1
f=~root/.ssh/authorized_keys; [ -e "$f" ] || exit 0
shift; for k; do sed -i --follow-symlinks "\| $k `+protocol.RootKeyMark+`\$|d" "$f" || exit 1; done' sh `+Quote(p.Admin)+blobs)
	if err != nil {
		return err
	}
	p.asRootUser().hangUp(context.WithoutCancel(ctx)) // the open connection would still work
	if p.RootWorks(ctx) {
		return ErrStillRoot
	}
	return nil
}
