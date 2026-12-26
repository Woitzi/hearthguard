package protocol

import (
	"testing"
	"time"
)

func at(hm string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02 15:04", "2026-12-26 "+hm, time.UTC)
	return t
}

func TestWindowRemaining(t *testing.T) {
	cases := []struct {
		from, until, now string
		want             int
	}{
		{"08:00", "20:00", "07:59", 0},
		{"08:00", "20:00", "19:00", 3600},
		{"08:00", "20:00", "20:00", 0},
		{"18:00", "02:00", "23:00", 3 * 3600}, // über Mitternacht
		{"18:00", "02:00", "01:00", 3600},
		{"18:00", "02:00", "12:00", 0},
		{"", "", "12:00", -1},
	}
	for _, c := range cases {
		if got := WindowRemaining(c.from, c.until, at(c.now)); got != c.want {
			t.Errorf("%s–%s um %s: %d, erwartet %d", c.from, c.until, c.now, got, c.want)
		}
	}
}

func TestRemainingOtherDay(t *testing.T) {
	r := Rules{LimitSeconds: 600, BonusSeconds: 1800, Blocked: true}
	if got := Remaining(r, "2026-12-26", "2026-12-26", 0, at("12:00")); got != 0 {
		t.Errorf("gesperrter Tag: %d", got)
	}
	// Bonus und Sperre gelten nur für ihren Tag
	if got := Remaining(r, "2026-12-25", "2026-12-26", 100, at("12:00")); got != 500 {
		t.Errorf("Folgetag: %d", got)
	}
}
