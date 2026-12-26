package parent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

var steamClient = &http.Client{Timeout: 10 * time.Second}

const retryLookup = time.Hour

// steamGameName fragt den Steam-Shop nach dem Namen eines Spiels.
// Gesendet wird nur die AppID, keine Daten über Kind oder Gerät.
func steamGameName(appID string) (string, error) {
	u := "https://store.steampowered.com/api/appdetails?filters=basic&appids=" + url.QueryEscape(appID)
	resp, err := steamClient.Get(u)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Steam antwortet %s", resp.Status)
	}
	var body map[string]struct {
		Success bool `json:"success"`
		Data    struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return "", err
	}
	e, ok := body[appID]
	if !ok || !e.Success || e.Data.Name == "" {
		return "", errors.New("unbekannt im Steam-Shop")
	}
	return cleanName(e.Data.Name), nil
}

func cleanName(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	return s
}

// LookupGameNames holt fehlende Spielnamen aus dem Steam-Shop – pro AppID
// höchstens einmal pro Stunde (die App läuft tagelang; ohne Netz beim Start
// oder bei Steam-Störungen wird es später erneut versucht). Bis zu
// vier Anfragen gleichzeitig, gespeichert wird einmal am Ende. true = neue
// Namen gefunden.
func (h *Household) LookupGameNames() bool {
	h.mu.Lock()
	h.refresh()
	var ids []string
	now := h.Now()
	for _, d := range h.d.Devices {
		for _, games := range d.Games {
			for app := range games {
				if _, known := h.d.GameNames[app]; !known && now.Sub(h.lookedUp[app]) >= retryLookup {
					h.lookedUp[app] = now
					ids = append(ids, app)
				}
			}
		}
	}
	lookup := h.GameLookup
	h.mu.Unlock()
	if len(ids) == 0 {
		return false
	}
	if lookup == nil {
		lookup = steamGameName
	}
	names := make([]string, len(ids))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, app := range ids {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			names[i], _ = lookup(app)
		})
	}
	wg.Wait()
	if !slices.ContainsFunc(names, func(n string) bool { return n != "" }) {
		return false
	}
	return h.change(func() error {
		for i, app := range ids {
			if names[i] != "" {
				h.d.GameNames[app] = names[i]
			}
		}
		return nil
	}) == nil
}
