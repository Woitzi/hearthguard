package remote

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// Package files of one's own. They come from no source of the PC, so nobody vouches for
// them: the file is sent first, then somebody reads what it says about itself, and only
// after that it is installed, as exactly the same file.

// OwnFile is such a file, already on the PC.
type OwnFile struct {
	Kind                           string // rpm, deb or flatpak
	Name, Version, Vendor, Summary string // what it says about itself; flatpak: only the file name
	Signed                         bool   // by somebody the PC trusts already

	path, sum string
}

// OwnKinds are the endings of the files.
var OwnKinds = []string{"rpm", "deb", "flatpak"}

var (
	ownPath     = regexp.MustCompile(`^/[^\n]*/\.hearthguard-file-[A-Za-z0-9]{6}/package\.(rpm|deb|flatpak)$`)
	errOwnFile  = errors.New(i18n.T("This file cannot be installed: it is damaged or not a package."))
	errOwnOther = errors.New(i18n.T("Only files that end in .rpm, .deb or .flatpak can be installed."))
)

func ownKind(file string) string {
	ending := strings.ToLower(strings.TrimPrefix(filepath.Ext(file), "."))
	for _, k := range OwnKinds {
		if k == ending {
			return k
		}
	}
	return ""
}

// readsOwn: can the PC install this kind?
const readsOwn = detect + `case $kind in
rpm) [ $pm = dnf ] ;;
deb) [ $pm = apt ] ;;
flatpak) command -v flatpak >/dev/null ;;
esac || { echo @own-kind >&2; exit 1; }
`

func ownError(err error, kind string) error {
	switch {
	case err == nil:
		return nil
	case strings.Contains(err.Error(), "@own-kind"):
		return fmt.Errorf(i18n.T("This PC cannot install .%s files: .rpm needs Fedora or a relative, .deb Debian or Ubuntu, .flatpak needs Flatpak. Atomic systems such as Bazzite only take .flatpak."), kind)
	case strings.Contains(err.Error(), "@own-bad"):
		return errOwnFile
	case strings.Contains(err.Error(), "@own-changed"):
		return errors.New(i18n.T("The file did not arrive completely, or it was changed on the PC. Nothing was installed."))
	}
	return err
}

// SendFile copies a file to the PC and reads there what it is. Nothing is installed yet;
// InstallFile or DropFile has to follow.
func (p PC) SendFile(ctx context.Context, file string) (OwnFile, error) {
	o := OwnFile{Kind: ownKind(file)}
	if o.Kind == "" {
		return o, errOwnOther
	}
	if _, err := p.run(ctx, "kind="+o.Kind+"\n"+readsOwn); err != nil { // before sending much for nothing
		return o, ownError(err, o.Kind)
	}
	f, err := os.Open(file)
	if err != nil {
		return o, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return o, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return o, err
	}
	o.sum = hex.EncodeToString(h.Sum(nil))
	out, err := p.stream(ctx, `umask 077
find "$HOME" -maxdepth 1 -name '.hearthguard-file-??????' -mmin +1440 -exec rm -rf {} + 2>/dev/null # left over
d=$(mktemp -d "$HOME/.hearthguard-file-XXXXXX") || exit 1
f=$d/package.`+o.Kind+`
bad() { rm -rf "$d"; echo "@own-$1" >&2; exit 1; }
cat > "$f" || bad changed
[ "$(sha256sum < "$f" | cut -d' ' -f1)" = `+o.sum+` ] || bad changed
echo @@path; echo "$f"
echo @@facts
# marked, as the text of a package may contain lines that look like ours
say() { [ -n "$1" ] || bad bad; printf '%s\n' "$1" | sed 's/^/|/'; }
case `+o.Kind+` in
rpm) say "$(rpm -qp --qf '%{NAME}\n%{VERSION}-%{RELEASE}\n%{VENDOR}\n%{SUMMARY}\n' "$f" 2>/dev/null || echo)"
  # "digests signatures OK": signed with a key that the PC knows
  if rpm -K "$f" 2>/dev/null | grep -q ' signatures OK$'; then echo @@signed; fi ;;
deb) say "$(dpkg-deb -W --showformat '${Package}\n${Version}\n${Maintainer}\n${binary:Summary}\n' "$f" 2>/dev/null || echo)" ;;
esac
echo @@end`, f)
	if err != nil {
		return o, ownError(err, o.Kind)
	}
	s, err := complete(out)
	if err != nil {
		return o, err
	}
	o.path = firstLine(s["path"])
	if !ownPath.MatchString(o.path) {
		return o, errors.New(i18n.T("the PC answered incompletely"))
	}
	if o.Kind == "flatpak" {
		o.Name = filepath.Base(file)
		return o, nil
	}
	facts := append(strings.Split(s["facts"], "\n"), "", "", "", "")
	for i, f := range facts {
		f, _ = strings.CutPrefix(f, "|")
		facts[i] = string([]rune(f)[:min(len([]rune(f)), 200)])
	}
	o.Name, o.Version, o.Vendor, o.Summary = facts[0], facts[1], facts[2], facts[3]
	if o.Vendor == "(none)" {
		o.Vendor = ""
	}
	_, signed := s["signed"]
	o.Signed = signed && o.Kind == "rpm"
	if !PackageName.MatchString(o.Name) {
		p.DropFile(ctx, o)
		return o, errOwnFile
	}
	return o, nil
}

