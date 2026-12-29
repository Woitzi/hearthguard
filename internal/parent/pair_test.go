package parent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPinHostKeys(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	file := filepath.Join(home, ".ssh", "known_hosts")
	ctx := context.Background()
	const a, b = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIB4n1oM8s0m6zQFZr6u2YwJ7mXr2p2x0M0p5m0bq5m0b", "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIC4n1oM8s0m6zQFZr6u2YwJ7mXr2p2x0M0p5m0bq5m0b"
	if err := pinHostKeys(ctx, "kid.local", []string{a}); err != nil {
		t.Fatal(err)
	}
	old, _ := os.ReadFile(file)
	os.WriteFile(file, []byte(string(old)+"other "+a), 0o600) // without a line break at the end
	if err := pinHostKeys(ctx, "kid.local", []string{b}); err != nil {
		t.Fatal(err)
	}
	if pinHostKeys(ctx, "kid.local", []string{b, "ssh-ed25519 AAAA\n* " + a}) == nil { // changes nothing
		t.Error("strange key")
	}
	got, _ := os.ReadFile(file)
	if string(got) != "other "+a+"\nkid.local "+b+"\n" {
		t.Errorf("%q", got)
	}
}

func TestPairChecksFirst(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, noAgent{t})
	g, _ := h.AddOffice("A")
	ctx := context.Background()
	if _, err := h.Pair(ctx, "ABCD-EFG0", "", g); err == nil || !strings.Contains(err.Error(), "ABCD-EFGH") {
		t.Error(err)
	}
	if _, err := h.Pair(ctx, "ABCD-EFGH", "", "nobody"); err != ErrNotFound {
		t.Error(err)
	}
	if _, err := h.Pair(ctx, "ABCD-EFGH", "-oProxyCommand=x", g); err == nil || strings.Contains(err.Error(), "answer") {
		t.Error(err)
	}
	for in, want := range map[string]string{"": "192.0.2.7", "-x": "192.0.2.7", "a b": "192.0.2.7", "localhost": "192.0.2.7", "surely-not-here-47148": "192.0.2.7"} {
		if got := lastingName(ctx, in, "192.0.2.7"); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
