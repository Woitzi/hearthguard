package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/Woitzi/hearthguard/internal/catalog"
	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// The store of a PC: areas on the left, programs as tiles, a page for each program.

func sectionNames() map[string]string {
	return map[string]string{"server": i18n.T("For servers"), "games": i18n.T("Games"), "learn": i18n.T("Learning"), "create": i18n.T("Creating"), "work": i18n.T("Office work"),
		"internet": i18n.T("Internet"), "develop": i18n.T("Developing"), "tools": i18n.T("Tools")}
}

var sectionIcons = map[string]string{"server": "network-server", "games": "applications-games", "learn": "applications-education", "create": "applications-graphics",
	"work": "applications-office", "internet": "applications-internet", "develop": "applications-development", "tools": "applications-utilities"}

// appIcons remembers the icons: looking for the files takes time, and there are many tiles.
type appIcons struct {
	pc    string
	known map[string]*qt.QIcon // Remote/Icon
}

func (c *appIcons) get(p catalog.App) *qt.QIcon {
	key := p.Remote + "/" + p.Icon
	if ic := c.known[key]; ic != nil {
		return ic
	}
	ic := qt.NewQIcon2(tilePicture("application-x-executable", "", 48))
	if f := parent.IconFile(c.pc, p); f != "" {
		if own := qt.NewQIcon4(f); len(own.AvailableSizes()) > 0 {
			ic = own
		}
	}
	c.known[key] = ic
	return ic
}

func (c *appIcons) forget(p catalog.App) { delete(c.known, p.Remote+"/"+p.Icon) }

