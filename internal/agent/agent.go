// Package agent läuft auf dem Kinder-PC: zählt Zeit, erkennt Spiele, setzt Regeln durch.
// Er arbeitet auch, wenn der Haupt-PC (Server) aus ist: Regeln und gezählte Zeit
// liegen lokal, die Zeit wird nachgemeldet, sobald der Server wieder da ist.
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"os"
	"os/user"
	"strconv"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/fsutil"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

const (
	reportTimeout = 3 * time.Second // Heimnetz: länger warten bringt nichts
	maxBackoff    = time.Minute     // Server aus: höchstens einmal pro Minute versuchen
	saveEvery     = time.Minute     // reine Zählerstände höchstens so oft schreiben
	// Ein Ausschalt-Termin, der länger vorbei ist (PC war aus), verfällt.
	shutdownGrace = 10 * time.Minute
)

// Config steht in /etc/hearthguard/agent.json (nur root lesbar, enthält den Token).
type Config struct {
	Server   string `json:"server"`
	DeviceID string `json:"device_id"`
	Token    string `json:"token"`
	User     string `json:"user"`
}

// State überlebt Neustarts (/var/lib/hearthguard/state.json), damit
// Stecker ziehen oder Netz trennen keine neue Zeit bringt.
type State struct {
	DeviceID     string         `json:"device_id"` // Zustand gehört zu dieser Kopplung
	Synced       bool           `json:"synced"`    // schon einmal Regeln bekommen
	TimeZone     string         `json:"time_zone"` // Zeitzone des Haushalts
	RulesDay     string         `json:"rules_day"` // Tag, für den Rules gelten
	Rules        protocol.Rules `json:"rules"`
	ServerUsed   int            `json:"server_used"` // Nutzung an RulesDay laut Server (alle Geräte)
	Totals       map[string]int `json:"totals"`      // auf diesem Gerät gezählt: Tag → Sekunden
	Acked        map[string]int `json:"acked"`       // davon vom Server bestätigt
	Locked       bool           `json:"locked"`
	ShutdownAt   *time.Time     `json:"shutdown_at,omitempty"`
	ShutdownDone *time.Time     `json:"shutdown_done,omitempty"` // erledigt → nicht wiederholen
	// Uhr: Zeitpunkt der letzten Server-Antwort samt Bootkennung und Laufzeit
	// seit dem Start. Im selben Systemlauf wird die Zeit daraus fortgeschrieben –
	// Verstellen der PC-Uhr bringt dann nichts. Nach einem Neustart ohne Server
	// gilt die PC-Uhr + ClockOffset, aber nie früher als LastKnown.
	SyncTime    time.Time     `json:"sync_time"`
	SyncBoot    string        `json:"sync_boot"`
	SyncUptime  time.Duration `json:"sync_uptime"`
	ClockOffset time.Duration `json:"clock_offset"` // Serverzeit − PC-Uhr (ganze Sekunden)
	LastKnown   time.Time     `json:"last_known"`
}

var httpClient = &http.Client{Timeout: 10 * time.Second}

func postJSON(ctx context.Context, url string, hdr map[string]string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		return &HTTPError{Status: resp.StatusCode, Msg: strings.TrimSpace(string(msg))}
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(out)
}

type HTTPError struct {
	Status int
	Msg    string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("Server: %d %s", e.Status, e.Msg) }

// Pair koppelt dieses Gerät mit dem Code aus der Eltern-Oberfläche.
func Pair(ctx context.Context, server, code, username string) (*Config, error) {
	host, _ := os.Hostname()
	var resp protocol.PairResponse
	server = strings.TrimRight(server, "/")
	if err := postJSON(ctx, server+"/api/v1/pair", nil, protocol.PairRequest{Code: code, Hostname: host}, &resp); err != nil {
		return nil, err
	}
	return &Config{Server: server, DeviceID: resp.DeviceID, Token: resp.Token, User: username}, nil
}

// Agent ist die Hauptschleife.
type Agent struct {
	Cfg       Config
	StatePath string
	Sys       System
	Interval  time.Duration
	Now       func() time.Time

	user     *user.User
	uid      uint32
	loc      *time.Location
	st       State
	lastTick time.Time
	carry    time.Duration // angefangene Sekunde aus dem letzten Tick
	lastBoot string        // Systemlauf und Laufzeit beim letzten Tick
	lastUp   time.Duration
	lockSure bool            // Kontosperre wurde in diesem Lauf schon gesetzt/geprüft
	gamePID  int             // Prozessnummer des zuletzt gefundenen Spiels
	warned   map[string]bool // schon gezeigte Warnungen (Schlüssel enthält das Ereignis)
	warnDay  string
	fails    int       // Fehlversuche in Folge beim Melden
	nextTry  time.Time // nächster Meldeversuch
	saved    []byte    // zuletzt geschriebener Zustand
	savedKey []byte    // … ohne reine Zählerstände
	savedAt  time.Time
}

