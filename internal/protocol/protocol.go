// Package protocol enthält die Nachrichten zwischen Agent (Kinder-PC) und Server
// sowie die Zeitregel, die beide Seiten gleich berechnen.
package protocol

import "time"

// PairRequest: Agent koppelt sich mit einem Einmal-Code.
type PairRequest struct {
	Code     string `json:"code"`
	Hostname string `json:"hostname"`
}

// PairResponse: Server vergibt Geräte-ID und geheimen Token.
type PairResponse struct {
	DeviceID string `json:"device_id"`
	Token    string `json:"token"`
}

// Report schickt der Agent regelmäßig an den Server.
type Report struct {
	// Totals: auf diesem Gerät gezählte aktive Sekunden je Tag (JJJJ-MM-TT) –
	// Gesamtstände, keine Zuwächse. So schadet es nicht, wenn ein Bericht doppelt
	// ankommt (z. B. Antwort verloren): der Server rechnet nur den Zuwachs an.
	// Pro Tag, damit offline gesammelte Zeit dem richtigen Tag angerechnet wird.
	Totals map[string]int `json:"totals,omitempty"`
	// SessionActive: Kinderkonto hat gerade eine aktive Sitzung.
	SessionActive bool `json:"session_active"`
	// GameAppID: Steam-AppID des laufenden Spiels, leer wenn keins läuft.
	GameAppID string `json:"game_app_id,omitempty"`
	// ShutdownDone: dieser Ausschalt-Termin ist erledigt (ausgeführt oder verfallen).
	ShutdownDone *time.Time `json:"shutdown_done,omitempty"`
}

// Rules sind die Regeln eines Kindes für einen bestimmten Tag.
type Rules struct {
	LimitSeconds int  `json:"limit_seconds"` // Tageslimit
	BonusSeconds int  `json:"bonus_seconds"` // Zusatzzeit nur für diesen Tag
	Blocked      bool `json:"blocked"`       // „Jetzt sperren“ – nur für diesen Tag
	// From/Until: erlaubtes Zeitfenster „HH:MM“, leer = ganzer Tag.
	From  string `json:"from,omitempty"`
	Until string `json:"until,omitempty"`
}

// Reply ist die Antwort des Servers auf einen Report.
type Reply struct {
	ServerTime time.Time `json:"server_time"`
	// TimeZone: Zeitzone des Haushalts (IANA-Name) – für Tageswechsel und Sperrzeit.
	TimeZone string `json:"time_zone"`
	// Day: Tag, für den Rules und UsedSeconds gelten.
	Day         string `json:"day"`
	Rules       Rules  `json:"rules"`
	UsedSeconds int    `json:"used_seconds"` // an Day genutzt, alle Geräte des Kindes
	// ShutdownAt: geplanter Zeitpunkt zum Ausschalten, nil = keiner.
	ShutdownAt *time.Time `json:"shutdown_at,omitempty"`
}

// Remaining ist DIE Zeitregel: erlaubte Restzeit in Sekunden am Tag `day`.
// rules gelten für rulesDay; an einem anderen Tag zählen nur Limit und Fenster
// (Bonus und Sperre gelten nur für ihren Tag). used = Nutzung am Tag `day`.
// now muss in der Zeitzone des Haushalts sein.
func Remaining(rules Rules, rulesDay, day string, used int, now time.Time) int {
	allowance := rules.LimitSeconds
	if day == rulesDay {
		if rules.Blocked {
			return 0
		}
		allowance += rules.BonusSeconds
	}
	rem := max(allowance-used, 0)
	if w := WindowRemaining(rules.From, rules.Until, now); w >= 0 {
		rem = min(rem, w)
	}
	return rem
}

// ParseHM liest „HH:MM“ als Minuten seit Mitternacht.
func ParseHM(s string) (int, bool) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

// WindowRemaining: Sekunden bis Ende des erlaubten Fensters; 0 = gerade Sperrzeit.
// -1 = kein Fenster eingestellt. Fenster über Mitternacht (From > Until) wird unterstützt.
func WindowRemaining(fromHM, untilHM string, now time.Time) int {
	from, ok1 := ParseHM(fromHM)
	until, ok2 := ParseHM(untilHM)
	if !ok1 || !ok2 || from == until {
		return -1
	}
	sec := now.Hour()*3600 + now.Minute()*60 + now.Second()
	f, u := from*60, until*60
	if f < u {
		if sec < f || sec >= u {
			return 0
		}
		return u - sec
	}
	// über Mitternacht, z. B. 18:00–02:00
	if sec >= f {
		return 86400 - sec + u
	}
	if sec < u {
		return u - sec
	}
	return 0
}
