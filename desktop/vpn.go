package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
	"github.com/Woitzi/hearthguard/internal/view"
)

// vpnSection: the VPN for PCs outside the own network, on the settings page.
func (a *app) vpnSection(page *qt.QVBoxLayout) {
	v := a.h.VPN()
	s := newSection(page, i18n.T("VPN for the home office"), i18n.T("For PCs outside your network. They connect to a PC of yours that is always on, and Hearthguard manages them through it. They get no access to your network or to each other, and their other internet traffic stays as it is."))
	if !v.On() {
		s.action("network-vpn", i18n.T("Set up VPN …"), i18n.T("Choose the server and its address on the internet"), a.vpnDialog)
		return
	}
	name := v.Server
	if d, _, ok := a.find(v.Server); ok {
		name = d.Name
	}
	s.open("network-vpn", i18n.T("Server"), fmt.Sprintf(i18n.T("%s · from outside: %s (UDP)"), name, v.Endpoint()), a.vpnDialog)
	for _, c := range a.prev {
		for _, d := range c.Devices {
			if d.SSH && d.ID != v.Server {
				a.vpnToggle(s, d, d.Name, a.reload)
			}
		}
	}
	s.action("view-refresh", i18n.T("Check connections"), "", a.vpnStates)
	s.danger("network-disconnect", i18n.T("Switch VPN off"), i18n.T("On all PCs"), func() {
		if !a.confirm(i18n.T("Switch the VPN off on all PCs? Those in the home office can then no longer be managed until they are back in your network.")) {
			return
		}
		var missed []string
		a.start(i18n.T("Switch VPN off"), "", setupTime, func(ctx context.Context) (err error) {
			missed, err = a.h.EndVPN(ctx)
			return err
		}, func(err error) {
			if err == nil && len(missed) > 0 {
				a.tell(fmt.Sprintf(i18n.T("The VPN is off. These PCs could not be reached and still have its settings: %s"), strings.Join(missed, ", ")))
			}
			a.reload()
		})
	})
}

func (a *app) tell(text string) { qt.QMessageBox_Information(a.win.QWidget, title, plain(text)) }

// vpnToggle switches the access of a PC on and off; then shows the page again.
func (a *app) vpnToggle(s *section, d parent.DeviceView, text string, then func()) {
	id, sub := d.ID, ""
	if d.OverVPN && d.Online() {
		sub = i18n.T("Reached through the VPN right now")
	}
	s.toggle("network-vpn", text, sub, d.VPN.Key != "", func(on bool) bool {
		if on {
			connected := false
			a.start(i18n.T("Switch home office on"), "", setupTime, func(ctx context.Context) (err error) {
				connected, err = a.h.JoinVPN(ctx, id)
				return err
			}, func(err error) {
				if err == nil && !connected {
					a.tell(parent.VPNPending)
				}
				then()
			})
			return true
		}
		if !a.confirm(i18n.T("Take away the access to the VPN? If this PC is not in your network, it can then no longer be managed.")) {
			return false
		}
		note := ""
		a.start(i18n.T("Switch home office off"), "", setupTime, func(ctx context.Context) (err error) {
			note, err = a.h.LeaveVPN(ctx, id)
			return err
		}, func(error) {
			if note != "" {
				a.tell(note)
			}
			then()
		})
		return true
	})
}

// vpnDialog sets the VPN up or changes its address.
func (a *app) vpnDialog() {
	v := a.h.VPN()
	var ids []string
	server, address, port := qt.NewQComboBox2(), qt.NewQLineEdit2(), qt.NewQSpinBox2()
	for _, c := range a.prev {
		for _, d := range c.Devices {
			if d.SSH && (!v.On() || d.ID == v.Server) {
				ids = append(ids, d.ID)
				server.AddItem(d.Name)
			}
		}
	}
	if len(ids) == 0 {
		a.tell(i18n.T("Please connect the PC first that is to be the server."))
		return
	}
	port.SetRange(1, 65535)
	port.SetValue(parent.DefaultVPNPort)
	if v.On() {
		port.SetValue(v.Port)
	}
	address.SetText(v.Address)
	address.SetPlaceholderText("vpn.example.org")
	if !a.form(i18n.T("VPN for the home office"), func(f *qt.QFormLayout) {
		formHint(f, i18n.T("The server should always be on. WireGuard is installed there if it is missing."))
		f.AddRow3(i18n.T("Server:"), server.QWidget)
		formHint(f, i18n.T("The address under which your network can be reached from the internet: a fixed IP or a name that always leads to it (DynDNS)."))
		f.AddRow3(i18n.T("Address:"), address.QWidget)
		f.AddRow3(i18n.T("Port (UDP):"), port.QWidget)
		formHint(f, i18n.T("In your router, please forward this UDP port to the server. Hearthguard cannot do that for you."))
	}) {
		return
	}
	id, to, n := ids[max(server.CurrentIndex(), 0)], address.Text(), port.Value()
	a.start(i18n.T("Set up VPN"), "", setupTime, func(ctx context.Context) error { return a.h.SetUpVPN(ctx, id, to, n) }, func(error) { a.reload() })
}

