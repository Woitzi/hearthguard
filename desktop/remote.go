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
	text += "\n\n" + parent.PasswordNotice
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
	for _, c := range a.prev {
		for _, d := range c.Devices {
			if d.ID == id && d.Err == "" && d.Status != nil && len(d.Status.Users) > 0 {
				return "\n\n⚠ " + strings.Join(d.Status.Users, ", ") + i18n.T(" is logged in there right now.")
			}
		}
	}
	return ""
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
	admin.SetText(os.Getenv("USER"))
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
			func(error) { a.offerProfile(id) })
	})
}