// InstallFile installs the file and removes it from the PC. The copy that root installs is
// compared with what was sent: the account there could have exchanged it in the meantime.
func (p PC) InstallFile(ctx context.Context, password string, o OwnFile) error {
	if !ownPath.MatchString(o.path) || ownKind(o.path) != o.Kind {
		return errOwnFile
	}
	_, err := p.rootScript(ctx, password, `kind=`+o.Kind+`
`+readsOwn+`as_root() { "$@"; }
d=$(mktemp -d /var/tmp/hearthguard-XXXXXX) || exit 1
trap 'rm -rf "$d"' EXIT
trap 'exit 1' HUP INT TERM PIPE
f=$d/package.$kind
cp -- "$1" "$f" && [ "$(sha256sum < "$f" | cut -d' ' -f1)" = "$2" ] || { echo @own-changed >&2; exit 1; }
case $kind in
rpm) ( `+job(`dnf -y install "$f"`)+` ) ;;
deb) `+apt+`update >/dev/null 2>&1 # it may need other packages
  ( `+job(`env DEBIAN_FRONTEND=noninteractive `+apt+`--no-remove install "$f"`)+` ) ;;
flatpak) ( `+job(`flatpak install -y --system --noninteractive --bundle "$f"`)+` ) ;;
esac`, o.path, o.sum)
	if errors.Is(err, ErrPassword) || errors.Is(err, ErrWrongPassword) {
		return err // the file is still needed
	}
	p.DropFile(ctx, o)
	return ownError(err, o.Kind)
}

// DropFile removes the file from the PC again.
func (p PC) DropFile(ctx context.Context, o OwnFile) {
	if ownPath.MatchString(o.path) {
		p.Live = nil
		_, _ = p.run(context.WithoutCancel(ctx), "rm -rf "+Quote(filepath.Dir(o.path))) // otherwise SendFile does it a day later
	}
}

// stream runs a script that reads in.
func (p PC) stream(ctx context.Context, body string, in io.Reader) (string, error) {
	script := "LC_ALL=C.UTF-8; export LC_ALL\nPATH=$PATH:/usr/sbin:/sbin\n" + p.guard() + body
	send := p.Stream
	if send == nil {
		p.Live = nil
		send = func(ctx context.Context, script string, in io.Reader) (string, string, error) {
			// only harmless characters: the login shell there may be any
			return p.sshWith(ctx, `sh -c 'eval "$(printf %s `+base64.StdEncoding.EncodeToString([]byte(script))+` | base64 -d)"'`, in)
		}
	}
	out, errOut, err := send(ctx, script, in)
	if err != nil {
		return "", errors.New(cmp.Or(strings.TrimSpace(errOut), err.Error()))
	}
	return out, nil
}
