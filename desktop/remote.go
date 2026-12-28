package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// Dialogs for managing PCs over SSH only: connecting, programs, updates.

// askPassword asks for the password of an admin account; false = cancelled.
func (a *app) askPassword(e *parent.PasswordError) bool {
	text := fmt.Sprintf(i18n.T("Password of %s on %s (kept until Hearthguard is closed, never saved):"), e.Admin, e.Device)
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

func (a *app) connectDialog() {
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
	for _, c := range children {
		combo.AddItem(c.Name)
	}
	if !a.form(i18n.T("Connect PC (SSH)"), func(f *qt.QFormLayout) {
		hint := qt.NewQLabel3(i18n.T("Nothing is installed on that PC. Hearthguard only stores this PC's key in the admin account there. SSH must be enabled – run this once in a terminal there:<br>") +
			"<code>sudo systemctl enable --now sshd</code>")
		hint.SetWordWrap(true)
		f.AddRowWithWidget(hint.QWidget)
		f.AddRow3(i18n.T("Address:"), host.QWidget)
		f.AddRow3(i18n.T("Admin account:"), admin.QWidget)
		f.AddRow3(i18n.T("Password:"), pass.QWidget)
		f.AddRow3(i18n.T("Belongs to:"), combo.QWidget)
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
	a.doHint(i18n.T("Connect PC (SSH)"), "", func(ctx context.Context) error {
		if err := parent.EnsureAccess(ctx, ho, ad, pw, askpass); err != nil {
			return err
		}
		id, err := a.h.AddSSHDevice(ctx, ho, ad, group)
		if err == nil && pw != "" {
			a.h.SetPassword(id, pw)
		}
		return err
	}, nil)
}

func (a *app) programsDialog(id, name string) {
	search, list := qt.NewQLineEdit2(), qt.NewQListWidget2()
	search.SetPlaceholderText(i18n.T("Search programs, e.g. gcompris (empty = installed ones)"))
	state := plainLabel()
	var apps []remote.App
	var act *qt.QPushButton
	busy, latest, closed := false, 0, false
	refresh := func() {
		i := list.CurrentRow()
		ok := !busy && i >= 0 && i < len(apps)
		act.SetEnabled(ok)
		act.SetText(i18n.T("Install"))
		if ok && apps[i].Installed {
			act.SetText(i18n.T("Remove"))
		}
	}
	load := func() {
		latest++
		mine, term := latest, search.Text()
		state.SetText(i18n.T("Searching …"))
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), actionTime)
			defer cancel()
			found, err := a.h.SearchApps(ctx, id, term)
			mainthread.Start(func() {
				if closed || mine != latest {
					return // an older search
				}
				apps = found
				list.Clear()
				for _, p := range apps {
					mark := ""
					if p.Installed {
						mark = "✓ "
					}
					list.AddItem(mark + p.Name + " – " + p.Description)
				}
				switch {
				case err != nil:
					state.SetText(err.Error())
				case strings.TrimSpace(term) == "":
					state.SetText(fmt.Sprintf(i18n.T("%d programs installed"), len(apps)))
				default:
					state.SetText(fmt.Sprintf(i18n.T("%d programs found"), len(apps)))
				}
				refresh()
			})
		}()
	}
	a.dialog(i18n.T("Programs on ")+name, qt.QDialogButtonBox__Close, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
		dlg.Resize(680, 480)
		row := qt.NewQHBoxLayout2()
		row.AddWidget(search.QWidget)
		find := button("edit-find", i18n.T("Search"), "", load)
		find.SetDefault(true) // Enter searches instead of closing the window
		row.AddWidget(find.QWidget)
		lay.AddLayout(row.QLayout)
		lay.AddWidget(list.QWidget)
		lay.AddWidget(state.QWidget)
		act = button("", i18n.T("Install"), i18n.T("For all accounts of that PC (Flatpak)"), func() {
			i := list.CurrentRow()
			if busy || i < 0 || i >= len(apps) {
				return
			}
			p := apps[i]
			what, q := i18n.T("Install"), fmt.Sprintf(i18n.T("Install %s on %s?"), p.Name, name)
			fn := func(ctx context.Context) error { return a.h.InstallApp(ctx, id, p) }
			if p.Installed {
				what, q = i18n.T("Remove"), fmt.Sprintf(i18n.T("Remove %s from %s? It is closed there without saving if it is running."), p.Name, name)
				fn = func(ctx context.Context) error { return a.h.RemoveApp(ctx, id, p.ID) }
			}
			if !a.confirm(q) {
				return
			}
			busy = true
			state.SetText(what + ": " + p.Name + " …")
			refresh()
			a.start(what+": "+p.Name, "", parent.LongAction, fn, func(err error) {
				busy = false
				if !closed {
					load()
				}
			})
		})
		lay.AddWidget(act.QWidget)
		list.OnCurrentRowChanged(func(int) { refresh() })
		refresh()
		load()
	})
	closed = true
}

func (a *app) updatesDialog(id, name string) {
	var system string
	var apps []string
	a.start(i18n.T("Check for updates"), "", 5*time.Minute, func(ctx context.Context) (err error) {
		system, apps, err = a.h.Updates(ctx, id)
		return err
	}, func(err error) {
		if err != nil {
			return
		}
		if system == "" && len(apps) == 0 {
			qt.QMessageBox_Information(a.win.QWidget, title, plain(name+i18n.T(": everything is up to date.")))
			return
		}
		var text strings.Builder
		if system != "" {
			text.WriteString(i18n.T("System:") + "\n" + system + "\n\n")
		}
		if len(apps) > 0 {
			text.WriteString(i18n.T("Programs:") + "\n" + strings.Join(apps, "\n"))
		}
		if !a.dialog(i18n.T("Updates for ")+name, qt.QDialogButtonBox__Ok|qt.QDialogButtonBox__Cancel, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
			dlg.Resize(640, 420)
			box := qt.NewQPlainTextEdit3(text.String())
			box.SetReadOnly(true)
			lay.AddWidget(box.QWidget)
			note := qt.NewQLabel3(i18n.T("OK installs these updates. The PC is not restarted; if that is needed, the overview says so."))
			note.SetWordWrap(true)
			lay.AddWidget(note.QWidget)
		}) {
			return
		}
		a.start(i18n.T("Install updates"), "", parent.LongAction, func(ctx context.Context) error { return a.h.Update(ctx, id) },
			func(err error) {
				if err == nil {
					a.syncNow()
				}
			})
	})
}
