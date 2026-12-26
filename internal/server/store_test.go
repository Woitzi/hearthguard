package server

import (
	"testing"
	"time"
)

func at(hm string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02 15:04", "2026-12-26 "+hm, time.Local)
	return t
}

func TestRemaining(t *testing.T) {
	now := at("19:30")
	c := &Child{LimitMin: 60, From: "08:00", Until: "20:00"}
	c.ensureMaps()
	day := now.Format(dayFmt)
	if got := c.remaining(now); got != 1800 { // Fenster begrenzt auf 30 Min
		t.Errorf("Fenster: %d", got)
	}
	c.From, c.Until = "", ""
	c.Usage[day] = 50 * 60
	if got := c.remaining(now); got != 600 {
		t.Errorf("Limit: %d", got)
	}
	c.BonusMin[day] = 30
	if got := c.remaining(now); got != 2400 {
		t.Errorf("Bonus: %d", got)
	}
	c.BlockedDay = day
	if got := c.remaining(now); got != 0 {
		t.Errorf("gesperrt: %d", got)
	}
	c.BlockedDay = "2000-01-01"
	c.Usage[day] = 999999
	if got := c.remaining(now); got != 0 {
		t.Errorf("überzogen: %d", got)
	}
}

func TestPassword(t *testing.T) {
	h, err := HashPassword("geheim123")
	if err != nil {
		t.Fatal(err)
	}
	if !checkPassword(h, "geheim123") || checkPassword(h, "geheim124") || checkPassword("kaputt", "x") {
		t.Fatal("Passwortprüfung falsch")
	}
}