func (a *Agent) Init() error {
	u, err := user.Lookup(a.Cfg.User)
	if err != nil {
		return fmt.Errorf("Kinderkonto %q: %w", a.Cfg.User, err)
	}
	uid, err := strconv.ParseUint(u.Uid, 10, 32)
	if err != nil {
		return err
	}
	a.user, a.uid = u, uint32(uid)
	if a.Now == nil {
		a.Now = time.Now
	}
	if a.Interval == 0 {
		a.Interval = 15 * time.Second
	}
	if IsAdmin(u) {
		log.Printf("WARNUNG: %s ist Administrator – das Kind könnte Hearthguard abschalten!", u.Username)
	}
	if err := fsutil.ReadJSON(a.StatePath, &a.st); err != nil && !errors.Is(err, os.ErrNotExist) {
		// Kaputter Zustand darf nicht „keine Regeln“ bedeuten: lieber sperren,
		// bis der Server wieder antwortet (Limit 0 gilt auch für Folgetage).
		log.Printf("Zustand nicht lesbar – sperre vorsichtshalber bis zur nächsten Server-Antwort: %v", err)
		a.st = State{DeviceID: a.Cfg.DeviceID, Synced: true}
	}
	if a.st.DeviceID != a.Cfg.DeviceID {
		// neu gekoppelt: alter Zustand gehört zu einem anderen Gerät beim Server
		a.st = State{DeviceID: a.Cfg.DeviceID}
	}
	if a.st.Totals == nil {
		a.st.Totals = map[string]int{}
	}
	if a.st.Acked == nil {
		a.st.Acked = map[string]int{}
	}
	a.setZone(a.st.TimeZone)
	a.warned = map[string]bool{}
	a.lastTick = a.Now()
	a.lastBoot, a.lastUp = a.Sys.BootClock()
	return nil
}

func (a *Agent) setZone(name string) {
	a.loc = time.Local
	if name == "" {
		return
	}
	if loc, err := time.LoadLocation(name); err == nil {
		a.loc = loc
	} else {
		log.Printf("Zeitzone %q unbekannt, nutze lokale: %v", name, err)
	}
}

// clock: Serverzeit in der Zeitzone des Haushalts (siehe State.SyncTime).
func (a *Agent) clock(now time.Time) time.Time {
	t := now.Add(a.st.ClockOffset)
	if boot, up := a.Sys.BootClock(); boot != "" && boot == a.st.SyncBoot {
		t = a.st.SyncTime.Add(up - a.st.SyncUptime)
	}
	if t.Before(a.st.LastKnown) {
		t = a.st.LastKnown // Uhr zurückdrehen bringt nichts
	}
	return t.In(a.loc)
}

// Run läuft bis ctx beendet wird.
func (a *Agent) Run(ctx context.Context) {
	t := time.NewTicker(a.Interval)
	defer t.Stop()
	a.Tick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.Tick(ctx)
		}
	}
}

// Tick: einmal messen, melden, durchsetzen, speichern.
func (a *Agent) Tick(ctx context.Context) {
	now := a.Now()
	// Gezählt wird höchstens zwei Intervalle – nach Ruhezustand o. Ä. keine
	// Riesensprünge. Angefangene Sekunden werden mitgenommen, nicht abgeschnitten.
	// Gemessen über die Laufzeit seit Systemstart, nicht über die verstellbare PC-Uhr.
	boot, up := a.Sys.BootClock()
	d := now.Sub(a.lastTick)
	if boot != "" && boot == a.lastBoot {
		d = up - a.lastUp
	}
	a.carry += min(max(d, 0), 2*a.Interval)
	a.lastTick, a.lastBoot, a.lastUp = now, boot, up
	elapsed := int(a.carry / time.Second)
	a.carry -= time.Duration(elapsed) * time.Second

	local := a.clock(now)
	a.st.LastKnown = local
	active := a.Sys.SessionActive(a.uid)
	game := ""
	if active {
		a.st.Totals[local.Format(time.DateOnly)] += elapsed
		game, a.gamePID = a.Sys.RunningGame(a.uid, a.gamePID)
	}
	if !now.Before(a.nextTry) {
		a.report(ctx, now, active, game)
	}
	a.enforce(active, now)
	a.save(now)
}

