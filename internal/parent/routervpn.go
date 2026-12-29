package parent

import (
	"context"
	"errors"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// RouterVPNPending: the PC is set up with the VPN of the router but did not answer there yet.
var RouterVPNPending = i18n.T("The PC is set up, but it does not answer through the VPN yet. As long as it is in your network, that may be normal: many routers do not allow this way from inside. Otherwise please check whether the router lets your network reach the VPN (firewall), and the address.")

// JoinRouterVPN gives a PC the access to the VPN of the router. connected = it already
// answers there.
func (h *Household) JoinRouterVPN(ctx context.Context, id string, v remote.RouterVPN) (connected bool, err error) {
	h.vpnWork.Lock()
	defer h.vpnWork.Unlock()
	if err := checkVPNAddress(v.Host, v.Port); err != nil {
		return false, err
	}
	check := func() error {
		d := h.device(id)
		switch {
		case d == nil:
			return ErrNotFound
		case !d.SSH:
			return ErrAgentless
		case h.d.VPN.On() && h.d.VPN.Server == id, d.VPN.IP != "":
			return errors.New(i18n.T("This PC already uses the VPN of Hearthguard. Please switch that off first."))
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

// leaveRouterVPN removes the settings from the PC. Whether it still gets in is up to the
// router. Call with h.vpnWork held.
func (h *Household) leaveRouterVPN(ctx context.Context, id string) (note string, err error) {
	reached := false
	left := h.on(id, func(pc remote.PC, pw string) error {
		reached = true
		return pc.LeaveVPN(ctx, pw)
	})
	if left != nil && (reached || isPasswordError(left) || errors.Is(left, ErrNotFound) || ctx.Err() != nil) {
		return "", left // still on, and the address is still needed
	}
	note = i18n.T("The VPN is switched off on the PC. Please also delete its client in the router.")
	if left != nil {
		note = i18n.T("The PC could not be reached, so it still has the access. Please delete its client in the router, then it no longer gets in.")
	}
	return note, h.forgetRouterVPN(id)
}

func (h *Household) forgetRouterVPN(id string) error {
	return h.change(func() error {
		if d := h.device(id); d != nil {
			d.RouterVPN = ""
		}
		delete(h.overVPN, id)
		return nil
	})
}
