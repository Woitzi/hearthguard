// Package protocol enthält die Nachrichten zwischen Eltern-App und Agent (Kinder-PC)
// sowie die Zeitregel, die beide Seiten gleich berechnen.
package protocol

import (
	"crypto/rand"
	"encoding/base64"
	"maps"
	"strings"
	"time"
	"unicode"
)

// ChildRules: dauerhafte Regeln eines Kindes (gelten jeden Tag).
type ChildRules struct {
	LimitSeconds int `json:"limit_seconds"`
	// From/Until: erlaubtes Zeitfenster „HH:MM“, leer = ganzer Tag.
	From  string `json:"from,omitempty"`
	Until string `json:"until,omitempty"`
	// AllowedExec: von den Eltern freigegebene Programme (SHA-256 der Datei,
	// hex) – gelten trotz Programmstart-Sperre (Stufe 2c).
	AllowedExec []string `json:"allowed_exec,omitempty"`
}

// Blocked: ein gesperrter Programmstart des Kindes (Anfrage an die Eltern).
type Blocked struct {
	SHA256 string    `json:"sha256,omitempty"` // leer = nicht freigebbar (z. B. eigenes Dateisystem)
	Name   string    `json:"name"`             // Dateiname
	Path   string    `json:"path"`
	Reason string    `json:"reason"` // warum gesperrt (für die Eltern)
	At     time.Time `json:"at"`     // letzter Versuch
	Count  int       `json:"count"`  // Versuche
}

// CanAllow: Lässt sich der Start freigeben? (Ohne Prüfsumme nicht.)
func (b Blocked) CanAllow() bool { return b.SHA256 != "" }

// Clean: Texte vom Kinder-PC (Dateinamen!) ohne Steuerzeichen – sonst könnte
// ein präparierter Name Terminal oder Anzeige der Eltern verstellen.
func (b Blocked) Clean() Blocked {
	safe := func(s string) string {
		return strings.Map(func(r rune) rune {
			if !unicode.IsPrint(r) {
				return '\uFFFD'
			}
			return r
		}, s)
	}
	b.Name, b.Path, b.Reason = safe(b.Name), safe(b.Path), safe(b.Reason)
	return b
}

// Key: Kennung einer Anfrage (Prüfsumme, sonst Pfad).
func (b Blocked) Key() string {
	if b.SHA256 != "" {
		return b.SHA256
	}
	return "pfad:" + b.Path
}

// Request schickt die Eltern-App per SSH an den Agenten (JSON auf stdin).
// Leer = nur Stand abfragen.
type Request struct {
	// Seq: fortlaufende Befehlsnummer des Haushalts (0 = nur abfragen). Der
	// Agent verwirft Befehle mit kleinerer Nummer als der zuletzt übernommenen
	// – kommt ein älterer Befehl verspätet an, überschreibt er nichts Neueres.
	Seq int64 `json:"seq,omitempty"`
	// DeviceID: Zielgerät. Antwortet unter der Adresse ein anderes Gerät
	// (z. B. IP-Adressen getauscht), lehnt es ab, statt fremde Regeln zu übernehmen.
	DeviceID string `json:"device_id,omitempty"`
	// Desired: vollständiger Soll-Zustand. Alle Werte sind Gesamtstände, keine
	// Zuwächse – derselbe Request zweimal richtet keinen Schaden an.
	Desired *Desired `json:"desired,omitempty"`
	// Release: Gerät wird aus der Eltern-App entfernt – Regeln vergessen,
	// Konto entsperren.
	Release bool `json:"release,omitempty"`
	// Uninstall: wie Release, danach entfernt sich der Agent samt SSH-Zugang
	// vom Kinder-PC (nur mit DeviceID). Agenten vor 0.6.0 ignorieren das –
	// Status.Uninstalling bestätigt es.
	Uninstall bool `json:"uninstall,omitempty"`
	// Load: Auslastung mitschicken (nur bei aufgeklappter Anzeige – die
	// Messung weckt z. B. eine NVIDIA-Karte im Laptop).
	Load bool `json:"load,omitempty"`
}

type Desired struct {
	// ParentTime: Uhr des Eltern-PCs – der Agent richtet seine Uhr daran aus.
	ParentTime time.Time  `json:"parent_time"`
	TimeZone   string     `json:"time_zone"` // Zeitzone des Haushalts (IANA-Name)
	Rules      ChildRules `json:"rules"`
	// Bonus: Zusatzzeit je Tag (JJJJ-MM-TT → Sekunden, Gesamtwert des Tages).
	Bonus map[string]int `json:"bonus"`
	// BlockedDay: an diesem Tag gesperrt („Jetzt sperren“), sonst "".
	BlockedDay string `json:"blocked_day"`
	// ShutdownAt: Ausschalt-Termin, nil = keiner. Ein schon erledigter Termin
	// (Status.ShutdownDone) wird nicht wiederholt.
	ShutdownAt *time.Time `json:"shutdown_at"`
	// Peers: heutige Gesamtstände der anderen Geräte desselben Kindes
	// (Geräte-ID → Tag → Sekunden). Pro Gerät und Tag zählt der höchste je
	// gemeldete Stand.
	Peers map[string]map[string]int `json:"peers"`
	// Own: zuletzt bekannte eigene Stände dieses Geräts (Tag → Sekunden). Hat
	// der Kinder-PC seinen Zustand verloren, zählt er davon weiter statt von 0.
	Own map[string]int `json:"own"`
	// GroupKey: Schlüssel des Kindes für den direkten Abgleich zwischen seinen
	// PCs (siehe PeerReport); PeerHosts: Adressen der anderen Geräte (SSH-Ziel
	// der Eltern-App und die IPs, die das Gerät selbst gemeldet hat).
	GroupKey  []byte              `json:"group_key,omitempty"`
	PeerHosts map[string][]string `json:"peer_hosts,omitempty"`
}

