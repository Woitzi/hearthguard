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
	router, byRouter := a.h.VPNRouter()
	hint := i18n.T("For PCs outside your network. They connect to your router or to a PC of yours that is always on, and Hearthguard manages them through it. Their other internet traffic stays as it is.")
	if byRouter {
		hint = i18n.T("For every PC, please create a WireGuard client of its own in the router and download its file; you choose it when you switch the PC on here.")
	}
	s := newSection(page, i18n.T("VPN for the home office"), hint)
	if !v.On() && !byRouter {
		s.action("network-vpn", i18n.T("Set up VPN …"), i18n.T("Choose the server and its address on the internet"), a.vpnDialog)
		return
	}
	if byRouter {
		sub := i18n.T("Address missing, please enter it here")
		if router.Address != "" {
			sub = fmt.Sprintf(i18n.T("%s · port %d"), router.Address, router.Port)
		}
		s.open("network-vpn", i18n.T("Server: your router"), sub, a.vpnDialog)
	} else {
		name := v.Server
		if d, _, ok := a.find(v.Server); ok {
			name = d.Name
		}
		s.open("network-vpn", i18n.T("Server"), fmt.Sprintf(i18n.T("%s · from outside: %s (UDP)"), name, v.Endpoint()), a.vpnDialog)
	}
	for _, c := range a.prev {
		for _, d := range c.Devices {
			if d.SSH && !d.Local && d.ID != v.Server {
				a.vpnToggle(s, d, d.Name, a.reload)
			}
		}
	}
	if !byRouter {
		s.action("view-refresh", i18n.T("Check connections"), "", a.vpnStates)
	}
	s.danger("network-disconnect", i18n.T("Switch VPN off"), i18n.T("On all PCs"), func() {
		if !a.confirm(i18n.T("Switch the VPN off on all PCs? Those in the home office can then no longer be managed until they are back in your network.")) {
			return
		}
		var missed []string
		a.start(i18n.T("Switch VPN off"), "", setupTime, func(ctx context.Context) (err error) {
			missed, err = a.h.EndVPN(ctx)
			return err
		}, func(err error) {
			if err == nil && byRouter {
				a.tell(parent.DeleteClients)
			}
			if len(missed) > 0 {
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
	if d.RouterVPN != "" {
		if sub != "" {
			sub = " · " + sub
		}
		sub = d.RouterVPN + sub
	}
	s.toggle("network-vpn", text, sub, d.HasVPN(), func(on bool) bool {
		if v, byRouter := a.h.VPNRouter(); on && byRouter {
			if v.Address == "" {
				a.vpnDialog()
				return false
			}
			return a.joinRouter(id, then)
		}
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

// joinRouter asks for the file of the PC's client in the router; false = cancelled.
func (a *app) joinRouter(id string, then func()) bool {
	file := qt.QFileDialog_GetOpenFileName4(a.win.QWidget, i18n.T("Configuration file of the WireGuard client"), qt.QStandardPaths_WritableLocation(qt.QStandardPaths__DownloadLocation), "WireGuard (*.conf);;"+i18n.T("All files")+" (*)")
	if file == "" {
		return false
	}
	v, err := remote.ReadRouterVPN(file)
	if err != nil {
		qt.QMessageBox_Warning(a.win.QWidget, title, plain(err.Error()))
		return false
	}
	router, _ := a.h.VPNRouter()
	if note := router.OtherPort(v); note != "" && !a.confirm(note+"\n\n"+i18n.T("Continue anyway?")) {
		return false
	}
	connected := false
	a.start(i18n.T("Switch home office on"), "", setupTime, func(ctx context.Context) (err error) {
		connected, err = a.h.JoinRouterVPN(ctx, id, v)
		return err
	}, func(err error) {
		if err == nil && !connected {
			a.tell(parent.RouterVPNPending)
		} else if err == nil && a.confirm(i18n.T("The PC is connected through the VPN of the router.\n\nThe file you chose contains its key and is no longer needed. Delete it now?")) {
			if err := os.Remove(file); err != nil {
				qt.QMessageBox_Warning(a.win.QWidget, title, plain(err.Error()))
			}
		}
		then()
	})
	return true
}

// vpnDialog sets the VPN up or changes its address.
func (a *app) vpnDialog() {
	v := a.h.VPN()
	router, byRouter := a.h.VPNRouter()
	var ids []string
	server, address, port := qt.NewQComboBox2(), qt.NewQLineEdit2(), qt.NewQSpinBox2()
	for _, c := range a.prev {
		for _, d := range c.Devices {
			if d.SSH && !d.Local && (!v.On() || d.ID == v.Server) {
				ids = append(ids, d.ID)
				server.AddItem(d.Name)
			}
		}
	}
	onRouter, onPC := qt.NewQRadioButton3(i18n.T("On my router (UniFi, FRITZ!Box …)")), qt.NewQRadioButton3(i18n.T("On one of my PCs"))
	onPC.SetEnabled(len(ids) > 0)
	onRouter.SetChecked(!v.On())
	onPC.SetChecked(v.On())
	port.SetRange(1, 65535)
	address.SetPlaceholderText("vpn.example.org")
	address.SetText(v.Address)
	if byRouter {
		address.SetText(router.Address)
	}
	if !a.form(i18n.T("VPN for the home office"), func(f *qt.QFormLayout) {
		if !v.On() && !byRouter {
			f.AddRowWithWidget(qt.NewQLabel3(i18n.T("Where does the VPN server run?")).QWidget)
			f.AddRowWithWidget(onRouter.QWidget)
			f.AddRowWithWidget(onPC.QWidget)
		}
		first := f.RowCount()
		formHint(f, i18n.T("WireGuard has to be switched on in the router as a VPN server."))
		formHint(f, i18n.T("The server should always be on. WireGuard is installed there if it is missing."))
		f.AddRow3(i18n.T("Server:"), server.QWidget)
		formHint(f, i18n.T("The address under which your network can be reached from the internet: a fixed IP or a name that always leads to it (DynDNS)."))
		f.AddRow3(i18n.T("Address:"), address.QWidget)
		f.AddRow3(i18n.T("Port (UDP):"), port.QWidget)
		formHint(f, i18n.T("In your router, please forward this UDP port to the server. Hearthguard cannot do that for you."))
		last := f.RowCount() - 1
		show := func(router bool) {
			f.SetRowVisible(first, router)
			f.SetRowVisible(first+1, !router)
			f.SetRowVisible(first+2, !router)
			f.SetRowVisible(last, !router)
			if router {
				port.SetValue(parent.DefaultRouterPort)
			} else {
				port.SetValue(parent.DefaultVPNPort)
			}
		}
		show(onRouter.IsChecked())
		onRouter.OnToggled(show)
		if v.On() {
			port.SetValue(v.Port)
		} else if router.Address != "" {
			port.SetValue(router.Port)
		}
	}) {
		return
	}
	to, n := address.Text(), port.Value()
	if onRouter.IsChecked() {
		var missed []string
		a.start(i18n.T("Set up VPN"), "", setupTime, func(ctx context.Context) (err error) {
			missed, err = a.h.SetVPNRouter(ctx, to, n)
			return err
		}, func(err error) {
			if err == nil && len(missed) > 0 {
				a.tell(fmt.Sprintf(parent.OldRouterAddress, strings.Join(missed, ", ")))
			}
			a.reload()
		})
		return
	}
	id := ids[max(server.CurrentIndex(), 0)]
	a.start(i18n.T("Set up VPN"), "", setupTime, func(ctx context.Context) error { return a.h.SetUpVPN(ctx, id, to, n) }, func(error) { a.reload() })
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
