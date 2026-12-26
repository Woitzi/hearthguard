// Package server ist der Eltern-Server: Weboberfläche + API für die Agenten.
package server

import (
	"cmp"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Woitzi/hearthguard/internal/fsutil"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

//go:embed web
var webFS embed.FS

const (
	onlineWindow  = 60 * time.Second
	pairingTTL    = 15 * time.Minute
	maxBodySize   = 16 << 10
	maxReportDays = 64 // so viele Tage nimmt ein Bericht höchstens mit
	// Offline gesammelte Zeit kann groß sein, aber nie mehr als ein Tag pro Tag.
	maxDaySeconds = 86400
)

var (
	appIDRe      = regexp.MustCompile(`^[0-9]{1,10}$`)
	errNotFound  = errors.New("nicht gefunden")
	errBadReport = errors.New("ungültiger Bericht")
)

type Server struct {
	store    *Store
	sessions *sessions
	tmpl     *template.Template
	now      func() time.Time
	loc      *time.Location
	// SecureCookies: Cookie nur über HTTPS senden (bei TLS oder Reverse-Proxy).
	SecureCookies bool

	lookupMu sync.Mutex
	lookedUp map[string]bool
	// gameLookup holt den Spielnamen zu einer AppID (in Tests ersetzbar).
	gameLookup func(appID string) (string, error)
}

// New: loc ist die Zeitzone des Haushalts (Tageswechsel, Sperrzeiten).
func New(store *Store, loc *time.Location) (*Server, error) {
	tmpl, err := template.New("").Funcs(template.FuncMap{
		"minutes": func(sec int) int { return (sec + 59) / 60 },
		"list":    func(a ...string) []string { return a },
	}).ParseFS(webFS, "web/*.html")
	if err != nil {
		return nil, err
	}
	return &Server{
		store:      store,
		sessions:   newSessions(),
		tmpl:       tmpl,
		now:        time.Now,
		loc:        loc,
		lookedUp:   map[string]bool{},
		gameLookup: steamGameName,
	}, nil
}

// clock: aktuelle Zeit in der Zeitzone des Haushalts.
func (srv *Server) clock() time.Time { return srv.now().In(srv.loc) }

// InitialPasswordFile: hier steht das Startpasswort (nur für den Besitzer lesbar),
// bis die Eltern es ändern. Bewusst nicht im Protokoll – Protokolle (z. B. von
// Docker oder journald) werden lange aufbewahrt und sind oft breiter lesbar.
func (srv *Server) InitialPasswordFile() string {
	return filepath.Join(srv.store.dir, "startpasswort.txt")
}

// EnsurePassword legt beim ersten Start ein Zufallspasswort an und schreibt es
// in InitialPasswordFile. Rückgabe true = neu angelegt.
func (srv *Server) EnsurePassword() (bool, error) {
	created := false
	err := srv.store.Change(func(d *data) (bool, error) {
		if d.PasswordHash != "" {
			return false, nil
		}
		pw := randomToken(9)
		h, err := HashPassword(pw)
		if err != nil {
			return false, err
		}
		if err := fsutil.WriteFileSync(srv.InitialPasswordFile(), []byte(pw+"\n")); err != nil {
			return false, err
		}
		d.PasswordHash, created = h, true
		return true, nil
	})
	return created, err
}

// SetPassword setzt das Eltern-Passwort neu, meldet alle Sitzungen ab und
// löscht die Datei mit dem Startpasswort.
func (srv *Server) SetPassword(pw string) error {
	h, err := HashPassword(pw)
	if err != nil {
		return err
	}
	if err := srv.store.Update(func(d *data) error { d.PasswordHash = h; return nil }); err != nil {
		return err
	}
	srv.sessions.dropAll()
	if err := os.Remove(srv.InitialPasswordFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("Startpasswort-Datei löschen: %v", err)
	}
	return nil
}

func (srv *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(webFS, "web/static")
	files := http.StripPrefix("/static/", http.FileServerFS(static))
	mux.HandleFunc("GET /static/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "max-age=3600")
		files.ServeHTTP(w, r)
	})

	mux.HandleFunc("GET /login", srv.loginPage)
	mux.HandleFunc("POST /login", srv.login)
	mux.HandleFunc("POST /logout", srv.parent(srv.logout))
	mux.HandleFunc("GET /{$}", srv.parent(srv.dashboard))

	mux.HandleFunc("POST /child", srv.parent(srv.addChild))
	mux.HandleFunc("POST /child/{id}/settings", srv.parent(srv.childSettings))
	mux.HandleFunc("POST /child/{id}/bonus", srv.parent(srv.childBonus))
	mux.HandleFunc("POST /child/{id}/block", srv.parent(srv.childBlock))
	mux.HandleFunc("POST /child/{id}/unblock", srv.parent(srv.childUnblock))
	mux.HandleFunc("POST /child/{id}/pair", srv.parent(srv.childPair))
	mux.HandleFunc("POST /child/{id}/delete", srv.parent(srv.childDelete))
	mux.HandleFunc("POST /device/{id}/shutdown", srv.parent(srv.deviceShutdown))
	mux.HandleFunc("POST /device/{id}/shutdown/cancel", srv.parent(srv.deviceShutdownCancel))
	mux.HandleFunc("POST /device/{id}/delete", srv.parent(srv.deviceDelete))
	mux.HandleFunc("POST /password", srv.parent(srv.changePassword))

	mux.HandleFunc("POST /api/v1/pair", srv.apiPair)
	mux.HandleFunc("POST /api/v1/report", srv.apiReport)
	// CSRF-Schutz aus der Standardbibliothek: lehnt Formulare fremder Seiten ab;
	// Agent-Anfragen (ohne Browser-Header) sind nicht betroffen.
	return securityHeaders(http.NewCrossOriginProtection().Handler(mux))
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; form-action 'self'")
		hd.Set("X-Content-Type-Options", "nosniff")
		// same-origin statt no-referrer: sonst sendet der Browser „Origin: null“ und der CSRF-Schutz lehnt ab.
		hd.Set("Referrer-Policy", "same-origin")
		h.ServeHTTP(w, r)
	})
}

