package parent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/remote"
)

// After a PC was brought back, its own host keys count again, not those of the live system.
func TestRestoreSystemRecordsKeys(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	file := filepath.Join(home, ".ssh", "known_hosts")
	const live, own = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIB4n1oM8s0m6zQFZr6u2YwJ7mXr2p2x0M0p5m0bq5m0b", "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIC4n1oM8s0m6zQFZr6u2YwJ7mXr2p2x0M0p5m0bq5m0b"
	os.MkdirAll(filepath.Dir(file), 0o700)
	os.WriteFile(file, []byte("pc.local "+live+"\n"), 0o600)

	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, noAgent{t})
	target, err := h.SaveBackupTarget(BackupTarget{Name: "NAS", Address: "http://nas:8000/", User: "me", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	h.change(func() error {
		h.d.Devices = append(h.d.Devices, &Device{ID: "dev", Name: "pc", Host: "pc.local", SSH: true})
		h.backupTarget(target).PCs = map[string]BackupPC{"dev": {Name: "pc", Folder: "dev", Key: strings.Repeat("a", 64)}, "gone": {Name: "old", Folder: "gone", Key: strings.Repeat("a", 64)}}
		return nil
	})
	l := &LiveSystem{pc: remote.PC{Host: "192.0.2.1", Admin: "ubuntu", Shell: func(context.Context, string) (string, string, error) {
		return "@@step 1 1 files\n@@hostkey " + own + "\n", "", nil
	}}}
	disk := remote.LiveDisk{Path: "/dev/vda", Size: 1}
	for source, want := range map[string]string{"gone": live, "dev": own} { // a PC that is not in Hearthguard any more changes nothing
		os.WriteFile(file, []byte("pc.local "+live+"\n"), 0o600)
		var lines []string
		if err := h.RestoreSystem(t.Context(), l, target, source, "12345678", disk, func(l string) { lines = append(lines, l) }); err != nil {
			t.Fatal(source, err)
		}
		if b, _ := os.ReadFile(file); string(b) != "pc.local "+want+"\n" {
			t.Errorf("%s: %q", source, b)
		}
		if strings.Contains(strings.Join(lines, "\n"), "hostkey") {
			t.Error("the keys are nothing to show:", lines)
		}
	}
	// the PC is back nevertheless, nobody should erase it once more
	os.WriteFile(file, []byte("nonsense\n"), 0o600)
	if err := h.RestoreSystem(t.Context(), l, target, "dev", "12345678", disk, nil); err == nil || !strings.HasPrefix(err.Error(), "The PC is back") {
		t.Error(err)
	}
}
