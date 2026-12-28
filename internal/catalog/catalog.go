// Package catalog reads the program catalog (AppStream) that every PC with Flatpak already
// has on its drive – the same one its software center shows. The main app copies it once
// over SSH. The age table comes from libappstream by way of FamilyTux (GPL-3.0).
package catalog

import (
	"archive/tar"
	"cmp"
	"compress/gzip"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/fsutil"
	"github.com/Woitzi/hearthguard/internal/remote"
)

type App struct {
	ID          string   `json:"id"` // Flatpak ID, e.g. org.kde.gcompris
	Remote      string   `json:"-"`  // set by whoever knows the PC
	Name        string   `json:"name"`
	Summary     string   `json:"summary,omitempty"`
	Description string   `json:"description,omitempty"` // plain text
	Developer   string   `json:"developer,omitempty"`
	License     string   `json:"license,omitempty"`
	Version     string   `json:"version,omitempty"`
	Released    int64    `json:"released,omitempty"` // Unix time of the last version
	Categories  []string `json:"categories,omitempty"`
	Keywords    string   `json:"keywords,omitempty"`   // lower case, for searching
	Icon        string   `json:"icon,omitempty"`       // file name
	Screenshot  string   `json:"screenshot,omitempty"` // https address
	Age         int      `json:"age"`                  // suitable from this age, -1 = not stated
	Verified    bool     `json:"verified,omitempty"`   // published by the developers themselves
}

// Section: one area of the store.
type Section struct {
	ID         string
	categories []string // freedesktop.org
}

var Sections = []Section{
	{"games", []string{"Game"}},
	{"learn", []string{"Education", "Science"}},
	{"create", []string{"Graphics", "AudioVideo", "Audio", "Video"}},
	{"work", []string{"Office"}},
	{"internet", []string{"Network"}},
	{"develop", []string{"Development"}},
	{"tools", []string{"Utility", "System", "Settings"}},
}

// In lists the programs of a section by name.
func In(apps []App, section string) []App {
	i := slices.IndexFunc(Sections, func(s Section) bool { return s.ID == section })
	if i < 0 {
		return nil
	}
	return filter(apps, func(a App) bool {
		return slices.ContainsFunc(a.Categories, func(c string) bool { return slices.Contains(Sections[i].categories, c) })
	})
}

// New lists the programs with the latest versions, only verified ones.
func New(apps []App, now time.Time, n int) []App {
	out := filter(apps, func(a App) bool { return a.Verified && a.Released > 0 && a.Released <= now.Unix() })
	slices.SortStableFunc(out, func(a, b App) int { return cmp.Compare(b.Released, a.Released) })
	return out[:min(n, len(out))]
}

func filter(apps []App, keep func(App) bool) (out []App) {
	for _, a := range apps {
		if keep(a) {
			out = append(out, a)
		}
	}
	return out
}

// Search finds programs that contain every word; hits in the name come first.
func Search(apps []App, term string) []App {
	term = strings.ToLower(strings.Join(strings.Fields(term), " "))
	if term == "" {
		return apps
	}
	type hit struct {
		App
		rank int
	}
	var hits []hit
	for _, a := range apps {
		name := strings.ToLower(a.Name)
		all := name + " " + strings.ToLower(a.Summary+" "+a.ID+" "+a.Developer) + " " + a.Keywords
		if slices.ContainsFunc(strings.Fields(term), func(w string) bool { return !strings.Contains(all, w) }) {
			continue
		}
		rank := 3
		switch {
		case name == term:
			rank = 0
		case strings.HasPrefix(name, term):
			rank = 1
		case strings.Contains(name, term):
			rank = 2
		}
		hits = append(hits, hit{a, rank})
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Compare(a.rank, b.rank) })
	out := make([]App, len(hits))
	for i, h := range hits {
		out[i] = h.App
	}
	return out
}

// ── Reading ──

type text struct {
	Lang string `xml:"lang,attr"`
	Text string `xml:",chardata"`
}

