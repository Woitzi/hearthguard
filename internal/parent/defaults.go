package parent

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// SystemZone determines the IANA name of the system time zone (TZ or the /etc/localtime
// link). "" = not detectable.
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

// ScreenTimeEnabled is the one switch for the screen time: time limits, bedtime, "Lock
// now", play times and setting up the service they need. It is off for now; the code stays
// and is still tested. true brings everything back in the app and on the command line.
const ScreenTimeEnabled = false

// OpenDefault opens the household at ~/.config/hearthguard/household.json with this PC's
// time zone (tz empty = automatic).
func OpenDefault(tz string, t Transport) (*Household, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	if tz == "" {
		tz = SystemZone()
	}
	if tz == "" {
		return nil, errors.New(i18n.T("time zone not detectable – please specify one, e.g. Europe/Berlin"))
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, err
	}
	h, err := Open(filepath.Join(dir, "hearthguard", "household.json"), loc, t)
	h.ScreenTime = ScreenTimeEnabled
	return h, err
}

// FindChild finds a child by ID or name (case-insensitive). If several match, that is an
// error – better to ask than to lock the wrong child.
func (h *Household) FindChild(s string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	return find(s, h.d.Children, func(c *Child) (string, bool) {
		return c.ID, c.ID == s || strings.EqualFold(c.Name, s)
	})
}

// FindProfile finds a program profile by ID or name.
func (h *Household) FindProfile(s string) (string, error) {
	if _, err := h.Profiles(); err != nil { // makes sure that the templates exist
		return "", err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return find(s, h.d.Profiles, func(p *Profile) (string, bool) {
		return p.ID, p.ID == s || strings.EqualFold(p.Name, s)
	})
}

// FindDevice finds a device by ID, name or address.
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
				return id, nil // an exact ID always wins
			}
			ids = append(ids, id)
		}
	}
	switch len(ids) {
	case 0:
		return "", fmt.Errorf(i18n.T("%q not found"), s)
	case 1:
		return ids[0], nil
	}
	return "", fmt.Errorf(i18n.T("%q is ambiguous – please give the ID: %s"), s, strings.Join(ids, ", "))
}

// PublicKey returns this PC's public SSH key (ed25519 preferred). If there is none, the
// error explains how to create one.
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
	return "", errors.New(i18n.T("no SSH key found – create one with \"ssh-keygen -t ed25519\""))
}

// gameName: name of a Steam game (otherwise "Steam game <AppID>").
func (h *Household) gameName(app string) string {
	return cmp.Or(h.d.GameNames[app], i18n.T("Steam game ")+app)
}
