package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
	"github.com/Woitzi/hearthguard/internal/view"
)

// The backups of a PC, and the destinations they go to.

func (a *app) backupTab(p *pcPage) (*qt.QWidget, func()) {
	id := p.id
	return a.loadedTab(p, i18n.T("Backup"), func(ctx context.Context) (func(*qt.QVBoxLayout, func()), error) {
		list, err := a.h.Backups(ctx, id)
		return func(page *qt.QVBoxLayout, reload func()) { a.backupRows(page, id, list, reload) }, err
	})
}

func (a *app) backupRows(page *qt.QVBoxLayout, id string, list []parent.Backup, reload func()) {
	s := newSection(page, "", i18n.T("The PC saves all home folders by itself every day; if it was off, it catches up on that. Left out are caches, the trash, installed Steam games, images of containers and other drives. You can change that with \"Choose what is saved …\". Everything is encrypted before it leaves the PC."))
	used := map[string]bool{}
	running := false
	live := map[string]func(b parent.Backup){} // by destination
	for _, b := range list {
		used[b.Target] = b.ID != "" // missing there: can be switched on again
		whole := b.System != nil
		text, ok := view.Backup(b, a.h.Loc)
		icon := "dialog-ok"
		if !ok {
			icon = "dialog-warning"
		}
		target, name, choice := b.Target, b.Name, b.Choice
		r := (*row)(nil)
		r = s.more(icon, name, text, func() {
			a.popup(r, func(menu *qt.QMenu) { a.backupMenu(menu, id, target, name, whole, choice, reload) })
		})
		bar := qt.NewQProgressBar2()
		bar.SetTextVisible(false)
		bar.SetFixedHeight(8)
		r.texts.AddWidget(bar.QWidget)
		live[target] = func(b parent.Backup) {
			text, _ := view.Backup(b, a.h.Loc)
			if also := view.BackupChoice(b.Choice); also != "" {
				text += "\n" + also
			}
			r.setSub(text)
			bar.SetVisible(b.Running)
			bar.SetRange(0, 0) // moves without a number
			for _, x := range b.Parts() {
				if x.Progress != nil {
					percent, _ := view.BackupProgress(*x.Progress)
					bar.SetRange(0, 100)
					bar.SetValue(percent)
				}
			}
		}
		live[target](b)
		running = running || b.Running
	}
	r := (*row)(nil)
	r = s.action("list-add", i18n.T("Back up to …"), "", func() {
		a.popup(r, func(menu *qt.QMenu) {
			a.targetMenu(menu, func(t string) bool { return !used[t] }, func(target, _ string) { a.startBackup(id, target, reload) })
		})
	})
	if running {
		a.followBackups(s.box, id, live, reload)
	}
	if len(list) > 0 {
		s.action("view-refresh", i18n.T("Refresh"), "", reload)
	}
	// also without a backup of its own: a new PC may take over the files of an old one
	if slices.ContainsFunc(a.h.BackupTargets(), func(t parent.BackupTarget) bool { return len(t.PCs) > 0 }) {
		s = newSection(page, i18n.T("Restore"), i18n.T("The files come into a new folder in the home folder. Nothing is overwritten."))
		r := (*row)(nil)
		r = s.action("edit-undo", i18n.T("Restore files …"), "", func() {
			a.popup(r, func(menu *qt.QMenu) { a.sourceMenu(menu, id) })
		})
		s.action("computer", i18n.T("Bring back a whole PC …"), "", func() { a.bringBack() })
	}
}

// followBackups shows how far the running backups are, as long as somebody looks at them.
func (a *app) followBackups(box *qt.QWidget, id string, live map[string]func(b parent.Backup), reload func()) {
	gone, asking := false, false
	box.OnDestroyed(func() { gone = true })
	t := qt.NewQTimer2(box.QObject)
	t.OnTimeout(func() {
		if asking || !box.IsVisible() {
			return
		}
		asking = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), actionTime)
			list, err := a.h.Backups(ctx, id)
			cancel()
			mainthread.Start(func() {
				asking = false
				if gone || err != nil { // it may only be the connection
					return
				}
				running := false
				for _, b := range list {
					if show := live[b.Target]; show != nil {
						show(b)
					}
					running = running || b.Running
				}
				if !running {
					t.Stop()
					reload()
				}
			})
		}()
	})
	t.Start(3000)
}