func (a *app) storeTab(p *pcPage, pcName string) (*qt.QWidget, func()) {
	pages := qt.NewQStackedWidget2()
	browse := qt.NewQWidget2()
	pages.AddWidget(browse)

	search := qt.NewQLineEdit2()
	search.SetPlaceholderText(i18n.T("Search programs"))
	search.SetClearButtonEnabled(true)
	state := plainLabel()
	state.SetStyleSheet(gray)
	areas, tiles := qt.NewQListWidget2(), qt.NewQListWidget2()
	areas.SetFixedWidth(180)
	areas.SetFrameShape(qt.QFrame__NoFrame)
	areas.SetIconSize(qt.NewQSize2(20, 20))
	areas.SetStyleSheet("QListWidget { background: transparent; } QListWidget::item { padding: 6px; }")
	tiles.SetFrameShape(qt.QFrame__NoFrame)
	tiles.SetStyleSheet("QListWidget { background: transparent; } QListWidget::item { padding: 6px; }")
	tiles.SetFlow(qt.QListView__LeftToRight)
	tiles.SetWrapping(true)
	tiles.SetResizeMode(qt.QListView__Adjust)
	tiles.SetUniformItemSizes(true)
	tiles.SetIconSize(qt.NewQSize2(48, 48))
	tiles.SetGridSize(qt.NewQSize2(330, 72))

	var all, shown []catalog.App
	var found []catalog.App // by the last search, beyond the catalog
	version := 0            // counts the loaded lists: hits from before are outdated
	icons := &appIcons{p.id, map[string]*qt.QIcon{}}
	loaded, note := false, "" // note: below the heading
	stopSearch := func() {}   // the one that is running
	complete := false         // nothing to gain from loading again
	p.release = func() {
		stopSearch()
		all, shown, found, loaded, complete = nil, nil, nil, false, false
		clear(icons.known)
	}
	scrolled := qt.NewQTimer2(browse.QObject)
	scrolled.SetSingleShot(true)
	asked := map[string]bool{}      // addresses of icons
	slots := make(chan struct{}, 6) // downloads at the same time
	show := func() {
		var heading string
		switch i := areas.CurrentRow(); {
		case strings.TrimSpace(search.Text()) != "":
			shown, heading = catalog.Search(catalog.Add(all, found), search.Text()), i18n.T("Search results")
		case i == 1:
			shown, heading = nil, i18n.T("Installed")
			for _, x := range all {
				if x.Installed {
					shown = append(shown, x)
				}
			}
		case i > 1 && i-2 < len(catalog.Sections):
			id := catalog.Sections[i-2].ID
			shown, heading = catalog.In(all, id), sectionNames()[id]
		default:
			shown, heading = catalog.New(all, time.Now(), 60), i18n.T("New versions")
		}
		state.SetText(fmt.Sprintf(i18n.T("%s · %d programs"), heading, len(shown)) + note)
		shown = shown[:min(len(shown), 1500)]
		tiles.Clear()
		for _, x := range shown {
			name := x.Name
			if x.Snap != "" { // often there is a package of the same name
				name += " · Snap"
			}
			if x.Installed {
				name = "✓ " + name
			}
			item := qt.NewQListWidgetItem3(icons.get(x), name+"\n"+x.Summary)
			item.SetToolTip(plain(x.Name + "\n" + x.Summary))
			item.SetSizeHint(qt.NewQSize2(324, 68)) // longer texts end in "…"
			tiles.AddItemWithItem(item)
		}
		scrolled.Start(50)
	}
	// icons of snaps are on the internet: only those in view are loaded
	scrolled.OnTimeout(func() {
		view := tiles.Viewport().Rect()
		for i, x := range shown {
			if x.IconURL == "" || asked[x.IconURL] || !view.Intersects(tiles.VisualItemRect(tiles.Item(i))) {
				continue
			}
			asked[x.IconURL] = true
			if _, err := os.Stat(parent.IconFile(p.id, x)); err == nil {
				continue
			}
			go func() {
				slots <- struct{}{}
				b := loadPicture(x.IconURL)
				<-slots
				if b == nil || parent.StoreIcon(p.id, x, b) != nil {
					return
				}
				mainthread.Start(func() {
					if p.closed {
						return
					}
					icons.forget(x)
					for n, y := range shown {
						if y.IconURL == x.IconURL {
							tiles.Item(n).SetIcon(icons.get(x))
						}
					}
				})
			}()
		}
	})
	tiles.VerticalScrollBar().OnValueChanged(func(int) { scrolled.Start(150) })

	areas.AddItemWithItem(qt.NewQListWidgetItem3(tileIcon("view-calendar-upcoming", ""), i18n.T("New versions")))
	areas.AddItemWithItem(qt.NewQListWidgetItem3(tileIcon("checkmark", ""), i18n.T("Installed")))
	for _, s := range catalog.Sections {
		areas.AddItemWithItem(qt.NewQListWidgetItem3(tileIcon(sectionIcons[s.ID], ""), sectionNames()[s.ID]))
	}
	areas.SetCurrentRow(0)

	wait := qt.NewQTimer2(browse.QObject) // before a search, see below
	wait.SetSingleShot(true)
	loading, again := false, false // again: something changed while loading
	var load func()
	load = func() {
		loading = true
		state.SetText(i18n.T("Loading the program catalog of this PC … (longer the first time)"))
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			apps, hint, err := a.h.Programs(ctx, p.id, func() {
				mainthread.Start(func() {
					if !p.closed && loaded {
						clear(icons.known)
						show() // now with icons
					}
				})
			})
			mainthread.Start(func() {
				if p.closed {
					return
				}
				if loading = false; again {
					again = false
					load()
					return
				}
				if err != nil && len(apps) == 0 {
					state.SetText(err.Error())
					return
				}
				first := !loaded
				all, found, loaded, note = apps, nil, true, ""
				complete = err == nil && len(apps) > 0
				if hint != "" {
					note = "\n" + hint
				}
				version++
				if err != nil { // the installed ones can still be removed
					note = "\n" + err.Error()
				}
				// areas with nothing in them would only be in the way
				areas.Item(0).SetHidden(len(catalog.New(all, time.Now(), 1)) == 0)
				start, first := areas.CurrentRow(), first && search.Text() == ""
				if first && note != "" {
					start = 1 // the installed ones
				}
				for i, s := range catalog.Sections {
					none := len(catalog.In(all, s.ID)) == 0
					areas.Item(i + 2).SetHidden(none)
					if s.ID == "server" && !none && first {
						start = i + 2
					}
				}
				if areas.Item(start).IsHidden() {
					start = 1
				}
				areas.BlockSignals(true) // a change by hand ends the search
				areas.SetCurrentRow(start)
				areas.BlockSignals(false)
				show()
				if search.Text() != "" {
					wait.Start(0) // the new list lacks what only the search had found
				}
			})
		}()
	}

	var program *qt.QWidget
	programKey := "" // of the program page that is open
	back := func() {
		if program != nil {
			pages.SetCurrentIndex(0)
			pages.RemoveWidget(program)
			program.DeleteLater()
			program, programKey = nil, ""
		}
	}
	p.programDone = func(key string) {
		if programKey == key { // not if another one is being read by now
			back()
		}
		if loading {
			again = true
		} else if loaded {
			load()
		}
	}
	open := func(x catalog.App) {
		back()
		program = a.programPage(p, pcName, x, icons.get(x), back)
		programKey = x.Key()
		pages.AddWidget(program)
		pages.SetCurrentWidget(program)
	}
	tiles.OnClicked(func(i *qt.QModelIndex) {
		if n := i.Row(); n >= 0 && n < len(shown) {
			open(shown[n])
		}
	})
	areas.OnCurrentRowChanged(func(int) {
		if search.Text() != "" {
			search.Clear() // shows the area as well
			return
		}
		if loaded {
			show()
		}
	})
	// search while typing, but not after every single letter
	wait.OnTimeout(func() {
		if !loaded {
			return
		}
		show()
		term := strings.TrimSpace(search.Text())
		if term == "" {
			return
		}
		stopSearch() // its hits would come too late
		ctx, cancel := context.WithTimeout(context.Background(), searchTime)
		stopSearch = cancel
		started := version
		go func() { // all packages and the whole Snap Store; the catalog only has a part of them
			defer cancel()
			more, err := a.h.SearchMore(ctx, p.id, term)
			mainthread.Start(func() {
				if p.closed || !loaded || started != version || strings.TrimSpace(search.Text()) != term {
					return
				}
				if len(found)+len(more) > 0 {
					found = more
					show()
				}
				if err != nil {
					state.SetText(state.Text() + "\n" + err.Error())
				}
			})
		}()
	})
	search.OnTextChanged(func(string) { wait.Start(350) })

	right := qt.NewQVBoxLayout2()
	bar := qt.NewQHBoxLayout2()
	bar.AddWidget2(search.QWidget, 1)
	bar.AddWidget(button("document-open", i18n.T("Own file …"), i18n.T("Install a file from this PC: .rpm, .deb or .flatpak"), func() { a.installOwnFile(p, pcName) }).QWidget)
	right.AddLayout(bar.QLayout)
	right.AddWidget(state.QWidget)
	right.AddWidget2(tiles.QWidget, 1)
	lay := qt.NewQHBoxLayout(browse)
	lay.SetContentsMargins(0, 12, 0, 0)
	lay.SetSpacing(14)
	lay.AddWidget(areas.QWidget)
	lay.AddLayout2(right.QLayout, 1)
	return pages.QWidget, func() { // on every visit, but only as long as something is missing
		if !loading && !complete {
			load()
		}
	}
}

