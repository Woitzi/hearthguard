package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/pair"
)

func TestMain(m *testing.M) {
	i18n.Use("en")
	os.Exit(m.Run())
}

// fake stands in for kdialog or zenity: it writes down its arguments and then runs script.
func fake(t *testing.T, name, script string) (*dialogs, func() string) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\nprintf '%s|' \"$@\" >> "+log+"; echo >> "+log+"\ncase $* in\n"+script+"\nesac\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return &dialogs{program: p, kde: name == "kdialog"}, func() string { b, _ := os.ReadFile(log); return string(b) }
}

func admins(names ...string) func() []string { return func() []string { return names } }

func shown() pair.Shown {
	return pair.Shown{Code: "ABCD-EFGH", Addresses: []string{"192.0.2.7"}, Until: time.Now()}
}

func TestConnected(t *testing.T) {
	for _, name := range []string{"kdialog", "zenity"} {
		// windows stay open until the program closes them
		d, log := fake(t, name, "*Preparing*) exec sleep 20 ;;\n*--textbox*|*--text-info*) cat > \"$0.input\"; exec sleep 20 ;;")
		start := time.Now()
		err := inWindows(t.Context(), d, "", admins("anna"), func(ctx context.Context, account string, root []string, show func(pair.Shown)) (string, error) {
			show(shown())
			time.Sleep(200 * time.Millisecond)
			if account != "anna" || ctx.Err() != nil {
				t.Error(account, ctx.Err())
			}
			return "<b>main</b>", nil
		})
		out := log()
		input, _ := os.ReadFile(d.program + ".input")
		if err != nil || time.Since(start) > 10*time.Second || !strings.Contains(string(input), "ABCD-EFGH") || !strings.Contains(string(input), "192.0.2.7") {
			t.Error(name, err, out, string(input))
		}
		if strings.Contains(out, "ABCD") {
			t.Error("every account on the PC can read the code:", out)
		}
		if strings.Contains(out, "<b>main") || !strings.Contains(out, "&lt;b&gt;main") {
			t.Error("a name from the network must not bring tags along:", out)
		}
	}
}

func TestClosedWindow(t *testing.T) {
	for _, name := range []string{"kdialog", "zenity"} {
		d, log := fake(t, name, "*Preparing*) exec sleep 20 ;;\n*--textbox*|*--text-info*) exit 1 ;;")
		err := inWindows(t.Context(), d, "anna", nil, func(ctx context.Context, _ string, _ []string, show func(pair.Shown)) (string, error) {
			show(shown())
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(10 * time.Second):
				return "", errors.New("goes on although the window was closed")
			}
		})
		if err == nil || !strings.Contains(log(), "Cancelled.") {
			t.Error(name, err, log())
		}
	}
}

func TestNothingHappens(t *testing.T) {
	never := func(context.Context, string, []string, func(pair.Shown)) (string, error) {
		t.Error("must not start")
		return "", nil
	}
	d, _ := fake(t, "kdialog", "*yesno*) exit 1 ;;")
	if err := inWindows(t.Context(), d, "anna", nil, never); err != nil { // "Cancel"
		t.Error(err)
	}
	d, _ = fake(t, "zenity", "*) exit 255 ;;")
	if err := inWindows(t.Context(), d, "anna", nil, never); !errors.Is(err, errNoWindow) {
		t.Error("the terminal has to take over:", err)
	}
	d, _ = fake(t, "zenity", "*) echo 'Failed to open display' >&2; exit 1 ;;")
	if err := inWindows(t.Context(), d, "", admins("anna", "bert"), never); !errors.Is(err, errNoWindow) {
		t.Error("the terminal has to take over:", err)
	}
	d, log := fake(t, "zenity", "")
	if err := inWindows(t.Context(), d, "", admins(), never); err == nil || !strings.Contains(log(), "--error") {
		t.Error(err, log())
	}
}

func TestChoose(t *testing.T) {
	for _, name := range []string{"kdialog", "zenity"} {
		d, _ := fake(t, name, "*Which*) echo bert ;;\n*Preparing*) exec sleep 20 ;;")
		got := ""
		inWindows(t.Context(), d, "", admins("anna", "bert"), func(_ context.Context, account string, _ []string, _ func(pair.Shown)) (string, error) {
			got = account
			return "main", nil
		})
		if got != "bert" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestMarkup(t *testing.T) {
	if got := (&dialogs{}).markup(`\074b<`); got != `\\074b&lt;` {
		t.Error(got)
	}
}

func TestFindDialogs(t *testing.T) {
	both := func(n string) (string, error) { return n, nil }
	for _, c := range []struct{ display, desktop, want string }{
		{":0", "KDE", "kdialog"}, {":0", "ubuntu:GNOME", "zenity"}, {"", "KDE", ""},
	} {
		got := ""
		if d := findDialogs(func(k string) string {
			return map[string]string{"DISPLAY": c.display, "XDG_CURRENT_DESKTOP": c.desktop}[k]
		}, both); d != nil {
			got = d.program
		}
		if got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}