func (a *app) startBackup(id, target string, reload func()) {
	a.start(i18n.T("Switch on the backup"), "", setupTime, func(ctx context.Context) error { return a.h.StartBackup(ctx, id, target) }, func(error) { reload() })
}

func (a *app) backupMenu(menu *qt.QMenu, id, target, name string, whole bool, choice remote.BackupChoice, reload func()) {
	now := func(name string) {
		a.start(i18n.T("Start backup"), "", actionTime, func(ctx context.Context) error { return a.h.BackupNow(ctx, id, target, name) }, func(error) { reload() })
	}
	menuItem(menu, "media-playback-start", i18n.T("Back up now"), func() { now("") })
	menuItem(menu, "bookmark-new", i18n.T("Back up now with a name …"), func() {
		var e *qt.QLineEdit
		if a.form(i18n.T("Back up now with a name …"), func(f *qt.QFormLayout) {
			e = qt.NewQLineEdit2()
			e.SetPlaceholderText(i18n.T("e.g. before the move"))
			f.AddRow3(i18n.T("Name:"), e.QWidget)
			formHint(f, i18n.T("With the name you find this state again under \"Restore files …\"."))
		}) {
			now(e.Text())
		}
	})
	menuItem(menu, "view-list-details", i18n.T("Choose what is saved …"), func() { a.chooseBackup(id, target, whole, choice, reload) })
	system := func(label string, on bool) {
		a.start(label, "", setupTime, func(ctx context.Context) error { return a.h.SystemBackup(ctx, id, target, on) }, func(error) { reload() })
	}
	if whole {
		menuItem(menu, "computer", i18n.T("No longer save the whole PC"), func() { system(i18n.T("Switch off the backup of the whole PC"), false) })
	} else {
		menuItem(menu, "computer", i18n.T("Save the whole PC as well …"), func() {
			if a.confirm(i18n.T("Save the whole PC to this destination every day, with system, programs and settings? With that, it can be brought back completely, also onto a new disk. The first time takes a while and needs about as much space as is in use on the PC.")) {
				system(i18n.T("Save the whole PC"), true)
			}
		})
	}
	menuItem(menu, "view-refresh", i18n.T("Set up again"), func() { // e.g. with a new password of the server
		a.startBackup(id, target, reload)
	})
	menuItem(menu, "process-stop", i18n.T("Switch off"), func() {
		if a.confirm(fmt.Sprintf(i18n.T("Stop backing up to \"%s\"? The backups that are there stay."), name)) {
			a.start(i18n.T("Switch off the backup"), "", actionTime, func(ctx context.Context) error { return a.h.StopBackup(ctx, id, target) }, func(error) { reload() })
		}
	})
}

// targetMenu offers the destinations that fit, and a new one.
func (a *app) targetMenu(menu *qt.QMenu, fits func(id string) bool, chosen func(id, name string)) {
	for _, t := range a.h.BackupTargets() {
		if fits(t.ID) {
			id, name := t.ID, t.Name // only these: Qt keeps the closure for good
			menuItem(menu, "network-server", name, func() { chosen(id, name) })
		}
	}
	menu.AddSeparator()
	a.newTargetItems(menu, func(t parent.BackupTarget) { chosen(t.ID, t.Name) })
}

// newTargetItems offers one new destination of each kind.
func (a *app) newTargetItems(menu *qt.QMenu, added func(t parent.BackupTarget)) {
	for _, x := range [][3]string{
		{remote.KindREST, "network-server", i18n.T("New: server or NAS with rest-server …")},
		{remote.KindSFTP, "folder-remote", i18n.T("New: Hetzner Storage Box or SFTP server …")},
		{remote.KindNextcloud, "folder-cloud", i18n.T("New: Nextcloud …")},
		{remote.KindS3, "folder-cloud", i18n.T("New: S3 cloud storage …")},
	} {
		kind := x[0]
		menuItem(menu, x[1], x[2], func() {
			t := parent.BackupTarget{Kind: kind}
			if kind == remote.KindSFTP || kind == remote.KindNextcloud {
				t.Path = "hearthguard"
			}
			if t, ok := a.targetDialog(t); ok {
				added(t)
			}
		})
	}
}