// installOwnFile sends a file to the PC, shows what it says about itself and installs it.
func (a *app) installOwnFile(p *pcPage, pcName string) {
	id := p.id
	file := qt.QFileDialog_GetOpenFileName4(a.win.QWidget, i18n.T("Install a file of your own"), qt.QStandardPaths_WritableLocation(qt.QStandardPaths__DownloadLocation), i18n.T("Packages")+" (*.rpm *.deb *.flatpak)")
	if file == "" {
		return
	}
	name := filepath.Base(file)
	var o remote.OwnFile
	a.start(fmt.Sprintf(i18n.T("Sending %s"), name), "", parent.LongAction, func(ctx context.Context) (err error) {
		o, err = a.h.SendFile(ctx, id, file)
		return err
	}, func(err error) {
		if err != nil {
			return
		}
		if !a.confirm(ownQuestion(o, name, pcName)) {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				defer cancel()
				a.h.DropFile(ctx, id, o)
			}()
			return
		}
		a.startJob(id, "file:"+name, i18n.T("Install")+": "+name, &job{}, func(ctx context.Context, _ func(string)) error { return a.h.InstallFile(ctx, id, o) })
	})
}

func ownQuestion(o remote.OwnFile, file, pcName string) string {
	facts := []string{fmt.Sprintf(i18n.T("Install %s on %s?"), o.Name, pcName), "", i18n.T("File:") + " " + file}
	for _, x := range [][2]string{{i18n.T("Version:"), o.Version}, {i18n.T("From:"), o.Vendor}, {i18n.T("Description:"), o.Summary}} {
		if x[1] != "" {
			facts = append(facts, x[0]+" "+x[1])
		}
	}
	if o.Signed {
		return strings.Join(append(facts, "", i18n.T("✓ Signed by a source that this PC trusts.")), "\n")
	}
	return strings.Join(append(facts, "", i18n.T("⚠ Nobody has confirmed where this file comes from; what is written above is only what it says about itself. A package gets full rights on that PC. Please only install it if you trust its source.")), "\n")
}

