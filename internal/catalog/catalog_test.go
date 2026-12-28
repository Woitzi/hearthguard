package catalog

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/remote"
)

const sample = `<?xml version="1.0"?><components origin="flatpak">
<component type="desktop-application"><id>org.kde.gcompris.desktop</id><name>GCompris</name><name xml:lang="de">GCompris DE</name>
<summary>Educational game</summary><summary xml:lang="de">Lernspiel für Kinder</summary>
<description><p>First
 line &amp; more</p><ul><li>One</li><li>Two</li></ul></description><description xml:lang="de"><p>Hallo</p></description>
<developer id="x"><name>KDE</name></developer><categories><category>Game</category><category>Education</category></categories>
<keywords><keyword xml:lang="de">Schule</keyword></keywords>
<icon type="cached" width="128" height="128">big.png</icon><icon type="cached" width="64" height="64">org.kde.gcompris.png</icon>
<bundle type="flatpak">app/org.kde.gcompris/x86_64/stable</bundle>
<releases><release version="1.0" timestamp="100"/><release version="2.0" timestamp="200"/></releases>
<screenshots><screenshot><image width="1600">https://x/big</image><image width="752">https://x/mid</image><image width="224">https://x/small</image></screenshot></screenshots>
<content_rating type="oars-1.1"><content_attribute id="violence-cartoon">mild</content_attribute><content_attribute id="social-chat">intense</content_attribute></content_rating>
<custom><value key="flathub::verification::verified">true</value></custom></component>
<component type="desktop"><id>b</id><name>Archive</name><summary>zip</summary><categories><category>Utility</category></categories><bundle type="flatpak">app/org.x.Archive/x86_64/stable</bundle></component>
<component type="runtime"><id>r</id><name>Runtime</name><bundle type="flatpak">runtime/org.x.R/x86_64/1</bundle></component>
<component type="desktop"><id>evil</id><name>Evil</name><bundle type="flatpak">app/--all/x86_64/stable</bundle></component>
</components>`

func TestParse(t *testing.T) {
	apps, err := Parse(strings.NewReader(sample), "de")
	apps = Merge(apps)
	if err != nil || len(apps) != 2 || apps[0].Name != "Archive" {
		t.Fatalf("%+v %v", apps, err)
	}
	a := apps[1]
	if a.ID != "org.kde.gcompris" || a.Name != "GCompris DE" || a.Summary != "Lernspiel für Kinder" || a.Description != "Hallo" ||
		a.Developer != "KDE" || a.Icon != "org.kde.gcompris.png" || a.Version != "2.0" || a.Screenshot != "https://x/mid" ||
		a.Age != 13 || !a.Verified || apps[0].Age != -1 {
		t.Errorf("%+v", a)
	}
	en, _ := Parse(strings.NewReader(sample), "en")
	en = Merge(en)
	if got := en[1].Description; got != "First line & more\n\n• One\n• Two" {
		t.Errorf("%q", got)
	}
	if g := In(apps, "games"); len(g) != 1 || g[0].ID != a.ID {
		t.Errorf("%+v", g)
	}
	if n := New(apps, time.Unix(300, 0), 5); len(n) != 1 || len(New(apps, time.Unix(150, 0), 5)) != 0 {
		t.Errorf("%+v", n)
	}
	for term, want := range map[string]string{"schule": a.ID, "lernspiel KDE": a.ID, "arch": "org.x.Archive"} {
		if r := Search(apps, term); len(r) != 1 || r[0].ID != want {
			t.Errorf("%s: %+v", term, r)
		}
	}
}

