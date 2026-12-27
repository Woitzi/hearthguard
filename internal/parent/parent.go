// Package parent ist der Kern der Eltern-App: Haushalt (Kinder, Geräte,
// Regeln) verwalten und per SSH an die Kinder-PCs verteilen. Die Qt-Oberfläche
// und das Kommandozeilen-Programm nutzen beide diesen Kern.
package parent

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Woitzi/hearthguard/internal/protocol"
)

const callTimeout = 15 * time.Second

type Child struct {
	ID    string              `json:"id"`
	Name  string              `json:"name"`
	Rules protocol.ChildRules `json:"rules"`
	// Bonus: Zusatzsekunden je Tag; BlockedDay: an diesem Tag gesperrt.
	Bonus      map[string]int `json:"bonus"`
	BlockedDay string         `json:"blocked_day,omitempty"`
	// Key: Schlüssel für den direkten Abgleich zwischen den PCs des Kindes
	// (wird beim ersten Abgleich angelegt; household.json ist nur für den
	// Eltern-Benutzer lesbar).
	Key []byte `json:"key,omitempty"`
	// ExecNames: Namen der freigegebenen Programme (Prüfsumme → Dateiname);
	// Dismissed: abgelehnte Anfragen (Schlüssel), werden nicht mehr gezeigt.
	ExecNames map[string]string `json:"exec_names,omitempty"`
	Dismissed []string          `json:"dismissed,omitempty"`
}

type Device struct {
	ID      string   `json:"id"`              // Geräte-ID des Agenten (vom ersten Kontakt)
	Name    string   `json:"name"`            // Anzeigename
	Host    string   `json:"host"`            // SSH-Ziel: Name oder IP (Konto ist immer root)
	Admin   string   `json:"admin,omitempty"` // Admin-Konto auf dem PC (für die Konsole)
	ChildID string   `json:"child_id"`
	Version string   `json:"version,omitempty"` // zuletzt gemeldete Agent-Version
	Addrs   []string `json:"addrs,omitempty"`   // vom Gerät gemeldete IPs (für den Abgleich)
	// Totals: zuletzt abgeholte Gesamtstände je Tag – für Verlauf und für die
	// anderen Geräte desselben Kindes, wenn dieses gerade nicht erreichbar ist.
	Totals map[string]int            `json:"totals"`
	Games  map[string]map[string]int `json:"games,omitempty"` // Tag → AppID → Sekunden
	// ShutdownAt: geplanter Ausschalt-Termin (wird bei jedem Abgleich geschickt,
	// bis das Gerät ihn als erledigt meldet).
	ShutdownAt *time.Time `json:"shutdown_at,omitempty"`
	LastSeen   time.Time  `json:"last_seen"` // letzter erfolgreicher Kontakt
}

// live: letzter Stand und letzter Fehler eines Geräts (nur im Speicher).
// Die Auslastung kommt getrennt (nur von Poll) und lebt eigenständig.
type live struct {
	status *protocol.Status
	err    string
	load   *protocol.Load
	noLoad bool // Agent kennt keine Auslastung – nicht weiter fragen
}

type data struct {
	Children []*Child  `json:"children"`
	Devices  []*Device `json:"devices"`
	// GameNames: Steam-AppID → Name (Zwischenspeicher)
	GameNames map[string]string `json:"game_names"`
	Seq       int64             `json:"seq"` // zuletzt vergebene Befehlsnummer
}

// Transport schickt einen Befehl an ein Gerät (echt: ssh; in Tests: direkt).
type Transport interface {
	Call(ctx context.Context, host string, req protocol.Request) (protocol.Status, error)
}

// Household hält den Zustand der Eltern-App (Datei household.json).
type Household struct {
	Path string
	Loc  *time.Location // Zeitzone des Haushalts (IANA, geht an die Agenten)
	T    Transport
	Now  func() time.Time

	// GameLookup: Spielname zu einer Steam-AppID (nil = Steam-Shop fragen).
	GameLookup func(appID string) (string, error)

	mu        sync.Mutex
	d         data
	loadedMod time.Time // Änderungszeit der zuletzt gelesenen Datei
	live      map[string]live
	lookedUp  map[string]time.Time // AppID → letzter Versuch
}

