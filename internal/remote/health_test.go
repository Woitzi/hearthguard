package remote

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestParseHealth(t *testing.T) {
	h := parseHealth(sections(`@@ostree
@@disks
/dev/sda2 1000 950 50 95% /
/dev/sdb1 1000 1000 0 100% /run/media/sam/STICK
@@security
@@old
yes
@@security
libssl3
openssl
@@failed
cups.service
@@end
`))
	if len(h.Disks) != 1 || h.Disks[0].Mount != "/" || h.Security != 2 || !h.ListsOld || len(h.Unknown) != 0 || !slices.Equal(h.Failed, []string{"cups"}) {
		t.Errorf("%+v", h)
	}
}

// what apt-get really prints, with the security source in different places
func TestSecurityLines(t *testing.T) {
	const out = `Inst libssl3 [3.0.1] (3.0.2 Debian-Security:12/stable-security [amd64])
Inst openssl [3.0.1] (3.0.2 Ubuntu:24.04/noble-updates, Ubuntu:24.04/noble-security [amd64]) []
Inst new-lib (1.0 Ubuntu:24.04/noble-security [amd64])
Inst my-security-tool [1] (2 Ubuntu:24.04/noble-updates [amd64])
Conf libssl3 (3.0.2 Debian-Security:12/stable-security [amd64])
`
	line := ""
	for l := range strings.Lines(healthScript) {
		if strings.Contains(l, "ecurity[^)]*)") {
			line = strings.TrimSpace(l)
		}
	}
	cmd := exec.Command("sh", "-c", "sim=$(cat); "+line)
	cmd.Stdin = strings.NewReader(out)
	got, err := cmd.Output()
	if err != nil || strings.Join(strings.Fields(string(got)), " ") != "libssl3 openssl new-lib" {
		t.Errorf("%q %v", got, err)
	}
}

// The real script must run in a plain sh and end completely on this PC, too.
func TestHealthHere(t *testing.T) {
	pc := PC{Shell: func(ctx context.Context, script string) (string, string, error) {
		cmd := exec.CommandContext(ctx, "sh", "-s")
		cmd.Stdin = strings.NewReader(script)
		out, err := cmd.Output()
		return string(out), "", err
	}}
	h, err := pc.Health(context.Background())
	if err != nil || len(h.Disks) == 0 {
		t.Errorf("%+v %v", h, err)
	}
	t.Logf("%+v", h)
}

func TestHealthUnknown(t *testing.T) {
	h := parseHealth(sections("@@ostree\nyes\n@@disks\n@@unknown\nsystem\n@@unknown\nservices\n@@end\n"))
	if !slices.Equal(h.Unknown, []string{"system", "services", "disks"}) {
		t.Errorf("%+v", h)
	}
	disks := parseDisks(sections("@@ostree\nyes\n@@disks\n/dev/a 100 90 5 95% /etc\n/dev/a 100 90 5 95% /var\n/dev/b 100 10 90 10% /var/home\n"))
	if len(disks) != 2 || disks[0].Mount != "/" || disks[0].Free != 5 || disks[1].Mount != "/var/home" {
		t.Errorf("%+v", disks)
	}
}
