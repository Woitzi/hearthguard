package parent

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// The server of the VPN is either one of the PCs (vpn.go) or the router. The router has a
// client for each PC, whose file is only needed once: it is passed on, not kept.

// VPNRouter: how the PCs find the router from outside.
type VPNRouter struct {
	Address string `json:"address"`
	Port    int    `json:"port"`
	Key     string `json:"key,omitempty"` // its public key, known since the first file
}

// DefaultRouterPort is the usual one of WireGuard.
const DefaultRouterPort = 51820

// Endpoint is the address of the router with the port, "" = not known.
func (v VPNRouter) Endpoint() string {
	if v.Address == "" {
		return ""
	}
	return net.JoinHostPort(v.Address, strconv.Itoa(v.Port))
}

// What is still to be done by hand.
var (
	OldRouterAddress = i18n.T("The address is saved. These PCs could not be reached and still use the previous one: %s. Please save it again when they can be reached.")
	DeleteClients    = i18n.T("Please also delete the clients of the PCs in the router.")
)

var errOtherVPN = errors.New(i18n.T("There already is a VPN with a different server. Please switch it off in the settings first."))

// VPNRouter: on = the router is the server of the VPN. The address may still be missing.
func (h *Household) VPNRouter() (v VPNRouter, on bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	on = h.d.VPNRouter.Address != ""
	for _, d := range h.d.Devices {
		on = on || d.RouterVPN != ""
	}
	return h.d.VPNRouter, on
}

// SetVPNRouter makes the router the server of the VPN or changes its address. missed names the
// PCs that could not be told and still have the previous address.
func (h *Household) SetVPNRouter(ctx context.Context, address string, port int) (missed []string, err error) {
	h.vpnWork.Lock()
	defer h.vpnWork.Unlock()
	address = strings.Trim(strings.TrimSpace(address), "[]")
	if err := checkVPNAddress(address, port); err != nil {
		return nil, err
	}
	v := VPNRouter{Address: address, Port: port} // without the key: the server may be a new one
	devices := h.routerDevices()
	if err := h.askPasswords(ctx, deviceIDs(devices)...); err != nil {
		return nil, err
	}
	if err := h.change(func() error {
		if h.d.VPN.On() {
			return errOtherVPN
		}
		h.d.VPNRouter = v
		return nil
	}); err != nil {
		return nil, err
	}
	errs := make([]error, len(devices))
	var wg sync.WaitGroup
	for i, d := range devices {
		wg.Go(func() {
			errs[i] = h.on(d.ID, func(pc remote.PC, pw string) error { return pc.SetVPNEndpoint(ctx, pw, v.Endpoint()) })
		})
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			missed = append(missed, devices[i].Name)
		}
	}
	return missed, nil
}

// routerDevices are the PCs in the VPN of the router.
func (h *Household) routerDevices() (list []Device) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	for _, d := range h.d.Devices {
		if d.RouterVPN != "" {
			list = append(list, *d)
		}
	}
	return list
}

func deviceIDs(devices []Device) (ids []string) {
	for _, d := range devices {
		ids = append(ids, d.ID)
	}
	return ids
}

// OtherPort warns if the file of a client names a different port than the settings; "" = fine.
func (v VPNRouter) OtherPort(file remote.RouterVPN) string {
	if file.Host == "" || file.Port == v.Port {
		return ""
	}
	return fmt.Sprintf(i18n.T("The file names port %d, but the settings say %d. If that is not on purpose, please correct the port in the settings first."), file.Port, v.Port)
}

// RouterVPNPending: the PC is set up with the VPN of the router but did not answer there yet.
var RouterVPNPending = i18n.T("The PC is set up, but it does not answer through the VPN yet. As long as it is in your network, that may be normal: many routers do not allow this way from inside. Otherwise please check whether the router lets your network reach the VPN (firewall), and the address and the port in the settings.\n\nThe file you chose contains the key of the PC. Please delete it as soon as the connection works.")

