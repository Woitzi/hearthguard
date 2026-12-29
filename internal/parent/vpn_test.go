package parent

import (
	"context"
	"errors"
	"net/netip"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/remote"
)

// vpnNet: PCs that answer at their address and, once they have joined, in the VPN.
type vpnNet struct {
	mu    sync.Mutex
	away  map[string]bool   // by address: does not answer
	ran   map[string]string // last script with root, by name of the PC
	lock  string            // this PC wants a password
	bad   string            // setting up the VPN fails on this PC
	stuck string            // switching it off fails on this PC
	keys  string            // start of the keys, another one = new keys
}

func (n *vpnNet) pc(d Device) remote.PC {
	return remote.PC{Shell: func(_ context.Context, s string) (string, string, error) {
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.away[d.Host] {
			return "", "no route", errors.New("exit 255")
		}
		name := d.Name
		if name == "" {
			name = d.Host
		}
		key := (name + strings.Repeat("A", 43))[:43-len(n.keys)] + n.keys + "="
		switch {
		case strings.Contains(s, "@@machine"):
			return "@@machine\n" + d.Host + "\n@@host\n" + d.Host + "\n@@end\n", "", nil
		case strings.Contains(s, "ip -4 route show"):
			return "default via 10.0.0.1\n192.168.1.0/24 dev eth0\n", "", nil
		case strings.Contains(s, "latest-handshakes 2>"):
			return "laptop" + strings.Repeat("A", 37) + "=\t990\nnow 1000\n", "", nil
		case strings.Contains(s, "as_root") && n.lock == name:
			return "", "", exec.Command("sh", "-c", "exit 91").Run()
		case strings.Contains(s, "PublicKey") && n.bad == name, strings.Contains(s, "vpn-leave --on") && n.stuck == name:
			return "", "@vpn-port", errors.New("exit 1")
		case strings.Contains(s, "as_root sh"), strings.Contains(s, "as_root_input "):
			n.ran[name] = s
			return key + "\n", "", nil
		}
		return "", "", nil
	}}
}