// routerVPN: the row for the VPN of the router in the settings of a PC.
func (a *app) routerVPN(s *section, d parent.DeviceView, then func()) {
	id := d.ID
	if d.RouterVPN != "" {
		sub := i18n.T("Address there: ") + d.RouterVPN
		if d.OverVPN && d.Online() {
			sub += " · " + i18n.T("Reached through the VPN right now")
		}
		s.toggle("network-vpn", i18n.T("VPN of the router"), sub, true, func(bool) bool {
			if !a.confirm(i18n.T("Switch the VPN off on this PC? If it is not in your network, it can then no longer be managed.")) {
				return false
			}
			note := ""
			a.start(i18n.T("Switch home office off"), "", setupTime, func(ctx context.Context) (err error) {
				note, err = a.h.LeaveVPN(ctx, id)
				return err
			}, func(error) {
				if note != "" {
					a.tell(note)
				}
				then()
			})
			return true
		})
		return
	}
	s.action("network-vpn", i18n.T("Use the VPN of the router …"), i18n.T("For routers with WireGuard, e.g. UniFi or FRITZ!Box"), func() {
		file := qt.QFileDialog_GetOpenFileName4(a.win.QWidget, i18n.T("Configuration file of the WireGuard client"), "", i18n.T("WireGuard")+" (*.conf);;"+i18n.T("All files")+" (*)")
		if file == "" {
			return
		}
		text, err := os.ReadFile(file)
		var v remote.RouterVPN
		if err == nil {
			v, err = remote.ParseRouterVPN(string(text))
		}
		if err != nil {
			qt.QMessageBox_Warning(a.win.QWidget, title, plain(err.Error()))
			return
		}
		address, port := qt.NewQLineEdit3(v.Host), qt.NewQSpinBox2()
		port.SetRange(1, 65535)
		port.SetValue(v.Port)
		if !a.form(i18n.T("VPN of the router"), func(f *qt.QFormLayout) {
			formHint(f, i18n.T("Every PC needs a client of its own in the router. Do not use the file on any other device."))
			f.AddRow3(i18n.T("Address of the PC:"), qt.NewQLabel3(v.IP).QWidget)
			formHint(f, i18n.T("Under this address the PC finds your router from outside. If the file contains an address of your home network, enter your public one here (fixed IP or DynDNS)."))
			f.AddRow3(i18n.T("Address:"), address.QWidget)
			f.AddRow3(i18n.T("Port (UDP):"), port.QWidget)
		}) {
			return
		}
		v.Host, v.Port = strings.TrimSpace(address.Text()), port.Value()
		connected := false
		a.start(i18n.T("Switch home office on"), "", setupTime, func(ctx context.Context) (err error) {
			connected, err = a.h.JoinRouterVPN(ctx, id, v)
			return err
		}, func(err error) {
			if err == nil && !connected {
				a.tell(parent.RouterVPNPending)
			} else if err == nil {
				a.tell(i18n.T("The PC is connected through the VPN of the router."))
			}
			then()
		})
	})
}

func (a *app) vpnStates() {
	var list []parent.VPNState
	a.run(i18n.T("Check connections"), actionTime, func(ctx context.Context) (err error) {
		list, err = a.h.VPNStates(ctx)
		return err
	}, func(err error) {
		a.status("", 0)
		if err != nil {
			qt.QMessageBox_Warning(a.win.QWidget, title, plain(err.Error()))
			return
		}
		text := i18n.T("The VPN is running on the server.")
		for _, s := range list {
			text += "\n\n" + s.Name + ": " + view.VPNState(s, a.h.Loc)
		}
		a.tell(text)
	})
}
