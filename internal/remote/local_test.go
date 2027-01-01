package remote

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The PC on which Hearthguard is running: the same scripts, but no ssh.
func TestLocal(t *testing.T) {
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\necho ssh was used >&2; exit 255\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("LD_LIBRARY_PATH", "/of/the/appimage")
	ctx := context.Background()
	p := PC{Local: true, Host: "here", Admin: "me"}

	var live []string
	p.Live = func(l string) { live = append(live, l) }
	if _, err := p.run(ctx, `echo one; echo "two$LD_LIBRARY_PATH"`); err != nil || strings.Join(live, ",") != "one,two" {
		t.Error(live, err)
	}
	p.Live = nil
	if out, err := p.stream(ctx, "cat", strings.NewReader("a 'file'")); err != nil || out != "a 'file'" {
		t.Errorf("%q %v", out, err)
	}
	if _, err := p.run(ctx, "exit 91"); !errors.Is(err, ErrPassword) {
		t.Error(err)
	}
	if _, err := p.run(ctx, "echo broken >&2; exit 1"); err == nil || err.Error() != "broken" {
		t.Error(err)
	}
	p.ID = DeviceID("another machine") // e.g. the home folder was copied to a new PC
	if _, err := p.run(ctx, "true"); !errors.Is(err, ErrOtherPC) {
		t.Error(err)
	}
	p.ID = ""
	if p.Root = true; p.RootWorks(ctx) {
		t.Error("there is no login for root")
	}
	if _, _, _, err := p.Screen(ctx, "secret", "", "", ScreenOptions{}); !errors.Is(err, ErrLocal) {
		t.Error(err)
	}
}
