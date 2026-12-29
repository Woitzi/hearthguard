package remote

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// Account is a person's account on a PC, no service.
type Account struct {
	Name, FullName string
	Admin          bool
	SignedIn       bool
	Login          bool // Hearthguard logs in with it: it cannot be locked
	Known          bool // Locked and NoPassword were readable, only root may do that
	Locked         bool // nobody gets in
	PasswordLocked bool // only the password is, SSH keys still work
	NoPassword     bool
}

// AccountName as all distributions accept it.
var AccountName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,30}$`)

// existing accounts may be called something else
var existingName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.@-]*\$?$`)

// people: the local accounts of persons, and which of them are administrators.
const people = `people() { awk -F: '$3 >= 1000 && $3 < 60000 && $7 !~ /(nologin|false)$/' /etc/passwd; }
is_admin() { id -nG "$1" 2>/dev/null | tr ' ' '\n' | grep -qxE 'wheel|sudo|admin'; }
`

// Accounts lists the accounts. The password is only used if it is there: without root the
// list lacks what is locked.
func (p PC) Accounts(ctx context.Context, password string) ([]Account, error) {
	const list = people + `echo @@accounts; people
echo @@admins; people | cut -d: -f1 | while IFS= read -r u; do if is_admin "$u"; then echo "$u"; fi; done
echo @@users; loginctl list-sessions --no-legend 2>/dev/null | awk '{print $3}'
echo @@shadow; if [ "$(id -u)" = 0 ]; then cut -d: -f1,2,8 /etc/shadow | sed -E 's/^([^:]*:!*[^:!]?)[^:]*/\1/'; echo @@root; fi
echo @@end`
	var out string
	err := error(ErrPassword)
	if p.Root || password != "" {
		out, err = p.root(ctx, password, "as_root sh -c "+Quote(list))
	}
	if errors.Is(err, ErrPassword) {
		out, err = p.run(ctx, list)
	}
	if err != nil {
		return nil, err
	}
	s, err := complete(out)
	if err != nil {
		return nil, err
	}
	return parseAccounts(s, p.Admin, time.Now()), nil
}

func parseAccounts(s map[string]string, login string, now time.Time) (accounts []Account) {
	admins, users := strings.Fields(s["admins"]), strings.Fields(s["users"])
	_, root := s["root"]
	shadow := map[string][]string{}
	for l := range strings.Lines(s["shadow"]) {
		if f := strings.Split(strings.TrimSpace(l), ":"); len(f) == 3 {
			shadow[f[0]] = f[1:]
		}
	}
	for l := range strings.Lines(s["accounts"]) {
		f := strings.Split(strings.TrimRight(l, "\n"), ":")
		if len(f) != 7 || !existingName.MatchString(f[0]) {
			continue
		}
		full, _, _ := strings.Cut(f[4], ",")
		a := Account{Name: f[0], FullName: strings.TrimSpace(full), Admin: slices.Contains(admins, f[0]),
			SignedIn: slices.Contains(users, f[0]), Login: f[0] == login}
		if e := shadow[a.Name]; root && e != nil {
			// "!" in front of a password locks it; alone, or as "*", there is none
			hash := strings.TrimLeft(e[0], "!")
			a.Known, a.NoPassword = true, hash == "" || hash == "*"
			day, err := strconv.ParseInt(e[1], 10, 64)
			a.Locked = err == nil && day <= now.Unix()/86400
			a.PasswordLocked = !a.Locked && !a.NoPassword && hash != e[0]
		}
		accounts = append(accounts, a)
	}
	return accounts
}

// lockDay: accounts locked here expired on this day (since 1970). The service uses day 1 for
// its own locks and lifts those by itself.
const lockDay = 2

