package parent

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/remote"
)

func keys(l []Warning) string {
	var out []string
	for _, w := range l {
		out = append(out, w.Key())
	}
	return strings.Join(out, " ")
}

func TestChecked(t *testing.T) {
	now := time.Now()
	disk := func(total, used float64) []remote.Disk {
		return []remote.Disk{{Mount: "/", Used: uint64(used * 1e9), Total: uint64(total * 1e9), Free: uint64((total - used) * 1e9)}}
	}
	w := checked(nil, remote.Health{Disks: disk(100, 95), Security: 3, Failed: []string{"cups"}}, true, now.Add(-time.Hour), now)
	if keys(w) != "disk// security/ restart/ service/cups" || w[0].N != 95 || w[1].N != 3 {
		t.Fatalf("%+v", w)
	}
	w[3].Ignored = true
	later := now.Add(24 * time.Hour)
	w = checked(w, remote.Health{Disks: disk(100, 89), Unknown: []string{"security"}, Failed: []string{"cups"}}, true, now.Add(-time.Hour), later)
	if keys(w) != "disk// security/ restart/ service/cups unchecked/" || !w[1].Since.Equal(now) || !w[2].Since.Equal(now) || !w[3].Ignored {
		t.Errorf("not remembered: %+v", w)
	}
	w = checked(w, remote.Health{Disks: disk(100, 80)}, true, later.Add(-time.Hour), later)
	if keys(w) != "restart/" || !w[0].Since.Equal(later) {
		t.Errorf("restarted since: %+v", w)
	}
	for _, d := range []struct {
		total, used float64
		full        bool
	}{{100, 89, false}, {100, 91, true}, {4000, 3700, false}, {4000, 3960, true}, {0, 0, false}} {
		if diskFull(disk(d.total, d.used)[0], false) != d.full {
			t.Error(d)
		}
	}
}

func TestCheckWarnings(t *testing.T) {
	ctx := context.Background()
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, noAgent{t})
	now := time.Now()
	h.Now = func() time.Time { return now }
	uptime, health, checks, down := "1000.0 1", "", 0, false
	h.pc = func(Device) remote.PC {
		return remote.PC{Shell: func(_ context.Context, script string) (string, string, error) {
			switch {
			case down:
				return "", "", errors.New("timeout")
			case strings.Contains(script, "unknown services"):
				checks++
				return health, "", nil
			}
			return "@@machine\nm\n@@host\npc\n@@uptime\n" + uptime + "\n@@reboot\nyes\n@@end\n", "", nil
		}}
	}
	g, _ := h.AddOffice("A")
	id, err := h.AddSSHDevice(ctx, "pc", "boss", g)
	if err != nil {
		t.Fatal(err)
	}
	check := func() string {
		h.SyncAll(ctx)
		var out []string
		news, _ := h.CheckWarnings(ctx)
		for _, n := range news {
			out = append(out, n.Key())
		}
		return strings.Join(out, " ")
	}
	due := func() string {
		w, _ := h.Children()[0].Devices[0].DueWarnings(now)
		return keys(w)
	}
	health = "@@disks\n/dev/a 100 10 90 10% /\n@@security\nopenssl\n@@failed\ncups.service\n@@end\n"
	if n := check(); n != "service/cups" || due() != "security/ service/cups" {
		t.Errorf("%q %q", n, due())
	}
	if n := check(); n != "" || checks != 1 {
		t.Errorf("%q, %d checks", n, checks)
	}
	uptime = "5.0 1" // restarted
	if check(); checks != 2 {
		t.Error("not checked after the restart")
	}
	h.CheckSoon(id)
	if check(); checks != 3 {
		t.Error("not checked on demand")
	}
	if err := h.IgnoreWarning(id, "service/cups", true); err != nil || due() != "security/" {
		t.Errorf("%v %q", err, due())
	}
	now = now.Add(73 * time.Hour)
	uptime = "263000.0 1"
	if n := check(); n != "security/ restart/" && n != "restart/ security/" {
		t.Errorf("%q", n)
	}
	h, _ = Open(h.Path, time.Local, noAgent{t}) // nothing twice after a restart of the app
	h.Now = func() time.Time { return now }
	h.pc = func(Device) remote.PC {
		return remote.PC{Shell: func(context.Context, string) (string, string, error) { return "", "", errors.New("timeout") }}
	}
	if n := check(); n != "" || due() != "security/" { // off: no restart needed
		t.Errorf("%q %q", n, due())
	}
	now = now.Add(20 * 24 * time.Hour) // holidays, this PC was off as well
	if n := check(); n != "" {
		t.Errorf("%q", n)
	}
	n := ""
	for range 4 {
		now = now.Add(24 * time.Hour)
		n += check()
	}
	if n != "unseen/" {
		t.Errorf("%q", n)
	}
}

func TestCheckFails(t *testing.T) {
	ctx := context.Background()
	h, id, _ := debianServer(t) // it does not know the script, so the answer has no drives
	now := time.Now()
	h.Now = func() time.Time { return now }
	h.SyncAll(ctx)
	if _, err := h.CheckWarnings(ctx); err == nil {
		t.Error("an incomplete check looks like a good one")
	}
	if w, _ := h.Children()[0].Devices[0].DueWarnings(now); len(w) != 0 {
		t.Errorf("%+v", w)
	}
	now = now.Add(25 * time.Hour)
	if w, _ := h.Children()[0].Devices[0].DueWarnings(now); keys(w) != "unchecked/" {
		t.Errorf("%+v", w)
	}
	if err := h.RemoveDevice(ctx, id, false); err != nil || len(h.checks) != 0 {
		t.Errorf("%v %v", err, h.checks)
	}
}