func Open(path string, loc *time.Location, t Transport) (*Household, error) {
	h := &Household{Path: path, Loc: loc, T: t, Now: time.Now, live: map[string]live{}, lookedUp: map[string]time.Time{}}
	return h, h.load()
}

func (h *Household) today() (time.Time, string) {
	now := h.Now().In(h.Loc)
	return now, protocol.Day(now)
}

// ── Abfragen (Kopien, damit die Oberfläche nichts versehentlich ändert) ──

// ChildView: alles, was die Oberfläche über ein Kind anzeigt (Kopien – die
// Oberfläche darf sie lesen, während im Hintergrund abgeglichen wird).
type ChildView struct {
	Child
	UsedToday  int
	LimitToday int // Limit + heutige Zusatzzeit
	Remaining  int
	Blocked    bool
	// OutsideWindow: gerade außerhalb des erlaubten Zeitfensters (Sperrzeit)
	OutsideWindow bool
	Devices       []DeviceView
	Games         map[string]int // heute: Spielname → Sekunden
	// Requests: gesperrte Programmstarts, über die die Eltern entscheiden
	// sollen (neueste zuerst); Approvals: freigegebene Programme.
	Requests  []ExecRequest
	Approvals []ExecApproval
}

type DeviceView struct {
	Device
	Status *protocol.Status // letzter Stand (nil = in diesem Programmlauf noch nicht erreicht)
	Err    string           // letzter Fehler
	// PeerWarning: beide Geräte erreichbar, aber dieses hört das andere nicht
	PeerWarning string
	Game        string // Name des gerade laufenden Spiels ("" = keins)
}

func (h *Household) Children() []ChildView {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	now, day := h.today()
	var out []ChildView
	for _, c := range h.d.Children {
		v := ChildView{Child: *c, Blocked: c.BlockedDay == day, Games: map[string]int{},
			LimitToday: c.Rules.LimitSeconds + c.Bonus[day]}
		v.Bonus = maps.Clone(c.Bonus)
		v.Key = nil // geheim – bleibt im Kern
		v.Rules.AllowedExec = slices.Clone(c.Rules.AllowedExec)
		v.ExecNames, v.Dismissed = maps.Clone(c.ExecNames), slices.Clone(c.Dismissed)
		v.Approvals = approvals(c)
		devs := h.devicesOf(c.ID)
		for _, d := range devs {
			v.UsedToday += d.Totals[day]
			for app, sec := range d.Games[day] {
				v.Games[h.gameName(app)] += sec
			}
			dv := DeviceView{Device: *d, Err: h.live[d.ID].err}
			dv.Totals = maps.Clone(d.Totals)
			dv.Games = map[string]map[string]int{}
			for day, g := range d.Games {
				dv.Games[day] = maps.Clone(g)
			}
			if st := h.live[d.ID].status; st != nil {
				cp := *st
				cp.Load = h.live[d.ID].load
				dv.Status = &cp
				if st.GameAppID != "" {
					dv.Game = h.gameName(st.GameAppID)
				}
				dv.PeerWarning = h.peerWarning(d, devs, now)
			}
			v.Devices = append(v.Devices, dv)
		}
		v.Requests = h.requests(c, devs)
		v.Remaining = protocol.Remaining(c.Rules, c.Bonus[day], v.Blocked, v.UsedToday, now)
		v.OutsideWindow = protocol.WindowRemaining(c.Rules.From, c.Rules.Until, now) == 0
		out = append(out, v)
	}
	return out
}

// peerWarning: Sind d und ein anderes Gerät des Kindes gerade erreichbar,
// muss d von ihm seit ein paar Minuten Berichte bekommen – sonst ist der
// direkte Abgleich gestört (Firewall, getrenntes WLAN, alter Agent).
func (h *Household) peerWarning(d *Device, devs []*Device, now time.Time) string {
	st := h.live[d.ID].status
	if st == nil || h.live[d.ID].err != "" {
		return ""
	}
	var deaf []string
	for _, o := range devs {
		if o == d || h.live[o.ID].status == nil || h.live[o.ID].err != "" {
			continue
		}
		last := st.PeerSeen[o.ID]
		if st.PeerSince.After(last) {
			last = st.PeerSince
		}
		if !last.IsZero() && now.Sub(last) > 3*time.Minute {
			deaf = append(deaf, o.Name)
		}
	}
	if len(deaf) == 0 {
		return ""
	}
	return "hört nichts von " + strings.Join(deaf, ", ") + " – Firewall (UDP 47474) oder Netz prüfen"
}