// targetTexts: what the fields of a destination are called.
func targetTexts(kind string) (hint, name, address, path, user, password string) {
	path, user, password = i18n.T("Folder there:"), i18n.T("User:"), i18n.T("Password:")
	risk := "\n\n" + i18n.T("Unlike with rest-server, malicious software with full rights on a PC could also delete the backups there.")
	switch kind {
	case remote.KindSFTP:
		return i18n.T("A Hetzner Storage Box or any other server with SSH. For a Storage Box, \"SSH support\" and \"External reachability\" have to be on in the Hetzner console. Without a password, Hearthguard creates an SSH key and shows what to enter at the server.") +
			risk + " " + i18n.T("The snapshots of a Storage Box protect against that."), i18n.T("e.g. Storage Box"), "u12345.your-storagebox.de", path, user, password
	case remote.KindNextcloud:
		return i18n.T("Use an app password: in Nextcloud under Settings → Security → \"Create new app password\". The user is the one shown there. If a PC syncs this Nextcloud, take the folder out of the sync there, otherwise it downloads all backups.") + risk,
			i18n.T("e.g. Nextcloud"), "https://cloud.example.org", path, user, i18n.T("App password:")
	case remote.KindS3:
		return i18n.T("Cloud storage that works like Amazon S3, e.g. Hetzner Object Storage, Backblaze B2, Wasabi or MinIO.") + risk,
			i18n.T("e.g. Cloud"), "https://fsn1.your-objectstorage.com", i18n.T("Bucket:"), i18n.T("Access key:"), i18n.T("Secret key:")
	}
	return i18n.T("A server or NAS with \"rest-server\", the server of the backup program restic. How to set it up is in the README."),
		i18n.T("e.g. NAS"), "http://192.168.1.10:8000", "", user, password
}

// targetDialog adds or changes a destination.
func (a *app) targetDialog(t parent.BackupTarget) (parent.BackupTarget, bool) {
	caption := i18n.T("New backup destination")
	if t.ID != "" {
		caption = i18n.T("Change backup destination")
	}
	hint, nameHint, addressHint, pathText, userText, passwordText := targetTexts(t.Kind)
	key := t.SSHPublic
	for {
		var name, address, path, user, pw *qt.QLineEdit
		if !a.form(caption, func(f *qt.QFormLayout) {
			formHint(f, hint)
			field := func(label, text, placeholder string) *qt.QLineEdit {
				e := qt.NewQLineEdit2()
				e.SetText(text)
				e.SetPlaceholderText(placeholder)
				f.AddRow3(label, e.QWidget)
				return e
			}
			name = field(i18n.T("Name:"), t.Name, nameHint)
			address = field(i18n.T("Address:"), t.Address, addressHint)
			if pathText != "" {
				path = field(pathText, t.Path, "")
			}
			user = field(userText, t.User, "")
			passwordHint := ""
			if t.Kind == remote.KindSFTP {
				passwordHint = i18n.T("empty = with an SSH key")
			}
			pw = field(passwordText, t.Password, passwordHint)
			pw.SetEchoMode(qt.QLineEdit__Password)
		}) {
			return t, false
		}
		t.Name, t.Address, t.User, t.Password = name.Text(), address.Text(), user.Text(), pw.Text()
		if path != nil {
			t.Path = path.Text()
		}
		id, err := a.h.SaveBackupTarget(t)
		if err != nil {
			qt.QMessageBox_Warning(a.win.QWidget, title, plain(err.Error()))
			continue
		}
		for _, saved := range a.h.BackupTargets() {
			if saved.ID == id {
				t = saved
			}
		}
		if t.SSHPublic != "" && t.SSHPublic != key {
			a.showText(t.Name, i18n.T("Please enter this SSH key at the server before you continue, there in the file .ssh/authorized_keys."), t.SSHPublic)
		}
		if t.Kind == remote.KindREST {
			a.checkGuard(t.ID)
		}
		return t, true
	}
}

// checkGuard warns if the PCs can delete backups at a new or changed destination.
func (a *app) checkGuard(id string) {
	a.run(i18n.T("Check the backup server"), actionTime, func(ctx context.Context) error { return a.h.CheckBackupGuard(ctx, id) }, func(err error) {
		a.status("", 0)
		if err != nil {
			qt.QMessageBox_Warning(a.win.QWidget, title, plain(err.Error()))
			return
		}
		for _, t := range a.h.BackupTargets() {
			if text := view.Unprotected(t); t.ID == id && text != "" {
				qt.QMessageBox_Warning(a.win.QWidget, title, plain(text))
			}
		}
	})
}

