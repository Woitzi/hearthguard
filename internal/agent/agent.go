// Package agent läuft auf dem Kinder-PC: zählt Zeit, erkennt Spiele, setzt Regeln durch.
// Die Eltern-App schickt Regeln per SSH (siehe Serve/Forward). Sie gelten lokal
// weiter, wenn der Eltern-PC aus ist; die gezählte Zeit holt die App beim
// nächsten Kontakt ab.
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"os/user"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Woitzi/hearthguard/internal/fsutil"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

// Version des Agenten (wird der Eltern-App gemeldet).
const Version = "0.6.0"

const (
	saveEvery = time.Minute // reine Zählerstände höchstens so oft schreiben
	// Ein Ausschalt-Termin, der länger vorbei ist (PC war aus), verfällt.
	shutdownGrace = 10 * time.Minute
)

// Config steht in /etc/hearthguard/agent.json (legt „setup“ an).
type Config struct {
	DeviceID string `json:"device_id"`
	User     string `json:"user"`
	// Lockdown: abgeriegelt (polkit-Regel, Benutzer-Flatpaks werden beendet).
	Lockdown bool `json:"lockdown,omitempty"`
	// GrubPassword: „setup“ hat das Startmenü-Passwort gesetzt (dann entfernt
	// „entfernen“ es auch wieder).
	GrubPassword bool `json:"grub_password,omitempty"`
}

// State überlebt Neustarts (/var/lib/hearthguard/state.json), damit
// Stecker ziehen oder Netz trennen keine neue Zeit bringt. Regeln kommen von
// der Eltern-App und gelten weiter, wenn deren PC aus ist.
type State struct {
	DeviceID   string                    `json:"device_id"`  // Zustand gehört zu diesem Gerät
	Configured bool                      `json:"configured"` // schon einmal Regeln bekommen
	TimeZone   string                    `json:"time_zone"`  // Zeitzone des Haushalts
	Rules      protocol.ChildRules       `json:"rules"`
	Bonus      map[string]int            `json:"bonus"`                // Tag → Zusatzsekunden
	BlockedDay string                    `json:"blocked_day"`          // an diesem Tag gesperrt
	Peers      map[string]map[string]int `json:"peers"`                // andere Geräte des Kindes: Gerät → Tag → Sekunden
	GroupKey   []byte                    `json:"group_key,omitempty"`  // Schlüssel für den Abgleich (peers.go)
	PeerHosts  map[string][]string       `json:"peer_hosts,omitempty"` // Gerät → Adressen laut Eltern-App
	PeerHeard  map[string]PeerAddr       `json:"peer_heard,omitempty"` // Gerät → zuletzt gehörte Adresse
	Totals     map[string]int            `json:"totals"`               // auf diesem Gerät gezählt: Tag → Sekunden
	Games      map[string]map[string]int `json:"games"`                // Tag → Steam-AppID → Sekunden
	Locked     bool                      `json:"locked"`
	// Ausschalt-Termin; ShutdownDone = zuletzt erledigter (nicht wiederholen)
	ShutdownAt   *time.Time `json:"shutdown_at,omitempty"`
	ShutdownDone *time.Time `json:"shutdown_done,omitempty"`
	// Uhr: Zeitpunkt der letzten Eltern-Nachricht samt Bootkennung und Laufzeit
	// seit dem Start. Im selben Systemlauf wird die Zeit daraus fortgeschrieben –
	// Verstellen der PC-Uhr bringt dann nichts. Nach einem Neustart gilt die
	// PC-Uhr + ClockOffset, aber nie früher als LastKnown.
	SyncTime    time.Time     `json:"sync_time"`
	SyncBoot    string        `json:"sync_boot"`
	SyncUptime  time.Duration `json:"sync_uptime"`
	ClockOffset time.Duration `json:"clock_offset"` // Eltern-Uhr − PC-Uhr (ganze Sekunden)
	LastKnown   time.Time     `json:"last_known"`
	// Removing: Deinstallation ist bestellt – keine neuen Regeln annehmen und
	// nach einem Neustart (PC zwischendurch aus) erneut ansetzen.
	Removing bool  `json:"removing,omitempty"`
	LastSeq  int64 `json:"last_seq"` // Nummer des zuletzt übernommenen Befehls
	// Blocked: gesperrte Programmstarts (Anfragen an die Eltern, neueste zuerst)
	Blocked []protocol.Blocked `json:"blocked,omitempty"`
}