// parent: nur für angemeldete Eltern.
func (srv *Server) parent(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !srv.loggedIn(r) {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		h(w, r)
	}
}

// back: zurück zur Übersicht, optional mit Hinweis (?msg=…).
func back(w http.ResponseWriter, r *http.Request, msg string) {
	url := "/"
	if msg != "" {
		url += "?msg=" + msg
	}
	http.Redirect(w, r, url, http.StatusSeeOther)
}

// finish beantwortet ein Formular je nach Ergebnis.
func finish(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errNotFound):
		http.NotFound(w, r)
	case err != nil:
		httpError(w, err)
	default:
		back(w, r, "")
	}
}

func httpError(w http.ResponseWriter, err error) {
	log.Printf("Fehler: %v", err)
	http.Error(w, "Interner Fehler", http.StatusInternalServerError)
}

// ---------- Anmeldung ----------

func (srv *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	srv.render(w, "login.html", map[string]any{"Error": r.URL.Query().Get("e")})
}

func (srv *Server) login(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !srv.sessions.beginAttempt(ip) {
		http.Redirect(w, r, "/login?e=gesperrt", http.StatusSeeOther)
		return
	}
	var hash string
	srv.store.View(func(d *data) { hash = d.PasswordHash })
	if hash == "" || !checkPassword(hash, r.FormValue("password")) {
		http.Redirect(w, r, "/login?e=falsch", http.StatusSeeOther)
		return
	}
	srv.sessions.succeeded(ip)
	http.SetCookie(w, &http.Cookie{
		Name: sessionName, Value: srv.sessions.create(), Path: "/",
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: srv.SecureCookies,
		MaxAge: int(sessionTTL.Seconds()),
	})
	back(w, r, "")
}

