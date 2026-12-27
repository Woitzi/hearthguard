package agent

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Woitzi/hearthguard/internal/protocol"
)

// sysInfo: overview of the PC. Only quick reads, no package manager is started.
func sysInfo(root string, uptime time.Duration) *protocol.SysInfo {
	path := func(p string) string { return filepath.Join(root, p) }
	info := &protocol.SysInfo{UptimeSeconds: int64(uptime / time.Second)}
	b, _ := os.ReadFile(path("/etc/os-release"))
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "PRETTY_NAME="); ok {
			info.OS = strings.Trim(v, `"'`)
		}
	}
	// /var: on atomic systems / is a read-only image that is always full
	var fs syscall.Statfs_t
	if syscall.Statfs(path("/var"), &fs) == nil {
		info.DiskFree, info.DiskTotal = fs.Bavail*uint64(fs.Bsize), fs.Blocks*uint64(fs.Bsize)
	}
	// an update is installed and waits for a restart (Fedora Atomic/Bazzite, Debian/Ubuntu)
	for _, p := range []string{"/run/ostree/staged-deployment", "/run/reboot-required"} {
		if _, err := os.Stat(path(p)); err == nil {
			info.RebootNeeded = true
		}
	}
	info.RebootNeeded = info.RebootNeeded || newKernel(root, uptime)
	return info
}

// newKernel: was another kernel installed since startup? Fedora with dnf leaves no marker
// file like the ones above. The change time of the kernel file is the time of installation
// (its modification time comes from the package). On atomic systems only the running
// kernel is visible here, so this never applies there.
func newKernel(root string, uptime time.Duration) bool {
	b, err := os.ReadFile(filepath.Join(root, "/proc/sys/kernel/osrelease"))
	if err != nil {
		return false
	}
	booted := time.Now().Add(-uptime)
	kernels, _ := filepath.Glob(filepath.Join(root, "/usr/lib/modules/*/vmlinuz"))
	for _, k := range kernels {
		var st syscall.Stat_t
		if filepath.Base(filepath.Dir(k)) != strings.TrimSpace(string(b)) && syscall.Stat(k, &st) == nil &&
			time.Unix(st.Ctim.Unix()).After(booted) {
			return true
		}
	}
	return false
}
