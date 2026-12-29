package remote

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// Many routers bring a WireGuard server of their own (UniFi, FRITZ!Box, OpenWrt …). A PC can
// use that as well: the router makes a file for each client, and Hearthguard sets the PC up
// with it. This PC then reaches it at its address in that VPN.

// RouterVPN is what is needed from such a file.
type RouterVPN struct {
	IP                         string // of the PC in the VPN
	private, public, preshared string
	Host                       string // address of the router on the internet
	Port                       int
	mtu                        int // 0 = not in the file
}

// Key is the public key of the router.
func (v RouterVPN) Key() string { return v.public }

// ReadRouterVPN reads the file of a client.
func ReadRouterVPN(file string) (RouterVPN, error) {
	text, err := os.ReadFile(file)
	if err != nil {
		return RouterVPN{}, err
	}
	return ParseRouterVPN(string(text))
}

// ParseRouterVPN reads the configuration file of a WireGuard client.
func ParseRouterVPN(text string) (v RouterVPN, err error) {
	v.Port = 51820 // the usual one, if the file has no address
	bad := errors.New(i18n.T("This is not the file of a WireGuard client. In your router, please create a client for this PC and download its configuration file (.conf)."))
	section, peers := "", 0
	for l := range strings.Lines(strings.TrimPrefix(text, "\ufeff")) {
		l, _, _ = strings.Cut(l, "#")
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "[") {
			if section = strings.ToLower(l); section == "[peer]" {
				peers++
			}
			continue
		}
		k, val, _ := strings.Cut(l, "=")
		val = strings.TrimSpace(val)
		switch section + strings.ToLower(strings.TrimSpace(k)) {
		case "[interface]privatekey":
			v.private = val
		case "[interface]address":
			for a := range strings.SplitSeq(val, ",") {
				a, _, _ = strings.Cut(strings.TrimSpace(a), "/")
				if ip, err := netip.ParseAddr(a); err == nil && ip.Is4() && v.IP == "" {
					v.IP = ip.String()
				}
			}
		case "[interface]mtu":
			if v.mtu, err = strconv.Atoi(val); err != nil || v.mtu < 576 || v.mtu > 9000 {
				return v, bad
			}
		case "[peer]publickey":
			v.public = val
		case "[peer]presharedkey":
			v.preshared = val
		case "[peer]endpoint":
			host, port, err := net.SplitHostPort(val)
			if err != nil {
				return v, bad
			}
			v.Host = host
			if v.Port, err = strconv.Atoi(port); err != nil || v.Port < 1 || v.Port > 65535 {
				return v, bad
			}
		}
	}
	for _, k := range []string{v.private, v.public, v.preshared} {
		if raw, err := base64.StdEncoding.DecodeString(k); (err != nil || len(raw) != 32) && !(k == "" && v.preshared == "" && v.private != "" && v.public != "") {
			return v, bad
		}
	}
	if peers != 1 || v.IP == "" {
		return v, bad
	}
	return v, nil
}

// Only what the PC sends from its address in the VPN goes there, that is its answers to
// Hearthguard. Everything else keeps its way, so the VPN can stay on at home as well, even if
// both networks use the same addresses. The key is only in the configuration, not in the file
// for the PC's own one: the VPN of Hearthguard must never use a key that others have seen.
const vpnRouter = `prepare $units/hearthguard-vpn-guard.service
read -r key psk && [ -n "$key" ] || no write
command -v wg >/dev/null && command -v wg-quick >/dev/null || packages wireguard-tools
mkdir -p $dir && rm -f $dir/$i.key || no write
{ printf '[Interface]\nPrivateKey = %s\nAddress = %s/32\nTable = off\n' "$key" "$1"
  rule="ip -4 rule del from $1 lookup 51830 priority 5183"
  printf 'PostUp = while %s 2>/dev/null; do :; done; ip -4 rule add from %s lookup 51830 priority 5183\n' "$rule" "$1"
  printf 'PostUp = ip -4 route replace default dev %%i table 51830\n'
  [ "$3" = 0 ] || printf 'MTU = %s\n' "$3"
  printf 'PostDown = %s 2>/dev/null || true\n' "$rule"
  printf '\n[Peer]\nPublicKey = %s\n' "$2"
  [ -z "$psk" ] || printf 'PresharedKey = %s\n' "$psk"
  printf 'AllowedIPs = 0.0.0.0/0\nPersistentKeepalive = 25\n'
} > $dir/$i.conf.new || no write
` + vpnStay

// JoinRouterVPN sets the PC up with the file of a router. Who may talk to it through the VPN
// is up to the router; so this PC may also move to another network.
func (p PC) JoinRouterVPN(ctx context.Context, password string, v RouterVPN) error {
	_, err := publicKey(p.rootInput(ctx, password, v.private+" "+v.preshared, vpnCommon+vpnRouter,
		v.IP, v.public, strconv.Itoa(v.mtu), net.JoinHostPort(v.Host, strconv.Itoa(v.Port))))
	return vpnError(err)
}

// SetVPNEndpoint notes a new address of the router. A connection that works stays as it is; the
// PC uses the address as soon as there is no contact any more (see hearthguard-vpn-renew).
func (p PC) SetVPNEndpoint(ctx context.Context, password, endpoint string) error {
	_, err := p.vpn(ctx, password, `[ -e $dir/$i.endpoint ] || no off
printf '%s\n' "$1" > $dir/$i.endpoint.new && mv $dir/$i.endpoint.new $dir/$i.endpoint || no write`, endpoint)
	return err
}

// At returns the options for ssh to reach a PC at another address, under its usual name.
func At(name, ip string) []string {
	return []string{"-o", "HostName=" + ip, "-o", "HostKeyAlias=" + name}
}