// Agent ist die Hauptschleife. Tick (Zeitgeber) und Handle (Befehle der
// Eltern-App) dürfen gleichzeitig kommen – mu schützt den Zustand.
type Agent struct {
	Cfg       Config
	StatePath string
	Sys       System
	Interval  time.Duration
	Now       func() time.Time

	mu          sync.Mutex
	user        *user.User
	uid         uint32
	hostname    string
	childAdm    bool
	loc         *time.Location
	st          State
	lastTick    time.Time
	carry       time.Duration // angefangene Sekunde aus dem letzten Tick
	lastBoot    string        // Systemlauf und Laufzeit beim letzten Tick
	lastUp      time.Duration
	active      bool
	game        string
	lockSure    bool            // Kontosperre wurde in diesem Lauf schon gesetzt/geprüft
	gamePID     int             // Prozessnummer des zuletzt gefundenen Spiels
	warned      map[string]bool // schon gezeigte Warnungen (Schlüssel enthält das Ereignis)
	warnDay     string
	saved       []byte // zuletzt geschriebener Zustand
	savedKey    []byte // … ohne reine Zählerstände
	savedAt     time.Time
	peerErr     string         // Abgleich mit den anderen PCs gestört (siehe RunPeers)
	peerSince   time.Time      // seit wann der aktuelle Schlüssel gilt (dieser Lauf)
	load        loadMeter      // eigene Sperre: misst ohne a.mu (nvidia-smi kann dauern)
	flatpakScan atomic.Bool    // Flatpak-Suche läuft gerade
	flatpakWG   sync.WaitGroup // für Tests: auf die Suche warten
	lockApplied *bool          // zuletzt geschriebener Stand der polkit-Regel
	exec        *ExecPolicy    // Programmstart-Sperre (Stufe 2c)
	execErr     string         // Sperre läuft nicht (Grund)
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
	if a.childAdm = IsAdmin(u); a.childAdm {
		log.Printf("WARNUNG: %s ist Administrator – das Kind könnte Hearthguard abschalten!", u.Username)
	}
	a.hostname, _ = os.Hostname()
	if err := fsutil.ReadJSON(a.StatePath, &a.st); err != nil && !errors.Is(err, os.ErrNotExist) {
		// Kaputter Zustand darf nicht „keine Regeln“ bedeuten: lieber sperren,
		// bis die Eltern-App neue Regeln schickt (Limit 0 gilt auch für Folgetage).
		log.Printf("Zustand nicht lesbar – sperre vorsichtshalber bis zu neuen Regeln: %v", err)
		a.st = State{DeviceID: a.Cfg.DeviceID, Configured: true}
	}
	if a.st.DeviceID != a.Cfg.DeviceID {
		// neu eingerichtet: alter Zustand gehört zu einem anderen Gerät
		a.st = State{DeviceID: a.Cfg.DeviceID}
	}
	a.st.ensureMaps()
	a.setZone(a.st.TimeZone)
	a.warned = map[string]bool{}
	a.lastTick = a.Now()
	a.lastBoot, a.lastUp = a.Sys.BootClock()
	a.exec = NewExecPolicy("/proc")
	if a.user != nil {
		a.exec.SetChild(a.uid, a.user.Username, a.user.HomeDir)
	}
	a.exec.Report = a.recordBlocked
	a.applyLockdown()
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

func (st *State) ensureMaps() {
	for _, m := range []*map[string]int{&st.Bonus, &st.Totals} {
		if *m == nil {
			*m = map[string]int{}
		}
	}
	for _, m := range []*map[string]map[string]int{&st.Peers, &st.Games} {
		if *m == nil {
			*m = map[string]map[string]int{}
		}
	}
	if st.PeerHosts == nil {
		st.PeerHosts = map[string][]string{}
	}
	if st.PeerHeard == nil {
		st.PeerHeard = map[string]PeerAddr{}
	}
}

// clock: Eltern-Zeit in der Zeitzone des Haushalts (siehe State.SyncTime).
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
	if a.st.Removing {
		if err := a.Sys.Uninstall(); err != nil {
			log.Printf("Deinstallation fortsetzen: %v", err)
		}
	}
	a.Tick()
	Watchdog()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.Tick()
			Watchdog() // nur wenn Tick durchkam (keine hängende Sperre)
		}
	}
}

