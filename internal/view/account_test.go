package view

import (
	"testing"

	"github.com/Woitzi/hearthguard/internal/remote"
)

func TestAccount(t *testing.T) {
	n, s, state := Account(remote.Account{Name: "anna", FullName: "Anna Muster", Admin: true, Login: true, SignedIn: true, Known: true, NoPassword: true, Locked: true})
	if n != "Anna Muster (anna)" || s != "Administrator · Hearthguard logs in with it · has no password" || state != "locked" {
		t.Errorf("%q %q %q", n, s, state)
	}
	for in, want := range map[string]string{"Jörg Müller": "joerg", " ": "", "3M Zimmer": "m", "Анна": "", "René-Luc X": "rene-luc"} {
		if got := AccountName(in); got != want {
			t.Errorf("%q: %q, not %q", in, got, want)
		}
	}
}
