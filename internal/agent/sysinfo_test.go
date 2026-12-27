package agent

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Fedora with dnf: a kernel installed since startup needs a restart; the running one and
// those installed before do not count.
func TestNewKernelNeedsRestart(t *testing.T) {
	root := t.TempDir()
	write := func(p, s string) {
		p = filepath.Join(root, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("proc/sys/kernel/osrelease", "6.1-running\n")
	write("usr/lib/modules/6.1-running/vmlinuz", "")
	write("usr/lib/modules/6.0-removed/extra", "") // leftovers without a kernel
	if sysInfo(root, time.Hour).RebootNeeded {
		t.Error("restart needed without a new kernel")
	}
	write("usr/lib/modules/6.2-new/vmlinuz", "")
	if !sysInfo(root, time.Hour).RebootNeeded {
		t.Error("new kernel not noticed")
	}
	if sysInfo(root, -time.Hour).RebootNeeded { // startup after the installation
		t.Error("kernel from before startup counts")
	}
}

func TestStagedUpdateNeedsRestart(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "run/ostree"), 0o755)
	os.WriteFile(filepath.Join(root, "run/ostree/staged-deployment"), nil, 0o644)
	if !sysInfo(root, time.Hour).RebootNeeded {
		t.Error("staged rpm-ostree update not noticed")
	}
}
