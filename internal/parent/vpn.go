package parent

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// PCs outside the own network, e.g. in the home office, are managed through a VPN (see
// remote/vpn.go). This PC is not in it: its SSH connections go through the server.

// VPN: which PC is the server and how the others find it.
type VPN struct {
	Server  string       `json:"server"`  // device ID
	Address string       `json:"address"` // on the internet: name or IP
	Port    int          `json:"port"`    // UDP
	Net     netip.Prefix `json:"net"`     // the server has the first address
	Key     string       `json:"key"`     // public key of the server
	// Restored: the server went back to an earlier state then and may let in the wrong PCs
	Restored time.Time `json:"restored,omitzero"`
}

// On: a VPN is set up.
func (v VPN) On() bool { return v.Key != "" }

// Endpoint is the address of the server with the port.
func (v VPN) Endpoint() string { return net.JoinHostPort(v.Address, strconv.Itoa(v.Port)) }

func (v VPN) serverIP() netip.Addr { return v.Net.Addr().Next() }

// VPNMember: the address of a PC in the VPN and its public key ("" = not in it).
type VPNMember struct {
	IP  string `json:"ip"`
	Key string `json:"key,omitempty"`
}

// DefaultVPNPort is not the usual one of WireGuard, which routers often use themselves.
const DefaultVPNPort = 51830

// ErrNoVPN: there is no VPN yet.
var ErrNoVPN = errors.New(i18n.T("Please set up the VPN in the settings first."))

// VPNPending: the PC is set up, but it has not reached the server yet.
var VPNPending = i18n.T("The PC is set up, but it has not reached the server yet. If it is in the same network as the server, that may be normal: many routers do not allow this way from inside. Otherwise please check the port forwarding in the router (UDP) and the address.")