func (srv *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionName); err == nil {
		srv.sessions.drop(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionName, Value: "", Path: "/", MaxAge: -1})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (srv *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var hash string
	srv.store.View(func(d *data) { hash = d.PasswordHash })
	if !checkPassword(hash, r.FormValue("old")) {
		back(w, r, "pw-falsch")
		return
	}
	pw := r.FormValue("new")
	if len(pw) < 8 {
		back(w, r, "pw-kurz")
		return
	}
	if err := srv.SetPassword(pw); err != nil {
		httpError(w, err)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// ---------- Dashboard ----------

// Views enthalten Kopien, keine Zeiger auf gemeinsame Daten: die Vorlage
// läuft ohne Sperre, während Agenten gleichzeitig Berichte schreiben.
type childView struct {
	ID, Name, From, Until      string
	LimitMin                   int
	Used, Allowance, Remaining int
	Bedtime, Blocked           bool
	Devices                    []deviceView
	Games                      []gameView
	Pairing                    *Pairing
}

type deviceView struct {
	ID, Name, GameName string
	Online, Active     bool
	ShutdownAt         string // „HH:MM“, leer = kein Termin
}

type gameView struct {
	Name    string
	Seconds int
}

func (srv *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	now := srv.clock()
	day := now.Format(dayFmt)
	var children []childView
	srv.store.View(func(d *data) {
		for _, c := range d.Children {
			rules := c.rules(day)
			cv := childView{
				ID: c.ID, Name: c.Name, From: c.From, Until: c.Until, LimitMin: c.LimitMin,
				Used: c.Usage[day], Allowance: rules.LimitSeconds + rules.BonusSeconds,
				Remaining: c.remaining(now), Blocked: rules.Blocked,
				Bedtime: protocol.WindowRemaining(c.From, c.Until, now) == 0,
			}
			for _, dev := range d.devicesOf(c.ID) {
				dv := deviceView{
					ID: dev.ID, Name: dev.Name, Active: dev.Active,
					Online:   now.Sub(dev.LastSeen) < onlineWindow,
					GameName: gameName(d, dev.GameAppID),
				}
				if dev.ShutdownAt != nil {
					dv.ShutdownAt = dev.ShutdownAt.In(srv.loc).Format("15:04")
				}
				cv.Devices = append(cv.Devices, dv)
			}
			for id, sec := range c.GameUsage[day] {
				cv.Games = append(cv.Games, gameView{Name: gameName(d, id), Seconds: sec})
			}
			slices.SortFunc(cv.Games, func(a, b gameView) int { return cmp.Compare(b.Seconds, a.Seconds) })
			for _, p := range d.Pairings {
				if p.ChildID == c.ID && now.Before(p.Expires) {
					pc := *p
					cv.Pairing = &pc
				}
			}
			children = append(children, cv)
		}
	})
	srv.render(w, "dashboard.html", map[string]any{
		"Children": children,
		"Msg":      r.URL.Query().Get("msg"),
		"Host":     r.Host,
		"Scheme":   map[bool]string{true: "https", false: "http"}[r.TLS != nil || srv.SecureCookies],
	})
}

func gameName(d *data, appID string) string {
	if appID == "" {
		return ""
	}
	if n := d.GameNames[appID]; n != "" {
		return n
	}
	return "Steam-Spiel " + appID
}

func (srv *Server) render(w http.ResponseWriter, name string, v any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := srv.tmpl.ExecuteTemplate(w, name, v); err != nil {
		log.Printf("Vorlage %s: %v", name, err)
	}
}

// ---------- Kinder ----------

func formInt(r *http.Request, key string, lo, hi int) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(r.FormValue(key)))
	return n, err == nil && n >= lo && n <= hi
}

func validHM(s string) bool {
	_, ok := protocol.ParseHM(s)
	return s == "" || ok
}

func cleanName(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	return s
}

// mutate sucht ein Kind bzw. Gerät über die ID im Pfad und ändert es (unbekannt → 404).
func mutate[T any](srv *Server, w http.ResponseWriter, r *http.Request,
	find func(*data, string) *T, fn func(*data, *T)) {
	finish(w, r, srv.store.Update(func(d *data) error {
		x := find(d, r.PathValue("id"))
		if x == nil {
			return errNotFound
		}
		fn(d, x)
		return nil
	}))
}

func (srv *Server) updateChild(w http.ResponseWriter, r *http.Request, fn func(*data, *Child)) {
	mutate(srv, w, r, (*data).child, fn)
}

func (srv *Server) updateDevice(w http.ResponseWriter, r *http.Request, fn func(*data, *Device)) {
	mutate(srv, w, r, (*data).device, fn)
}

func (srv *Server) addChild(w http.ResponseWriter, r *http.Request) {
	name := cleanName(r.FormValue("name"))
	limit, ok := formInt(r, "limit", 0, 1440)
	if name == "" || !ok {
		back(w, r, "eingabe")
		return
	}
	c := &Child{ID: randomToken(6), Name: name, LimitMin: limit}
	c.ensureMaps()
	finish(w, r, srv.store.Update(func(d *data) error { d.Children = append(d.Children, c); return nil }))
}

func (srv *Server) childSettings(w http.ResponseWriter, r *http.Request) {
	name := cleanName(r.FormValue("name"))
	limit, ok := formInt(r, "limit", 0, 1440)
	from, until := r.FormValue("from"), r.FormValue("until")
	if name == "" || !ok || !validHM(from) || !validHM(until) || (from == "") != (until == "") {
		back(w, r, "eingabe")
		return
	}
	srv.updateChild(w, r, func(_ *data, c *Child) {
		c.Name, c.LimitMin, c.From, c.Until = name, limit, from, until
	})
}

func (srv *Server) childBonus(w http.ResponseWriter, r *http.Request) {
	m, ok := formInt(r, "minutes", -1440, 1440)
	if !ok {
		back(w, r, "eingabe")
		return
	}
	day := srv.clock().Format(dayFmt)
	srv.updateChild(w, r, func(_ *data, c *Child) {
		c.BonusMin[day] += m
		if m > 0 {
			c.BlockedDay = "" // Zeit geben hebt die Sperre auf
		}
	})
}

