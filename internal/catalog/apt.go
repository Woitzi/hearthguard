package catalog

import (
	"bufio"
	"bytes"
	"cmp"
	"errors"
	"io"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Woitzi/hearthguard/internal/remote"
)

// Debian and Ubuntu ship the same data as YAML (DEP-11) with their package lists.

type yamlTexts map[string]string // language → text, "C" = untranslated

func (t yamlTexts) pick(lang string) string {
	if s := t[lang]; s != "" {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(t["C"])
}

type yamlComponent struct {
	ID          string    `yaml:"ID"`
	Package     string    `yaml:"Package"`
	Name        yamlTexts `yaml:"Name"`
	Summary     yamlTexts `yaml:"Summary"`
	Description yamlTexts `yaml:"Description"`
	License     string    `yaml:"ProjectLicense"`
	Developer   struct {
		Name yamlTexts `yaml:"name"`
	} `yaml:"Developer"`
	OldDeveloper yamlTexts           `yaml:"DeveloperName"`
	Categories   []string            `yaml:"Categories"`
	Keywords     map[string][]string `yaml:"Keywords"`
	Icon         struct {
		Cached []struct {
			Name  string `yaml:"name"`
			Width int    `yaml:"width"`
		} `yaml:"cached"`
	} `yaml:"Icon"`
	Releases []struct {
		Version string `yaml:"version"`
		Time    int64  `yaml:"unix-timestamp"`
	} `yaml:"Releases"`
	Screenshots []struct {
		Thumbnails []struct {
			URL   string `yaml:"url"`
			Width int    `yaml:"width"`
		} `yaml:"thumbnails"`
	} `yaml:"Screenshots"`
	Rating map[string]map[string]string `yaml:"ContentRating"`
}

// ParseApt reads a catalog of Debian or Ubuntu. Only programs are decoded: that is much
// faster than reading the many other entries as well.
func ParseApt(r io.Reader, lang string) ([]App, error) {
	var apps []App
	media := ""
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 32<<20)
	sc.Split(splitDocuments)
	for sc.Scan() {
		doc := sc.Bytes()
		if bytes.HasPrefix(doc, []byte("File:")) {
			var head struct {
				Media string `yaml:"MediaBaseUrl"`
			}
			if err := yaml.Unmarshal(doc, &head); err != nil {
				return nil, err
			}
			media = strings.TrimSuffix(head.Media, "/") + "/"
			continue
		}
		if !bytes.HasPrefix(doc, []byte("Type: desktop-application\n")) && !bytes.HasPrefix(doc, []byte("Type: console-application\n")) {
			continue
		}
		var c yamlComponent
		// a type error only concerns one field; the others are filled in nevertheless
		var typeErr *yaml.TypeError
		if err := yaml.Unmarshal(doc, &c); err != nil && !errors.As(err, &typeErr) {
			continue // one broken entry must not cost the whole catalog
		}
		if a, ok := c.app(media, lang); ok {
			apps = append(apps, a)
		}
	}
	return apps, sc.Err()
}

// FromPackages turns packages that the catalog does not contain into programs.
func FromPackages(packages []remote.Package) []App {
	apps := make([]App, len(packages))
	for i, p := range packages {
		apps[i] = App{ID: p.Name, Package: p.Name, Name: p.Name, Summary: p.Summary, Installed: p.Installed, Age: -1}
	}
	return apps
}

// splitDocuments: bufio.SplitFunc for YAML documents, without their "---" lines.
func splitDocuments(data []byte, atEOF bool) (int, []byte, error) {
	if bytes.HasPrefix(data, []byte("---\n")) {
		return 4, nil, nil
	}
	if i := bytes.Index(data, []byte("\n---\n")); i >= 0 {
		return i + 5, data[:i+1], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

func (c yamlComponent) app(media, lang string) (App, bool) {
	a := App{ID: strings.TrimSuffix(c.ID, ".desktop"), Package: c.Package, Name: c.Name.pick(lang), Summary: c.Summary.pick(lang),
		Description: plainText(c.Description.pick(lang)), License: c.License, Developer: cmp.Or(c.Developer.Name.pick(lang), c.OldDeveloper.pick(lang)),
		Categories: c.Categories, Age: -1}
	if a.Name == "" || !remote.PackageName.MatchString(a.Package) {
		return a, false
	}
	a.Keywords = strings.ToLower(strings.Join(append(c.Keywords["C"], c.Keywords[lang]...), " ") + " " + a.Package)
	for _, i := range c.Icon.Cached {
		if i.Width == 64 && iconName.MatchString(i.Name) {
			a.Icon = i.Name
		}
	}
	for _, r := range c.Releases {
		if r.Time > a.Released {
			a.Released, a.Version = r.Time, r.Version
		}
	}
	if len(c.Screenshots) > 0 && strings.HasPrefix(media, "https://") {
		best := 0
		for _, t := range c.Screenshots[0].Thumbnails {
			if better(best, t.Width) {
				a.Screenshot, best = media+t.URL, t.Width
			}
		}
	}
	for _, values := range c.Rating {
		a.Age = 0
		for id, v := range values {
			a.Age = max(a.Age, ageFor(id, v))
		}
	}
	return a, true
}