// Tick: einmal messen, durchsetzen, speichern.
func (a *Agent) Tick() {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.Now()
	a.measure(now)
	a.enforce(now)
	a.save(false)
	if a.lockedDown() && a.active {
		a.blockUserFlatpaks()
	}
}

// measure zählt die Zeit seit dem letzten Aufruf. Gezählt wird höchstens zwei
// Intervalle – nach Ruhezustand o. Ä. keine Riesensprünge. Angefangene Sekunden
// werden mitgenommen, nicht abgeschnitten. Gemessen über die Laufzeit seit
// Systemstart, nicht über die verstellbare PC-Uhr.
func (a *Agent) measure(now time.Time) {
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
	a.active = a.Sys.SessionActive(a.uid)
	a.game = ""
	if !a.active {
		return
	}
	day := protocol.Day(local)
	a.st.Totals[day] += elapsed
	a.game, a.gamePID = a.Sys.RunningGame(a.uid, a.gamePID)
	if a.game != "" {
		if a.st.Games[day] == nil {
			a.st.Games[day] = map[string]int{}
		}
		a.st.Games[day][a.game] += elapsed
	}
}

// Handle übernimmt einen Befehl der Eltern-App, setzt ihn sofort durch und
// antwortet mit dem aktuellen Stand. Ohne Desired/Release nur Stand abfragen.
func (a *Agent) Handle(req protocol.Request) protocol.Status {
	var load *protocol.Load
	if req.Load {
		load = a.load.read() // vor der Sperre: hält Zeitkontrolle nie auf
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.Now()
	if req.DeviceID != "" && req.DeviceID != a.Cfg.DeviceID {
		return protocol.Status{DeviceID: a.Cfg.DeviceID, Error: "Befehl gilt einem anderen Gerät"}
	}
	a.measure(now) // Zeit bis jetzt nach der alten Regel zählen
	stale := req.Seq != 0 && req.Seq < a.st.LastSeq
	if !stale && req.Seq != 0 {
		a.st.LastSeq = req.Seq
	}
	// gilt auch, wenn gerade ein neuerer Abgleich ankam (kein „stale“)
	// und beim Wiederholen: Der erste Versuch könnte gescheitert sein
	uninstall := req.Uninstall && req.DeviceID != ""
	if uninstall { // zuerst: Klappt es nicht, gelten die Regeln unverändert weiter
		if err := a.Sys.Uninstall(); err != nil {
			return protocol.Status{DeviceID: a.Cfg.DeviceID, Error: "Deinstallation nicht gestartet: " + err.Error()}
		}
	}
	switch d := req.Desired; {
	case a.st.Removing && !uninstall:
		// wird gerade entfernt
	case stale && !uninstall:
		// verspätet angekommen – ein neuerer Befehl gilt schon
	case req.Release || uninstall:
		log.Printf("Von der Eltern-App entfernt – Regeln gelöscht.")
		a.st.Configured, a.st.Rules, a.st.Bonus, a.st.BlockedDay = false, protocol.ChildRules{}, map[string]int{}, ""
		a.st.Peers, a.st.ShutdownAt = map[string]map[string]int{}, nil
		a.st.GroupKey, a.st.PeerHosts, a.st.PeerHeard = nil, map[string][]string{}, map[string]PeerAddr{}
		a.st.Blocked = nil
	case d != nil:
		a.apply(d, now)
	}
	a.enforce(now)
	a.applyLockdown()
	a.st.Removing = a.st.Removing || uninstall
	a.save(req.Release || uninstall) // Regeländerungen schreibt save ohnehin sofort
	st := a.status(now)
	st.Stale, st.Load, st.Uninstalling = stale, load, a.st.Removing
	return st
}

func (a *Agent) apply(d *protocol.Desired, now time.Time) {
	a.st.ClockOffset = d.ParentTime.Sub(now).Round(time.Second)
	a.st.SyncTime, a.st.LastKnown = d.ParentTime, d.ParentTime
	a.st.SyncBoot, a.st.SyncUptime = a.Sys.BootClock()
	if d.TimeZone != "" && d.TimeZone != a.st.TimeZone {
		a.st.TimeZone = d.TimeZone
		a.setZone(d.TimeZone)
	}
	a.st.Configured, a.st.Rules, a.st.BlockedDay = true, d.Rules, d.BlockedDay
	a.st.Bonus = maps.Clone(d.Bonus)
	a.st.ensureMaps()
	// Geräteliste ersetzen; je Gerät und Tag zählt der höchste je gemeldete Stand.
	peers := map[string]map[string]int{}
	for dev, days := range d.Peers {
		if dev == a.Cfg.DeviceID {
			continue
		}
		peers[dev] = map[string]int{}
		for day, sec := range days {
			peers[dev][day] = max(a.st.Peers[dev][day], min(max(sec, 0), 86400))
		}
	}
	a.st.Peers = peers
	if !bytes.Equal(a.st.GroupKey, d.GroupKey) || a.peerSince.IsZero() {
		a.peerSince = a.clock(now) // (neuer) Schlüssel: Abgleich beginnt jetzt
	}
	a.st.GroupKey, a.st.PeerHosts = d.GroupKey, maps.Clone(d.PeerHosts)
	a.st.ensureMaps()
	maps.DeleteFunc(a.st.PeerHeard, func(dev string, _ PeerAddr) bool { _, ok := peers[dev]; return !ok })
	for day, sec := range d.Own {
		a.st.Totals[day] = max(a.st.Totals[day], min(max(sec, 0), 86400))
	}
	a.st.ShutdownAt = d.ShutdownAt
	if d.ShutdownAt != nil && a.st.ShutdownDone != nil && d.ShutdownAt.Equal(*a.st.ShutdownDone) {
		a.st.ShutdownAt = nil // schon erledigt
	}
}

func (a *Agent) status(now time.Time) protocol.Status {
	return protocol.Status{
		DeviceID: a.Cfg.DeviceID, Hostname: a.hostname, Version: Version, ChildIsAdmin: a.childAdm,
		Active: a.active, GameAppID: a.game, Locked: a.st.Locked, PeerError: a.peerErr,
		PeerSince: a.peerSince, PeerSeen: a.peerSeen(), Addrs: localAddrs(),
		Blocked: slices.Clone(a.st.Blocked), ExecError: a.execErrorIfOn(),
		Totals: maps.Clone(a.st.Totals), GamesToday: maps.Clone(a.st.Games[protocol.Day(a.clock(now))]),
		ShutdownAt: a.st.ShutdownAt, ShutdownDone: a.st.ShutdownDone,
	}
}

// used: heute genutzte Sekunden des Kindes auf allen seinen Geräten.
func (a *Agent) used(day string) int {
	used := a.st.Totals[day]
	for _, days := range a.st.Peers {
		used += days[day]
	}
	return used
}

// remaining rechnet mit derselben Regel wie die Eltern-App – auch offline.
func (a *Agent) remaining(local time.Time) int {
	today := protocol.Day(local)
	return protocol.Remaining(a.st.Rules, a.st.Bonus[today], a.st.BlockedDay == today, a.used(today), local)
}

func (a *Agent) notify(title, body string) {
	log.Printf("Hinweis an %s: %s – %s", a.Cfg.User, title, body)
	go a.Sys.Notify(a.user, title, body) // darf hängen (D-Bus), ohne den Agenten aufzuhalten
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

// lockedDown: abgeriegelt UND von der Eltern-App eingerichtet (entfernt →
// Regel weg, wieder hinzugefügt → wieder da).
func (a *Agent) lockedDown() bool { return a.Cfg.Lockdown && a.st.Configured }

// applyLockdown schreibt die polkit-Regel – nur wenn sich der Stand ändert
// (beim Start immer einmal).
func (a *Agent) applyLockdown() {
	on := a.lockedDown()
	a.exec.Set(on, a.st.Rules.AllowedExec)
	// freigegebene Programme sind keine offenen Anfragen mehr
	a.st.Blocked = slices.DeleteFunc(a.st.Blocked, func(b protocol.Blocked) bool {
		return b.CanAllow() && slices.Contains(a.st.Rules.AllowedExec, b.SHA256)
	})
	if a.lockApplied != nil && *a.lockApplied == on {
		return
	}
	if err := a.Sys.SetLockdown(a.Cfg.User, on); err != nil {
		log.Printf("Sperr-Regel: %v", err)
		return
	}
	a.lockApplied = &on
}

// blockUserFlatpaks beendet Programme, die das Kind ohne Admin selbst
// installiert hat (flatpak --user) – Installieren geht ohne Rechte, Starten
// soll es nicht. Die Suche liest Dateien aus Prozessen des Kindes; sie läuft
// deshalb ohne Sperre im Hintergrund und nie doppelt – hängt sie, bleibt die
// Zeitkontrolle davon unberührt.
func (a *Agent) blockUserFlatpaks() {
	// Hängen kann die Suche nicht: jedes Lesen hat eine Zeitgrenze.
	if !a.flatpakScan.CompareAndSwap(false, true) {
		return
	}
	a.flatpakWG.Go(func() {
		defer a.flatpakScan.Store(false)
		for _, app := range a.Sys.KillUserFlatpaks(a.uid) {
			a.mu.Lock()
			a.warnOnce("flatpak:"+app, "Programm nicht erlaubt",
				app+" wurde ohne Erlaubnis installiert und deshalb beendet.")
			a.mu.Unlock()
		}
	})
}

// CheckFlatpaksForTest startet die Flatpak-Suche und wartet auf sie.
func (a *Agent) CheckFlatpaksForTest() {
	a.blockUserFlatpaks()
	a.flatpakWG.Wait()
}

func (a *Agent) logout() {
	if err := a.Sys.Logout(a.Cfg.User); err != nil {
		log.Printf("Abmelden: %v", err)
	}
}

func (a *Agent) enforce(now time.Time) {
	active := a.active
	local := a.clock(now)
	if day := protocol.Day(local); day != a.warnDay {
		a.warnDay = day
		clear(a.warned)
		a.pruneDays(local)
	}
	if !a.st.Configured {
		a.setLocked(false) // ohne Regeln (neu oder entfernt) nie gesperrt
		return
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
	a.handleShutdown(now)
}

func (a *Agent) handleShutdown(now time.Time) {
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
		if a.active {
			a.logout()
		}
		a.st.ShutdownDone, a.st.ShutdownAt = at, nil
		a.save(true) // vor dem Ausschalten sicher speichern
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
// Fall geht nach Stromausfall eine Minute Zählung verloren). force: sofort.
func (a *Agent) save(force bool) {
	now := a.Now()
	full, err := json.Marshal(&a.st)
	if err != nil {
		log.Printf("Zustand: %v", err)
		return
	}
	if bytes.Equal(full, a.saved) {
		return
	}
	keyState := a.st
	// Zähler und Uhr-Anker ändern sich bei jedem Befehl – sie allein lösen kein
	// sofortiges Schreiben aus (ein älterer Anker ist genauso gültig).
	keyState.Totals, keyState.Games, keyState.Peers, keyState.PeerHeard, keyState.LastKnown = nil, nil, nil, nil, time.Time{}
	keyState.SyncTime, keyState.SyncUptime, keyState.ClockOffset = time.Time{}, 0, 0
	// gesperrte Starts: nur eine neue Anfrage zählt, nicht Zähler/Zeit/Reihenfolge
	blocked := make([]string, 0, len(a.st.Blocked))
	for _, b := range a.st.Blocked {
		blocked = append(blocked, b.Key())
	}
	slices.Sort(blocked)
	keyState.Blocked = nil
	key, _ := json.Marshal(struct {
		S *State
		B []string
	}{&keyState, blocked})
	if !force && bytes.Equal(key, a.savedKey) && now.Sub(a.savedAt) < saveEvery {
		return
	}
	if err := fsutil.WriteJSON(a.StatePath, &a.st); err != nil {
		log.Printf("Zustand speichern: %v", err)
		return
	}
	a.saved, a.savedKey, a.savedAt = full, key, now
}

// RemainingNow: aktuelle Restzeit in Sekunden (für Tests und Diagnose).
func (a *Agent) RemainingNow() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.remaining(a.clock(a.Now()))
}

// pruneDays vergisst alte Tageswerte.
func (a *Agent) pruneDays(local time.Time) {
	protocol.PruneDays(a.st.Totals, local)
	protocol.PruneDays(a.st.Bonus, local)
	protocol.PruneDays(a.st.Games, local)
	for _, days := range a.st.Peers {
		protocol.PruneDays(days, local)
	}
}

// ExecPolicy: die Programmstart-Sperre (für die fanotify-Schleife).
func (a *Agent) ExecPolicy() *ExecPolicy { return a.exec }

// SetExecError meldet, dass die Programmstart-Sperre nicht läuft ("" = läuft).
func (a *Agent) SetExecError(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	if msg != "" && msg != a.execErr { // nur Änderungen protokollieren (kommt alle 2 s)
		log.Printf("Programmstart-Sperre: %s", msg)
	}
	a.execErr = msg
}

func (a *Agent) execErrorIfOn() string {
	if a.lockedDown() {
		return a.execErr
	}
	return ""
}

// recordBlocked merkt sich einen gesperrten Start als Anfrage an die Eltern
// (höchstens 30, eine Woche lang) und sagt es dem Kind.
func (a *Agent) recordBlocked(b protocol.Blocked) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cut := b.At.Add(-7 * 24 * time.Hour)
	a.st.Blocked = slices.DeleteFunc(a.st.Blocked, func(x protocol.Blocked) bool { return x.At.Before(cut) })
	if i := slices.IndexFunc(a.st.Blocked, func(x protocol.Blocked) bool { return x.Key() == b.Key() }); i >= 0 {
		b.Count += a.st.Blocked[i].Count
		a.st.Blocked = slices.Delete(a.st.Blocked, i, i+1)
	}
	a.st.Blocked = slices.Insert(a.st.Blocked, 0, b)
	if len(a.st.Blocked) > 30 {
		a.st.Blocked = a.st.Blocked[:30]
	}
	msg := b.Name + " darf nicht gestartet werden – deine Eltern wurden gefragt."
	if !b.CanAllow() {
		msg = b.Name + " darf nicht gestartet werden."
	}
	a.warnOnce("exec:"+b.Key(), "Programm gesperrt", msg)
	a.save(false)
}
