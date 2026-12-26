package parent

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SystemZone ermittelt den IANA-Namen der Systemzeitzone (TZ oder Verweis
// /etc/localtime). "" = nicht erkennbar.
func SystemZone() string {
	if tz := strings.TrimPrefix(os.Getenv("TZ"), ":"); tz != "" && !strings.HasPrefix(tz, "/") {
		return tz
	}
	if target, err := filepath.EvalSymlinks("/etc/localtime"); err == nil {
		if _, name, ok := strings.Cut(target, "zoneinfo/"); ok {
			return name
		}
	}
	return ""
}

// OpenDefault öffnet den Haushalt unter ~/.config/hearthguard/household.json
// mit der Zeitzone dieses PCs (tz leer = automatisch).
func OpenDefault(tz string, t Transport) (*Household, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	if tz == "" {
		tz = SystemZone()
	}
	if tz == "" {
		return nil, errors.New("Zeitzone nicht erkennbar – bitte angeben, z. B. Europe/Berlin")
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, err
	}
	return Open(filepath.Join(dir, "hearthguard", "household.json"), loc, t)
}

// FindChild sucht ein Kind über ID oder Namen (Groß-/Kleinschreibung egal).
// Passen mehrere, ist das ein Fehler – lieber nachfragen als das falsche Kind sperren.
func (h *Household) FindChild(s string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	return find(s, h.d.Children, func(c *Child) (string, bool) {
		return c.ID, c.ID == s || strings.EqualFold(c.Name, s)
	})
}

// FindDevice sucht ein Gerät über ID, Namen oder Adresse.
func (h *Household) FindDevice(s string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	return find(s, h.d.Devices, func(d *Device) (string, bool) {
		return d.ID, d.ID == s || strings.EqualFold(d.Name, s) || d.Host == s
	})
}

func find[T any](s string, items []T, match func(T) (string, bool)) (string, error) {
	var ids []string
	for _, it := range items {
		if id, ok := match(it); ok {
			if id == s {
				return id, nil // genaue ID gewinnt immer
			}
			ids = append(ids, id)
		}
	}
	switch len(ids) {
	case 0:
		return "", fmt.Errorf("%q nicht gefunden", s)
	case 1:
		return ids[0], nil
	}
	return "", fmt.Errorf("%q ist mehrdeutig – bitte die ID angeben: %s", s, strings.Join(ids, ", "))
}

// PublicKey liefert den öffentlichen SSH-Schlüssel dieses PCs (ed25519
// bevorzugt). Fehlt einer, erklärt der Fehler, wie man ihn anlegt.
func PublicKey() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	for _, name := range []string{"id_ed25519.pub", "id_ecdsa.pub", "id_rsa.pub"} {
		if b, err := os.ReadFile(filepath.Join(home, ".ssh", name)); err == nil {
			return strings.TrimSpace(string(b)), nil
		}
	}
	return "", errors.New("kein SSH-Schlüssel gefunden – mit „ssh-keygen -t ed25519“ einen anlegen")
}

// gameName: Name eines Steam-Spiels (sonst „Steam-Spiel <AppID>“).
func (h *Household) gameName(app string) string {
	return cmp.Or(h.d.GameNames[app], "Steam-Spiel "+app)
}
