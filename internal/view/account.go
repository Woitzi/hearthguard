package view

import (
	"strings"
	"unicode"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// Account returns the name of an account, what is special about it, and "locked" if it is.
func Account(a remote.Account) (name, sub, state string) {
	name = a.Name
	if a.FullName != "" && a.FullName != a.Name {
		name = a.FullName + " (" + a.Name + ")"
	}
	var parts []string
	if a.Admin {
		parts = append(parts, i18n.T("Administrator"))
	}
	if a.Login {
		parts = append(parts, i18n.T("Hearthguard logs in with it"))
	} else if a.SignedIn {
		parts = append(parts, i18n.T("logged in"))
	}
	if a.PasswordLocked {
		parts = append(parts, i18n.T("password locked, SSH keys still work"))
	}
	if a.NoPassword {
		parts = append(parts, i18n.T("has no password"))
	}
	if a.Locked {
		state = i18n.T("locked")
	}
	return name, strings.Join(parts, " · "), state
}

// AccountName suggests an account name for a person: the first name, in plain letters.
func AccountName(full string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(strings.ToLower(full)), " ")
	first = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "é", "e", "è", "e", "ç", "c").Replace(first)
	name := strings.Map(func(r rune) rune {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) || r == '-' {
			return r
		}
		return -1
	}, first)
	name = strings.TrimLeft(name, "-0123456789")
	return name[:min(len(name), 31)]
}
