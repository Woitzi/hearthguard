package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/Woitzi/hearthguard/internal/catalog"
	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
)

// The store of a PC: areas on the left, programs as tiles, a page for each program.

func sectionNames() map[string]string {
	return map[string]string{"games": i18n.T("Games"), "learn": i18n.T("Learning"), "create": i18n.T("Creating"), "work": i18n.T("Office work"),
		"internet": i18n.T("Internet"), "develop": i18n.T("Developing"), "tools": i18n.T("Tools")}
}

var sectionIcons = map[string]string{"games": "applications-games", "learn": "applications-education", "create": "applications-graphics",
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
	ic := qt.QIcon_FromTheme("application-x-executable")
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
	state.SetStyleSheet("color: gray;")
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
	icons := &appIcons{p.id, map[string]*qt.QIcon{}}
	loaded, note := false, "" // note: why there is no catalog
	p.release = func() {
		all, shown, loaded = nil, nil, false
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
			shown, heading = catalog.Search(all, search.Text()), i18n.T("Search results")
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

	areas.AddItemWithItem(qt.NewQListWidgetItem3(qt.QIcon_FromTheme("view-calendar-upcoming"), i18n.T("New versions")))
	areas.AddItemWithItem(qt.NewQListWidgetItem3(qt.QIcon_FromTheme("checkmark"), i18n.T("Installed")))
	for _, s := range catalog.Sections {
		areas.AddItemWithItem(qt.NewQListWidgetItem3(qt.QIcon_FromTheme(sectionIcons[s.ID]), sectionNames()[s.ID]))
	}
	areas.SetCurrentRow(0)

	loading := false
	load := func() {
		loading = true
		state.SetText(i18n.T("Loading the program catalog of this PC … (longer the first time)"))
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			apps, err := a.h.Programs(ctx, p.id, func() {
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
				loading = false
				if err != nil && len(apps) == 0 {
					state.SetText(err.Error())
					return
				}
				first := !loaded
				all, loaded, note = apps, true, ""
				if err != nil { // the installed ones can still be removed
					note = "\n" + err.Error()
					if first {
						areas.SetCurrentRow(1) // shows them
					}
				}
				show()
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
		if loaded {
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
	wait := qt.NewQTimer2(browse.QObject)
	wait.SetSingleShot(true)
	wait.OnTimeout(func() {
		if !loaded {
			return
		}
		show()
		term := strings.TrimSpace(search.Text())
		if len(term) < 3 || !slices.ContainsFunc(all, func(x catalog.App) bool { return x.Snap != "" }) {
			return
		}
		go func() { // the whole Snap Store; the catalog only has a part of it
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			more, err := a.h.SearchSnaps(ctx, p.id, term)
			if err != nil {
				return // the results from the catalog are there
			}
			mainthread.Start(func() {
				if p.closed || !loaded {
					return
				}
				n := len(all)
				if all = catalog.Add(all, more); len(all) > n && strings.TrimSpace(search.Text()) == term {
					show()
				}
			})
		}()
	})
	search.OnTextChanged(func(string) { wait.Start(350) })

	right := qt.NewQVBoxLayout2()
	right.AddWidget(search.QWidget)
	right.AddWidget(state.QWidget)
	right.AddWidget2(tiles.QWidget, 1)
	lay := qt.NewQHBoxLayout(browse)
	lay.SetContentsMargins(0, 12, 0, 0)
	lay.SetSpacing(14)
	lay.AddWidget(areas.QWidget)
	lay.AddLayout2(right.QLayout, 1)
	return pages.QWidget, func() { // on every visit, but only as long as something is missing
		if !loading && (!loaded || note != "") {
			load()
		}
	}
}

// jobKey names something that is being installed on a PC. It outlives the page of the PC.
func jobKey(device, what string) string { return device + "/" + what }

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
	by.SetStyleSheet("color: gray;")
	titles := qt.NewQVBoxLayout2()
	titles.SetSpacing(2)
	titles.AddWidget(name.QWidget)
	titles.AddWidget(by.QWidget)
	job := jobKey(p.id, x.Key())
	var act *qt.QPushButton
	label, symbol := i18n.T("Install"), "download"
	if x.Installed {
		label, symbol = i18n.T("Remove"), "edit-delete"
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
		act.SetEnabled(false)
		act.SetText(i18n.T("Working …"))
		a.jobs[job] = true
		a.start(label+": "+x.Name, "", parent.LongAction, func(ctx context.Context) error {
			if x.Installed {
				return a.h.RemoveApp(ctx, p.id, x)
			}
			return a.h.InstallApp(ctx, p.id, x)
		}, func(err error) {
			delete(a.jobs, job)
			if a.page != nil && a.page.id == p.id { // maybe opened anew in the meantime
				a.page.programDone(x.Key())
			}
		})
	})
	if a.jobs[job] {
		act.SetEnabled(false)
		act.SetText(i18n.T("Working …"))
	}
	head := qt.NewQHBoxLayout2()
	head.SetSpacing(14)
	head.AddWidget(logo.QWidget)
	head.AddLayout2(titles.QLayout, 1)
	head.AddWidget(act.QWidget)
	lay.AddLayout(head.QLayout)

	facts := []string{"Flatpak"}
	if x.Package != "" {
		facts[0] = fmt.Sprintf(i18n.T("package %s"), x.Package)
	} else if x.Snap != "" {
		facts[0] = "Snap"
	}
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
	info := plainLabel()
	info.SetText(strings.Join(facts, "  ·  "))
	info.SetStyleSheet("color: gray;")
	text := plainLabel()
	text.SetText(strings.TrimSpace(x.Summary + "\n\n" + x.Description))
	lay.AddWidget(info.QWidget)
	picture := qt.NewQLabel3("")
	picture.Hide()
	lay.AddWidget(picture.QWidget)
	lay.AddWidget(text.QWidget)
	lay.AddStretch()
	area := scrolled(w)

	gone := false
	area.OnDestroyed(func() { gone = true })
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