var vpnHost = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$`)

func (h *Household) VPN() VPN {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	return h.d.VPN
}

// inVPN says why a PC cannot be removed: only the server ends its access.
func (h *Household) inVPN(id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	d := h.device(id)
	switch {
	case h.d.VPN.On() && h.d.VPN.Server == id:
		return errors.New(i18n.T("This PC is the server of the VPN. Please switch the VPN off in the settings first."))
	case d != nil && d.RouterVPN != "":
		return errors.New(i18n.T("This PC uses the VPN of your router. Please switch that off in its settings first."))
	case d != nil && d.VPN.IP != "":
		return errors.New(i18n.T("This PC has access to the VPN. Please switch off \"Home office\" in its settings first."))
	}
	return nil
}

// ── The way to a PC ──

// route returns the access to a PC. If it is in the VPN, it finds out whether the PC answers
// directly or through the VPN; the way that worked last is tried first. Nothing else is done on
// the way, so trying twice does no harm.
func (h *Household) route(d Device) (remote.PC, error) {
	if !d.HasVPN() {
		return h.access(d, false), nil
	}
	h.mu.Lock()
	over := h.overVPN[d.ID]
	h.mu.Unlock()
	var direct error
	for _, vpn := range []bool{over, !over} {
		pc := h.access(d, vpn)
		err := h.reach(pc)
		if err == nil {
			h.mu.Lock()
			if h.overVPN == nil {
				h.overVPN = map[string]bool{}
			}
			h.overVPN[d.ID] = vpn
			h.mu.Unlock()
			return pc, nil
		}
		if !vpn {
			direct = err
		}
	}
	return remote.PC{}, direct
}

// HasVPN: there is a second way to the PC, through the VPN of Hearthguard or of the router.
func (d Device) HasVPN() bool { return d.VPN.Key != "" || d.RouterVPN != "" }

func (h *Household) reach(pc remote.PC) error {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	return pc.Reach(ctx)
}

// access to a PC, directly or through its VPN
func (h *Household) access(d Device, vpn bool) remote.PC {
	h.mu.Lock()
	mk, server := h.pc, h.device(h.d.VPN.Server)
	pc, ip := remote.PC{Host: d.Host, Admin: d.Admin, Local: d.Local}, ""
	if vpn && d.RouterVPN != "" {
		ip, pc.Options = d.RouterVPN, remote.At(d.Host, d.RouterVPN)
	} else if vpn && server != nil {
		ip, pc.Options = d.VPN.IP, remote.Through(server.Host, server.Admin, d.Host, d.VPN.IP)
	}
	h.mu.Unlock()
	if mk != nil { // tests: the PC answers at each address by itself
		x, options := d, pc.Options
		if ip != "" {
			x.Host = ip
		}
		pc = mk(x)
		pc.Options = options
	}
	if d.SSH { // the ID of the others belongs to the service, which checks it itself
		pc.ID = d.ID
	}
	pc.Root = d.Root
	return pc
}

// ── Setting it up ──

func checkVPNAddress(address string, port int) error {
	if _, err := netip.ParseAddr(address); err != nil && !vpnHost.MatchString(address) {
		return errors.New(i18n.T("address missing or invalid (host name or IP only)"))
	}
	if port < 1 || port > 65535 {
		return errors.New(i18n.T("The port must be between 1 and 65535."))
	}
	return nil
}

// freeNet picks a network that overlaps with none of these.
func freeNet(used []netip.Prefix) (netip.Prefix, error) {
	for i := range 400 {
		a := [4]byte{10, byte(64 + rand.IntN(190)), byte(rand.IntN(256)), 0}
		if i >= 200 { // all of 10.x.x.x may be in use there
			a[0], a[1] = 172, byte(16+rand.IntN(16))
		}
		p := netip.PrefixFrom(netip.AddrFrom4(a), 24)
		if !slices.ContainsFunc(used, func(u netip.Prefix) bool { return u.Bits() > 0 && u.Overlaps(p) }) {
			return p, nil
		}
	}
	return netip.Prefix{}, errors.New(i18n.T("no free address range found for the VPN"))
}

// SetUpVPN makes a PC the server, or changes the address or port of the VPN. PCs that could
// not be told about a new address are named in the error; the change applies nevertheless.
func (h *Household) SetUpVPN(ctx context.Context, server, address string, port int) error {
	h.vpnWork.Lock()
	defer h.vpnWork.Unlock()
	address = strings.Trim(strings.TrimSpace(address), "[]")
	if err := checkVPNAddress(address, port); err != nil {
		return err
	}
	if !h.isSSH(server) {
		return ErrAgentless
	}
	if h.isLocal(server) { // the other PCs would have to come through here with ssh
		return remote.ErrLocal
	}
	if _, on := h.VPNRouter(); on {
		return errOtherVPN
	}
	old := h.VPN()
	v := VPN{Server: server, Address: address, Port: port, Net: old.Net, Key: old.Key}
	if old.On() && old.Server != server {
		return errors.New(i18n.T("The VPN already has a server. To use a different PC, please switch the VPN off first."))
	}
	if !old.On() {
		err := h.on(server, func(pc remote.PC, _ string) error {
			used, err := pc.Networks(ctx)
			if err == nil {
				v.Net, err = freeNet(used)
			}
			return err
		})
		if err != nil {
			return err
		}
	}
	var ids []string
	members := h.vpnDevices()
	for _, d := range members {
		ids = append(ids, d.ID)
	}
	if err := h.askPasswords(ctx, ids...); err != nil {
		return err
	}
	if err := h.on(server, func(pc remote.PC, pw string) error { return pc.CheckVPNPort(ctx, pw, port) }); err != nil {
		return err
	}
	// the PCs first: they may only be reachable as long as the server listens at the old port
	var missed []string
	moved := old.On() && old.Endpoint() != v.Endpoint()
	if moved {
		missed = h.joinAll(ctx, members, v)
	}
	err := h.refreshServer(ctx, v)
	var left *missedError
	if err != nil && !errors.As(err, &left) {
		if moved { // the server stays as it was, so they need the old address
			h.joinAll(context.WithoutCancel(ctx), members, old)
		}
		return err
	}
	if left == nil && len(missed) > 0 {
		left = &missedError{missed}
	}
	if left != nil {
		return left
	}
	return nil
}

// missedError names the PCs that could not be told about a change of the server.
type missedError struct{ names []string }

func (e *missedError) Error() string {
	return fmt.Sprintf(i18n.T("The server is ready, but these PCs could not be told about the change: %s. Once they can be reached, please switch \"Home office\" off and on again there."), strings.Join(e.names, ", "))
}

// refreshServer brings the server up to date and saves v. If the server has a new key, e.g.
// because its disk was replaced, the PCs get it, too.
func (h *Household) refreshServer(ctx context.Context, v VPN, without ...string) error {
	key, err := h.updateServer(ctx, v, without...)
	if err != nil {
		return err
	}
	renewed := v.Key != "" && v.Key != key
	v.Key, v.Restored = key, time.Time{}
	if err := h.change(func() error { h.d.VPN = v; return nil }); err != nil || !renewed {
		return err
	}
	members := slices.DeleteFunc(h.vpnDevices(), func(d Device) bool { return d.VPN.Key == "" || slices.Contains(without, d.ID) })
	if missed := h.joinAll(ctx, members, v); len(missed) > 0 {
		return &missedError{missed}
	}
	return nil
}

// vpnRestored: a PC goes back to an earlier state. If it is the server, that may bring back
// PCs that were locked out since, so it is brought up to date as soon as it has started again.
func (h *Household) vpnRestored(id string) error {
	if h.VPN().Server != id {
		return nil
	}
	return h.change(func() error { h.d.VPN.Restored = h.Now(); return nil })
}

// refreshRestored does that; uptime tells whether the PC has started since.
func (h *Household) refreshRestored(id string, uptime time.Duration) {
	if v := h.VPN(); v.Server != id || v.Restored.IsZero() || !h.Now().Add(-uptime).After(v.Restored) || !h.vpnWork.TryLock() {
		return
	}
	go func() {
		defer h.vpnWork.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if v := h.VPN(); v.On() {
			h.refreshServer(ctx, v) // if it fails, the next contact tries again
		}
	}()
}

func isPasswordError(err error) bool {
	var need *PasswordError
	return errors.As(err, &need)
}

// askPasswords returns a PasswordError if one of the PCs needs a password that is not known
// yet. This has to come first: once the VPN is changed, there may be no way back to a PC.
func (h *Household) askPasswords(ctx context.Context, ids ...string) error {
	errs := make([]error, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() {
			errs[i] = h.checkRoot(ctx, id)
		})
	}
	wg.Wait()
	for _, err := range errs {
		if isPasswordError(err) {
			return err
		}
	}
	return nil // the action itself reports the others
}

func (h *Household) checkRoot(ctx context.Context, id string) error {
	return h.on(id, func(pc remote.PC, pw string) error { return pc.CheckRoot(ctx, pw) })
}

// vpnDevices lists the PCs with an address in the VPN (copies).
func (h *Household) vpnDevices() (list []Device) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	for _, d := range h.d.Devices {
		if d.VPN.IP != "" {
			list = append(list, *d)
		}
	}
	return list
}

// updateServer tells the server who gets in: all members but those in without.
func (h *Household) updateServer(ctx context.Context, v VPN, without ...string) (key string, err error) {
	var peers []remote.VPNPeer
	for _, d := range h.vpnDevices() {
		if d.VPN.Key != "" && !slices.Contains(without, d.ID) {
			peers = append(peers, remote.VPNPeer(d.VPN))
		}
	}
	err = h.on(v.Server, func(pc remote.PC, pw string) (err error) {
		key, err = pc.SetUpVPNServer(ctx, pw, netip.PrefixFrom(v.serverIP(), v.Net.Bits()), v.Port, peers)
		return err
	})
	return key, err
}

func (h *Household) join(ctx context.Context, d Device, v VPN) (key string, err error) {
	err = h.on(d.ID, func(pc remote.PC, pw string) (err error) {
		key, err = pc.JoinVPN(ctx, pw, d.VPN.IP, remote.VPNPeer{IP: v.serverIP().String(), Key: v.Key}, v.Endpoint())
		return err
	})
	return key, err
}

// joinAll tells PCs about a change of the server and names those that could not be reached.
func (h *Household) joinAll(ctx context.Context, devices []Device, v VPN) (missed []string) {
	errs := make([]error, len(devices))
	var wg sync.WaitGroup
	for i, d := range devices {
		wg.Go(func() { _, errs[i] = h.join(ctx, d, v) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			missed = append(missed, devices[i].Name)
		}
	}
	return missed
}

// JoinVPN gives a PC access to the VPN. connected = it has already reached the server.
func (h *Household) JoinVPN(ctx context.Context, id string) (connected bool, err error) {
	h.vpnWork.Lock()
	defer h.vpnWork.Unlock()
	var d Device
	var v VPN
	fresh := false
	err = h.change(func() error { // reserves the address
		p := h.device(id)
		v = h.d.VPN
		switch {
		case p == nil:
			return ErrNotFound
		case !v.On():
			return ErrNoVPN
		case !p.SSH:
			return ErrAgentless
		case p.Local:
			return remote.ErrLocal
		case v.Server == id:
			return errors.New(i18n.T("This PC is the server of the VPN."))
		}
		if p.VPN.IP == "" {
			ip, err := h.freeIP(v)
			if err != nil {
				return err
			}
			p.VPN.IP, fresh = ip, true
		}
		d = *p
		return nil
	})
	if err != nil {
		return false, err
	}
	key := ""
	// without the server the PC would have settings that lead nowhere
	if err = h.checkRoot(ctx, v.Server); err == nil {
		key, err = h.join(ctx, d, v)
	}
	undo := func() {
		if fresh {
			h.change(func() error {
				if p := h.device(id); p != nil {
					p.VPN = VPNMember{}
				}
				return nil
			})
		}
	}
	if err != nil {
		undo()
		return false, err
	}
	err = h.change(func() error {
		p := h.device(id)
		if p == nil {
			return ErrNotFound
		}
		p.VPN.Key = key
		return nil
	})
	if err != nil {
		return false, err
	}
	if err := h.refreshServer(ctx, v); err != nil {
		var left *missedError
		if !errors.As(err, &left) {
			undo()
		}
		return false, err
	}
	for range 8 { // the PC tries every 5 seconds
		select {
		case <-ctx.Done():
			return false, nil
		case <-time.After(h.vpnPause()):
		}
		if m, err := h.contacts(ctx, v); err == nil {
			if _, ok := m[key]; ok {
				return true, nil
			}
		}
	}
	return false, nil
}

func (h *Household) vpnPause() time.Duration {
	if h.pc != nil { // tests
		return time.Millisecond
	}
	return 2 * time.Second
}

// freeIP: the first free address of the VPN. Call with h.mu held.
func (h *Household) freeIP(v VPN) (string, error) {
	used := map[string]bool{}
	for _, d := range h.d.Devices {
		used[d.VPN.IP] = true
	}
	for ip := v.serverIP().Next(); v.Net.Contains(ip.Next()); ip = ip.Next() { // the last one is for broadcasts
		if s := ip.String(); !used[s] {
			return s, nil
		}
	}
	return "", errors.New(i18n.T("The VPN is full."))
}

// LeaveVPN takes the access away. What counts is the server; if only the PC itself cannot be
// reached, its access is gone all the same and note says what is left there.
func (h *Household) LeaveVPN(ctx context.Context, id string) (note string, err error) {
	h.vpnWork.Lock()
	defer h.vpnWork.Unlock()
	h.mu.Lock()
	h.refresh()
	d := h.device(id)
	router := d != nil && d.RouterVPN != ""
	h.mu.Unlock()
	if router {
		reached, err := h.leaveRouterVPN(ctx, id)
		if err != nil {
			return "", err
		}
		if !reached {
			return i18n.T("The PC could not be reached, so it still has the access. Please delete its client in the router, then it no longer gets in."), nil
		}
		return i18n.T("The VPN is switched off on the PC. Please also delete its client in the router."), nil
	}
	v := h.VPN()
	if v.On() {
		if err := h.askPasswords(ctx, v.Server, id); err != nil {
			return "", err
		}
	}
	left := h.leave(ctx, id)
	if isPasswordError(left) || errors.Is(left, ErrNotFound) {
		return "", left
	}
	if v.On() {
		var missed *missedError
		if err := h.refreshServer(ctx, v, id); errors.As(err, &missed) {
			note = missed.Error()
		} else if err != nil {
			return "", err
		}
	}
	err = h.change(func() error {
		if d := h.device(id); d != nil {
			d.VPN = VPNMember{}
		}
		delete(h.overVPN, id)
		return nil
	})
	if err == nil && left != nil {
		if note != "" {
			note += "\n\n"
		}
		note += i18n.T("The access is gone. The PC itself could not be reached, so the settings of the VPN are still there; they no longer work.")
	}
	return note, err
}

func (h *Household) leave(ctx context.Context, id string) error {
	return h.on(id, func(pc remote.PC, pw string) error { return pc.LeaveVPN(ctx, pw) })
}

// EndVPN switches the VPN off everywhere and forgets it. missed names the PCs that could not
// be reached and still have the settings.
func (h *Household) EndVPN(ctx context.Context) (missed []string, err error) {
	h.vpnWork.Lock()
	defer h.vpnWork.Unlock()
	if _, on := h.VPNRouter(); on {
		return h.endRouterVPN(ctx)
	}
	v, devices := h.VPN(), h.vpnDevices()
	ids := []string{v.Server}
	for _, d := range devices {
		ids = append(ids, d.ID)
	}
	if err := h.askPasswords(ctx, ids...); err != nil {
		return nil, err
	}
	errs := make([]error, len(devices))
	var wg sync.WaitGroup
	for i, d := range devices {
		wg.Go(func() { errs[i] = h.leave(ctx, d.ID) })
	}
	wg.Wait()
	for i, err := range errs {
		if isPasswordError(err) {
			return nil, err
		} else if err != nil {
			missed = append(missed, devices[i].Name)
		}
	}
	if v.On() { // last, the others may only be reachable through it
		if err := h.leave(ctx, v.Server); isPasswordError(err) {
			return nil, err
		} else if err != nil {
			missed = append(missed, h.deviceName(v.Server))
		}
	}
	return missed, h.change(func() error {
		h.d.VPN = VPN{}
		for _, d := range h.d.Devices {
			d.VPN = VPNMember{}
		}
		h.overVPN = nil
		return nil
	})
}

// VPNState: how a PC is doing in the VPN.
type VPNState struct {
	Name string
	Seen time.Time // last contact with the server, zero = none yet
	Now  bool      // connected right now
}

func (h *Household) contacts(ctx context.Context, v VPN) (m map[string]time.Duration, err error) {
	err = h.on(v.Server, func(pc remote.PC, pw string) (err error) {
		m, err = pc.VPNContacts(ctx, pw)
		return err
	})
	return m, err
}

// VPNStates asks the server which PCs are connected.
func (h *Household) VPNStates(ctx context.Context) (list []VPNState, err error) {
	v := h.VPN()
	if !v.On() {
		return nil, ErrNoVPN
	}
	m, err := h.contacts(ctx, v)
	if err != nil {
		return nil, err
	}
	for _, d := range h.vpnDevices() {
		s := VPNState{Name: d.Name}
		if age, ok := m[d.VPN.Key]; ok {
			s.Seen, s.Now = h.Now().Add(-age), age < 3*time.Minute+30*time.Second
		}
		list = append(list, s)
	}
	return list, nil
}