func (h *Household) child(id string) *Child {
	for _, c := range h.d.Children {
		if c.ID == id {
			return c
		}
	}
	return nil
}

func (h *Household) device(id string) *Device {
	for _, d := range h.d.Devices {
		if d.ID == id {
			return d
		}
	}
	return nil
}

func (h *Household) devicesOf(childID string) []*Device {
	var out []*Device
	for _, d := range h.d.Devices {
		if d.ChildID == childID {
			out = append(out, d)
		}
	}
	return out
}

var ErrNotFound = errors.New("nicht gefunden")

// ── Ändern ──

func (h *Household) AddChild(name string, limitMin int) (string, error) {
	name = cleanName(name)
	if name == "" {
		return "", errors.New("Name fehlt")
	}
	c := &Child{ID: protocol.NewID(6), Name: name, Rules: protocol.ChildRules{LimitSeconds: limitMin * 60}, Bonus: map[string]int{}}
	return c.ID, h.change(func() error { h.d.Children = append(h.d.Children, c); return nil })
}

// SetRules: Tageslimit in Minuten und Zeitfenster („HH:MM“, beide leer = ganzer Tag).
func (h *Household) SetRules(ctx context.Context, childID string, limitMin int, from, until string) error {
	if limitMin < 0 || limitMin > 24*60 {
		return errors.New("Limit muss zwischen 0 und 1440 Minuten liegen")
	}
	_, okF := protocol.ParseHM(from)
	_, okU := protocol.ParseHM(until)
	if (from == "") != (until == "") || (from != "" && (!okF || !okU)) {
		return errors.New("Zeitfenster: beide Uhrzeiten als HH:MM angeben oder beide leer lassen")
	}
	return h.withChild(ctx, childID, func(c *Child) {
		c.Rules.LimitSeconds, c.Rules.From, c.Rules.Until = limitMin*60, from, until
	})
}

// AddTime gibt (oder nimmt bei negativen Minuten) Zeit für heute. Zeit geben
// hebt „Jetzt sperren“ auf.
func (h *Household) AddTime(ctx context.Context, childID string, minutes int) error {
	_, day := h.today()
	return h.withChild(ctx, childID, func(c *Child) {
		c.Bonus[day] += minutes * 60
		if minutes > 0 {
			c.BlockedDay = ""
		}
	})
}

// Block sperrt für den Rest des Tages (Kind wird sofort abgemeldet);
// Unblock hebt das auf.
func (h *Household) Block(ctx context.Context, childID string) error {
	_, day := h.today()
	return h.withChild(ctx, childID, func(c *Child) { c.BlockedDay = day })
}

func (h *Household) Unblock(ctx context.Context, childID string) error {
	return h.withChild(ctx, childID, func(c *Child) { c.BlockedDay = "" })
}

func (h *Household) RemoveChild(childID string) error {
	return h.change(func() error {
		if h.child(childID) == nil {
			return ErrNotFound
		}
		if len(h.devicesOf(childID)) > 0 {
			return errors.New("zuerst die Geräte des Kindes entfernen")
		}
		h.d.Children = slices.DeleteFunc(h.d.Children, func(c *Child) bool { return c.ID == childID })
		return nil
	})
}

// withChild ändert ein Kind, speichert und schickt die neuen Regeln sofort an
// seine Geräte. Ein Fehler danach heißt: gespeichert, aber (noch) nicht bei
// allen Geräten angekommen – die nächste Runde holt das nach.
func (h *Household) withChild(ctx context.Context, id string, fn func(*Child)) error {
	err := h.change(func() error {
		c := h.child(id)
		if c == nil {
			return ErrNotFound
		}
		fn(c)
		return nil
	})
	if err != nil {
		return err
	}
	return h.SyncChild(ctx, id)
}

