package remote

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// The remote screen: two programs are copied to the PC the first time, and hearthguard-screen
// runs there as long as the connection lasts. It keeps to what the person there decides.

const screenDir = "/var/lib/hearthguard-screen"

// ScreenOptions for one connection
type ScreenOptions struct {
	From       string // name of this PC, shown there
	Unattended bool   // allowed without asking as long as nobody is logged in
	Width      int    // largest width of the picture
	Rate       int    // kbit/s
}

// Screen starts the remote screen. helper and video are the programs on this PC. It ends
// with ctx or when in is closed.
func (p PC) Screen(ctx context.Context, password, helper, video string, o ScreenOptions) (in io.WriteCloser, out io.Reader, wait func() error, err error) {
	if p.Local {
		return nil, nil, nil, ErrLocal
	}
	if p.Root {
		if _, err := p.asRootUser().run(ctx, "true"); err != nil && !strings.Contains(err.Error(), "Permission denied") {
			return nil, nil, nil, err // the key itself is not the problem
		} else if err != nil {
			password = ""
			p.Root = false
		}
	}
	if !p.Root && password == "" {
		return nil, nil, nil, ErrPassword // with it, root gets the key
	} else if !p.Root { // that has just been tried
		return nil, nil, nil, fmt.Errorf("%s %w", i18n.T("The remote screen needs root's login with a key:"), ErrNoRootLogin)
	}
	p = p.asRootUser()
	a, err := os.ReadFile(helper)
	if err != nil {
		return nil, nil, nil, err
	}
	b, err := os.ReadFile(video)
	if err != nil {
		return nil, nil, nil, err
	}
	sum := sha256.Sum256(append(append([]byte{}, a...), b...))
	dir := fmt.Sprintf("%s/%x", screenDir, sum[:12])
	have, err := p.run(ctx, "uname -m; [ ! -e "+dir+"/ready ] || echo ready")
	if err != nil {
		return nil, nil, nil, err
	}
	if !strings.HasPrefix(have, "x86_64") {
		return nil, nil, nil, errors.New(i18n.T("The remote screen only works on PCs with a 64-bit processor by Intel or AMD."))
	}
	if !strings.Contains(have, "ready") {
		// the checksum decides whether everything has arrived
		copying := fmt.Sprintf(`umask 022; new=%[2]s.$$.tmp; mkdir -p "$new" && cd "$new" && head -c %[3]d > hearthguard-screen && head -c %[4]d > hearthguard-video &&
[ "$(cat hearthguard-screen hearthguard-video | sha256sum | cut -d" " -f1)" = %[5]x ] && chmod 755 hearthguard-screen hearthguard-video && touch ready || { rm -rf "$new"; exit 1; }
[ -e %[2]s/ready ] && rm -rf "$new" || { rm -rf %[2]s; mv -T "$new" %[2]s; } || exit 1
for d in %[1]s/*; do # other versions, unless somebody is using them
  [ "$d" != %[2]s ] || continue
  case $d in *.tmp) [ -n "$(find "$d" -maxdepth 0 -mmin +60)" ] || continue ;; esac
  ls -l /proc/[0-9]*/exe 2>/dev/null | grep -qF "$d/" || rm -rf "$d"
done`, screenDir, dir, len(a), len(b), sum)
		cmd := p.screenCommand(ctx, copying)
		cmd.Stdin = io.MultiReader(strings.NewReader(string(a)), strings.NewReader(string(b)))
		if text, err := cmd.CombinedOutput(); err != nil {
			return nil, nil, nil, errors.New(i18n.T("The programs for the remote screen could not be copied to that PC.") + " " + strings.TrimSpace(string(text)))
		}
	}
	run := fmt.Sprintf("HEARTHGUARD_LANG=%s exec %s/hearthguard-screen -from %s -unattended=%t -video %s/hearthguard-video -width %d -rate %d",
		i18n.Lang(), dir, Quote(o.From), o.Unattended, dir, o.Width, o.Rate)
	cmd := p.screenCommand(ctx, run)
	if in, err = cmd.StdinPipe(); err != nil {
		return nil, nil, nil, err
	}
	if out, err = cmd.StdoutPipe(); err != nil {
		return nil, nil, nil, err
	}
	var problem strings.Builder
	cmd.Stderr = &problem
	cmd.WaitDelay = 2 * time.Second
	if err = cmd.Start(); err != nil {
		return nil, nil, nil, err
	}
	return in, out, func() error {
		err := cmd.Wait()
		if text := strings.TrimSpace(problem.String()); err != nil && text != "" {
			return errors.New(text)
		}
		return err
	}, nil
}

// screenCommand has a connection of its own, so that nothing else slows the pictures down.
func (p PC) screenCommand(ctx context.Context, command string) *exec.Cmd {
	args := []string{"-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "-o", "ServerAliveInterval=5", "-o", "ServerAliveCountMax=2",
		"-o", "StrictHostKeyChecking=accept-new", "-o", "ControlPath=none", "-o", "Compression=no", "-o", "IPQoS=lowdelay", "-l", p.Admin}
	args = append(append(args, Identity()...), p.Options...)
	return exec.CommandContext(ctx, "ssh", append(args, "--", p.Host, command)...)
}