type component struct {
	Type        string `xml:"type,attr"`
	ID          string `xml:"id"`
	Names       []text `xml:"name"`
	Summaries   []text `xml:"summary"`
	Description []struct {
		Lang  string `xml:"lang,attr"`
		Inner string `xml:",innerxml"`
	} `xml:"description"`
	OldDeveloper []text   `xml:"developer_name"`
	Developer    []text   `xml:"developer>name"`
	License      string   `xml:"project_license"`
	Categories   []string `xml:"categories>category"`
	Keywords     []struct {
		Lang  string `xml:"lang,attr"`
		Words []text `xml:"keyword"`
	} `xml:"keywords"`
	Icons []struct {
		Type  string `xml:"type,attr"`
		Width int    `xml:"width,attr"`
		File  string `xml:",chardata"`
	} `xml:"icon"`
	Bundles []struct {
		Type string `xml:"type,attr"`
		Ref  string `xml:",chardata"`
	} `xml:"bundle"`
	Releases []struct {
		Version   string `xml:"version,attr"`
		Timestamp int64  `xml:"timestamp,attr"`
	} `xml:"releases>release"`
	Screenshots []struct {
		Images []struct {
			Width int    `xml:"width,attr"`
			URL   string `xml:",chardata"`
		} `xml:"image"`
	} `xml:"screenshots>screenshot"`
	Rating *struct {
		Values []struct {
			ID    string `xml:"id,attr"`
			Value string `xml:",chardata"`
		} `xml:"content_attribute"`
	} `xml:"content_rating"`
	Custom []struct {
		Key   string `xml:"key,attr"`
		Value string `xml:",chardata"`
	} `xml:"custom>value"`
}

// pick: the text in the language, otherwise the untranslated one.
func pick(t []text, lang string) string {
	out := ""
	for _, x := range t {
		if x.Lang == lang {
			return strings.TrimSpace(x.Text)
		}
		if x.Lang == "" && out == "" {
			out = strings.TrimSpace(x.Text)
		}
	}
	return out
}