// AddDevice meldet ein eingerichtetes Gerät an: einmal per SSH fragen, wer es
// ist (Geräte-ID), dann dem Kind zuordnen und Regeln schicken.
func (h *Household) AddDevice(ctx context.Context, host, childID string) error {
	host = strings.TrimSpace(host)
	if host == "" || strings.HasPrefix(host, "-") || strings.ContainsAny(host, " \t\n") {
		return errors.New("ungültige Adresse")
	}
	h.mu.Lock()
	h.refresh()
	ok := h.child(childID) != nil
	h.mu.Unlock()
	if !ok {
		return ErrNotFound
	}
	st, err := h.call(ctx, host, protocol.Request{})
	if err != nil {
		return err
	}
	if st.DeviceID == "" {
		return errors.New("Gerät hat keine Kennung gemeldet")
	}
	oldChild := ""
	err = h.change(func() error {
		if h.child(childID) == nil {
			return ErrNotFound
		}
		if d := h.device(st.DeviceID); d != nil {
			// neu zugeordnet oder neue Adresse
			oldChild, d.Host, d.ChildID, d.Version = d.ChildID, host, childID, st.Version
			if c := h.child(oldChild); c != nil && oldChild != childID {
				c.Key = nil // neuer Schlüssel für das bisherige Kind
			}
			return nil
		}
		// gleiche Namen (jeder Bazzite-PC heißt „bazzite“) klärt FindDevice über die Adresse
		h.d.Devices = append(h.d.Devices, &Device{ID: st.DeviceID, Name: cleanName(cmp.Or(st.Hostname, host)),
			Host: host, ChildID: childID, Version: st.Version, Totals: map[string]int{}, Games: map[string]map[string]int{}})
		return nil
	})
	if err != nil {
		return err
	}
	err = h.SyncChild(ctx, childID)
	if oldChild != "" && oldChild != childID {
		// die anderen Geräte des bisherigen Kindes vergessen seine Zeit
		err = errors.Join(err, h.SyncChild(ctx, oldChild))
	}
	if err != nil {
		return fmt.Errorf("%w – %w", ErrPartlySynced, err)
	}
	return nil
}

// ErrPartlySynced: Das Gerät ist zugeordnet, aber nicht alle Geräte des Kindes
// waren erreichbar (sie bekommen den Stand beim nächsten Abgleich).
var ErrPartlySynced = errors.New("Gerät zugeordnet, aber nicht alle Geräte erreichbar")

// RemoveDevice gibt das Gerät frei (Agent vergisst die Regeln, Konto wird
// entsperrt) und entfernt es. Ist es nicht erreichbar, bleibt es eingetragen –
// außer mit force (dann sperrt der Agent dort ggf. weiter, bis er
// deinstalliert wird).
func (h *Household) RemoveDevice(ctx context.Context, id string, force bool) error {
	// Im selben Schritt Befehlsnummer vergeben und austragen: ein gleichzeitiger
	// Abgleich (z. B. der App im Hintergrund) schickt dem Gerät dann nichts mehr.
	var removed *Device
	var seq int64
	err := h.change(func() error {
		i := slices.IndexFunc(h.d.Devices, func(d *Device) bool { return d.ID == id })
		if i < 0 {
			return ErrNotFound
		}
		removed, seq = h.d.Devices[i], h.nextSeq(h.Now())
		if c := h.child(removed.ChildID); c != nil {
			c.Key = nil // neuer Schlüssel: das entfernte Gerät kennt den alten
		}
		h.d.Devices = slices.Delete(h.d.Devices, i, i+1)
		return nil
	})
	if err != nil {
		return err
	}
	if _, err := h.call(ctx, removed.Host, protocol.Request{Seq: seq, DeviceID: id, Release: true}); err != nil && !force {
		// wieder eintragen (eine spätere Freigabe braucht ohnehin eine neue Nummer)
		h.change(func() error {
			if h.device(id) == nil {
				h.d.Devices = append(h.d.Devices, removed)
			}
			return nil
		})
		return fmt.Errorf("Gerät nicht erreichbar, nicht entfernt (mit Erzwingen trotzdem): %w", err)
	}
	return h.SyncChild(ctx, removed.ChildID) // andere Geräte vergessen seine Zeit
}