// childBlock: „Jetzt sperren“ – Restzeit heute 0. Der Agent meldet ab und sperrt
// das Konto, sodass auch die automatische Anmeldung (Gaming Mode) scheitert.
// Gilt bis Mitternacht oder bis die Eltern wieder freigeben – auch offline.
func (srv *Server) childBlock(w http.ResponseWriter, r *http.Request) {
	day := srv.clock().Format(dayFmt)
	srv.updateChild(w, r, func(_ *data, c *Child) { c.BlockedDay = day })
}

func (srv *Server) childUnblock(w http.ResponseWriter, r *http.Request) {
	srv.updateChild(w, r, func(_ *data, c *Child) { c.BlockedDay = "" })
}

// Kopplungscode: 8 Zeichen ohne verwechselbare Zeichen (0/O, 1/I/l).
const codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func newPairCode() string {
	raw := make([]byte, 8)
	rand.Read(raw)
	for i := range raw {
		raw[i] = codeAlphabet[int(raw[i])%len(codeAlphabet)] // 256 % 32 == 0 → gleichverteilt
	}
	return string(raw[:4]) + "-" + string(raw[4:])
}

func (srv *Server) childPair(w http.ResponseWriter, r *http.Request) {
	now := srv.now()
	srv.updateChild(w, r, func(d *data, c *Child) {
		// abgelaufene Codes und ältere Codes dieses Kindes entfernen
		d.Pairings = slices.DeleteFunc(d.Pairings, func(p *Pairing) bool {
			return !now.Before(p.Expires) || p.ChildID == c.ID
		})
		d.Pairings = append(d.Pairings, &Pairing{Code: newPairCode(), ChildID: c.ID, Expires: now.Add(pairingTTL)})
	})
}

func (srv *Server) childDelete(w http.ResponseWriter, r *http.Request) {
	srv.updateChild(w, r, func(d *data, c *Child) {
		d.Children = slices.DeleteFunc(d.Children, func(x *Child) bool { return x == c })
		d.Devices = slices.DeleteFunc(d.Devices, func(x *Device) bool { return x.ChildID == c.ID })
		d.Pairings = slices.DeleteFunc(d.Pairings, func(x *Pairing) bool { return x.ChildID == c.ID })
	})
}

// ---------- Geräte ----------

func (srv *Server) deviceShutdown(w http.ResponseWriter, r *http.Request) {
	m, ok := formInt(r, "minutes", 0, 24*60)
	if !ok {
		back(w, r, "eingabe")
		return
	}
	at := srv.now().Add(time.Duration(m) * time.Minute).Truncate(time.Second)
	srv.updateDevice(w, r, func(_ *data, dev *Device) { dev.ShutdownAt = &at })
}

func (srv *Server) deviceShutdownCancel(w http.ResponseWriter, r *http.Request) {
	srv.updateDevice(w, r, func(_ *data, dev *Device) { dev.ShutdownAt = nil })
}

func (srv *Server) deviceDelete(w http.ResponseWriter, r *http.Request) {
	srv.updateDevice(w, r, func(d *data, dev *Device) {
		d.Devices = slices.DeleteFunc(d.Devices, func(x *Device) bool { return x == dev })
	})
}

// ---------- API für Agenten ----------

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodySize)).Decode(v); err != nil {
		http.Error(w, "ungültige Anfrage", http.StatusBadRequest)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("JSON: %v", err)
	}
}

// apiError beantwortet eine Agent-Anfrage mit Fehler; true = es gab einen.
func apiError(w http.ResponseWriter, err error, notFound string, status int) bool {
	switch {
	case errors.Is(err, errNotFound):
		http.Error(w, notFound, status)
	case err != nil:
		httpError(w, err)
	default:
		return false
	}
	return true
}