// Parse reads a catalog. Only programs are kept, no runtimes or extensions.
func Parse(r io.Reader, lang string) ([]App, error) {
	d := xml.NewDecoder(r)
	var apps []App
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		s, ok := t.(xml.StartElement)
		if !ok || s.Name.Local != "component" {
			continue
		}
		var c component
		if err := d.DecodeElement(&c, &s); err != nil {
			return nil, err
		}
		if a, ok := c.app(lang); ok {
			apps = append(apps, a)
		}
	}
	slices.SortStableFunc(apps, func(a, b App) int { return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return apps, nil
}

func (c component) app(lang string) (App, bool) {
	a := App{Name: pick(c.Names, lang), Summary: pick(c.Summaries, lang), License: c.License,
		Categories: c.Categories, Developer: cmp.Or(pick(c.Developer, lang), pick(c.OldDeveloper, lang)), Age: c.age()}
	if !slices.Contains([]string{"desktop", "desktop-application", "console-application"}, c.Type) || a.Name == "" {
		return a, false
	}
	for _, b := range c.Bundles { // app/org.kde.gcompris/x86_64/stable
		if p := strings.Split(strings.TrimSpace(b.Ref), "/"); b.Type == "flatpak" && len(p) == 4 && p[0] == "app" {
			a.ID = p[1]
		}
	}
	if !remote.SafeName.MatchString(a.ID) {
		return a, false
	}
	for _, d := range c.Description {
		if d.Lang == lang || d.Lang == "" && a.Description == "" {
			a.Description = plainText(d.Inner)
		}
	}
	var words []string
	for _, k := range c.Keywords {
		for _, w := range k.Words {
			if l := cmp.Or(w.Lang, k.Lang); l == "" || l == lang {
				words = append(words, strings.ToLower(strings.TrimSpace(w.Text)))
			}
		}
	}
	a.Keywords = strings.Join(words, " ")
	for _, i := range c.Icons {
		if f := strings.TrimSpace(i.File); i.Type == "cached" && i.Width <= 64 && remote.SafeName.MatchString(f) {
			a.Icon = f
		}
	}
	for _, r := range c.Releases {
		if r.Timestamp > a.Released {
			a.Released, a.Version = r.Timestamp, r.Version
		}
	}
	if len(c.Screenshots) > 0 {
		best := 0 // the smallest one that still looks good
		for _, i := range c.Screenshots[0].Images {
			u := strings.TrimSpace(i.URL)
			if strings.HasPrefix(u, "https://") && (a.Screenshot == "" || i.Width >= 600 && (i.Width < best || best < 600)) {
				a.Screenshot, best = u, i.Width
			}
		}
	}
	for _, v := range c.Custom {
		if v.Key == "flathub::verification::verified" && strings.TrimSpace(v.Value) == "true" {
			a.Verified = true
		}
	}
	return a, true
}

// plainText turns the simple markup of descriptions (p, ul, ol, li, em, code) into text.
func plainText(s string) string {
	d := xml.NewDecoder(strings.NewReader("<x>" + s + "</x>"))
	var out, cur strings.Builder
	flush := func(end string) {
		if t := strings.Join(strings.Fields(cur.String()), " "); t != "" {
			out.WriteString(t + end)
		}
		cur.Reset()
	}
	for {
		t, err := d.Token()
		if err != nil {
			break
		}
		switch t := t.(type) {
		case xml.CharData:
			cur.Write(t)
		case xml.StartElement:
			if t.Name.Local == "li" {
				cur.WriteString("• ")
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "p":
				flush("\n\n")
			case "li":
				flush("\n")
			case "ul", "ol":
				out.WriteString("\n")
			}
		}
	}
	flush("")
	return strings.TrimSpace(out.String())
}

// ages: from which age a rating (mild, moderate, intense) is suitable.
var ages = map[string][3]int{
	"violence-cartoon": {3, 4, 6}, "violence-fantasy": {3, 7, 8}, "violence-realistic": {4, 9, 14}, "violence-bloodshed": {9, 11, 18},
	"violence-sexual": {18, 18, 18}, "violence-desecration": {13, 15, 18}, "violence-slavery": {13, 15, 18}, "violence-worship": {13, 15, 18},
	"drugs-alcohol": {11, 13, 16}, "drugs-narcotics": {12, 14, 17}, "drugs-tobacco": {10, 13, 13},
	"sex-nudity": {12, 14, 14}, "sex-themes": {13, 14, 15}, "sex-prostitution": {12, 14, 18}, "sex-adultery": {8, 10, 18},
	"sex-appearance": {10, 10, 15}, "language-profanity": {8, 11, 14}, "language-humor": {3, 8, 14}, "language-discrimination": {9, 10, 11},
	"money-advertising": {7, 8, 10}, "money-gambling": {7, 10, 18}, "money-purchasing": {12, 14, 15},
	"social-chat": {4, 10, 13}, "social-audio": {15, 15, 15}, "social-contacts": {12, 12, 12}, "social-info": {0, 13, 13}, "social-location": {13, 13, 13},
}

func (c component) age() int {
	if c.Rating == nil {
		return -1
	}
	age := 0
	for _, v := range c.Rating.Values {
		if i := slices.Index([]string{"mild", "moderate", "intense"}, strings.TrimSpace(v.Value)); i >= 0 {
			if a, ok := ages[v.ID]; ok {
				age = max(age, a[i])
			}
		}
	}
	return age
}

// ── Cache ──

// Cache keeps catalogs by the checksum of their file: PCs with the same state share one.
type Cache struct{ Dir string }

func (c Cache) file(sum, lang string) string {
	return filepath.Join(c.Dir, sum+"-"+lang+".json")
}

// Load returns a remembered catalog.
func (c Cache) Load(sum, lang string) ([]App, bool) {
	f := c.file(sum, lang)
	var apps []App
	if fsutil.ReadJSON(f, &apps) != nil {
		return nil, false
	}
	now := time.Now()
	os.Chtimes(f, now, now) // still in use
	return apps, true
}

// Store reads the compressed catalog and remembers the result.
func (c Cache) Store(gz io.Reader, sum, lang string) ([]App, error) {
	z, err := gzip.NewReader(gz)
	if err != nil {
		return nil, err
	}
	apps, err := Parse(io.LimitReader(z, 1<<30), lang)
	if err != nil {
		return nil, err
	}
	old, _ := filepath.Glob(filepath.Join(c.Dir, "*.json"))
	for _, f := range old { // superseded ones
		if st, err := os.Stat(f); err == nil && time.Since(st.ModTime()) > 60*24*time.Hour {
			os.Remove(f)
		}
	}
	return apps, fsutil.WriteJSON(c.file(sum, lang), apps)
}

// IconDir: folder with the icons for a key (PC and source).
func (c Cache) IconDir(key string) string { return filepath.Join(c.Dir, "icons-"+key) }

// HasIcons: were the icons for this state of the catalog fetched already?
func (c Cache) HasIcons(key, sum string) bool {
	b, err := os.ReadFile(filepath.Join(c.IconDir(key), ".sum"))
	return err == nil && string(b) == sum
}

// StoreIcons unpacks a tar archive with icons. Only plain file names are accepted.
func (c Cache) StoreIcons(r io.Reader, key, sum string) error {
	dir := c.IconDir(key)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	t := tar.NewReader(r)
	for {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(h.Name, "./")
		if h.Typeflag != tar.TypeReg || h.Size > 1<<20 || !remote.SafeName.MatchString(name) || !strings.HasSuffix(name, ".png") {
			continue
		}
		b, err := io.ReadAll(t)
		if err != nil {
			return err
		}
		if err := writeFile(filepath.Join(dir, name), b); err != nil {
			return err
		}
	}
	return fsutil.WriteFile(filepath.Join(dir, ".sum"), []byte(sum), 0o600)
}

// writeFile replaces a file in one step. Unlike fsutil.WriteFile it does not wait for the
// drive: that would take long for thousands of icons, and they can be fetched again.
func writeFile(path string, b []byte) error {
	if err := os.WriteFile(path+".new", b, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}
