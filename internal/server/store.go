package server

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/Woitzi/hearthguard/internal/fsutil"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

// Child ist ein Kind mit seinen Regeln. Die Zeit gilt über alle seine Geräte.
type Child struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	LimitMin int    `json:"limit_min"`
	// From/Until: erlaubtes Zeitfenster „HH:MM“; leer = ganzer Tag.
	From  string `json:"from"`
	Until string `json:"until"`
	// Usage: Tag → genutzte Sekunden.
	Usage map[string]int `json:"usage"`
	// BonusMin: Tag → zusätzliche Minuten.
	BonusMin map[string]int `json:"bonus_min"`
	// GameUsage: Tag → AppID → Sekunden.
	GameUsage map[string]map[string]int `json:"game_usage"`
	// BlockedDay: Eltern haben für diesen Tag gesperrt („Jetzt sperren“).
	BlockedDay string `json:"blocked_day,omitempty"`
}

// Device ist ein gekoppelter Kinder-PC.
type Device struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	ChildID    string     `json:"child_id"`
	TokenHash  string     `json:"token_hash"`
	ShutdownAt *time.Time `json:"shutdown_at,omitempty"`
	// Applied: Gesamtstand je Tag, den dieses Gerät gemeldet hat und der schon
	// angerechnet ist – macht doppelte Berichte harmlos.
	Applied map[string]int `json:"applied,omitempty"`
	// Nur im Speicher (ändern sich bei jedem Bericht, sollen keine Schreibvorgänge auslösen):
	LastSeen  time.Time `json:"-"`
	Active    bool      `json:"-"`
	GameAppID string    `json:"-"`
}

// Pairing ist ein Einmal-Code zum Koppeln eines neuen Geräts.
type Pairing struct {
	Code    string    `json:"code"`
	ChildID string    `json:"child_id"`
	Expires time.Time `json:"expires"`
}

type data struct {
	PasswordHash string            `json:"password_hash"`
	Children     []*Child          `json:"children"`
	Devices      []*Device         `json:"devices"`
	Pairings     []*Pairing        `json:"pairings"`
	GameNames    map[string]string `json:"game_names"`
	prunedDay    string            // letzter Tag, an dem alte Tageswerte gelöscht wurden
}

// Store hält alle Daten im Speicher und schreibt sie als JSON-Datei.
// Alle Zugriffe laufen über mu.
type Store struct {
	mu   sync.Mutex
	dir  string
	path string
	d    data
	lock *os.File // hält die Sperre auf dem Datenordner
}

// ErrInUse: ein anderer Hearthguard-Server nutzt den Datenordner schon.
var ErrInUse = errors.New("der Datenordner wird schon von einem laufenden Hearthguard-Server benutzt – bitte den Server zuerst beenden")

const (
	keepDays = 30
	dayFmt   = time.DateOnly
)

func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, path: filepath.Join(dir, "hearthguard.json")}
	// Nur ein Prozess darf die Daten halten, sonst überschreiben sich zwei Stände gegenseitig.
	lf, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lf.Close()
		return nil, ErrInUse
	}
	s.lock = lf
	if err := s.loadLocked(); err != nil {
		lf.Close()
		return nil, err
	}
	return s, nil
}

// loadLocked liest die Datei (fehlt sie: leerer Stand). Aufrufer hält mu.
func (s *Store) loadLocked() error {
	var d data
	if err := fsutil.ReadJSON(s.path, &d); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s nicht lesbar: %w", s.path, err)
	}
	if d.GameNames == nil {
		d.GameNames = map[string]string{}
	}
	for _, c := range d.Children {
		c.ensureMaps()
	}
	for _, dev := range d.Devices {
		if dev.Applied == nil {
			dev.Applied = map[string]int{}
		}
		// Werte, die nur im Speicher stehen, beim Neuladen behalten
		if old := s.d.device(dev.ID); old != nil {
			dev.LastSeen, dev.Active, dev.GameAppID = old.LastSeen, old.Active, old.GameAppID
		}
	}
	s.d = d
	return nil
}

func (c *Child) ensureMaps() {
	if c.Usage == nil {
		c.Usage = map[string]int{}
	}
	if c.BonusMin == nil {
		c.BonusMin = map[string]int{}
	}
	if c.GameUsage == nil {
		c.GameUsage = map[string]map[string]int{}
	}
}

// Change führt fn unter Sperre aus. fn meldet, ob gespeichert werden muss.
// Vertrag: fn gibt einen Fehler nur zurück, bevor es etwas geändert hat
// (alle Prüfungen zuerst). Schlägt das Speichern fehl, wird der letzte
// gespeicherte Stand neu geladen, damit Speicher und Datei übereinstimmen.
func (s *Store) Change(fn func(d *data) (save bool, err error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	save, err := fn(&s.d)
	if err != nil || !save {
		return err
	}
	if err := fsutil.WriteJSON(s.path, &s.d); err != nil {
		if lerr := s.loadLocked(); lerr != nil {
			log.Printf("Datenstand nach Speicherfehler nicht wiederherstellbar: %v", lerr)
		}
		return err
	}
	return nil
}

// Update ist Change mit immer Speichern.
func (s *Store) Update(fn func(d *data) error) error {
	return s.Change(func(d *data) (bool, error) { return true, fn(d) })
}

// View führt fn unter Sperre aus, ohne zu speichern.
func (s *Store) View(fn func(d *data)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.d)
}

func (d *data) child(id string) *Child {
	for _, c := range d.Children {
		if c.ID == id {
			return c
		}
	}
	return nil
}

func (d *data) device(id string) *Device {
	for _, dev := range d.Devices {
		if dev.ID == id {
			return dev
		}
	}
	return nil
}

func (d *data) devicesOf(childID string) []*Device {
	var out []*Device
	for _, dev := range d.Devices {
		if dev.ChildID == childID {
			out = append(out, dev)
		}
	}
	return out
}

// pruneOnce löscht einmal pro Tag Tageswerte, die älter als keepDays sind.
func (d *data) pruneOnce(now time.Time) {
	day := now.Format(dayFmt)
	if d.prunedDay == day {
		return
	}
	d.prunedDay = day
	cut := now.AddDate(0, 0, -keepDays).Format(dayFmt)
	for _, c := range d.Children {
		pruneDays(c.Usage, cut)
		pruneDays(c.BonusMin, cut)
		pruneDays(c.GameUsage, cut)
	}
	for _, dev := range d.Devices {
		pruneDays(dev.Applied, cut)
	}
}

func pruneDays[V any](m map[string]V, cut string) {
	maps.DeleteFunc(m, func(day string, _ V) bool { return day < cut })
}

// rules: Regeln des Kindes für einen Tag.
func (c *Child) rules(day string) protocol.Rules {
	return protocol.Rules{
		LimitSeconds: c.LimitMin * 60,
		BonusSeconds: c.BonusMin[day] * 60,
		Blocked:      c.BlockedDay == day,
		From:         c.From,
		Until:        c.Until,
	}
}

// remaining: Restzeit heute – dieselbe Regel, die auch der Agent rechnet.
func (c *Child) remaining(now time.Time) int {
	day := now.Format(dayFmt)
	return protocol.Remaining(c.rules(day), day, day, c.Usage[day], now)
}