// Status antwortet der Agent auf jeden Request.
type Status struct {
	// Error: Request abgelehnt (dann ist sonst nichts gefüllt).
	Error string `json:"error,omitempty"`
	// Stale: Befehl verworfen, weil schon ein neuerer übernommen ist (kein
	// Fehler – der neuere enthält alle Änderungen bis dahin).
	Stale bool `json:"stale,omitempty"`
	// Uninstalling: Der Agent entfernt sich gleich.
	Uninstalling bool   `json:"uninstalling,omitempty"`
	DeviceID     string `json:"device_id"`
	Hostname     string `json:"hostname"`
	Version      string `json:"version"`
	// PeerError: direkter Abgleich mit den anderen PCs des Kindes gestört.
	PeerError string `json:"peer_error,omitempty"`
	// PeerSince: seit wann der Abgleich läuft; PeerSeen: wann zuletzt ein
	// gültiger Bericht je Gerät kam (Uhr der Eltern-App).
	PeerSince time.Time            `json:"peer_since,omitzero"`
	PeerSeen  map[string]time.Time `json:"peer_seen,omitempty"`
	// Addrs: eigene IPv4-Adressen im Heimnetz (für den Abgleich der anderen).
	Addrs []string `json:"addrs,omitempty"`
	// Load: aktuelle Auslastung des PCs (nil = unbekannt).
	Load *Load `json:"load,omitempty"`
	// Blocked: gesperrte Programmstarts der letzten Tage (neueste zuerst);
	// ExecError: Programmstart-Sperre läuft nicht (obwohl abgeriegelt).
	Blocked   []Blocked `json:"blocked,omitempty"`
	ExecError string    `json:"exec_error,omitempty"`
	// ChildIsAdmin: Kinderkonto hat Admin-Rechte – Schutz wäre umgehbar.
	ChildIsAdmin bool   `json:"child_is_admin"`
	Active       bool   `json:"active"`                // Kind gerade angemeldet
	GameAppID    string `json:"game_app_id,omitempty"` // läuft gerade
	Locked       bool   `json:"locked"`
	// Totals: eigene Gesamtstände je Tag (letzte KeepDays Tage).
	Totals map[string]int `json:"totals"`
	// GamesToday: heutige Spielzeit je Steam-AppID auf diesem Gerät.
	GamesToday   map[string]int `json:"games_today,omitempty"`
	ShutdownAt   *time.Time     `json:"shutdown_at,omitempty"`
	ShutdownDone *time.Time     `json:"shutdown_done,omitempty"`
}

// KeepDays: so lange bleiben Tageswerte erhalten (Agent und Eltern-App).
const KeepDays = 31

// Day: Tageskennung „JJJJ-MM-TT“ (t in der Zeitzone des Haushalts).
func Day(t time.Time) string { return t.Format(time.DateOnly) }

// PruneDays löscht Tageswerte, die älter als KeepDays sind.
func PruneDays[V any](m map[string]V, now time.Time) {
	cut := Day(now.AddDate(0, 0, -KeepDays))
	maps.DeleteFunc(m, func(day string, _ V) bool { return day < cut })
}

// NewID: zufällige Kennung (n Byte, URL-sicher kodiert).
func NewID(n int) string {
	b := make([]byte, n)
	rand.Read(b) // liefert laut Doku nie einen Fehler
	return base64.RawURLEncoding.EncodeToString(b)
}

// Remaining ist DIE Zeitregel: erlaubte Restzeit in Sekunden für heute.
// bonus und blocked gelten für heute, used = heute genutzt (alle Geräte des
// Kindes). now muss in der Zeitzone des Haushalts sein. Agent und Eltern-App
// rechnen beide damit – so zeigen sie immer dasselbe an.
func Remaining(r ChildRules, bonus int, blocked bool, used int, now time.Time) int {
	if blocked {
		return 0
	}
	rem := max(r.LimitSeconds+bonus-used, 0)
	if w := WindowRemaining(r.From, r.Until, now); w >= 0 {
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

// Load: Auslastung eines Kinder-PCs. Prozentwerte 0–100, -1 = nicht messbar
// (z. B. Grafikkarte ohne passende Schnittstelle); Speicher in Bytes.
type Load struct {
	CPU       float64 `json:"cpu"`
	MemUsed   uint64  `json:"mem_used"`
	MemTotal  uint64  `json:"mem_total"`
	GPU       float64 `json:"gpu"`
	VRAMUsed  uint64  `json:"vram_used,omitempty"`
	VRAMTotal uint64  `json:"vram_total,omitempty"`
}