// JoinRouterVPN gives a PC the access to the VPN of the router. connected = it already
// answers there.
func (h *Household) JoinRouterVPN(ctx context.Context, id string, v remote.RouterVPN) (connected bool, err error) {
	h.vpnWork.Lock()
	defer h.vpnWork.Unlock()
	check := func() error {
		d := h.device(id)
		switch {
		case d == nil:
			return ErrNotFound
		case !d.SSH:
			return ErrAgentless
		case d.Local:
			return remote.ErrLocal
		case h.d.VPN.On():
			return errOtherVPN
		case h.d.VPNRouter.Address == "":
			return ErrNoVPN
		case h.d.VPNRouter.Key != "" && h.d.VPNRouter.Key != v.Key():
			return errors.New(i18n.T("This file belongs to a different VPN server than those of the other PCs. If you have set the VPN up anew in the router, please save its address in the settings again."))
		case d.RouterVPN != "": // the new file might cut the only way to it
			return errors.New(i18n.T("This PC uses the VPN of your router. Please switch that off in its settings first."))
		}
		for _, o := range h.d.Devices {
			if o.ID != id && o.RouterVPN == v.IP {
				return errors.New(i18n.T("Another PC already uses this file. Please create a client of its own in the router for every PC.") + " (" + o.Name + ")")
			}
		}
		return nil
	}
	// It is noted first: a PC with a VPN that nobody knows of could not be switched off again.
	var d Device
	if err := h.change(func() error {
		if err := check(); err != nil {
			return err
		}
		p := h.device(id)
		p.RouterVPN = v.IP
		d = *p
		v.Host, v.Port = h.d.VPNRouter.Address, h.d.VPNRouter.Port
		return nil
	}); err != nil {
		return false, err
	}
	started := false
	if err := h.on(id, func(pc remote.PC, pw string) error {
		started = true
		return pc.JoinRouterVPN(ctx, pw, v)
	}); err != nil {
		if !started || isPasswordError(err) || h.leave(ctx, id) == nil {
			return false, errors.Join(err, h.forgetRouterVPN(id))
		}
		return false, err
	}
	if err := h.change(func() error {
		h.d.VPNRouter.Key = v.Key()
		return nil
	}); err != nil {
		return false, err
	}
	for range 5 {
		if ctx.Err() != nil {
			break
		}
		if h.reach(h.access(d, true)) == nil {
			return true, nil
		}
		time.Sleep(h.vpnPause())
	}
	return false, nil
}

// leaveRouterVPN removes the settings from the PC and forgets its address; reached = false: the
// PC still has them. Whether it still gets in is up to the router. Call with h.vpnWork held.
func (h *Household) leaveRouterVPN(ctx context.Context, id string) (reached bool, err error) {
	err = h.on(id, func(pc remote.PC, pw string) error {
		reached = true
		return pc.LeaveVPN(ctx, pw)
	})
	if err != nil && (reached || isPasswordError(err) || errors.Is(err, ErrNotFound) || ctx.Err() != nil) {
		return reached, err // still on, and the address is still needed
	}
	return reached, h.forgetRouterVPN(id)
}

func (h *Household) forgetRouterVPN(id string) error {
	return h.change(func() error {
		if d := h.device(id); d != nil {
			d.RouterVPN = ""
		}
		if !slices.ContainsFunc(h.d.Devices, func(d *Device) bool { return d.RouterVPN != "" }) {
			h.d.VPNRouter.Key = "" // the last one may have had the wrong file
		}
		delete(h.overVPN, id)
		return nil
	})
}

// endRouterVPN switches the VPN off on all PCs and forgets the router. missed: see EndVPN.
// Call with h.vpnWork held.
func (h *Household) endRouterVPN(ctx context.Context) (missed []string, err error) {
	devices := h.routerDevices()
	if err := h.askPasswords(ctx, deviceIDs(devices)...); err != nil {
		return nil, err
	}
	reached, errs := make([]bool, len(devices)), make([]error, len(devices))
	var wg sync.WaitGroup
	for i, d := range devices {
		wg.Go(func() { reached[i], errs[i] = h.leaveRouterVPN(ctx, d.ID) })
	}
	wg.Wait()
	for i, d := range devices {
		if !reached[i] && errs[i] == nil {
			missed = append(missed, d.Name)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return missed, err // the missed ones are forgotten nevertheless
	}
	return missed, h.change(func() error {
		h.d.VPNRouter = VPNRouter{}
		return nil
	})
}