// report meldet an den Server. Ist er nicht erreichbar, wird seltener versucht
// (15 s, 30 s, 60 s …) – die Regeln gelten lokal weiter.
func (a *Agent) report(ctx context.Context, now time.Time, active bool, game string) {
	// nur Tage mit unbestätigtem Stand senden (hält den Bericht klein)
	sent := map[string]int{}
	for day, total := range a.st.Totals {
		if total != a.st.Acked[day] {
			sent[day] = total
		}
	}
	rep := protocol.Report{
		Totals: sent, SessionActive: active, GameAppID: game, ShutdownDone: a.st.ShutdownDone,
	}
	var reply protocol.Reply
	rctx, cancel := context.WithTimeout(ctx, reportTimeout)
	err := postJSON(rctx, a.Cfg.Server+"/api/v1/report", map[string]string{
		"Authorization": "Bearer " + a.Cfg.Token,
		"X-Device-ID":   a.Cfg.DeviceID,
	}, rep, &reply)
	cancel()
	if err != nil {
		a.fails++
		a.nextTry = now.Add(min(a.Interval<<min(a.fails-1, 6), maxBackoff))
		var he *HTTPError
		if errors.As(err, &he) && he.Status == http.StatusUnauthorized {
			log.Printf("Server kennt dieses Gerät nicht mehr – bitte neu koppeln.")
		} else if a.fails == 1 {
			log.Printf("Server nicht erreichbar, nutze letzte Regeln: %v", err)
		}
		return
	}
	if a.fails > 0 {
		log.Printf("Server wieder erreichbar.")
	}
	a.fails, a.nextTry = 0, time.Time{}
	maps.Copy(a.st.Acked, sent)
	a.st.Synced = true
	a.st.RulesDay, a.st.Rules, a.st.ServerUsed = reply.Day, reply.Rules, reply.UsedSeconds
	a.st.ClockOffset = reply.ServerTime.Sub(now).Round(time.Second)
	a.st.SyncTime, a.st.LastKnown = reply.ServerTime, reply.ServerTime
	a.st.SyncBoot, a.st.SyncUptime = a.Sys.BootClock()
	if reply.TimeZone != a.st.TimeZone {
		a.st.TimeZone = reply.TimeZone
		a.setZone(reply.TimeZone)
	}
	a.st.ShutdownAt = reply.ShutdownAt
	if reply.ShutdownAt != nil && a.st.ShutdownDone != nil && reply.ShutdownAt.Equal(*a.st.ShutdownDone) {
		a.st.ShutdownAt = nil // schon erledigt, Server hat die Bestätigung noch nicht verarbeitet
	}
}

// remaining rechnet mit derselben Regel wie der Server – auch offline.
func (a *Agent) remaining(local time.Time) int {
	today := local.Format(time.DateOnly)
	used := a.st.Totals[today] - a.st.Acked[today] // noch nicht beim Server
	if a.st.RulesDay == today {
		used += a.st.ServerUsed
	}
	return protocol.Remaining(a.st.Rules, a.st.RulesDay, today, used, local)
}

func (a *Agent) notify(title, body string) {
	log.Printf("Hinweis an %s: %s – %s", a.Cfg.User, title, body)
	a.Sys.Notify(a.user, title, body)
}

// warnOnce zeigt eine Warnung pro Schlüssel nur einmal. Der Schlüssel enthält
// das Ereignis (z. B. den Ausschalt-Zeitpunkt): ein neues Ereignis warnt neu.
func (a *Agent) warnOnce(key, title, body string) {
	if !a.warned[key] {
		a.warned[key] = true
		a.notify(title, body)
	}
}

// setLocked setzt die Kontosperre. Nach jedem Start wird sie einmal sicher
// gesetzt – der gespeicherte Wert könnte von einem Probelauf oder einer
// gelöschten Zustandsdatei stammen und nicht zum echten Konto passen.
func (a *Agent) setLocked(locked bool) {
	if a.lockSure && a.st.Locked == locked {
		return
	}
	if err := a.Sys.SetLocked(a.Cfg.User, locked); err != nil {
		log.Printf("Konto sperren/entsperren: %v", err)
		return
	}
	a.st.Locked, a.lockSure = locked, true
}

func (a *Agent) logout() {
	if err := a.Sys.Logout(a.Cfg.User); err != nil {
		log.Printf("Abmelden: %v", err)
	}
}