// showText shows something to copy.
func (a *app) showText(caption, hint, text string) {
	a.dialog(caption, qt.QDialogButtonBox__Ok, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
		if hint != "" {
			l := plainLabel()
			l.SetText(hint)
			lay.AddWidget(l.QWidget)
		}
		e := qt.NewQPlainTextEdit2()
		e.SetReadOnly(true)
		e.SetPlainText(text)
		lay.AddWidget(e.QWidget)
		dlg.Resize(560, 360)
	})
}

// targetSection: the destinations on the page with the settings.
func (a *app) targetSection(page *qt.QVBoxLayout) {
	s := newSection(page, i18n.T("Backup destinations"), i18n.T("Keep the recovery data somewhere else as well, e.g. in a password manager: if this PC breaks, nobody can read the backups without it."))
	for _, t := range a.h.BackupTargets() {
		n := 0
		for id, pc := range t.PCs {
			if _, _, ok := a.find(id); ok && pc.On {
				n++
			}
		}
		id, name, hasKey, isBox, canClean := t.ID, t.Name, t.SSHPublic != "", t.IsStorageBox(), t.CanClean()
		sub := t.Address
		if state := view.Unprotected(t); state != "" {
			sub += "\n" + state
		}
		if state := view.CleanState(t); state != "" {
			sub += "\n" + state
		}
		r := (*row)(nil)
		r = s.more("network-server", name, sub, func() {
			a.popup(r, func(menu *qt.QMenu) { a.targetActions(menu, id, name, hasKey, isBox, canClean) })
		})
		if n == 1 {
			r.value.SetText("1 PC")
		} else {
			r.value.SetText(fmt.Sprintf(i18n.T("%d PCs"), n))
		}
	}
	r := (*row)(nil)
	r = s.action("list-add", i18n.T("New destination …"), "", func() {
		a.popup(r, func(menu *qt.QMenu) { a.newTargetItems(menu, func(parent.BackupTarget) { a.reload() }) })
	})
	// also here: the PC in question may not start any more
	s.action("computer", i18n.T("Bring back a whole PC …"), "", func() { a.bringBack() })
}

func (a *app) targetActions(menu *qt.QMenu, id, name string, hasKey, isBox, canClean bool) {
	with := func(fn func(t parent.BackupTarget)) func() { // looked up only then, see targetMenu
		return func() {
			for _, t := range a.h.BackupTargets() {
				if t.ID == id {
					fn(t)
				}
			}
		}
	}
	if isBox {
		menuItem(menu, "camera-photo", i18n.T("Snapshots of the Storage Box …"), func() { a.boxSnapshots(id) })
	}
	if canClean {
		menuItem(menu, "edit-clear-history", i18n.T("Delete old backups …"), with(a.cleanTarget))
	}
	menuItem(menu, "dialog-password", i18n.T("Show recovery data"), with(func(t parent.BackupTarget) {
		a.showText(t.Name, "", t.Recovery())
	}))
	if hasKey {
		menuItem(menu, "document-encrypt", i18n.T("Show SSH key for the server"), with(func(t parent.BackupTarget) { a.showText(t.Name, "", t.SSHPublic) }))
	}
	menuItem(menu, "configure", i18n.T("Change …"), with(func(t parent.BackupTarget) {
		if _, ok := a.targetDialog(t); ok {
			a.reload()
			if slices.ContainsFunc(slices.Collect(maps.Values(t.PCs)), func(pc parent.BackupPC) bool { return pc.On }) {
				a.info(i18n.T("PCs that already save their backups there keep the old data. Please choose \"Back up all\" on the page of their group once."))
			}
		}
	}))
	menuItem(menu, "list-remove", i18n.T("Remove"), func() {
		if a.confirm(fmt.Sprintf(i18n.T("Remove \"%s\" together with its keys? The backups stay on the server, but without the recovery data nobody can read them any more."), name)) {
			a.save(a.h.RemoveBackupTarget(id))
			a.reload()
		}
	})
}