// programPage: everything about one program, with the button to install or remove it.
func (a *app) programPage(p *pcPage, pcName string, x catalog.App, icon *qt.QIcon, back func()) *qt.QWidget {
	w := qt.NewQWidget2()
	lay := qt.NewQVBoxLayout(w)
	lay.SetContentsMargins(6, 12, 6, 6)
	lay.SetSpacing(12)
	backBtn := button("go-previous", i18n.T("Back"), "", back)
	backBtn.SetFlat(true)
	top := qt.NewQHBoxLayout2()
	top.AddWidget(backBtn.QWidget)
	top.AddStretch()
	lay.AddLayout(top.QLayout)

	logo := qt.NewQLabel3("")
	logo.SetPixmap(icon.Pixmap2(64, 64))
	name, by := plainLabel(), plainLabel()
	name.SetText(x.Name)
	name.SetStyleSheet("font-size: 16pt; font-weight: 600;")
	who := x.Developer
	if x.Verified {
		who = strings.TrimSpace(who + " ✓ " + i18n.T("verified"))
	}
	by.SetText(who)
	by.SetStyleSheet(gray)
	titles := qt.NewQVBoxLayout2()
	titles.SetSpacing(2)
	titles.AddWidget(name.QWidget)
	titles.AddWidget(by.QWidget)
	var act *qt.QPushButton
	label, symbol := i18n.T("Install"), "download"
	if x.Installed {
		label, symbol = i18n.T("Remove"), "edit-delete"
	}
	gone := false // the page may vanish while a question is open
	working := func() {
		if gone {
			return
		}
		act.SetEnabled(false)
		act.SetText(i18n.T("Working …"))
	}
	act = button(symbol, label, i18n.T("For all accounts of that PC"), func() {
		q := fmt.Sprintf(i18n.T("Install %s on %s?"), x.Name, pcName)
		if x.Classic {
			q += "\n\n" + i18n.T("This snap runs without confinement: it may access everything the account may.")
		}
		if x.Installed {
			q = fmt.Sprintf(i18n.T("Remove %s from %s? It is closed there without saving if it is running."), x.Name, pcName)
		}
		if !a.confirm(q) {
			return
		}
		working()
		a.startJob(p.id, x.Key(), label+": "+x.Name, &job{}, func(ctx context.Context, _ func(string)) error {
			if x.Installed {
				return a.h.RemoveApp(ctx, p.id, x)
			}
			return a.h.InstallApp(ctx, p.id, x)
		})
	})
	if a.jobs[jobKey(p.id, x.Key())] != nil {
		working()
	}
	plainApp := !x.Classic && x.ID != catalog.DockerID // can be installed like all others
	head := qt.NewQHBoxLayout2()
	head.SetSpacing(14)
	head.AddWidget(logo.QWidget)
	head.AddLayout2(titles.QLayout, 1)
	if _, c, ok := a.find(p.id); ok && len(c.Devices) > 1 && plainApp {
		head.AddWidget(button("network-workgroup", i18n.T("On all PCs"), i18n.T("Install on all PCs of the group that do not have it yet"),
			func() { a.installEverywhere(p.id, x, working) }).QWidget)
	}
	if plainApp {
		head.AddWidget(a.profileButton(x).QWidget)
	}
	head.AddWidget(act.QWidget)
	lay.AddLayout(head.QLayout)

	info, text := plainLabel(), plainLabel()
	info.SetStyleSheet(gray)
	describe := func(x catalog.App) {
		info.SetText(strings.Join(programFacts(x), "  ·  "))
		text.SetText(strings.TrimSpace(x.Summary + "\n\n" + x.Description))
	}
	describe(x)
	lay.AddWidget(info.QWidget)
	picture := qt.NewQLabel3("")
	picture.Hide()
	lay.AddWidget(picture.QWidget)
	lay.AddWidget(text.QWidget)
	lay.AddStretch()
	area := scrolled(w)

	area.OnDestroyed(func() { gone = true })
	if x.Package != "" && x.Description == "" { // not from the catalog
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			version, description, err := a.h.PackageDetails(ctx, p.id, x.Package)
			if err != nil {
				return // the summary is there
			}
			mainthread.Start(func() {
				if !gone && !p.closed {
					full := x // a copy: an installation may be reading x
					full.Version, full.Description = cmp.Or(x.Version, version), description
					describe(full)
				}
			})
		}()
	}
	go func() {
		b := loadPicture(x.Screenshot)
		if b == nil {
			return
		}
		mainthread.Start(func() {
			pm := qt.NewQPixmap()
			if gone || p.closed || !pm.LoadFromDataWithData(b) {
				return
			}
			picture.SetPixmap(pm.Scaled3(560, 340, qt.KeepAspectRatio, qt.SmoothTransformation))
			picture.Show()
		})
	}()
	return area
}

