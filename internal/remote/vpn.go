package remote

import (
	"context"
	"errors"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// A small VPN with WireGuard, so that PCs outside the own network can be managed: they
// connect to one PC that is always on (the server), and SSH to them goes through that one.
// Only the server can reach them; they reach neither each other nor anything behind it.
// Every PC makes its private key itself, and the key never leaves it.

// VPNPeer is a PC in the VPN as the server knows it.
type VPNPeer struct{ IP, Key string }

var vpnKey = regexp.MustCompile(`^[A-Za-z0-9+/]{43}=$`)

const vpnCommon = `PATH=/usr/sbin:/usr/bin:/sbin:/bin; export PATH
umask 077
i=hearthguard dir=/etc/wireguard units=/etc/systemd/system
no() { echo "@vpn-$1" >&2; exit 1; }
packages() {
  [ ! -e /run/ostree-booted ] || no tool
  umask 022 # dnf creates its state with it; if only root can read that, nobody else can look for updates
  if command -v apt-get >/dev/null; then
    export DEBIAN_FRONTEND=noninteractive
    set -- apt-get -o DPkg::Lock::Timeout=120 install -y --no-install-recommends "$@"
    { "$@" || { apt-get update; "$@"; }; } >/dev/null 2>&1 || no install
  elif command -v dnf >/dev/null; then dnf install -y "$@" >/dev/null 2>&1 || no install
  else no tool; fi
  umask 077
}
own_key() {
  mkdir -p $dir || no write
  [ -s $dir/$i.key ] || { wg genkey > $dir/$i.key.new && mv $dir/$i.key.new $dir/$i.key; } || no write
  key=$(cat $dir/$i.key)
}
label() { ! command -v restorecon >/dev/null || restorecon -R $dir "$@" 2>/dev/null; }
readable() { chmod 644 "$@" || no write; }
start() { systemctl "$1" wg-quick@$i >/dev/null 2>&1 || fail start; systemctl enable wg-quick@$i >/dev/null 2>&1; }
firewalld() { command -v firewall-cmd >/dev/null && firewall-cmd --state >/dev/null 2>&1; }
ufw_on() { command -v ufw >/dev/null && LC_ALL=C ufw status | grep -q '^Status: active'; }
port() { # add|remove NUMBER
  if firewalld; then
    firewall-cmd --"$1"-port="$2/udp"; firewall-cmd --permanent --"$1"-port="$2/udp"
  elif ufw_on; then
    if [ "$1" = add ]; then ufw allow "$2/udp"; else ufw delete allow "$2/udp"; fi
  fi >/dev/null 2>&1
}
old() { sed -n "s/^$1 = //p" $dir/$i.conf 2>/dev/null; }
check_port() {
  if [ "$(old ListenPort)" != "$1" ] || ! systemctl -q is-active wg-quick@$i; then
    [ -z "$(ss -Hlun "sport = :$1")" ] || no port
  fi
}
remove() {
  systemctl disable --now hearthguard-vpn-renew.timer
  systemctl disable --now wg-quick@$i
  systemctl disable --now hearthguard-vpn-guard.service
  systemctl reset-failed wg-quick@$i
  nft delete table inet hearthguard_vpn
  p=$(old ListenPort); [ -z "$p" ] || port remove "$p"
  rm -f $dir/$i.conf $dir/$i.key $dir/$i.endpoint /etc/hearthguard-vpn.nft /etc/hearthguard-vpn-renew $units/hearthguard-vpn-guard.service $units/hearthguard-vpn-renew.service $units/hearthguard-vpn-renew.timer $units/wg-quick@$i.service.d/hearthguard.conf
  rmdir $units/wg-quick@$i.service.d
  systemctl daemon-reload
} >/dev/null 2>&1
fail() { [ -z "$first" ] || remove; no "$1"; } # a first attempt leaves nothing behind
prepare() { # FILE that only the other role has
  for n in 1 2 3 4 5 6 7 8 9 10; do # switched off a moment ago
    systemctl -q is-active hearthguard-vpn-leave.timer hearthguard-vpn-leave.service || break
    sleep 1
  done
  [ ! -e "$1" ] || remove # it could not be reached when that VPN was switched off
  ! grep -qs '^Table = off' $dir/$i.conf || remove # the same with the VPN of the router
  first=; [ -e $dir/$i.conf ] || first=1
}
`

// The rules for the server do not depend on the firewall there: Docker for example lets the
// PC pass on packets, and then the PCs in the VPN could get into the network behind it.
const vpnServer = `prepare $units/hearthguard-vpn-renew.timer
command -v wg >/dev/null && command -v wg-quick >/dev/null && command -v nft >/dev/null || packages wireguard-tools nftables
own_key
check_port "$2"
was=$(old ListenPort) address=$(old Address)
printf '[Interface]\nPrivateKey = %s\nAddress = %s\nListenPort = %s\n%s' "$key" "$1" "$2" "$3" > $dir/$i.conf.new && mv $dir/$i.conf.new $dir/$i.conf || no write
cat > /etc/hearthguard-vpn.nft <<'END' || no write
table inet hearthguard_vpn
delete table inet hearthguard_vpn
table inet hearthguard_vpn {
  chain input {
    type filter hook input priority -5; policy accept;
    iifname "hearthguard" ct state established,related accept
    iifname "hearthguard" drop
  }
  chain forward {
    type filter hook forward priority -5; policy accept;
    iifname "hearthguard" drop
    oifname "hearthguard" drop
  }
}
END
cat > $units/hearthguard-vpn-guard.service <<END || no write
[Unit]
Description=Hearthguard: PCs in the VPN reach nothing here
After=nftables.service firewalld.service ufw.service
# it throws away all rules when it starts again, ours as well
PartOf=nftables.service
ReloadPropagatedFrom=nftables.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=$(command -v nft) -f /etc/hearthguard-vpn.nft
ExecReload=$(command -v nft) -f /etc/hearthguard-vpn.nft

[Install]
WantedBy=multi-user.target
END
mkdir -p $units/wg-quick@$i.service.d
printf '[Unit]\nRequires=hearthguard-vpn-guard.service\nAfter=hearthguard-vpn-guard.service\n' > $units/wg-quick@$i.service.d/hearthguard.conf || no write
chmod 755 $units/wg-quick@$i.service.d
readable /etc/hearthguard-vpn.nft $units/hearthguard-vpn-guard.service $units/wg-quick@$i.service.d/hearthguard.conf
label /etc/hearthguard-vpn.nft $units
systemctl daemon-reload
nft -f /etc/hearthguard-vpn.nft 2>/dev/null || fail guard
systemctl enable hearthguard-vpn-guard.service >/dev/null 2>&1
if [ "$address" = "$1" ] && systemctl -q is-active wg-quick@$i; then # nobody loses the connection
  systemctl enable wg-quick@$i >/dev/null 2>&1
  wg-quick strip $i > $dir/$i.sync && wg syncconf $i $dir/$i.sync; ok=$?
  rm -f $dir/$i.sync
  [ $ok = 0 ] || fail start
else start restart; fi
[ -z "$was" ] || [ "$was" = "$2" ] || port remove "$was"
port add "$2"
printf '%s\n' "$key" | wg pubkey`

// The address of the server is not in the configuration: the name may not be known yet when
// the PC starts, and it may belong to a different address later. The timer takes care of both.
const vpnMember = `prepare $units/hearthguard-vpn-guard.service
command -v wg >/dev/null && command -v wg-quick >/dev/null || packages wireguard-tools
own_key
printf '[Interface]\nPrivateKey = %s\nAddress = %s/32\n\n[Peer]\nPublicKey = %s\nAllowedIPs = %s/32\nPersistentKeepalive = 25\n' "$key" "$1" "$3" "$2" > $dir/$i.conf.new || no write
` + vpnStay

// vpnStay: the rest for every PC that connects to a server, with $4 = its address
const vpnStay = `printf '%s\n' "$4" > $dir/$i.endpoint || no write
how=start
cmp -s $dir/$i.conf.new $dir/$i.conf || how=restart
mv $dir/$i.conf.new $dir/$i.conf || no write
cat > /etc/hearthguard-vpn-renew <<'END' || no write
# Started every minute by hearthguard-vpn-renew.timer: looks up the address of the server
# again if there has been no contact for three minutes.
PATH=/usr/sbin:/usr/bin:/sbin:/bin WG_ENDPOINT_RESOLUTION_RETRIES=1; export PATH WG_ENDPOINT_RESOLUTION_RETRIES
i=hearthguard
systemctl -q is-active wg-quick@$i || systemctl restart wg-quick@$i || exit 1
set -- $(wg show $i latest-handshakes)
[ -n "$1" ] || exit 1
age=$(( $(date +%s) - ${2:-0} ))
[ $age -lt 0 ] || [ $age -gt 180 ] || exit 0
wg set $i peer "$1" persistent-keepalive 0 # switching it on again makes WireGuard try at once
wg set $i peer "$1" endpoint "$(cat /etc/wireguard/$i.endpoint)" persistent-keepalive 25
END
printf '[Unit]\nDescription=Hearthguard: keep the VPN connected\n\n[Service]\nType=oneshot\nExecStart=/bin/sh /etc/hearthguard-vpn-renew\n' > $units/hearthguard-vpn-renew.service || no write
printf '[Unit]\nDescription=Hearthguard: keep the VPN connected\n\n[Timer]\nOnActiveSec=5\nOnUnitInactiveSec=60\nAccuracySec=5\n\n[Install]\nWantedBy=timers.target\n' > $units/hearthguard-vpn-renew.timer || no write
readable /etc/hearthguard-vpn-renew $units/hearthguard-vpn-renew.service $units/hearthguard-vpn-renew.timer
label /etc/hearthguard-vpn-renew $units
systemctl daemon-reload
start $how
systemctl enable --now hearthguard-vpn-renew.timer >/dev/null 2>&1 || fail start
sh /etc/hearthguard-vpn-renew >/dev/null 2>&1 # without the internet the timer does it later
printf '%s\n' "$key" | wg pubkey`

func vpnError(err error) error {
	if err == nil {
		return nil
	}
	for _, x := range [][2]string{
		{"@vpn-tool", i18n.T("WireGuard (wireguard-tools) is missing on this PC, and Hearthguard cannot install it on this system. Please install it there by hand.")},
		{"@vpn-install", i18n.T("WireGuard could not be installed on this PC. Please check its internet connection and its updates.")},
		{"@vpn-port", i18n.T("Another program on this PC already uses this UDP port. Please choose a different one.")},
		{"@vpn-guard", i18n.T("The firewall rules for the VPN could not be loaded, so it was not switched on.")},
		{"@vpn-start", i18n.T("WireGuard does not start on this PC. The reason is shown there by: journalctl -u wg-quick@hearthguard")},
		{"@vpn-write", i18n.T("The settings of the VPN could not be saved on this PC, e.g. because the disk is full.")},
		{"@vpn-off", i18n.T("The VPN is not running on the server.")},
	} {
		if strings.Contains(err.Error(), x[0]) {
			return errors.New(x[1])
		}
	}
	return err
}

func (p PC) vpn(ctx context.Context, password, script string, args ...string) (string, error) {
	call := "as_root sh -c " + Quote(vpnCommon+script) + " sh"
	for _, a := range args {
		call += " " + Quote(a)
	}
	out, err := p.root(ctx, password, call)
	return out, vpnError(err)
}

func publicKey(out string, err error) (string, error) {
	if err != nil {
		return "", err
	}
	key := strings.TrimSpace(out)
	if !vpnKey.MatchString(key) {
		return "", errors.New(i18n.T("the PC answered incompletely"))
	}
	return key, nil
}

// SetUpVPNServer makes the PC the server of the VPN, or brings it up to date: exactly these
// peers get in. address is its own one in the VPN with the size of the network. It returns
// the public key.
func (p PC) SetUpVPNServer(ctx context.Context, password string, address netip.Prefix, port int, peers []VPNPeer) (string, error) {
	var b strings.Builder
	for _, x := range peers {
		b.WriteString("\n[Peer]\nPublicKey = " + x.Key + "\nAllowedIPs = " + x.IP + "/32\n")
	}
	return publicKey(p.vpn(ctx, password, vpnServer, address.String(), strconv.Itoa(port), b.String()))
}

// JoinVPN connects the PC to the server; endpoint is its address on the internet with the
// port. Only the server is reached through the VPN, everything else stays as it is. It
// returns the public key.
func (p PC) JoinVPN(ctx context.Context, password, ip string, server VPNPeer, endpoint string) (string, error) {
	return publicKey(p.vpn(ctx, password, vpnMember, ip, server.IP, server.Key, endpoint))
}

// LeaveVPN removes everything about the VPN, on a member or the server. It happens a moment
// later, because this very connection may run through the VPN.
func (p PC) LeaveVPN(ctx context.Context, password string) error {
	_, err := p.vpn(ctx, password, `systemd-run --quiet --collect --unit=hearthguard-vpn-leave --on-active=1 --timer-property=AccuracySec=100ms /bin/sh -c "$1"`, vpnCommon+"remove")
	return err
}

// CheckVPNPort checks that root is available and that nothing else uses the UDP port.
func (p PC) CheckVPNPort(ctx context.Context, password string, port int) error {
	_, err := p.vpn(ctx, password, `check_port "$1"`, strconv.Itoa(port))
	return err
}

// CheckRoot does nothing but ask for the password if one is needed.
func (p PC) CheckRoot(ctx context.Context, password string) error {
	_, err := p.root(ctx, password, "as_root true")
	return err
}

// VPNContacts asks the server how long ago each PC was in contact, by public key; those that
// never were are missing. Connected ones are in contact at least every three minutes.
func (p PC) VPNContacts(ctx context.Context, password string) (map[string]time.Duration, error) {
	out, err := p.vpn(ctx, password, `wg show $i latest-handshakes 2>/dev/null || no off
echo "now $(date +%s)"`)
	if err != nil {
		return nil, err
	}
	return parseContacts(out), nil
}

func parseContacts(out string) map[string]time.Duration {
	at, now := map[string]int64{}, int64(0)
	for l := range strings.Lines(out) {
		if f := strings.Fields(l); len(f) == 2 {
			n, _ := strconv.ParseInt(f[1], 10, 64)
			if f[0] == "now" {
				now = n
			} else if n > 0 {
				at[f[0]] = n
			}
		}
	}
	m := map[string]time.Duration{}
	for k, n := range at {
		m[k] = time.Duration(max(now-n, 0)) * time.Second
	}
	return m
}

// Networks lists the networks the PC has routes to. Needs no root.
func (p PC) Networks(ctx context.Context) (list []netip.Prefix, err error) {
	out, err := p.run(ctx, "ip -4 route show table all")
	for l := range strings.Lines(out) {
		for _, f := range strings.Fields(l) {
			if n, err := netip.ParsePrefix(f); err == nil {
				list = append(list, n)
			}
		}
	}
	return list, err
}

// Reach checks whether the PC answers and is the expected one.
func (p PC) Reach(ctx context.Context) error {
	_, err := p.run(ctx, "true")
	return err
}

// Through returns the options for ssh to reach a PC at the address ip through another one. The
// name of the PC stays the same for ssh: its host key is known under it, and what the user has
// set for it in ~/.ssh/config still applies, e.g. a different port.
// ssh itself puts "exec" in front of the command.
func Through(host, admin, name, ip string) []string {
	cmd := "ssh -o BatchMode=yes -o ConnectTimeout=5 -o StrictHostKeyChecking=accept-new"
	if path := controlPath(); path != "" { // use the open connection if there is one
		cmd += " -o " + Quote("ControlPath="+path)
	}
	for _, x := range Identity() {
		cmd += " " + Quote(x)
	}
	cmd = strings.ReplaceAll(cmd+" -l "+Quote(admin), "%", "%%") + " -W '[%h]:%p' -- " + strings.ReplaceAll(Quote(host), "%", "%%")
	return []string{"-o", "HostName=" + ip, "-o", "HostKeyAlias=" + name, "-o", "ProxyCommand=" + cmd}
}