// accountScript runs as root: lock|unlock NAME LOGIN, password NAME LOGIN RENEW, or
// create NAME LOGIN RENEW FULLNAME ADMIN. A new password comes through the input.
func accountScript() string {
	fail := func(text string) string { return "fail " + Quote(text) }
	return people + `
what=$1 name=$2 login=$3 renew=$4 mine=` + strconv.Itoa(lockDay) + ` saved=/var/lib/hearthguard-accounts
fail() { echo "$1" >&2; exit 1; }
grants() { grep -qsE "^[[:space:]]*%$1[[:space:]]" /etc/sudoers /etc/sudoers.d/*; } # does sudo care for this group?
hash() { getent shadow "$1" | cut -d: -f2; }
expires() { getent shadow "$1" | cut -d: -f8; }
today=$(($(date +%s) / 86400))
locked() { case $(hash "$1") in '!'|'!!'|'!*'|'!!*') return 1 ;; '!'*) return 0 ;; esac; return 1; }
usable() { # an administrator who can log in with a password
  case $(hash "$1") in ''|'!'*|'*'*) return 1 ;; esac
  day=$(expires "$1"); [ -z "$day" ] || [ "$day" -gt $today ] || return 1
  for g in wheel sudo admin; do if id -nG "$1" | tr ' ' '\n' | grep -qx $g && grants $g; then return 0; fi; done
  return 1
}
set_password() { IFS= read -r new; printf '%s:%s\n' "$name" "$new" | chpasswd; }
# a new password at the next login; without one, SSH keys stop working until then
renew() { [ -z "$renew" ] || [ "$name" = "$login" ] || chage -d 0 -- "$name" || exit ` + strconv.Itoa(exitNotRenewed) + `; }
if [ "$what" = create ]; then
  group=
  if [ -n "$6" ]; then
    for g in wheel sudo admin; do if getent group $g >/dev/null && grants $g; then group=$g; break; fi; done
    [ -n "$group" ] || ` + fail(i18n.T("this PC has no group for administrators")) + `
  fi
  # the files in it are of somebody who had this name before
  base=$(useradd -D | sed -n 's/^HOME=//p')
  [ ! -e "${base:-/home}/$name" ] || ` + fail(i18n.T("There is still a home folder with this name, probably of an earlier account. Please rename or delete it first, or choose another name.")) + `
  shell=/bin/bash; [ -x $shell ] || shell=/bin/sh
  useradd -m -s $shell -c "$5" ${group:+-G $group} -- "$name" || exit 1
  # without a password it would be of no use; it was created just now, so nothing is lost
  set_password || { userdel -r -- "$name" >/dev/null 2>&1; exit 1; }
  renew
  exit 0
fi
people | cut -d: -f1 | grep -qxF -e "$name" || ` + fail(i18n.T("there is no such account on this PC")) + `
case $what in
password)
  was=; if locked "$name"; then was=locked; fi
  set_password || exit 1
  [ -z "$was" ] || usermod -L -- "$name" || exit 1 # the new password has unlocked it
  renew ;;
lock)
  [ "$name" != "$login" ] || ` + fail(i18n.T("Hearthguard logs in with this account. If it were locked, the PC could no longer be managed.")) + `
  if is_admin "$name"; then
    others=$(people | cut -d: -f1 | while IFS= read -r u; do if [ "$u" != "$name" ] && usable "$u"; then echo "$u"; fi; done)
    [ -n "$others" ] || ` + fail(i18n.T("This is the last administrator who can still log in. Locked, nobody could manage the PC there any more.")) + `
  fi
  day=$(expires "$name")
  if [ "$day" != $mine ]; then # it may have an end of its own
    rm -f "$saved/$name"
    if [ -n "$day" ]; then mkdir -p $saved && echo "$day" > "$saved/$name" || exit 1; fi
  fi
  # the date also stops SSH keys, which a locked password does not
  chage -E $mine -- "$name" || exit 1
  locked "$name" || usermod -L -- "$name" || exit 1
  loginctl terminate-user "$name" 2>/dev/null
  true ;;
unlock)
  day=$(expires "$name")
  if [ "$day" = $mine ]; then day=$(cat "$saved/$name" 2>/dev/null); fi
  case $day in ''|*[!0-9]*) day=-1 ;; esac
  [ "$day" -gt $today ] || day=-1
  chage -E "$day" -- "$name" || exit 1
  rm -f "$saved/$name"
  for i in 1 2 3; do if locked "$name"; then usermod -U -- "$name" || exit 1; fi; done ;;
esac
`
}

// asRootInput defines as_root_input LINE COMMAND: as_root for a command that reads a line.
// So that line appears on no command line, everybody can read those. sudo takes its password
// from the same input, but only if it needs one, hence the mark between them.
const asRootInput = `as_root_input() {
  line=$1; shift
  if [ "$(id -u)" = 0 ]; then printf '%s\n' "$line" | "$@"
  else printf '%s\n%s\n%s\n' "$pw" @@now "$line" | sudo -S -p '' sh -c 'while IFS= read -r l && [ "$l" != @@now ]; do :; done; exec "$@"' sh "$@"; fi
}
`

func (p PC) account(ctx context.Context, password, newPassword string, args ...string) error {
	_, err := p.rootInput(ctx, password, newPassword, accountScript(), args...)
	return err
}

// rootInput runs a script as root that reads line from its input; args are $1 and so on.
func (p PC) rootInput(ctx context.Context, password, line, script string, args ...string) (string, error) {
	call := asRootInput + "as_root_input " + Quote(line) + " sh -c " + Quote(script) + " sh"
	for _, a := range args {
		call += " " + Quote(a)
	}
	return p.root(ctx, password, call)
}

// LockAccount: nobody can log in with it any more, whoever is logged in is logged out. The
// files stay.
func (p PC) LockAccount(ctx context.Context, password, name string) error {
	return p.account(ctx, password, "", "lock", name, p.Admin)
}

func (p PC) UnlockAccount(ctx context.Context, password, name string) error {
	return p.account(ctx, password, "", "unlock", name, p.Admin)
}

// ErrNotRenewed: the password is set, but it does not have to be changed.
var ErrNotRenewed = errors.New(i18n.T("The password is set. But the PC did not accept that it has to be changed at the next login."))

func checkNew(pw string) error {
	if pw == "" || strings.ContainsFunc(pw, unicode.IsControl) {
		return errors.New(i18n.T("the new password is empty or contains invalid characters"))
	}
	return nil
}

func flag(on bool) string {
	if on {
		return "yes"
	}
	return ""
}

// SetAccountPassword sets a new password; renew = it has to be changed at the next login
// (not for the account Hearthguard uses, its key would stop working until then).
func (p PC) SetAccountPassword(ctx context.Context, password, name, newPassword string, renew bool) error {
	if err := checkNew(newPassword); err != nil {
		return err
	}
	return p.account(ctx, password, newPassword, "password", name, p.Admin, flag(renew))
}

// CreateAccount creates an account with a home folder.
func (p PC) CreateAccount(ctx context.Context, password string, a Account, newPassword string, renew bool) error {
	if !AccountName.MatchString(a.Name) {
		return errors.New(i18n.T("The account name must start with a small letter and may only contain a-z, 0-9, - and _ (at most 31 characters)."))
	}
	if strings.ContainsAny(a.FullName, ":,") || strings.ContainsFunc(a.FullName, unicode.IsControl) {
		return errors.New(i18n.T("The full name must not contain a colon or a comma."))
	}
	if err := checkNew(newPassword); err != nil {
		return err
	}
	return p.account(ctx, password, newPassword, "create", a.Name, p.Admin, flag(renew), a.FullName, flag(a.Admin))
}