// searchTime: dnf may load its lists first.
const searchTime = 90 * time.Second

func programKind(x catalog.App) string {
	if x.Package != "" {
		return fmt.Sprintf(i18n.T("package %s"), x.Package)
	} else if x.Snap != "" {
		return "Snap"
	}
	return "Flatpak"
}

// programFacts: the line with kind, age, version and license.
func programFacts(x catalog.App) []string {
	facts := []string{programKind(x)}
	if x.Age >= 0 {
		age := i18n.T("for every age")
		if x.Age > 0 {
			age = fmt.Sprintf(i18n.T("from %d years"), x.Age)
		}
		facts = append(facts, age)
	}
	released := ""
	if x.Released > 0 {
		released = time.Unix(x.Released, 0).Format(i18n.T(" (Jan 2, 2006)"))
	}
	if x.Version != "" {
		facts = append(facts, i18n.T("version ")+x.Version+released)
	}
	if x.License != "" && len(x.License) < 60 {
		facts = append(facts, x.License)
	}
	return facts
}

// pictureHosts: only from here are pictures loaded.
var pictureHosts = []string{".flathub.org", ".ubuntu.com", ".debian.org", ".snapcraft.io"}

func allowed(u *url.URL) bool {
	return u.Scheme == "https" && slices.ContainsFunc(pictureHosts, func(h string) bool { return strings.HasSuffix(u.Hostname(), h) })
}

// loadPicture loads a screenshot or icon (nil = none).
func loadPicture(address string) []byte {
	u, err := url.Parse(address)
	if err != nil || !allowed(u) {
		return nil
	}
	c := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 || !allowed(r.URL) {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	r, err := c.Get(address)
	if err != nil {
		return nil
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil || r.StatusCode != http.StatusOK {
		return nil
	}
	return b
}