// UninstallDevice entfernt Hearthguard vollständig vom Kinder-PC. Ausgetragen
// wird das Gerät erst nach der Bestätigung; ein Abgleich dazwischen schadet
// nicht (der Agent nimmt ab dann keine Regeln mehr an).
func (h *Household) UninstallDevice(ctx context.Context, id string) error {
	childID, err := h.uninstall(ctx, id)
	if err != nil {
		return err
	}
	// Die anderen Geräte vergessen seine Zeit. Ist eins nicht erreichbar, holt
	// das der nächste Abgleich nach – deinstalliert ist trotzdem.
	h.SyncChild(ctx, childID)
	return nil
}

// UninstallAll entfernt Hearthguard von allen Kinder-PCs. Der Fehler nennt die
// Geräte, bei denen es nicht geklappt hat – sie bleiben eingetragen.
func (h *Household) UninstallAll(ctx context.Context) error {
	h.mu.Lock()
	h.refresh()
	var ids, names []string
	for _, d := range h.d.Devices {
		ids, names = append(ids, d.ID), append(names, d.Name)
	}
	h.mu.Unlock()
	errs := make([]error, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() {
			if _, err := h.uninstall(ctx, id); err != nil {
				errs[i] = fmt.Errorf("%s: %w", names[i], err)
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

func (h *Household) uninstall(ctx context.Context, id string) (childID string, err error) {
	var host string
	var seq int64
	err = h.change(func() error {
		d := h.device(id)
		if d == nil {
			return ErrNotFound
		}
		host, seq = d.Host, h.nextSeq(h.Now())
		return nil
	})
	if err != nil {
		return "", err
	}
	st, err := h.call(ctx, host, protocol.Request{Seq: seq, DeviceID: id, Uninstall: true})
	if err != nil {
		return "", fmt.Errorf("keine Bestätigung, Gerät bleibt eingetragen (hat es sich schon entfernt, "+
			"hier nur noch „Entfernen“ erzwingen): %w", err)
	}
	if !st.Uninstalling {
		return "", fmt.Errorf("Agent %s kann sich noch nicht selbst entfernen – zuerst „Kinder-PC einrichten“ "+
			"wiederholen (aktualisiert ihn)", st.Version)
	}
	err = h.change(func() error {
		if d := h.device(id); d != nil {
			childID = d.ChildID
			if c := h.child(childID); c != nil {
				c.Key = nil // neuer Schlüssel: das entfernte Gerät kennt den alten
			}
		}
		h.d.Devices = slices.DeleteFunc(h.d.Devices, func(d *Device) bool { return d.ID == id })
		return nil
	})
	return childID, err
}

// Shutdown plant das Ausschalten in minutes Minuten (0 = sofort);
// CancelShutdown bricht ab. Beides wird sofort ans Gerät geschickt.
func (h *Household) Shutdown(ctx context.Context, deviceID string, minutes int) error {
	at := h.Now().Add(time.Duration(minutes) * time.Minute).Truncate(time.Second)
	return h.setShutdown(ctx, deviceID, &at)
}

func (h *Household) CancelShutdown(ctx context.Context, deviceID string) error {
	return h.setShutdown(ctx, deviceID, nil)
}

func (h *Household) setShutdown(ctx context.Context, deviceID string, at *time.Time) error {
	var childID string
	err := h.change(func() error {
		d := h.device(deviceID)
		if d == nil {
			return ErrNotFound
		}
		d.ShutdownAt, childID = at, d.ChildID
		return nil
	})
	if err != nil {
		return err
	}
	return h.SyncChild(ctx, childID)
}

// ── Verteilen ──

// SyncAll gleicht alle Kinder gleichzeitig ab. Fehler stehen danach in
// Device.Err; zurückgegeben werden alle nicht erreichbaren Geräte.
func (h *Household) SyncAll(ctx context.Context) error {
	h.mu.Lock()
	h.refresh()
	ids := make([]string, 0, len(h.d.Children))
	for _, c := range h.d.Children {
		ids = append(ids, c.ID)
	}
	h.mu.Unlock()
	errs := make([]error, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() { errs[i] = h.SyncChild(ctx, id) })
	}
	wg.Wait()
	return errors.Join(errs...)
}

// SyncChild schickt allen Geräten eines Kindes den Soll-Zustand samt der
// Stände der jeweils anderen Geräte und holt ihre Stände ab. Hat ein Gerät
// dabei einen neuen Stand gemeldet, bekommen die anderen ihn in einem zweiten
// Durchgang (sonst erst beim nächsten Abgleich).
func (h *Household) SyncChild(ctx context.Context, childID string) error {
	again, err := h.syncOnce(ctx, childID, nil)
	if len(again) > 0 {
		_, err2 := h.syncOnce(ctx, childID, again)
		err = errors.Join(err, err2)
	}
	return err
}

// syncOnce gleicht die Geräte des Kindes ab (only != nil: nur diese). Zurück
// kommen die Geräte, deren Peer-Stände dabei veraltet sind.
func (h *Household) syncOnce(ctx context.Context, childID string, only []string) ([]string, error) {
	type job struct {
		devID, host, name string
		req               protocol.Request
		peers             map[string]int // mitgeschickte heutige Stände der anderen
	}
	var jobs []job
	err := h.change(func() error { // Soll-Zustand festhalten, Befehlsnummer vergeben
		c := h.child(childID)
		if c == nil {
			return ErrNotFound
		}
		now, day := h.today()
		protocol.PruneDays(c.Bonus, now)
		seq := h.nextSeq(now)
		devs := h.devicesOf(childID)
		if len(c.Key) == 0 {
			c.Key = make([]byte, 32)
			rand.Read(c.Key)
		}
		for _, d := range devs {
			if only != nil && !slices.Contains(only, d.ID) {
				continue
			}
			if d.ShutdownAt != nil && now.Sub(*d.ShutdownAt) > 10*time.Minute {
				d.ShutdownAt = nil // verfallen, das Gerät war aus
			}
			want := protocol.Desired{ParentTime: now, TimeZone: h.Loc.String(), Rules: c.Rules,
				Bonus: maps.Clone(c.Bonus), BlockedDay: c.BlockedDay, ShutdownAt: d.ShutdownAt,
				Peers: map[string]map[string]int{}, Own: map[string]int{day: d.Totals[day]},
				GroupKey: c.Key, PeerHosts: map[string][]string{}}
			peers := map[string]int{}
			for _, o := range devs {
				if o != d {
					peers[o.ID] = o.Totals[day]
					want.Peers[o.ID] = map[string]int{day: o.Totals[day]}
					want.PeerHosts[o.ID] = append([]string{o.Host}, o.Addrs...)
				}
			}
			jobs = append(jobs, job{d.ID, d.Host, d.Name, protocol.Request{Seq: seq, DeviceID: d.ID, Desired: &want}, peers})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	results := make([]protocol.Status, len(jobs))
	errs := make([]error, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Go(func() {
			results[i], errs[i] = h.call(ctx, j.host, j.req)
			if errs[i] != nil && strings.Contains(errs[i].Error(), "unknown field") {
				// Agent vor Version 0.3.0 kennt den Abgleich nicht: ohne ihn schicken
				d := *j.req.Desired
				d.GroupKey, d.PeerHosts = nil, nil
				j.req.Desired = &d
				results[i], errs[i] = h.call(ctx, j.host, j.req)
			}
		})
	}
	wg.Wait()

	var again []string
	err = h.change(func() error { // Ergebnisse eintragen
		now, day := h.today()
		fresh := map[string]int{} // neue heutige Stände der erreichten Geräte
		for i, j := range jobs {
			d, st := h.device(j.devID), results[i]
			if d == nil || d.ChildID != childID {
				errs[i] = nil // inzwischen entfernt oder anderem Kind zugeordnet
				continue
			}
			if errs[i] == nil && st.DeviceID != d.ID {
				errs[i] = errors.New("anderes Gerät unter dieser Adresse – bitte neu hinzufügen")
			}
			if errs[i] != nil {
				l := h.live[d.ID]
				l.err = errs[i].Error()
				h.live[d.ID] = l
				errs[i] = fmt.Errorf("%s: %w", j.name, errs[i])
				continue
			}
			l := h.live[d.ID]
			l.status, l.err = &st, ""
			h.live[d.ID] = l
			d.LastSeen, d.Version, d.Addrs = now, st.Version, st.Addrs
			for day, sec := range st.Totals { // Stände sinken nie (Zustand verloren ≠ neue Zeit)
				d.Totals[day] = max(d.Totals[day], sec)
			}
			protocol.PruneDays(d.Totals, now)
			fresh[d.ID] = d.Totals[day]
			if len(st.GamesToday) > 0 {
				d.Games[day] = st.GamesToday
			}
			protocol.PruneDays(d.Games, now)
			if d.ShutdownAt != nil && st.ShutdownDone != nil && d.ShutdownAt.Equal(*st.ShutdownDone) {
				d.ShutdownAt = nil // erledigt
			}
		}
		for i, j := range jobs {
			if errs[i] != nil || len(fresh) < 2 {
				continue
			}
			for id, sent := range j.peers {
				if v, ok := fresh[id]; ok && v != sent {
					again = append(again, j.devID)
					break
				}
			}
		}
		return nil
	})
	return again, errors.Join(append(errs, err)...)
}

func (h *Household) call(ctx context.Context, host string, req protocol.Request) (protocol.Status, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return h.T.Call(ctx, host, req)
}

// SSH ruft den Agenten über das normale ssh-Programm auf: Schlüssel,
// known_hosts und ~/.ssh/config gelten wie im Terminal. Auf dem Kinder-PC
// erzwingt authorized_keys ohnehin „hearthguard-agent ssh“.
type SSH struct {
	// Extra: zusätzliche ssh-Optionen (z. B. -i Schlüsseldatei).
	Extra []string
}

func (s SSH) Call(ctx context.Context, host string, req protocol.Request) (protocol.Status, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return protocol.Status{}, err
	}
	args := []string{"-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5",
		// Beim ersten Kontakt den Schlüssel des Kinder-PCs merken (wie „yes“ beim
		// ersten ssh von Hand); ändert er sich später, bricht ssh ab.
		"-o", "StrictHostKeyChecking=accept-new", "-l", "root"}
	if dir, err := os.UserCacheDir(); err == nil {
		// Verbindung 2 Minuten offen halten: regelmäßige Abfragen sparen sich
		// den Verbindungsaufbau (und dem Kinder-PC die Anmeldung).
		dir = filepath.Join(dir, "hearthguard")
		if os.MkdirAll(dir, 0o700) == nil {
			args = append(args, "-o", "ControlMaster=auto", "-o", "ControlPersist=120",
				"-o", "ControlPath="+filepath.Join(dir, "ssh-%C"))
		}
	}
	args = append(append(args, s.Extra...), "--", host, "hearthguard")
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Stdin = bytes.NewReader(body)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		// ssh meldet selbst z. B. „ssh: connect to host … No route to host“
		return protocol.Status{}, errors.New(cmp.Or(msg, "ssh "+host+": "+err.Error()))
	}
	return DecodeStatus(out.Bytes())
}

// DecodeStatus liest die Antwort des Agenten (auch dessen Fehlermeldung).
func DecodeStatus(b []byte) (protocol.Status, error) {
	var st protocol.Status
	if err := json.Unmarshal(b, &st); err != nil {
		return st, fmt.Errorf("Antwort des Agenten unlesbar: %w", err)
	}
	if st.Error != "" {
		return st, errors.New(st.Error)
	}
	return st, nil
}

// PollLoad fragt nur die Auslastung eines Geräts ab (für die aufgeklappte
// Anzeige alle paar Sekunden). Fehler landen nicht beim Gerät – dafür ist
// der Abgleich zuständig; die Anzeige zeigt dann einfach „nicht verfügbar“.
func (h *Household) PollLoad(ctx context.Context, id string) {
	h.mu.Lock()
	h.refresh()
	var host string
	if d := h.device(id); d != nil && !h.live[id].noLoad {
		host = d.Host
	}
	h.mu.Unlock()
	if host == "" {
		return
	}
	st, err := h.call(ctx, host, protocol.Request{DeviceID: id, Load: true})
	h.mu.Lock()
	defer h.mu.Unlock()
	l := h.live[id]
	l.load = nil
	if err == nil && st.DeviceID == id {
		l.load = st.Load
	}
	// Agent vor 0.3.0 lehnt das Feld ab: nicht alle 3 s erneut fragen
	l.noLoad = err != nil && strings.Contains(err.Error(), "unknown field")
	h.live[id] = l
}
