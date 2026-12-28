package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
	installed := map[string]string{} // ID → name
	icons := &appIcons{p.id, map[string]*qt.QIcon{}}
	loaded, note := false, "" // note: why there is no catalog
	p.release = func() {
		all, shown, loaded = nil, nil, false
		clear(installed)
		clear(icons.known)
	}
	show := func() {
		var heading string
		switch i := areas.CurrentRow(); {
		case strings.TrimSpace(search.Text()) != "":
			shown, heading = catalog.Search(all, search.Text()), i18n.T("Search results")
		case i == 1:
			shown, heading = nil, i18n.T("Installed")
			known := map[string]bool{}
			for _, x := range all {
				if installed[x.ID] != "" && !known[x.ID] {
					shown, known[x.ID] = append(shown, x), true
				}
			}
			for id, name := range installed { // from a source without a catalog
				if !known[id] {
					shown = append(shown, catalog.App{ID: id, Name: name, Age: -1})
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
			if installed[x.ID] != "" {
				name = "✓ " + name
			}
			item := qt.NewQListWidgetItem3(icons.get(x), name+"\n"+x.Summary)
			item.SetToolTip(plain(x.Name + "\n" + x.Summary))
			item.SetSizeHint(qt.NewQSize2(324, 68)) // longer texts end in "…"
			tiles.AddItemWithItem(item)
		}
	}

	areas.AddItemWithItem(qt.NewQListWidgetItem3(qt.QIcon_FromTheme("view-calendar-upcoming"), i18n.T("New versions")))
	areas.AddItemWithItem(qt.NewQListWidgetItem3(qt.QIcon_FromTheme("checkmark"), i18n.T("Installed")))
	for _, s := range catalog.Sections {
		areas.AddItemWithItem(qt.NewQListWidgetItem3(qt.QIcon_FromTheme(sectionIcons[s.ID]), sectionNames()[s.ID]))
	}
	areas.SetCurrentRow(0)

	// load asks which programs are installed and, the first time, for the catalog
	load := func() {
		state.SetText(i18n.T("Loading the program catalog of this PC … (longer the first time)"))
		apps := all // still on the main thread
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			have, err := a.h.SearchApps(ctx, p.id, "") // the installed ones
			var noCatalog error
			if err == nil && len(apps) == 0 {
				apps, noCatalog = a.h.Catalog(ctx, p.id, func() {
					mainthread.Start(func() {
						if !p.closed && loaded {
							clear(icons.known)
							show() // now with icons
						}
					})
				})
			}
			mainthread.Start(func() {
				if p.closed {
					return
				}
				if err != nil {
					state.SetText(err.Error())
					return
				}
				all = apps
				clear(installed)
				for _, x := range have {
					installed[x.ID] = x.Name
				}
				first := !loaded
				loaded, note = true, ""
				if noCatalog != nil { // the installed ones can still be removed
					note = "\n" + noCatalog.Error()
					if first {
						areas.SetCurrentRow(1) // shows them
						return
					}
				}
				show()
			})
		}()
	}

	var program *qt.QWidget
	back := func() {
		if program != nil {
			pages.SetCurrentIndex(0)
			pages.RemoveWidget(program)
			program.DeleteLater()
			program = nil
		}
	}
	open := func(x catalog.App) {
		back()
		program = a.programPage(p, pcName, x, icons.get(x), installed[x.ID] != "", back, func() { back(); load() })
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
		if loaded {
			show()
		}
	})
	search.OnTextChanged(func(string) { wait.Start(250) })

	right := qt.NewQVBoxLayout2()
	right.AddWidget(search.QWidget)
	right.AddWidget(state.QWidget)
	right.AddWidget2(tiles.QWidget, 1)
	lay := qt.NewQHBoxLayout(browse)
	lay.SetContentsMargins(0, 12, 0, 0)
	lay.SetSpacing(14)
	lay.AddWidget(areas.QWidget)
	lay.AddLayout2(right.QLayout, 1)
	return pages.QWidget, load
}

// programPage: everything about one program, with the button to install or remove it.
func (a *app) programPage(p *pcPage, pcName string, x catalog.App, icon *qt.QIcon, installed bool, back, changed func()) *qt.QWidget {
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
	var act *qt.QPushButton
	label, symbol := i18n.T("Install"), "download"
	if installed {
		label, symbol = i18n.T("Remove"), "edit-delete"
	}
	act = button(symbol, label, i18n.T("For all accounts of that PC (Flatpak)"), func() {
		q := fmt.Sprintf(i18n.T("Install %s on %s?"), x.Name, pcName)
		if installed {
			q = fmt.Sprintf(i18n.T("Remove %s from %s? It is closed there without saving if it is running."), x.Name, pcName)
		}
		if !a.confirm(q) {
			return
		}
		act.SetEnabled(false)
		act.SetText(i18n.T("Working …"))
		a.start(label+": "+x.Name, "", parent.LongAction, func(ctx context.Context) error {
			if installed {
				return a.h.RemoveApp(ctx, p.id, x.ID)
			}
			return a.h.InstallApp(ctx, p.id, remote.App{ID: x.ID, Name: x.Name, Remote: x.Remote})
		}, func(err error) {
			if p.closed {
				return
			}
			changed()
		})
	})
	head := qt.NewQHBoxLayout2()
	head.SetSpacing(14)
	head.AddWidget(logo.QWidget)
	head.AddLayout2(titles.QLayout, 1)
	head.AddWidget(act.QWidget)
	lay.AddLayout(head.QLayout)

	var facts []string
	if x.Age >= 0 {
		age := i18n.T("for every age")
		if x.Age > 0 {
			age = fmt.Sprintf(i18n.T("from %d years"), x.Age)
		}
		facts = append(facts, age)
	}
	if x.Version != "" {
		facts = append(facts, i18n.T("version ")+x.Version+time.Unix(x.Released, 0).Format(i18n.T(" (Jan 2, 2006)")))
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
		b := screenshot(x.Screenshot)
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

// screenshot loads the picture of a program from Flathub (nil = none). Addresses from
// other sources are not opened.
func screenshot(address string) []byte {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || !strings.HasSuffix(u.Hostname(), ".flathub.org") {
		return nil
	}
	c := http.Client{Timeout: 15 * time.Second}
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