// sourceMenu: whose backup, and from where.
func (a *app) sourceMenu(menu *qt.QMenu, id string) {
	for _, t := range a.h.BackupTargets() {
		for source, pc := range t.PCs {
			target := t.ID
			menuItem(menu, "computer", fmt.Sprintf(i18n.T("%s from \"%s\""), pc.Name, t.Name), func() { a.restore(id, target, source) })
		}
	}
}

func (a *app) restore(id, target, source string) {
	var list []remote.Snapshot
	var accounts []remote.Account
	a.start(i18n.T("Look for backups"), "", setupTime, func(ctx context.Context) (err error) {
		if list, err = a.h.Snapshots(ctx, id, target, source); err == nil {
			accounts, err = a.h.Accounts(ctx, id)
		}
		return err
	}, func(err error) {
		if err != nil {
			return
		}
		if len(list) == 0 {
			a.info(i18n.T("There is no backup yet."))
			return
		}
		when, who, file := qt.NewQComboBox2(), qt.NewQComboBox2(), qt.NewQLineEdit2()
		for _, s := range list {
			when.AddItem(view.Snapshot(s, a.h.Loc))
		}
		when.SetCurrentIndex(remote.LatestFiles(list))
		for _, x := range accounts {
			who.AddItem(x.Name)
		}
		who.AddItem(i18n.T("Other folders, e.g. /etc"))
		file.SetPlaceholderText(i18n.T("empty = everything"))
		if !a.form(i18n.T("Restore files"), func(f *qt.QFormLayout) {
			f.AddRow3(i18n.T("Backup from:"), when.QWidget)
			f.AddRow3(i18n.T("Account:"), who.QWidget)
			f.AddRow3(i18n.T("File or folder:"), file.QWidget)
			formHint(f, i18n.T("As seen from the home folder, e.g. Documents/Letter.odt"))
			formHint(f, i18n.T("For other folders the whole path, e.g. /srv/data. They are put into the home folder of root."))
		}) {
			return
		}
		snapshot, account, path := list[max(when.CurrentIndex(), 0)].ID, "", file.Text()
		if i := max(who.CurrentIndex(), 0); i < len(accounts) {
			account = accounts[i].Name
		}
		folder := ""
		a.start(i18n.T("Restore files"), "", parent.RestoreTime, func(ctx context.Context) (err error) {
			folder, err = a.h.Restore(ctx, id, target, source, snapshot, account, path)
			return err
		}, func(err error) {
			if err == nil {
				a.info(i18n.T("The files are here:") + "\n" + folder)
			}
		})
	})
}

func (a *app) info(text string) { qt.QMessageBox_Information(a.win.QWidget, title, plain(text)) }

// chooseBackup asks what the backups to a destination contain.
func (a *app) chooseBackup(id, target string, whole bool, old remote.BackupChoice, reload func()) {
	var src remote.BackupSources
	a.start(i18n.T("Look what there is to save"), "", setupTime, func(ctx context.Context) (err error) {
		src, err = a.h.BackupSources(ctx, id)
		return err
	}, func(err error) {
		if err == nil {
			a.chooseFrom(id, target, whole, old, src, reload)
		}
	})
}

