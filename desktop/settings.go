package main

import (
	"fmt"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

// The settings: an overview of the categories, each of them opens on a page of its own.

const (
	setGeneral = "general"
	setAccess  = "access"
	setBackup  = "backup"
	setVPN     = "vpn"
	setMainPC  = "mainpc"
	setAbout   = "about"
)

func (a *app) settingsPage(page *qt.QVBoxLayout, category string) {
	sub := func(name string) {
		topBar(page, i18n.T("Settings"), func() { a.goTo(place{area: atSettings}) })
		heading(page, name)
	}
	switch category {
	case setGeneral:
		sub(i18n.T("General"))
		a.generalSettings(page)
	case setAccess:
		sub(i18n.T("Access to the PCs"))
		a.keySection(page)
		a.accessSection(page)
	case setBackup:
		sub(i18n.T("Backup destinations"))
		a.targetSection(page)
	case setVPN:
		sub(i18n.T("VPN for the home office"))
		a.vpnSection(page)
	case setMainPC:
		sub(i18n.T("This PC and main PCs"))
		s := newSection(page, i18n.T("This PC"), "")
		a.thisPCRow(s)
		s.action("network-connect", i18n.T("Let this PC be managed"), i18n.T("Shows a code to enter on the main PC"), a.showCodeDialog)
		a.mainPCSection(page)
	case setAbout:
		sub(i18n.T("About Hearthguard"))
		aboutSection(page)
	default:
		heading(page, i18n.T("Settings"))
		a.settingsOverview(page)
	}
}

func (a *app) settingsOverview(page *qt.QVBoxLayout) {
	open := func(s *section, icon, text, sub, category string) *row {
		return s.open(icon, text, sub, func() { a.goTo(place{atSettings, category}) })
	}
	s := newSection(page, "", "")
	// the language in both languages: whoever looks for it may not understand the rest
	open(s, "configure", i18n.T("General"), i18n.T("Start and appearance")+" · Language / Sprache", setGeneral)

	s = newSection(page, i18n.T("Managed PCs"), "")
	r := open(s, "object-locked", i18n.T("Access to the PCs"), i18n.T("SSH key, access without a password"), setAccess)
	if ready, all := accessState(a.sshPCs()); parent.OwnKey() == "" {
		r.badge(i18n.T("Key missing"), look.orange)
	} else if ready < all {
		r.badge(fmt.Sprintf(i18n.T("%d of %d PCs ready"), ready, all), look.orange)
	}
	r = open(s, "folder-sync", i18n.T("Backup destinations"), i18n.T("Where the backups go, bring back a whole PC"), setBackup)
	if n := len(a.h.BackupTargets()); n > 0 {
		r.value.SetText(fmt.Sprint(n))
	}
	r = open(s, "network-vpn", i18n.T("VPN for the home office"), i18n.T("Manage PCs outside your network"), setVPN)
	if _, byRouter := a.h.VPNRouter(); byRouter || a.h.VPN().On() {
		r.value.SetText(i18n.T("Set up"))
	}

	s = newSection(page, "Hearthguard", "")
	open(s, "computer", i18n.T("This PC and main PCs"), i18n.T("Manage this PC, second main PC"), setMainPC)
	open(s, "dialog-information", i18n.T("About Hearthguard"), i18n.T("Version, source code, license"), setAbout).value.SetText(protocol.Version)
}

// accessState counts the PCs on which nothing needs a password any more.
func accessState(pcs []parent.DeviceView) (ready, all int) {
	for _, d := range pcs {
		if d.RootAccess() == parent.RootOpen {
			ready++
		}
	}
	return ready, len(pcs)
}

func (a *app) generalSettings(page *qt.QVBoxLayout) {
	newSection(page, "", "").toggle("system-run", i18n.T("Start at login"), i18n.T("Hearthguard then waits in the system tray"), parent.Autostart(), a.setAutostart)
	s := newSection(page, i18n.T("Appearance"), "")
	for _, t := range []struct{ text, theme string }{{i18n.T("Automatic (like the desktop)"), themeAuto}, {i18n.T("Light"), themeLight}, {i18n.T("Dark"), themeDark}} {
		s.choice(t.text, "", t.theme == themeSetting(), func() {
			if a.save(saveTheme(t.theme)) {
				a.later.Start(0) // not in the middle of the click
				a.reload()
			}
		})
	}
	s = newSection(page, "Language / Sprache", "")
	for _, l := range i18n.Languages {
		s.choice(languageName(l), "", l == i18n.Setting(), func() {
			a.setLanguage(l)
			a.reload()
		})
	}
}

func aboutSection(page *qt.QVBoxLayout) {
	const home = "https://github.com/Woitzi/hearthguard"
	web := func(address string) func() {
		return func() { qt.QDesktopServices_OpenUrl(qt.NewQUrl3(address)) }
	}
	s := newSection(page, "", "")
	s.add("dialog-information", i18n.T("Version"), "").value.SetText(protocol.Version)
	s.open("applications-development", i18n.T("Source code"), "", web(home)).value.SetText("GitHub")
	s.open("text-x-log", i18n.T("License"), "", web(home+"/blob/main/LICENSE")).value.SetText("GPL-3.0")
}
