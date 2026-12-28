package remote

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestParseAccounts(t *testing.T) {
	now := time.Unix(20000*86400, 0)
	list := parseAccounts(map[string]string{
		"accounts": "boss:x:1000:1000:The Boss,,,:/home/boss:/bin/bash\nmia:x:1001:1001::/home/mia:/bin/sh\nold:x:1002:1002::/h:/bin/sh\nnew:x:1003:1003::/h:/bin/sh\nfuture:x:1004:1004::/h:/bin/sh\n-x:x:1005:1005::/h:/bin/sh\n",
		"admins":   "boss\n", "users": "mia\nmia\n", "root": "",
		"shadow": "root:*:\nboss:$:\nmia:!$:\nold:$:1\nnew:!:\nfuture:$:20001\n",
	}, "boss", now)
	want := []Account{
		{Name: "boss", FullName: "The Boss", Admin: true, Login: true, Known: true},
		{Name: "mia", SignedIn: true, Known: true, PasswordLocked: true},
		{Name: "old", Known: true, Locked: true},
		{Name: "new", Known: true, NoPassword: true},
		{Name: "future", Known: true},
	}
	if len(list) != len(want) {
		t.Fatalf("%+v", list)
	}
	for i := range want {
		if list[i] != want[i] {
			t.Errorf("%+v, not %+v", list[i], want[i])
		}
	}
}

// What is not allowed must not even reach the PC.
func TestAccountInput(t *testing.T) {
	ctx := context.Background()
	pc := PC{Admin: "boss", Shell: func(context.Context, string) (string, string, error) {
		t.Error("asked the PC")
		return "", "", nil
	}}
	for _, name := range []string{"", "-r", "Anna", "a b", "a:b", "a;id", "1a", strings.Repeat("a", 32)} {
		if pc.CreateAccount(ctx, "", Account{Name: name}, "secret", false) == nil {
			t.Errorf("accepted %q", name)
		}
	}
	for _, full := range []string{"a:b", "a,b", "a\nb"} {
		if pc.CreateAccount(ctx, "", Account{Name: "anna", FullName: full}, "secret", false) == nil {
			t.Errorf("accepted %q", full)
		}
	}
	for _, pw := range []string{"", "a\nroot:x"} {
		if pc.CreateAccount(ctx, "", Account{Name: "anna"}, pw, false) == nil || pc.SetAccountPassword(ctx, "", "anna", pw, false) == nil {
			t.Errorf("accepted %q", pw)
		}
	}
}

// The new password must not appear on a command line.
func TestPasswordHidden(t *testing.T) {
	pc, log := local(t, "secret", nil)
	// a sudo that writes down how it was called
	if _, err := pc.run(context.Background(), `d=$(dirname "$(command -v sudo)"); mv "$d/sudo" "$d/sudo.real"
printf '#!/bin/sh\necho "sudo $*" >> "%s/log"\nexec "%s/sudo.real" "$@"\n' "$d" "$d" > "$d/sudo"; chmod 755 "$d/sudo"`); err != nil {
		t.Fatal(err)
	}
	_ = pc.SetAccountPassword(context.Background(), "secret", "nobody-here", "brand-new", false)
	if !strings.Contains(log(), "nobody-here") || strings.Contains(log(), "brand-new") || strings.Contains(log(), "secret") {
		t.Error(log())
	}
}