func TestVPN(t *testing.T) {
	ctx := t.Context()
	n := &vpnNet{away: map[string]bool{}, ran: map[string]string{}}
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, noAgent{t})
	h.pc = n.pc
	g, _ := h.AddOffice("Office")
	id := map[string]string{}
	for _, name := range []string{"hub", "laptop", "desk"} {
		var err error
		if id[name], err = h.AddSSHDevice(ctx, name, "boss", g); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.JoinVPN(ctx, id["laptop"]); !errors.Is(err, ErrNoVPN) {
		t.Errorf("joined nothing: %v", err)
	}
	for _, bad := range []string{"", "-x", "a b", "a;b", "a'b"} {
		if h.SetUpVPN(ctx, id["hub"], bad, 51830) == nil {
			t.Errorf("address %q accepted", bad)
		}
	}
	if err := h.SetUpVPN(ctx, id["hub"], "vpn.example.org", 51830); err != nil {
		t.Fatal(err)
	}
	if _, err := h.JoinVPN(ctx, id["hub"]); err == nil {
		t.Error("the server joined itself")
	}
	if ok, err := h.JoinVPN(ctx, id["laptop"]); err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	if ok, err := h.JoinVPN(ctx, id["desk"]); err != nil || ok { // never seen by the server
		t.Fatalf("%v %v", ok, err)
	}
	v, laptop := h.VPN(), h.vpnDevices()[0].VPN
	if !v.Net.Contains(netip.MustParseAddr(laptop.IP)) || laptop.IP == v.serverIP().String() || laptop.IP == h.vpnDevices()[1].VPN.IP {
		t.Errorf("%+v %+v", v, laptop)
	}
	if s := n.ran["hub"]; !strings.Contains(s, "PublicKey = laptopA") || !strings.Contains(s, "PublicKey = deskA") {
		t.Errorf("server does not know both: %s", s)
	}
	if list, err := h.VPNStates(ctx); err != nil || len(list) != 2 || !list[0].Now || !list[1].Seen.IsZero() {
		t.Errorf("%+v %v", list, err)
	}

	// at home it only answers through the VPN, and back in the office directly again
	over := func() bool {
		for _, d := range h.Children()[0].Devices {
			if d.ID == id["laptop"] {
				return d.OverVPN
			}
		}
		return false
	}
	for _, away := range []bool{true, false} {
		n.away["laptop"], n.away[laptop.IP] = away, !away
		if err := h.probe(ctx, id["laptop"], true); err != nil || over() != away {
			t.Errorf("away %v: %v, over the VPN: %v", away, err, over())
		}
		cmd, _ := h.ConsoleCommand(id["laptop"])
		if got := strings.Contains(strings.Join(cmd, " "), "ProxyCommand"); got != away {
			t.Errorf("console: %v", cmd)
		}
	}

	// a password that is missing on the server is asked for before anything happens
	n.lock, n.ran = "hub", map[string]string{}
	_, leave := h.LeaveVPN(ctx, id["laptop"])
	_, end := h.EndVPN(ctx)
	for _, err := range []error{leave, end, h.SetUpVPN(ctx, id["hub"], "x.example.org", 1)} {
		if !isPasswordError(err) || len(n.ran) != 0 {
			t.Errorf("%v, already done: %v", err, n.ran)
		}
	}
	// if the server refuses the new port, the PCs get the old address back
	n.lock, n.bad = "", "hub"
	if err := h.SetUpVPN(ctx, id["hub"], "x.example.org", 1); err == nil || !strings.Contains(n.ran["laptop"], "vpn.example.org:51830") || h.VPN().Port != 51830 {
		t.Errorf("%v %s", err, n.ran["laptop"])
	}
	n.bad = ""

	// an offline server stops it before the PC has settings that lead nowhere
	n.away["hub"] = true
	if _, err := h.LeaveVPN(ctx, id["desk"]); err == nil {
		t.Error("left without the server")
	}
	n.away["hub"] = false
	h.LeaveVPN(ctx, id["desk"])
	n.away["hub"] = true
	if _, err := h.JoinVPN(ctx, id["desk"]); err == nil || len(h.vpnDevices()) != 1 {
		t.Errorf("joined without the server: %v", err)
	}
	n.away["hub"] = false
	if _, err := h.JoinVPN(ctx, id["desk"]); err != nil {
		t.Error(err)
	}
	if err := h.AddDevice(ctx, "hub", g); err == nil {
		t.Error("the server was replaced by an entry without the VPN")
	}
	// the server comes back from a backup: it hears who gets in, and the PCs hear its new key
	if err := h.vpnRestored(id["hub"]); err != nil {
		t.Fatal(err)
	}
	n.mu.Lock()
	n.keys, n.ran = "B", map[string]string{}
	n.mu.Unlock()
	h.refreshRestored(id["hub"], time.Hour) // has not started again yet
	if h.VPN().Restored.IsZero() {
		t.Error("refreshed too early")
	}
	h.refreshRestored(id["hub"], -time.Minute)
	h.vpnWork.Lock()
	h.vpnWork.Unlock()
	if v := h.VPN(); !v.Restored.IsZero() || !strings.HasSuffix(v.Key, "B=") || !strings.Contains(n.ran["laptop"], v.Key) || !strings.Contains(n.ran["hub"], "deskA") {
		t.Errorf("%+v %v", v, n.ran)
	}
	n.keys = ""

	for _, name := range []string{"hub", "laptop"} {
		if h.RemoveDevice(ctx, id[name], true) == nil {
			t.Errorf("%s removed with access", name)
		}
	}
	// a new address reaches everybody who is there, the others are named
	n.away["desk"], n.away[h.vpnDevices()[1].VPN.IP] = true, true
	if err := h.SetUpVPN(ctx, id["hub"], "new.example.org", 51840); err == nil || !strings.Contains(err.Error(), "desk") {
		t.Errorf("%v", err)
	}
	if !strings.Contains(n.ran["laptop"], "new.example.org:51840") || h.VPN().Port != 51840 {
		t.Error("new address not passed on")
	}
	// a lost PC is locked out although it cannot be reached
	if note, err := h.LeaveVPN(ctx, id["desk"]); err != nil || note == "" || strings.Contains(n.ran["hub"], "deskA") {
		t.Errorf("%q %v", note, err)
	}
	// without the server nobody can be locked out, and it says so
	n.away["hub"] = true
	if _, err := h.LeaveVPN(ctx, id["laptop"]); err == nil || len(h.vpnDevices()) != 1 {
		t.Errorf("%v", err)
	}
	if missed, err := h.EndVPN(ctx); err != nil || len(missed) != 1 || missed[0] != "hub" || h.VPN().On() || len(h.vpnDevices()) != 0 {
		t.Errorf("%v %v", missed, err)
	}
}

