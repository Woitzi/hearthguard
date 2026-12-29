package remote

import (
	"context"
	"net/netip"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestVPNScripts(t *testing.T) {
	for name, s := range map[string]string{"server": vpnServer, "member": vpnMember} {
		cmd := exec.Command("sh", "-n")
		cmd.Stdin = strings.NewReader(vpnCommon + s)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v %s", name, err, out)
		}
	}
	var ran string
	answer := strings.Repeat("A", 43) + "=\n"
	pc := PC{Shell: func(_ context.Context, s string) (string, string, error) { ran = s; return answer, "", nil }}
	key, err := pc.SetUpVPNServer(t.Context(), "", netip.MustParsePrefix("10.70.1.1/24"), 51830, []VPNPeer{{"10.70.1.2", "K="}})
	if err != nil || key+"\n" != answer || !strings.Contains(ran, "AllowedIPs = 10.70.1.2/32") || !strings.Contains(ran, "'10.70.1.1/24' '51830'") {
		t.Errorf("%q %v %s", key, err, ran)
	}
	answer = "something else\n"
	if _, err := pc.JoinVPN(t.Context(), "", "10.70.1.2", VPNPeer{"10.70.1.1", "K="}, "vpn.example.org:51830"); err == nil {
		t.Error("an answer without a key was accepted")
	}
}

func TestContacts(t *testing.T) {
	m := parseContacts("a=\t1000\nb=\t0\nc=\t1200\nnow 1100\n")
	if len(m) != 2 || m["a="] != 100*time.Second || m["c="] != 0 {
		t.Errorf("%v", m)
	}
}

func TestThrough(t *testing.T) {
	// ssh itself has to understand the options
	args := append([]string{"-G", "-F", "/dev/null"}, Through("hub%1", "boss", "laptop", "10.70.1.2")...)
	out, err := exec.Command("ssh", append(args, "laptop")...).Output()
	if err != nil {
		t.Skip("no ssh:", err)
	}
	for _, want := range []string{"hostkeyalias laptop", "hostname 10.70.1.2", "proxycommand ssh ", `-W '[%h]:%p' -- 'hub%%1'`, "ssh-%%C'"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("%q missing in %s", want, out)
		}
	}
}