func (a *app) chooseFrom(id, target string, whole bool, old remote.BackupChoice, src remote.BackupSources, reload func()) {
	c := old
	size := func(of string) string {
		if n, ok := src.Sizes[of]; ok {
			return view.Size(float64(n))
		}
		return ""
	}
	// with returns the list with x or without it
	with := func(list []string, x string, on bool) []string {
		list = slices.DeleteFunc(slices.Clone(list), func(y string) bool { return y == x })
		if on {
			list = append(list, x)
		}
		return list
	}
	ok := a.dialog(i18n.T("Choose what is saved"), qt.QDialogButtonBox__Ok|qt.QDialogButtonBox__Cancel, func(dlg *qt.QDialog, lay *qt.QVBoxLayout) {
		area := newScroll()
		content, page := newPage(12)
		toggle := func(s *section, icon, text, sub, of string, on bool, fn func(on bool)) {
			r := s.toggle(icon, text, sub, on, func(on bool) bool { fn(on); return true })
			r.value.SetText(size(of))
		}
		s := newSection(page, i18n.T("Accounts"), i18n.T("New accounts are saved as well."))
		for _, x := range src.Accounts {
			toggle(s, "user-identity", x, "", "account "+x, !slices.Contains(c.NoAccounts, x), func(on bool) { c.NoAccounts = with(c.NoAccounts, x, !on) })
		}
		s = newSection(page, i18n.T("In the home folders"), i18n.T("All other folders there are always saved. Caches and the trash never are."))
		for _, x := range remote.BackupFolders {
			toggle(s, "folder", view.BackupFolder(x), "", "folder "+x, !slices.Contains(c.NoFolders, x), func(on bool) { c.NoFolders = with(c.NoFolders, x, !on) })
		}
		toggle(s, "configure", i18n.T("Settings and saved games"), i18n.T("Everything hidden, also mails, browser profiles and keys"), "settings", !c.NoSettings, func(on bool) { c.NoSettings = !on })
		toggle(s, "applications-games", i18n.T("Steam games"), i18n.T("They could also be downloaded again. Only together with the settings."), "games", c.Games, func(on bool) { c.Games = on })
		s = newSection(page, i18n.T("Rest of the PC"), "")
		paths := slices.Clone(src.Paths)
		for _, x := range old.Extra {
			if !slices.Contains(paths, x) {
				paths = append(paths, x)
			}
		}
		for _, x := range paths {
			toggle(s, "folder-remote", x, folderHint(x), "path "+x, slices.Contains(c.Extra, x), func(on bool) { c.Extra = with(c.Extra, x, on) })
		}
		if src.Docker || old.Volumes || old.Freeze {
			toggle(s, "application-x-container", i18n.T("Docker volumes"), i18n.T("The data of the containers"), "volumes", c.Volumes, func(on bool) { c.Volumes = on })
			toggle(s, "system-lock-screen", i18n.T("Pause containers"), i18n.T("For a moment during the backup, so that databases are saved intact. Only containers that have files in the chosen folders."), "", c.Freeze, func(on bool) { c.Freeze = on })
		}
		own := func(s *section, list *[]string, add string) {
			ask := func() {
				text, ok := askName(i18n.T("Folder on that PC, e.g. /srv/data:"), "")
				if !ok {
					return
				}
				x, err := remote.CheckBackupFolder(text)
				if err != nil {
					qt.QMessageBox_Warning(dlg.QWidget, title, plain(err.Error()))
					return
				}
				if !slices.Contains(*list, x) {
					*list = append(slices.Clone(*list), x)
					toggle(s, "folder", x, "", "path "+x, true, func(on bool) { *list = with(*list, x, on) })
				}
			}
			s.action("list-add", add, "", ask)
		}
		s = newSection(page, i18n.T("Own folders"), "")
		own(s, &c.Extra, i18n.T("Save another folder …"))
		note := i18n.T("What is no longer chosen stays in the older backups.")
		if whole {
			note += " " + i18n.T("The backup of the whole PC still contains everything.")
		}
		s = newSection(page, i18n.T("Never save"), note)
		for _, x := range old.Without {
			toggle(s, "folder", x, "", "path "+x, true, func(on bool) { c.Without = with(c.Without, x, on) })
		}
		own(s, &c.Without, i18n.T("Leave out a folder …"))
		page.AddStretch()
		area.SetWidget(content)
		lay.AddWidget(area.QWidget)
		dlg.Resize(620, 720)
	})
	if !ok {
		return
	}
	if len(c.Extra) == 0 && !c.Volumes && len(src.Accounts) > 0 && !slices.ContainsFunc(src.Accounts, func(x string) bool { return !slices.Contains(c.NoAccounts, x) }) {
		a.info(i18n.T("Nothing is chosen, so nothing was changed. To stop the backup, choose \"Switch off\"."))
		return
	}
	var missing []string
	a.start(i18n.T("Choose what is saved"), "", setupTime, func(ctx context.Context) (err error) {
		missing, err = a.h.SetBackupChoice(ctx, id, target, c)
		return err
	}, func(err error) {
		if err == nil && len(missing) > 0 {
			a.info(i18n.T("Saved. But these folders are not there right now:") + "\n" + strings.Join(missing, "\n"))
		}
		reload()
	})
}

// folderHint explains the usual folders of a system.
func folderHint(folder string) string {
	switch folder {
	case "/etc":
		return i18n.T("Settings of the system and its services")
	case "/srv", "/opt", "/usr/local":
		return i18n.T("Often own programs and their data")
	case "/var/www":
		return i18n.T("Websites")
	case "/root":
		return i18n.T("Home folder of root")
	}
	return ""
}