func TestCache(t *testing.T) {
	c := Cache{Dir: t.TempDir()}
	var gz bytes.Buffer
	z := gzip.NewWriter(&gz)
	z.Write([]byte(sample))
	z.Close()
	if _, ok := c.Load("s", "de", false); ok {
		t.Fatal("empty cache")
	}
	if _, err := c.Store(&gz, "s", "de", false); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Load("s", "de", true); ok {
		t.Error("other format from the cache")
	}
	if apps, ok := c.Load("s", "de", false); !ok || len(apps) != 2 {
		t.Errorf("%+v", apps)
	}
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, n := range []string{"./a.png", "../evil.png", "sub/x.png", "script.sh"} {
		w.WriteHeader(&tar.Header{Name: n, Typeflag: tar.TypeReg, Size: 1, Mode: 0o644})
		w.Write([]byte("x"))
	}
	w.WriteHeader(&tar.Header{Name: "link.png", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
	w.Close()
	if err := c.StoreIcons(&b, "flathub", "s"); err != nil || !c.HasIcons("flathub", "s") || c.HasIcons("flathub", "t") {
		t.Fatal(err)
	}
	if f, _ := os.ReadDir(c.IconDir("flathub")); len(f) != 2 { // .sum, a.png
		t.Errorf("%v", f)
	}
	if _, err := os.Stat(filepath.Join(c.Dir, "evil.png")); err == nil {
		t.Error("escaped from the folder")
	}
}

const aptSample = `---
File: DEP-11
Version: '1.0'
MediaBaseUrl: https://appstream.ubuntu.com/media/x
---
Type: font
ID: font
Package: fonts-x
Name:
  C: Font
---
Type: desktop-application
ID: org.kde.picmi.desktop
Package: picmi
ProjectLicense: GPL
Name:
  C: Picmi
Summary:
  C: Logic game
  de: Logikspiel
Description:
  C: >-
    <p>One</p>
    <p>Two</p>
Developer:
  id: org.kde
  name:
    C: KDE
Categories:
- Game
Keywords:
  C:
  - Nonogram
Icon:
  cached:
  - name: picmi_picmi.png
    width: 48
  - name: picmi_picmi.png
    width: 64
Releases:
- version: 2.0
  unix-timestamp: 200
- version: '1.0'
  unix-timestamp: 100
Screenshots:
- thumbnails:
  - url: a/224.png
    width: 224
  - url: a/624.png
    width: 624
ContentRating:
  oars-1.1:
    violence-cartoon: moderate
---
Type: desktop-application
ID: evil
Package: --x
Name:
  C: Evil
---
Type: desktop-application
ID: broken
Package: [a: b
`

func TestParseApt(t *testing.T) {
	apps, err := ParseApt(strings.NewReader(aptSample), "de")
	if err != nil || len(apps) != 1 {
		t.Fatalf("%+v %v", apps, err)
	}
	a := apps[0]
	if a.ID != "org.kde.picmi" || a.Package != "picmi" || a.Summary != "Logikspiel" || a.Description != "One\n\nTwo" || a.Developer != "KDE" ||
		a.Icon != "picmi_picmi.png" || a.Version != "2.0" || a.Released != 200 || a.Age != 4 || a.Screenshot != "https://appstream.ubuntu.com/media/x/a/624.png" {
		t.Errorf("%+v", a)
	}
	if len(Search(apps, "nonogram")) != 1 || len(New(apps, time.Unix(300, 0), 5)) != 1 {
		t.Error("not found")
	}
	newer := a
	newer.Version, newer.Released = "3.0", 300
	flat := App{ID: a.ID, Name: a.Name, Remote: "flathub"}
	if m := Merge(apps, []App{newer, flat}); len(m) != 2 || m[0].Version != "3.0" {
		t.Errorf("%+v", m)
	}
}

func TestSnaps(t *testing.T) {
	var s remote.Snap
	if err := json.Unmarshal([]byte(`{"name":"vlc","title":"VLC","type":"app","confinement":"classic","icon":"https://x/i.png","publisher":{"display-name":"V","validation":"verified"},
"categories":[{"name":"photo-and-video"}],"media":[{"type":"screenshot","url":"https://x/s.png"}]}`), &s); err != nil {
		t.Fatal(err)
	}
	a := FromSnaps([]remote.Snap{s})[0]
	if a.Key() != "snap:vlc" || !a.Classic || !a.Verified || a.IconURL != "https://x/i.png" || a.Icon == "" || a.Screenshot != "https://x/s.png" || len(In([]App{a}, "create")) != 1 {
		t.Errorf("%+v", a)
	}
	deb := App{ID: "vlc", Package: "vlc", Name: "VLC"}
	if m := Merge([]App{a}, []App{deb}); len(m) != 2 {
		t.Errorf("snap and package are not the same: %+v", m)
	}
	if m := Add([]App{a}, []App{a, deb}); len(m) != 2 {
		t.Errorf("%+v", m)
	}
	english := []App{{ID: "htop", Package: "htop", Name: "htop", Summary: "process viewer"}}
	both := Add(english, []App{{ID: "htop", Package: "htop", Name: "htop", Summary: "Prozessbetrachter"}})
	if len(Search(both, "prozess")) != 1 || len(Search(both, "viewer")) != 1 || english[0].Keywords != "" {
		t.Errorf("%+v %+v", both, english)
	}
	c := Cache{Dir: t.TempDir()}
	if c.StoreSnaps("k", []App{a}) != nil || c.StoreIcon("k", "../x.png", nil) == nil {
		t.Error("store")
	}
	if l, ok := c.LoadSnaps("k"); !ok || len(l) != 1 {
		t.Error("load")
	}
}