func TestFreeNet(t *testing.T) {
	p, err := freeNet([]netip.Prefix{netip.MustParsePrefix("0.0.0.0/0"), netip.MustParsePrefix("10.0.0.0/8")})
	if err != nil || !strings.HasPrefix(p.String(), "172.") {
		t.Errorf("%v %v", p, err)
	}
	if _, err := freeNet([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12")}); err == nil {
		t.Error("found one that is in use")
	}
}

func TestRouterVPN(t *testing.T) {
	ctx := t.Context()
	n := &vpnNet{away: map[string]bool{"127.0.0.9": true}, ran: map[string]string{}}
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, noAgent{t})
	h.pc = n.pc
	g, _ := h.AddOffice("Office")
	laptop, _ := h.AddSSHDevice(ctx, "laptop", "boss", g)
	desk, _ := h.AddSSHDevice(ctx, "desk", "boss", g)
	key := strings.Repeat("a", 42) + "A="
	v, err := remote.ParseRouterVPN("[Interface]\nPrivateKey = " + key + "\nAddress = 127.0.0.9/32\n[Peer]\nPublicKey = " + key + "\nEndpoint = vpn.example.org:51820\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.JoinRouterVPN(ctx, laptop, v); !errors.Is(err, ErrNoVPN) {
		t.Errorf("joined nothing: %v", err)
	}
	if _, err := h.SetVPNRouter(ctx, "a;b", 51820); err == nil {
		t.Error("bad address accepted")
	}
	if old, err := h.SetVPNRouter(ctx, " home.example.org ", 51821); err != nil || len(old) > 0 {
		t.Fatal(old, err)
	}
	if ok, err := h.JoinRouterVPN(ctx, laptop, v); err != nil || ok { // at home it does not answer there
		t.Fatal(ok, err)
	}
	if _, err := h.JoinRouterVPN(ctx, desk, v); err == nil {
		t.Error("the same file for two PCs")
	}
	if s := n.ran["laptop"]; !strings.Contains(s, "home.example.org:51821") || strings.Contains(s, "vpn.example.org") {
		t.Error("not the address from the settings:", s)
	}
	read := func(ip, server string) remote.RouterVPN {
		v, err := remote.ParseRouterVPN("[Interface]\nPrivateKey = " + key + "\nAddress = " + ip + "/32\n[Peer]\nPublicKey = " + strings.Repeat(server, 42) + "A=\n")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if _, err := h.JoinRouterVPN(ctx, desk, read("127.0.0.7", "b")); err == nil {
		t.Error("file of a different router accepted")
	}
	other := read("127.0.0.8", "a")
	if _, err := h.JoinRouterVPN(ctx, laptop, other); err == nil {
		t.Error("a second file might cut the only way to the PC")
	}
	n.bad = "desk"
	if _, err := h.JoinRouterVPN(ctx, desk, other); err == nil {
		t.Error("failure not reported")
	}
	n.stuck = "laptop" // switching it off fails there: the address is still needed
	if _, err := h.LeaveVPN(ctx, laptop); err == nil {
		t.Error("failure not reported")
	}
	n.bad, n.stuck = "", ""
	for _, d := range h.Children()[0].Devices {
		if (d.ID == laptop) != (d.RouterVPN != "") {
			t.Errorf("%s: %q", d.Name, d.RouterVPN)
		}
	}
	if h.RemoveDevice(ctx, laptop, true) == nil || h.SetUpVPN(ctx, desk, "vpn.example.org", 51830) == nil {
		t.Error("removed or made a server while it is in the VPN of the router")
	}
	for _, away := range []bool{true, false} {
		n.away["laptop"], n.away["127.0.0.9"] = away, !away
		cmd, err := h.ConsoleCommand(laptop)
		if got := strings.Contains(strings.Join(cmd, " "), "HostName=127.0.0.9 -o HostKeyAlias=laptop"); err != nil || got != away {
			t.Errorf("away %v: %v %v", away, cmd, err)
		}
	}
	n.away["laptop"], n.away["127.0.0.9"] = true, true
	if note, err := h.LeaveVPN(ctx, laptop); err != nil || note == "" { // lost: it can still be forgotten
		t.Error(note, err)
	}
	if err := h.RemoveDevice(ctx, laptop, true); err != nil {
		t.Error(err)
	}
	if v, _ := h.VPNRouter(); v.Key != "" || v.Address == "" {
		t.Errorf("a wrong file would keep out the right ones: %+v", v)
	}

	// switching it off everywhere: nothing is forgotten if it fails on a PC that answers
	n.away = map[string]bool{"127.0.0.8": true, "127.0.0.9": true}
	if _, err := h.JoinRouterVPN(ctx, desk, v); err != nil {
		t.Fatal(err)
	}
	n.away["desk"] = true
	if missed, err := h.SetVPNRouter(ctx, "new.example.org", 51820); err != nil || len(missed) != 1 || missed[0] != "desk" {
		t.Error(missed, err)
	}
	n.away["desk"] = false
	if missed, err := h.SetVPNRouter(ctx, "new.example.org", 51820); err != nil || len(missed) > 0 || !strings.Contains(n.ran["desk"], "'new.example.org:51820'") {
		t.Error(missed, err)
	}
	n.stuck = "desk"
	if _, err := h.EndVPN(ctx); err == nil {
		t.Error("failure not reported")
	}
	if _, on := h.VPNRouter(); !on {
		t.Error("forgotten although it is still on")
	}
	n.stuck, n.away["desk"] = "", true
	if missed, err := h.EndVPN(ctx); err != nil || len(missed) != 1 {
		t.Error(missed, err)
	}
	if _, on := h.VPNRouter(); on {
		t.Error("still on")
	}
}
