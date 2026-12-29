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
	for name, s := range map[string]string{"server": vpnServer, "member": vpnMember, "router": vpnRouter} {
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

func TestRouterVPN(t *testing.T) {
	k := func(c string) string { return strings.Repeat(c, 42) + "A=" }
	good := "\ufeff[Interface]\r\nPrivateKey = " + k("a") + "\r\nAddress = fd00::3/128, 192.168.4.3/32\r\nDNS = 192.168.4.1\r\nMTU = 1280\r\n\r\n[Peer]\r\nPublicKey=" + k("b") +
		"\r\nPresharedKey = " + k("c") + "\r\nAllowedIPs = 0.0.0.0/0\r\nEndpoint = vpn.example.org:51820 # home\r\n"
	v, err := ParseRouterVPN(good)
	if err != nil || v.IP != "192.168.4.3" || v.Host != "vpn.example.org" || v.Port != 51820 || v.private != k("a") || v.public != k("b") || v.preshared != k("c") {
		t.Fatalf("%+v %v", v, err)
	}
	if _, err := ParseRouterVPN(strings.Replace(good, "PresharedKey", "#", 1)); err != nil {
		t.Error("without the third key:", err)
	}
	for _, bad := range []string{"", "hello", strings.Replace(good, "PrivateKey", "#", 1), strings.Replace(good, "PublicKey", "#", 1), strings.Replace(good, k("b"), "$(id)", 1),
		strings.Replace(good, k("c"), "x", 1), strings.Replace(good, "192.168.4.3", "a;b", 1), good + "[Peer]\nPublicKey = " + k("d"), strings.Replace(good, ":51820", "", 1),
		strings.Replace(good, ":51820", ":x", 1), strings.Replace(good, "1280", "9;id", 1)} {
		if _, err := ParseRouterVPN(bad); err == nil {
			t.Errorf("accepted: %q", bad)
		}
	}
	ran := ""
	pc := PC{Shell: func(_ context.Context, s string) (string, string, error) { ran = s; return k("e") + "\n", "", nil }}
	if err := pc.JoinRouterVPN(t.Context(), "", v); err != nil || !strings.Contains(ran, "'1280' 'vpn.example.org:51820'") {
		t.Errorf("%v %s", err, ran)
	}
	if strings.Count(ran, k("a")) != 1 || !strings.Contains(ran, "as_root_input '"+k("a")) {
		t.Error("the private key is in the arguments, everybody there can see them")
	}
}
