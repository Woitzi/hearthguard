package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

var steamClient = &http.Client{Timeout: 10 * time.Second}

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
