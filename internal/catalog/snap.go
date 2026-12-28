package catalog

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/fsutil"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// snapCategories translates the categories of the Snap Store to those of freedesktop.org.
var snapCategories = map[string]string{
	"games": "Game", "education": "Education", "science": "Science", "art-and-design": "Graphics", "photo-and-video": "Video",
	"music-and-audio": "Audio", "entertainment": "AudioVideo", "productivity": "Office", "finance": "Office", "books-and-reference": "Office",
	"social": "Network", "news-and-weather": "Network", "development": "Development", "server-and-cloud": "Development",
	"devices-and-iot": "Development", "utilities": "Utility", "security": "Utility", "health-and-fitness": "Utility", "personalisation": "Settings",
}

// FromSnaps turns snaps into programs.
func FromSnaps(snaps []remote.Snap) []App {
	var apps []App
	for _, s := range snaps {
		a := App{ID: s.Name, Snap: s.Name, Classic: s.Confinement == "classic", Name: cmp.Or(s.Title, s.Name), Summary: s.Summary,
			Description: s.Description, Developer: s.Publisher.Name, License: s.License, Version: s.Version, Age: -1,
			Verified: s.Publisher.Validation == "verified" || s.Publisher.Validation == "starred", Keywords: s.Name}
		for _, c := range s.Categories {
			if f := snapCategories[c.Name]; f != "" {
				a.Categories = append(a.Categories, f)
			}
		}
		for _, m := range s.Media {
			if m.Type == "screenshot" && a.Screenshot == "" && strings.HasPrefix(m.URL, "https://") {
				a.Screenshot = m.URL
			}
			if m.Type == "icon" && a.IconURL == "" {
				s.Icon = m.URL // installed snaps only name a path of snapd
			}
		}
		if strings.HasPrefix(s.Icon, "https://") {
			sum := sha256.Sum256([]byte(s.Icon))
			a.IconURL, a.Icon = s.Icon, hex.EncodeToString(sum[:12])+".png"
		}
		apps = append(apps, a)
	}
	return apps
}

// SnapAge: the list of the Snap Store has no checksum, it is fetched again after this time.
const SnapAge = 24 * time.Hour

// LoadSnaps returns the remembered snaps of a PC; ok = still fresh.
func (c Cache) LoadSnaps(key string) (apps []App, ok bool) {
	f := filepath.Join(c.Dir, "snaps-"+key+".json")
	st, err := os.Stat(f)
	if err != nil || fsutil.ReadJSON(f, &apps) != nil {
		return nil, false
	}
	return apps, time.Since(st.ModTime()) < SnapAge
}

func (c Cache) StoreSnaps(key string, apps []App) error {
	return fsutil.WriteJSON(filepath.Join(c.Dir, "snaps-"+key+".json"), apps)
}

// StoreIcon keeps a single icon.
func (c Cache) StoreIcon(key, name string, b []byte) error {
	if !iconName.MatchString(name) {
		return os.ErrInvalid
	}
	if err := os.MkdirAll(c.IconDir(key), 0o700); err != nil {
		return err
	}
	return writeFile(filepath.Join(c.IconDir(key), name), b)
}