func (a *Agent) enforce(active bool, now time.Time) {
	if !a.st.Synced {
		return // nie mit dem Server gesprochen → keine Regeln bekannt
	}
	local := a.clock(now)
	if day := local.Format(time.DateOnly); day != a.warnDay {
		a.warnDay = day
		clear(a.warned)
		a.pruneDays(local)
	}
	rem := a.remaining(local)
	// Ende der erlaubten Zeit als Uhrzeit – bleibt beim Spielen gleich und
	// ändert sich bei Bonus oder Sperre: so warnt jedes neue Ende neu.
	end := local.Add(time.Duration(rem) * time.Second).Truncate(time.Minute).Format("15:04")
	switch {
	case rem <= 0:
		a.setLocked(true)
		if active {
			a.warnOnce("timeup", "Zeit ist um", "Deine Bildschirmzeit für heute ist aufgebraucht.")
			a.logout()
		}
	default:
		a.setLocked(false)
		delete(a.warned, "timeup")
		if active && rem <= 60 {
			a.warnOnce("time1@"+end, "Noch 1 Minute", "Gleich ist deine Zeit um – bitte speichern!")
		} else if active && rem <= 300 {
			a.warnOnce("time5@"+end, "Noch 5 Minuten", "Deine Bildschirmzeit ist bald um.")
		}
	}
	a.handleShutdown(active, now)
}

func (a *Agent) handleShutdown(active bool, now time.Time) {
	at := a.st.ShutdownAt
	if at == nil {
		return
	}
	key := strconv.FormatInt(at.Unix(), 10)
	left := at.Sub(a.clock(now))
	switch {
	case left < -shutdownGrace:
		log.Printf("Ausschalt-Termin %s ist verfallen (PC war aus)", at.In(a.loc).Format("15:04"))
		a.st.ShutdownDone, a.st.ShutdownAt = at, nil
	case left <= 0:
		a.notify("Ausschalten", "Der PC wird jetzt ausgeschaltet.")
		if active {
			a.logout()
		}
		a.st.ShutdownDone, a.st.ShutdownAt = at, nil
		a.save(time.Time{}) // vor dem Ausschalten sicher speichern
		if err := a.Sys.Poweroff(); err != nil {
			log.Printf("Ausschalten: %v", err)
		}
	case left <= time.Minute:
		a.warnOnce("off1@"+key, "PC geht gleich aus", "In einer Minute wird der PC ausgeschaltet – bitte speichern!")
	case left <= 5*time.Minute:
		a.warnOnce("off5@"+key, "PC geht bald aus", "In 5 Minuten wird der PC ausgeschaltet.")
	}
}

// save schreibt den Zustand nur, wenn er sich geändert hat. Ändern sich nur
// Zählerstände, höchstens einmal pro Minute (schont die SSD; im schlimmsten
// Fall geht nach Stromausfall eine Minute Zählung verloren). now = 0: sofort.
func (a *Agent) save(now time.Time) {
	full, err := json.Marshal(&a.st)
	if err != nil {
		log.Printf("Zustand: %v", err)
		return
	}
	if bytes.Equal(full, a.saved) {
		return
	}
	keyState := a.st
	// Zähler und Uhr-Anker ändern sich bei jedem Bericht – sie allein lösen kein
	// sofortiges Schreiben aus (ein älterer Anker ist genauso gültig).
	keyState.Totals, keyState.Acked, keyState.ServerUsed, keyState.LastKnown = nil, nil, 0, time.Time{}
	keyState.SyncTime, keyState.SyncUptime, keyState.ClockOffset = time.Time{}, 0, 0
	key, _ := json.Marshal(&keyState)
	if !now.IsZero() && bytes.Equal(key, a.savedKey) && now.Sub(a.savedAt) < saveEvery {
		return
	}
	if err := fsutil.WriteJSON(a.StatePath, &a.st); err != nil {
		log.Printf("Zustand speichern: %v", err)
		return
	}
	a.saved, a.savedKey, a.savedAt = full, key, now
}

// RemainingNow: aktuelle Restzeit in Sekunden (für Tests und Diagnose).
func (a *Agent) RemainingNow() int { return a.remaining(a.clock(a.Now())) }

// pruneDays vergisst Tageswerte, die älter als 31 Tage sind (auch unbestätigte –
// so lange wird ein Server nicht aus sein).
func (a *Agent) pruneDays(local time.Time) {
	cut := local.AddDate(0, 0, -31).Format(time.DateOnly)
	old := func(day string, _ int) bool { return day < cut }
	maps.DeleteFunc(a.st.Totals, old)
	maps.DeleteFunc(a.st.Acked, old)
}

// Unsent: noch nicht vom Server bestätigte Sekunden an einem Tag (für Tests und Diagnose).
func (a *Agent) Unsent(day string) int { return a.st.Totals[day] - a.st.Acked[day] }
