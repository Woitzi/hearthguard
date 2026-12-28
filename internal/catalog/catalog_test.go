package catalog

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	if _, ok := c.Load("s", "de"); ok {
		t.Fatal("empty cache")
	}
	if _, err := c.Store(&gz, "s", "de"); err != nil {
		t.Fatal(err)
	}
	if apps, ok := c.Load("s", "de"); !ok || len(apps) != 2 {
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