func (srv *Server) apiPair(w http.ResponseWriter, r *http.Request) {
	var req protocol.PairRequest
	if !readJSON(w, r, &req) {
		return
	}
	code := strings.ToUpper(strings.TrimSpace(req.Code))
	now := srv.now()
	token := randomToken(32)
	var resp protocol.PairResponse
	err := srv.store.Update(func(d *data) error {
		i := slices.IndexFunc(d.Pairings, func(p *Pairing) bool {
			return subtle.ConstantTimeCompare([]byte(p.Code), []byte(code)) == 1 &&
				now.Before(p.Expires) && d.child(p.ChildID) != nil
		})
		if i < 0 {
			return errNotFound
		}
		dev := &Device{
			ID: randomToken(9), Name: cmp.Or(cleanName(req.Hostname), "Kinder-PC"),
			ChildID: d.Pairings[i].ChildID, TokenHash: hashToken(token), Applied: map[string]int{},
		}
		d.Devices = append(d.Devices, dev)
		d.Pairings = slices.Delete(d.Pairings, i, i+1) // Code nur einmal gültig
		resp = protocol.PairResponse{DeviceID: dev.ID, Token: token}
		return nil
	})
	if !apiError(w, err, "Code ungültig oder abgelaufen", http.StatusForbidden) {
		writeJSON(w, resp)
	}
}

func (srv *Server) apiReport(w http.ResponseWriter, r *http.Request) {
	devID := r.Header.Get("X-Device-ID")
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	var rep protocol.Report
	if !readJSON(w, r, &rep) {
		return
	}
	if !appIDRe.MatchString(rep.GameAppID) {
		rep.GameAppID = ""
	}
	now := srv.clock()
	day := now.Format(dayFmt)
	var reply protocol.Reply
	var unknownGame string
	err := srv.store.Change(func(d *data) (bool, error) {
		dev := d.device(devID)
		if dev == nil || subtle.ConstantTimeCompare([]byte(dev.TokenHash), []byte(hashToken(token))) != 1 {
			return false, errNotFound
		}
		c := d.child(dev.ChildID)
		if c == nil {
			return false, errNotFound
		}
		if len(rep.Totals) > maxReportDays {
			return false, errBadReport
		}
		save := false
		for uday, total := range rep.Totals {
			total = min(max(total, 0), maxDaySeconds)
			if _, err := time.Parse(dayFmt, uday); err != nil {
				continue
			}
			// Nur der Zuwachs gegenüber dem schon angerechneten Stand zählt.
			// Kleinerer Stand = Agent hat neu angefangen (Zustand verloren).
			sec := total - dev.Applied[uday]
			if total < dev.Applied[uday] {
				sec = total
			}
			dev.Applied[uday] = total
			if sec == 0 {
				continue
			}
			c.Usage[uday] += sec
			save = true
			// Spielzeit zählt nur für heute: die AppID gilt für den Moment des Berichts.
			if rep.GameAppID != "" && uday == day {
				if c.GameUsage[day] == nil {
					c.GameUsage[day] = map[string]int{}
				}
				c.GameUsage[day][rep.GameAppID] += sec
				if _, ok := d.GameNames[rep.GameAppID]; !ok {
					unknownGame = rep.GameAppID
				}
			}
		}
		if rep.ShutdownDone != nil && dev.ShutdownAt != nil && dev.ShutdownAt.Equal(*rep.ShutdownDone) {
			dev.ShutdownAt = nil
			save = true
		}
		if save {
			d.pruneOnce(now)
		}
		dev.LastSeen, dev.Active, dev.GameAppID = now, rep.SessionActive, rep.GameAppID
		reply = protocol.Reply{
			ServerTime: now, TimeZone: srv.loc.String(), Day: day,
			Rules: c.rules(day), UsedSeconds: c.Usage[day], ShutdownAt: dev.ShutdownAt,
		}
		return save, nil
	})
	if errors.Is(err, errBadReport) {
		http.Error(w, "zu viele Tage im Bericht", http.StatusBadRequest)
		return
	}
	if apiError(w, err, "Gerät unbekannt", http.StatusUnauthorized) {
		return
	}
	if unknownGame != "" {
		go srv.lookupGameName(unknownGame)
	}
	writeJSON(w, reply)
}

// lookupGameName holt den Namen einmal pro Serverlauf und AppID.
func (srv *Server) lookupGameName(appID string) {
	srv.lookupMu.Lock()
	if srv.lookedUp[appID] {
		srv.lookupMu.Unlock()
		return
	}
	srv.lookedUp[appID] = true
	srv.lookupMu.Unlock()

	name, err := srv.gameLookup(appID)
	if err != nil {
		log.Printf("Spielname %s: %v", appID, err)
		return
	}
	if err := srv.store.Update(func(d *data) error { d.GameNames[appID] = name; return nil }); err != nil {
		log.Printf("Spielname speichern: %v", err)
	}
}

// ListenAndServe startet den Server (mit TLS, wenn Zertifikat angegeben).
func (srv *Server) ListenAndServe(addr, certFile, keyFile string) error {
	hs := &http.Server{
		Addr: addr, Handler: srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second,
	}
	if certFile != "" {
		return hs.ListenAndServeTLS(certFile, keyFile)
	}
	return hs.ListenAndServe()
}
