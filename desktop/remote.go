package main

import (
	"context"
	"fmt"
	"html"
	"os"
	"strings"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// Dialogs for managing PCs over SSH only.

// askPassword asks for the password of an admin account; false = cancelled.
func (a *app) askPassword(e *parent.PasswordError) bool {
	text := fmt.Sprintf(i18n.T("Password of %s on %s (kept until Hearthguard is closed, never saved):"), e.Admin, e.Device)
	if n := e.Notice(); n != "" {
		text += "\n\n" + n
	}
	if e.Wrong {
		text = i18n.T("That password was refused.") + "\n" + text
	}
	var ok bool
	pw := qt.QInputDialog_GetText4(qt.QApplication_ActiveWindow(), title, text, qt.QLineEdit__Password, "", &ok)
	if ok {
		a.h.SetPassword(e.DeviceID, pw)
	}
	return ok && pw != ""
}

// loggedIn: hint for questions about shutting down, naming who is at the screen.
func (a *app) loggedIn(id string) string {
	if d, ok := a.thisPC(); ok && d.ID == id {
		return "\n\n⚠ " + i18n.T("This is the PC you are sitting at. Hearthguard ends with it.")
	}
	for _, c := range a.prev {
		for _, d := range c.Devices {
			if d.ID == id && d.Err == "" && d.Status != nil && len(d.Status.Users) > 0 {
				return "\n\n⚠ " + strings.Join(d.Status.Users, ", ") + i18n.T(" is logged in there right now.")
			}
		}
	}
	return ""
}

// withThisPC is the same for all PCs of a group.
func withThisPC(c parent.ChildView) string {
	for _, d := range c.Devices {
		if d.Local {
			return "\n\n⚠ " + fmt.Sprintf(i18n.T("This includes %s, the PC you are sitting at. Hearthguard ends with it."), d.Name)
		}
	}
	return ""
}

// thisPC is the entry of the PC on which Hearthguard is running.
func (a *app) thisPC() (d parent.DeviceView, ok bool) {
	for _, c := range a.prev {
		for _, d := range c.Devices {
			if d.Local {
				return d, true
			}
		}
	}
	return d, false
}

// thisPCRow offers to manage this PC, or opens its page.
func (a *app) thisPCRow(s *section) {
	if d, ok := a.thisPC(); ok {
		id := d.ID
		s.open("computer", d.Name, i18n.T("Is managed here"), func() { a.openPC(id, secHome) })
		return
	}
	s.action("computer", i18n.T("Manage this PC"), i18n.T("Programs, updates, services and more, without SSH"), func() { a.thisPCDialog("") })
}

// thisPCDialog adds the PC on which Hearthguard is running; groupID as in connectDialog.
func (a *app) thisPCDialog(groupID string) {
	if len(a.prev) == 0 {
		qt.QMessageBox_Information(a.win.QWidget, title, i18n.T("Please add a group first."))
		return
	}
	combo, pass := qt.NewQComboBox2(), qt.NewQLineEdit2()
	var groups []string
	for i, c := range a.prev {
		groups = append(groups, c.ID)
		combo.AddItem(c.Name)
		if c.ID == groupID {
			combo.SetCurrentIndex(i)
		}
	}
	pass.SetEchoMode(qt.QLineEdit__Password)
	pass.SetPlaceholderText(i18n.T("is not stored"))
	if !a.form(i18n.T("Manage this PC"), func(f *qt.QFormLayout) {
		formHint(f, i18n.T("This PC then appears in the list like the others. Hearthguard works directly on it: no SSH is needed, and root gets no key.")+"\n\n"+
			i18n.T("With your password, updates and programs need none from now on. Other programs in your account can then start such installations as well. You can also leave it empty; Hearthguard then asks when it is needed."))
		f.AddRow3(i18n.T("Belongs to:"), combo.QWidget)
		f.AddRow3(i18n.T("Password:"), pass.QWidget)
	}) {
		return
	}
	group, pw, id := groups[max(combo.CurrentIndex(), 0)], pass.Text(), ""
	a.start(i18n.T("Manage this PC"), "", actionTime, func(ctx context.Context) (err error) {
		id, err = a.h.AddThisPC(ctx, group)
		return err
	}, func(err error) {
		if err != nil {
			return
		}
		a.reload()
		if pw != "" {
			a.h.SetPassword(id, pw)
			a.start(i18n.T("Allow access without a password"), "", actionTime, func(ctx context.Context) error { return a.h.EndPasswords(ctx, id) }, func(error) {})
		}
	})
}

// connectDialog adds a PC over SSH; groupID is the suggested group ("" = the first one).
func (a *app) connectDialog(groupID string) {
	children := a.prev
	if len(children) == 0 {
		qt.QMessageBox_Information(a.win.QWidget, title, i18n.T("Please add a group first."))
		return
	}
	host, admin, pass := qt.NewQLineEdit2(), qt.NewQLineEdit2(), qt.NewQLineEdit2()
	host.SetPlaceholderText(i18n.T("Host name or IP, e.g. 192.168.1.50"))
	admin.SetPlaceholderText(i18n.T("Your account on the managed PC (with sudo rights)"))
	pass.SetEchoMode(qt.QLineEdit__Password)
	pass.SetPlaceholderText(i18n.T("is not stored"))
	combo := qt.NewQComboBox2()
	for i, c := range children {
		combo.AddItem(c.Name)
		if c.ID == groupID {
			combo.SetCurrentIndex(i)
		}
	}
	if !a.form(i18n.T("Connect PC (SSH)"), func(f *qt.QFormLayout) {
		hint := qt.NewQLabel3(i18n.T("Hearthguard stores this PC's key in the admin account there and, with the password, for root as well: then nothing needs a password any more. No service is installed. SSH must be enabled – run this once in a terminal there:<br>") +
			"<code>sudo systemctl enable --now sshd</code>")
		hint.SetWordWrap(true)
		f.AddRowWithWidget(hint.QWidget)
		f.AddRow3(i18n.T("Address:"), host.QWidget)
		f.AddRow3(i18n.T("Admin account:"), admin.QWidget)
		f.AddRow3(i18n.T("Password:"), pass.QWidget)
		f.AddRow3(i18n.T("Belongs to:"), combo.QWidget)
		rule := qt.NewQLabel2()
		rule.SetWordWrap(true)
		rule.SetTextFormat(qt.RichText)
		rule.SetTextInteractionFlags(qt.TextSelectableByMouse)
		show := func(name string) {
			if name == "" {
				name = "USER"
			}
			rule.SetText(i18n.T("Or without ever entering the password here (Debian, Ubuntu): leave it empty, run <code>sudo visudo -f /etc/sudoers.d/hearthguard</code> there and add this line. The PC must already accept this PC's SSH key. Note: with it, every program in that account can get full root rights.") +
				"<br><code>" + html.EscapeString(remote.SudoRule(name)) + "</code>")
		}
		show(admin.Text())
		admin.OnTextChanged(show)
		f.AddRowWithWidget(rule.QWidget)
		if a.h.ScreenTime {
			note := qt.NewQLabel3(i18n.T("Screen time and warnings need the Hearthguard service instead: \"Set up PC\"."))
			note.SetWordWrap(true)
			f.AddRowWithWidget(note.QWidget)
		}
	}) {
		return
	}
	askpass, _ := os.Executable()
	ho, ad, pw, group := host.Text(), admin.Text(), pass.Text(), children[max(combo.CurrentIndex(), 0)].ID
	var id string
	a.start(i18n.T("Connect PC (SSH)"), "", actionTime, func(ctx context.Context) (err error) {
		if err = parent.EnsureAccess(ctx, ho, ad, pw, askpass); err == nil {
			id, err = a.h.AddSSHDevice(ctx, ho, ad, group)
		}
		return err
	}, func(err error) {
		if err != nil {
			return
		}
		if pw == "" { // the first installation asks for it
			a.offerProfile(id)
			return
		}
		// on its own: the PC is connected, whatever comes of this
		a.h.SetPassword(id, pw)
		a.start(i18n.T("Allow access without a password"), "", actionTime, func(ctx context.Context) error { return a.h.EndPasswords(ctx, id) },
			func(err error) {
				if err == nil && a.h.RootAccess(id) == parent.RootBlocked {
					qt.QMessageBox_Information(a.win.QWidget, title, plain(rootBlocked()))
				}
				a.offerProfile(id)
			})
	})
}
